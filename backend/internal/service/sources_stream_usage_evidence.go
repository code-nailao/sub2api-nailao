package service

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/gin-gonic/gin"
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

func (m *StreamUsageEvidence) responsesEvent(event, data string) {
	if strings.TrimSpace(data) == "[DONE]" {
		m.terminal("[DONE]")
	} else if openAIStreamEventTypeIsTerminal(event) {
		// A provisional bare error can be superseded by a typed terminal.
		m.TerminalUsage = false
		m.terminal(event)
	}
}

func (m *StreamUsageEvidence) responsesUsage(event string) {
	switch {
	case openAIStreamEventTypeIsTerminal(event):
		m.TerminalUsage = true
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
		if m.TerminalEvent != "error" {
			m.TerminalEvent, m.EndReason = "message_stop", "completed"
		}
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
