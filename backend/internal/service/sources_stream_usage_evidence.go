package service

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// StreamUsageEvidence records observations from one upstream HTTP stream.
// No frame, error text, response ID or upstream-supplied reason is retained.
// A terminal event alone does not certify the counters used for billing.
type StreamUsageEvidence struct {
	Protocol          string `json:"protocol"`
	InitialUsage      bool   `json:"initial_usage"`
	CumulativeUsage   bool   `json:"cumulative_usage"`
	TerminalUsage     bool   `json:"terminal_usage"`
	TerminalEvent     string `json:"terminal_event,omitempty"`
	EndReason         string `json:"end_reason"`
	DownstreamAborted bool   `json:"downstream_aborted"`
}

// Validate the three labels again at the storage boundary, including when a
// future producer constructs an evidence record without the stream parser.
func (m StreamUsageEvidence) safeLabels() bool {
	switch m.Protocol {
	case "responses", "messages", "chat":
	default:
		return false
	}
	var known StreamUsageEvidence
	known.terminal(m.TerminalEvent)
	if known.TerminalEvent != m.TerminalEvent {
		return false
	}
	switch m.EndReason {
	case "eof", "read_error", "timeout", "canceled", "limit":
		return true
	default:
		return m.EndReason != "" && known.EndReason == m.EndReason
	}
}

// Only the upstream parser supplies these facts. Never reconstruct them from
// the final token count, the downstream status or a previous forwarding turn.
func (e *UsageEvidence) withStreamUsage(log *UsageLog, observed *StreamUsageEvidence) *UsageEvidence {
	if log.Stream && !log.OpenAIWSMode && e.Kind == "usage" && observed != nil {
		e.StreamUsage = evidenceValue(observed)
	}
	return e
}

// The event name, envelope and embedded response must agree before evidence
// can report success. Never change the event passed to the usage parser.
func (m *StreamUsageEvidence) responsesFrame(event, name, data string) {
	switch name {
	case "error", "response.failed", "response.incomplete", "response.canceled", "response.cancelled":
		m.terminal(name)
	default:
		if sourcesResponsesCompletion(event) && name != "" && name != "message" && name != event {
			return
		}
	}
	m.responsesEvent(event, data)
}

// A hint only. Check the same quoted literal as the generic path before
// consulting the JSON parser, even for malformed or truncated input.
func streamMentionsError(data string) bool {
	const key = `"error"`
	for range 8 {
		if len(data) < len(key) {
			return false
		}
		// Match the first r instead of starting at each JSON quote.
		i := strings.IndexByte(data[2:], 'r')
		if i < 0 {
			return false
		}
		if strings.HasPrefix(data[i:], key) {
			return true
		}
		data = data[i+1:]
	}
	return strings.Contains(data, key)
}

func (m *StreamUsageEvidence) responsesEvent(event, data string) {
	if strings.TrimSpace(data) == "[DONE]" {
		m.terminal("[DONE]")
		return
	}
	if !sourcesResponsesCompletion(event) {
		if openAIStreamEventTypeIsTerminal(event) {
			m.terminal(event)
		} else if streamMentionsError(data) && openAIResponsesCompletedHasError(streamEventBytes(data)) {
			m.terminal("error")
		}
		return
	}
	if !gjson.Valid(data) || !gjson.Parse(data).IsObject() {
		return
	}
	if toolLimitFailedCompletion(streamEventBytes(data)) {
		m.terminal("response.failed")
		return
	}
	// An event header can supply an absent type, but cannot repair a
	// malformed one. Do not pick a winner among repeated JSON fields.
	if kind := gjson.Get(data, "type"); kind.Exists() && (kind.Type != gjson.String || strings.TrimSpace(kind.Str) != event) {
		return
	}
	if _, duplicate := requestmodel.ConflictingField("", streamEventBytes(data)); duplicate {
		return
	}
	if response := gjson.Get(data, "response"); response.Exists() && !response.IsObject() {
		return
	}
	for _, prefix := range []string{"response.", ""} {
		status := gjson.Get(data, prefix+"status")
		if status.Exists() && status.Str != "completed" {
			switch strings.TrimSpace(status.Str) {
			case "canceled", "cancelled":
				m.terminal("response.canceled")
			default:
				m.terminal("response.incomplete")
			}
			return
		}
		if gjson.Get(data, prefix+"incomplete_details").Type != gjson.Null {
			m.terminal("response.incomplete")
			return
		}
	}
	m.terminal(event)
}

// Compatibility converters may flush an unterminated frame at EOF. Preserve
// that behavior for delivery and billing, but do not count it as evidence.
func (m *StreamUsageEvidence) compatFrame(frame openAICompatSSEFrame, event string, dispatched bool) *StreamUsageEvidence {
	if !dispatched || frame.ambiguous {
		return nil
	}
	m.responsesFrame(strings.TrimSpace(event), frame.EventType, frame.Data)
	return m
}

func (m *StreamUsageEvidence) responsesUsage(event string) {
	switch {
	case openAIStreamEventTypeIsTerminal(event):
		m.TerminalUsage = m.TerminalEvent != "" && m.TerminalEvent != "[DONE]"
	case event == "response.created" || event == "response.queued":
		m.InitialUsage = true
	default:
		m.CumulativeUsage = true
	}
}

func (m *StreamUsageEvidence) messagesPatch(event string, patch *sseUsagePatch) {
	if patch == nil {
		return
	}
	switch event {
	case "message_start":
		m.InitialUsage = m.InitialUsage || patch.inputTokens > 0 || patch.outputTokens > 0 ||
			patch.cacheReadInputTokens > 0 || patch.cacheCreationInputTokens > 0 ||
			patch.cacheCreation5mTokens > 0 || patch.cacheCreation1hTokens > 0 || patch.promptTokens > 0
	case "message_delta":
		m.CumulativeUsage = m.CumulativeUsage || patch.hasOutputTokens
	}
}

func (m *StreamUsageEvidence) chatUsage(usage *OpenAIUsage, trailer bool) {
	if !openAIUsageHasTokens(usage) {
		return
	}
	switch {
	case trailer:
		m.TerminalUsage = true
	case m.InitialUsage:
		m.CumulativeUsage = true
	default:
		m.InitialUsage = true
	}
}

// The event name is protocol data. Store only known tokens and never the
// string backing an upstream frame. A trailing sentinel cannot erase an
// earlier failure or upgrade a Responses stream to a completed response.
func (m *StreamUsageEvidence) terminal(event string) {
	// A later sentinel, stop reason or success cannot repair a contradiction.
	if m.TerminalEvent != "" {
		switch m.EndReason {
		case "failed":
			return
		case "incomplete", "canceled":
			if event != "error" && event != "response.failed" {
				return
			}
		case "completed":
			if event == "message_delta" || event == "finish_reason" {
				return
			}
		}
	}
	switch event {
	case "response.completed":
		m.TerminalEvent, m.EndReason = "response.completed", "completed"
	case "response.done":
		m.TerminalEvent, m.EndReason = "response.done", "completed"
	case "response.failed":
		m.TerminalEvent, m.EndReason = "response.failed", "failed"
	case "response.incomplete":
		m.TerminalEvent, m.EndReason = "response.incomplete", "incomplete"
	case "response.canceled", "response.cancelled":
		m.TerminalEvent, m.EndReason = "response.canceled", "canceled"
	case "error":
		m.TerminalEvent, m.EndReason = "error", "failed"
	case "message_stop":
		m.TerminalEvent, m.EndReason = "message_stop", "completed"
	case "message_delta":
		m.TerminalEvent, m.EndReason = "message_delta", "done"
	case "finish_reason":
		m.TerminalEvent, m.EndReason = "finish_reason", "done"
	case "[DONE]":
		if m.TerminalEvent == "" || m.TerminalEvent == "finish_reason" {
			m.TerminalEvent, m.EndReason = "[DONE]", "done"
		}
	}
}

func (m *StreamUsageEvidence) readError(err error) {
	if err == nil || errors.Is(err, io.EOF) || m.TerminalEvent != "" {
		return
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, errAnthropicNativeStreamIdle):
		m.EndReason = "timeout"
	case errors.Is(err, context.Canceled):
		m.EndReason = "canceled"
	default:
		m.EndReason = "read_error"
	}
}

func (m StreamUsageEvidence) snapshot(c *gin.Context, disconnected bool) *StreamUsageEvidence {
	if m.EndReason == "" {
		m.EndReason = "eof"
	}
	m.DownstreamAborted = disconnected || (c != nil && c.Request != nil && c.Request.Context().Err() == context.Canceled)
	return &m
}

// Line-oriented gateways may forward or meter data before a blank line.
// Keep tentative evidence separate: a partial frame must not upgrade the last
// confirmed observation. Store only fixed categories and flags, never wire data.
type streamUsageFrame struct {
	pending          StreamUsageEvidence
	header           string
	hasName          bool
	hasData, invalid bool
}

// The client-tool adapter rebuilds separators. The tool limiter preserves
// complete frames but can fold multiple upstream event fields into one.
func untrustedResponsesFraming(body io.Reader) bool {
	switch source := body.(type) {
	case *responsesClientToolStreamBody:
		return true
	case *toolLimitSSEBody:
		return source.ambiguousFrame.Load()
	default:
		return false
	}
}

// Only the scanner goroutine examines pending. Expansion returns its first
// line immediately and queues the rest, including the final synthetic blank.
// Carry provenance with each line: a later repair must not invalidate earlier
// observations, nor should it taint a subsequent independent upstream frame.
func (s *openAISSEJSONDocumentScanner) scanUsageLine(body io.Reader, synthetic *bool) bool {
	queued := len(s.pending) != 0
	if !s.Scan() {
		return false
	}
	*synthetic = untrustedResponsesFraming(body) || (s.repaired.Load() && (queued || len(s.pending) != 0))
	return true
}

func (f *streamUsageFrame) responsesLine(m *StreamUsageEvidence, line string, synthetic bool) {
	if synthetic {
		// The client-tool adapter also emits its own event separators. Only
		// a real upstream blank can reset the invalid frame for the next one.
		f.invalid = true
		if line == "" {
			return
		}
	}
	f.line(m, line)
}

// The native Responses reader can stop immediately after the terminal data
// line when the client disconnects. Check only bytes already in the scanner;
// never read ahead, alter a token or delay the existing return.
func streamUsageBoundary(split bufio.SplitFunc, buffered *bool) bufio.SplitFunc {
	return func(data []byte, eof bool) (int, []byte, error) {
		n, token, err := split(data, eof)
		*buffered = token != nil && n < len(data) && (data[n] == '\n' ||
			(data[n] == '\r' && n+1 < len(data) && data[n+1] == '\n'))
		return n, token, err
	}
}

func (f *streamUsageFrame) dispatch(m *StreamUsageEvidence) {
	if f.hasData && !f.invalid && (m.EndReason != "failed" || f.pending.EndReason == "failed") {
		*m = f.pending
	}
	*f = streamUsageFrame{}
}

func (f *streamUsageFrame) line(m *StreamUsageEvidence, line string) {
	if line == "" {
		f.dispatch(m)
		return
	}
	if name, ok := extractOpenAISSEEventLine(line); ok {
		if name == "error" || (m.Protocol == "responses" && name == "response.failed") {
			// A repeated event field can invalidate a positive observation,
			// but cannot conceal an explicit failure earlier in the same frame.
			m.terminal(name)
		}
		if f.hasData || f.hasName {
			f.invalid = true
		}
		f.hasName = true
		switch name {
		case "message_stop":
			f.header = "message_stop"
		case "message_start":
			f.header = "message_start"
		case "message_delta":
			f.header = "message_delta"
		case "", "message":
		default:
			f.header = "other"
		}
		return
	}
	data, ok := extractOpenAISSEDataLine(line)
	if !ok {
		return
	}
	// Never attach another frame's counters to an already closed stream.
	// Multiple physical data lines cannot be certified by a line parser.
	if f.hasData || m.TerminalEvent == "[DONE]" || m.EndReason == "completed" {
		f.invalid = true
	}
	f.hasData = true
	f.pending = *m
	if m.Protocol == "responses" {
		return
	}
	data = strings.TrimSpace(data)
	if data == "[DONE]" {
		f.pending.terminal("[DONE]")
		return
	}
	if strings.Contains(data, `"error"`) && (gjson.Get(data, "type").Str == "error" ||
		openAIResponsesCompletedHasError(streamEventBytes(data)) ||
		(m.Protocol == "chat" && gjson.Get(data, `choices.#(finish_reason=="error")`).Exists())) {
		m.terminal("error")
		f.pending = *m
		return
	}
	if m.Protocol != "messages" {
		return
	}
	// Skip the ubiquitous content deltas. A name alone cannot terminate a
	// message, and gjson.Get can extract a type even from truncated JSON.
	if !strings.Contains(data, "message_") && f.header != "message_stop" {
		return
	}
	kind := gjson.Get(data, "type").Str
	switch kind {
	case "message_start", "message_delta", "message_stop":
		if (f.header != "" && f.header != kind) || !gjson.Valid(data) {
			f.invalid = true
			return
		}
		if kind == "message_stop" {
			f.pending.terminal("message_stop")
		}
	default:
		if f.header == "message_stop" {
			f.invalid = true
		}
	}
}
