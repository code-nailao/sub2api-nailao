package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/tidwall/gjson"
)

type probeTextStream struct {
	queue       probeQueueStage
	queueMarked bool
	started     time.Time
	chat        bool
	stopped     bool
	usage       *ProbeUsage
	usageSeen   bool
	id          string
	first       *int64
	text        strings.Builder
	runes       int
	commentary  bool
	textDone    bool // a final visible text/item snapshot was received
	// Only an initial, empty in-progress stream with a padding delta can
	// precede the real response. This exception never follows actual output.
	placeholder    bool
	paddingMessage *probePaddingMessage
	paddingDelta   bool
	restarted      bool
	detail         string // allowlisted diagnostic only, never the raw event or error message
	content        probeContentMessage
	frameNumber    int
	conflictStage  string
}

// Some text relays pad frames or answers with a BOM, zero-width space or
// word joiner. Never remove interior characters or Unicode direction controls.
func probePadding(r rune) bool {
	return r == '\uFEFF' || r == '\u200B' || r == '\u2060'
}

func trimProbeAnswer(text string) string {
	return strings.TrimFunc(text, func(r rune) bool { return unicode.IsSpace(r) || probePadding(r) })
}

func (s *probeTextStream) invalid(detail string) string {
	s.detail = detail
	return "invalid_response"
}

func (s *probeTextStream) conflict(stage string) string {
	s.conflictStage = stage
	return s.invalid("output_conflict")
}

func (s *probeTextStream) truncated() string {
	s.detail = "upstream_incomplete"
	return "incomplete"
}

// Frame boundaries matter: EOF is not a blank line and a complete terminal
// event must not wait for the peer to close the HTTP connection.
func (s *probeTextStream) read(ctx context.Context, body io.Reader) string {
	reader := bufio.NewReader(io.LimitReader(body, probeMaxStreamBytes+1))
	var parser openAICompatSSEFrameParser
	var bytesRead int
	for {
		line, err := reader.ReadString('\n')
		bytesRead += len(line)
		if bytesRead > probeMaxStreamBytes {
			return "response_too_large"
		}
		if err != nil || ctx.Err() != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return probeTransportError(ctx, err, "incomplete")
			}
			return probeTransportError(ctx, err, "transport_error")
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		// Only a physical blank line dispatches an event. Never synthesize
		// a boundary by trimming an otherwise non-empty line.
		if line != "" {
			line = strings.TrimLeftFunc(line, probePadding)
			if line == "" {
				if parser.eventType == "" && len(parser.dataLines) == 0 {
					continue
				}
				return s.invalid("invalid_sse")
			}
		}
		if !utf8.ValidString(line) || strings.ContainsRune(line, '\r') ||
			(parser.eventType != "" && strings.HasPrefix(line, "event:")) {
			return s.invalid("invalid_sse")
		}
		if line == "" {
			switch parser.eventType {
			case "error", "response.failed":
				if parser.eventType == "response.failed" {
					s.detail = "response_failed"
				}
				return "upstream_error"
			case "response.incomplete":
				return s.truncated()
			}
			if parser.eventType != "" && len(parser.dataLines) == 0 {
				return s.invalid("invalid_sse")
			}
		} else if line[0] != ':' && !strings.HasPrefix(line, "data:") && !strings.HasPrefix(line, "event:") &&
			!strings.HasPrefix(line, "id:") && !strings.HasPrefix(line, "retry:") {
			return s.invalid("invalid_sse")
		}
		frame, ok := parser.AddLine(line)
		if !ok {
			continue
		}
		s.frameNumber++
		done, code := s.consume(frame)
		if done || code != "" {
			return code
		}
	}
}

func (s *probeTextStream) consume(frame openAICompatSSEFrame) (bool, string) {
	frame.Data = strings.TrimFunc(frame.Data, func(r rune) bool { return probePadding(r) || r == ' ' || r == '\t' || r == '\n' || r == '\r' })
	if frame.Data == "[DONE]" {
		if !s.chat || !s.stopped || (frame.EventType != "" && frame.EventType != "message") {
			return false, "incomplete"
		}
		return true, ""
	}
	raw := []byte(frame.Data)
	if !json.Valid(raw) {
		return false, s.invalid("invalid_event_json")
	}
	if _, duplicate := requestmodel.ConflictingField("", raw); duplicate {
		return false, s.invalid("conflicting_fields")
	}
	v := gjson.Parse(frame.Data)
	kind := v.Get("type").Str
	if kind == "" && !s.chat {
		kind = frame.EventType
	}
	if !v.IsObject() || (frame.EventType != "" && frame.EventType != "message" && frame.EventType != kind) {
		return false, s.invalid("event_type_conflict")
	}
	if kind == "response.failed" || kind == "response.cancelled" || kind == "response.canceled" {
		s.detail = "response_failed"
		return false, "upstream_error"
	}
	if kind == "error" || v.Get("error").Type != gjson.Null || v.Get("response.error").Type != gjson.Null || v.Get("item.error").Type != gjson.Null {
		return false, "upstream_error"
	}
	for _, path := range []string{"status", "response.status", "item.status"} {
		switch v.Get(path).Str {
		case "failed", "cancelled", "canceled":
			s.detail = "response_failed"
			return false, "upstream_error"
		case "incomplete":
			return false, s.truncated()
		}
	}
	if kind == "response.incomplete" || v.Get("response.incomplete_details").Type != gjson.Null || v.Get("incomplete_details").Type != gjson.Null {
		return false, s.truncated()
	}
	if kind == "response.done" || kind == "response.completed" || kind == "response.output_item.done" {
		for _, path := range []string{"status", "response.status", "item.status"} {
			if value := v.Get(path); value.Exists() && value.Str != "completed" {
				return false, s.invalid("terminal_status_conflict")
			}
		}
	}
	if s.chat {
		if !s.acceptID(v.Get("id")) {
			return false, s.invalid("response_id_conflict")
		}
		code := s.consumeChat(v)
		// Some providers include usage on the stop chunk, others send a
		// separate empty-choice chunk. A second summary is ambiguous.
		if usage := v.Get("usage"); code == "" && s.stopped && usage.Type != gjson.Null {
			if s.usageSeen {
				s.usage = nil
			} else {
				s.usageSeen = true
				s.usage = parseProbeUsage(usage, true)
			}
		}
		return false, code
	}
	if handled, valid := s.controlEvent(kind, v); !valid {
		return false, s.invalid("unexpected_payload")
	} else if handled {
		return false, ""
	}
	if !s.acceptResponseIdentity(kind, v) {
		return false, s.invalid("response_id_conflict")
	}
	if !s.checkMessageBoundary(kind, v) {
		return false, s.conflict("message_boundary")
	}
	// Both the indexed and single-part decoders can consume the terminal
	// event. Only its response object can supply the final usage.
	if (kind == "response.completed" || kind == "response.done") && v.Get("usage").Type == gjson.Null {
		s.usage = parseProbeUsage(v.Get("response.usage"), false)
	}
	if handled, done, code := s.scopedContent(kind, v); handled {
		return done, code
	}
	return s.consumeResponses(kind, v)
}

type probeQueueStage uint8

const (
	probeQueueInitial probeQueueStage = iota
	probeQueueCreated
	probeQueueWaiting
	probeQueueMarked
	probeQueueStopped
	probeQueueActive
	probeQueueDisabled
)

func probeOnlyKeys(v gjson.Result, keys ...string) bool {
	if !v.IsObject() {
		return false
	}
	ok := true
	v.ForEach(func(k, _ gjson.Result) bool {
		ok = slices.Contains(keys, k.Str)
		return ok
	})
	return ok
}

func probeQueuedLifecycle(v gjson.Result, seq string) bool {
	r := v.Get("response")
	return probeOnlyKeys(v, "type", "sequence_number", "response") && v.Get("type").Str != "" && v.Get("sequence_number").Raw == seq &&
		probeOnlyKeys(r, "id", "object", "created_at", "model", "status", "output") &&
		(!r.Get("id").Exists() || r.Get("id").Raw == `""`) &&
		(!r.Get("object").Exists() || r.Get("object").Str == "response") &&
		(!r.Get("model").Exists() || r.Get("model").Type == gjson.String) &&
		(!r.Get("created_at").Exists() || r.Get("created_at").Type == gjson.Number) &&
		r.Get("status").Str == "queued" && r.Get("output").IsArray() && r.Get("output.#").Int() == 0
}

// Handle Responses control frames before tracking identity, output or TTFT.
// A gateway status delta is only a prelude, never assistant text.
func (s *probeTextStream) controlEvent(kind string, v gjson.Result) (handled, valid bool) {
	switch kind {
	case "codex.client.keepalive":
		return true, v.Get("type").Str == kind && probeOnlyKeys(v, "type")
	case "gateway.status.delta":
		meta := v.Get("metadata")
		delta, status := v.Get("delta").Str, meta.Get("gateway_status").Str
		return true, s.queue == probeQueueInitial && v.Get("type").Str == kind &&
			probeOnlyKeys(v, "type", "delta", "metadata") && probeOnlyKeys(meta, "gateway_status") &&
			strings.TrimSpace(delta) != "" && strings.TrimSpace(status) != "" &&
			probePlainText(delta) && probePlainText(status)
	default:
		return s.queueEvent(kind, v)
	}
}

// Track only an uninterrupted prefix. Before the first marker, a mismatch
// permanently disables this exception but leaves ordinary parsing unchanged.
func (s *probeTextStream) queueEvent(kind string, v gjson.Result) (handled, valid bool) {
	switch s.queue {
	case probeQueueDisabled:
		return false, true
	case probeQueueActive:
		switch kind {
		case "response.created", "response.queued", "response.audio.delta", "response.audio.done":
			return false, false
		case "response.completed", "response.done":
			return false, probeOnlyKeys(v, "type", "sequence_number", "response", "response_id", "safety_buffering", "status") &&
				probeQueueTerminal(v.Get("response"), s.id)
		}
		return false, true
	case probeQueueInitial, probeQueueMarked, probeQueueStopped:
		if kind == "response.created" && probeQueuedLifecycle(v, "0") {
			s.queue = probeQueueCreated
			return false, true
		}
		if s.queue == probeQueueMarked && kind == "response.audio.done" && v.Get("type").Str == kind &&
			probeOnlyKeys(v, "type", "sequence_number") && (!v.Get("sequence_number").Exists() || v.Get("sequence_number").Raw == "3") {
			s.queue = probeQueueStopped
			return true, true
		}
		if (s.queue == probeQueueMarked || s.queue == probeQueueStopped) && kind == "response.created" && v.Get("type").Str == kind && v.Get("sequence_number").Raw == "0" &&
			probeOnlyKeys(v, "type", "sequence_number", "response", "safety_buffering") {
			r := v.Get("response")
			if strings.TrimSpace(r.Get("id").Str) != "" && r.Get("status").Str == "in_progress" &&
				r.Get("output").IsArray() && r.Get("output.#").Int() == 0 && r.Get("output_text").Type == gjson.Null &&
				(!r.Get("text").Exists() || r.Get("text").IsObject()) && probeAssistantText(r) &&
				!r.Get("content").Exists() && !r.Get("delta").Exists() {
				s.queue = probeQueueActive
				return false, true
			}
		}
	case probeQueueCreated:
		if kind == "response.queued" && probeQueuedLifecycle(v, "1") {
			s.queue = probeQueueWaiting
			return false, true
		}
	case probeQueueWaiting:
		// Preserve ordinary done handling while allowing another empty queue.
		if !s.queueMarked && kind == "response.audio.done" && v.Get("type").Str == kind && v.Get("sequence_number").Raw == "2" &&
			probeOnlyKeys(v, "type", "sequence_number") {
			s.queue = probeQueueInitial
			return false, true
		}
		// Canonical Base64 for exactly twelve zero bytes.
		if kind == "response.audio.delta" && v.Get("type").Str == kind && v.Get("sequence_number").Raw == "2" &&
			v.Get("delta").Raw == `"AAAAAAAAAAAAAAAA"` && probeOnlyKeys(v, "type", "sequence_number", "delta") {
			s.queueMarked = true
			s.queue = probeQueueMarked
			return true, true
		}
	}
	s.queue = probeQueueDisabled
	return false, !s.queueMarked
}

// Require one complete answer. completeResponses still compares the actual
// text with all accumulated deltas, done events and the optional summary.
func probeQueueTerminal(r gjson.Result, id string) bool {
	if id == "" || r.Get("id").Str != id || r.Get("status").Str != "completed" || !r.Get("output").IsArray() ||
		r.Get("output.#").Int() > 64 || !probeAssistantText(r) {
		return false
	}
	found := false
	for _, item := range r.Get("output").Array() {
		if !probeAssistantText(item) {
			return false
		}
		if item.Get("type").Str == "reasoning" {
			continue
		}
		if found || item.Get("type").Str != "message" || item.Get("role").Str != "assistant" ||
			item.Get("status").Str != "completed" || (item.Get("phase").Exists() && item.Get("phase").Str != "final_answer") {
			return false
		}
		text, code := probeMessageText(item)
		if code != "" || !probeHasVisibleText(text) {
			return false
		}
		for _, block := range item.Get("content").Array() {
			if !probeAssistantText(block) {
				return false
			}
		}
		found = true
	}
	return found
}

// A few relays send a synthetic in-progress message and a blank delta while
// waiting for the model. Allow one fresh created event after precisely that
// prelude, not an arbitrary ID switch or an extra output segment.
func (s *probeTextStream) acceptResponseIdentity(kind string, v gjson.Result) bool {
	id := v.Get("response.id")
	if kind == "response.created" && id.Type == gjson.String && id.Str != "" {
		empty := v.Get("response.status").Str == "in_progress" && v.Get("response.output").IsArray() &&
			v.Get("response.output.#").Int() == 0 && v.Get("response.output_text").Type == gjson.Null &&
			!s.textDone && s.first == nil && !s.commentary
		if s.id != "" && id.Str != s.id && !s.restarted && s.placeholder && s.paddingDelta && empty &&
			s.text.Len() > 0 && trimProbeAnswer(s.text.String()) == "" {
			s.id = ""
			s.text.Reset()
			s.content = probeContentMessage{}
			s.restarted = true
		}
		s.placeholder = !s.restarted && empty && s.id == ""
		s.paddingDelta = false
	} else if s.placeholder {
		switch kind {
		case "response.in_progress":
			if v.Get("response.output.#").Int() > 0 || v.Get("response.output_text").Type != gjson.Null {
				s.placeholder = false
			}
		case "response.output_item.added":
			s.placeholder = probeMessageStart(v.Get("item")) && v.Get("item.phase").Str != "commentary"
		case "response.content_part.added":
			s.placeholder = v.Get("part.type").Str == "output_text" && v.Get("part.text").Type == gjson.String && trimProbeAnswer(v.Get("part.text").Str) == ""
		case "response.output_text.delta":
			fragment := v.Get("delta")
			s.placeholder = fragment.Type == gjson.String && trimProbeAnswer(fragment.Str) == "" && v.Get("phase").Str != "commentary"
			s.paddingDelta = s.paddingDelta || fragment.Str != ""
		case "ping", "keepalive", "responsesapi.websocket_timing", "response.audio.done":
			// Identity and marker payloads are checked below and by consumeResponses.
		default:
			s.placeholder = false
		}
	}
	return s.acceptID(id) && s.acceptID(v.Get("response_id"))
}

func (s *probeTextStream) acceptID(value gjson.Result) bool {
	if value.Type == gjson.Null || (value.Str == "" && value.Type == gjson.String) {
		return true
	}
	if value.Type != gjson.String || (s.id != "" && value.Str != s.id) {
		return false
	}
	s.id = value.Str
	return true
}

// A done event or terminal snapshot may repeat the full answer. A conflict is
// not a second text fragment and neither version is safe to grade.
func (s *probeTextStream) add(text string, snapshot bool) string {
	if !s.chat && !snapshot && s.textDone && trimProbeAnswer(text) != "" {
		// Don't append a second item or a late delta to a complete answer.
		return s.conflict("late_delta")
	}
	if snapshot {
		// Padding-only deltas can precede a full answer; a done snapshot,
		// even blank, is authoritative and can never be replaced by text.
		current := trimProbeAnswer(s.text.String())
		alreadyDone := s.textDone
		s.textDone = true
		if alreadyDone || current != "" {
			if current != trimProbeAnswer(text) {
				return s.conflict("text_snapshot")
			}
			return ""
		}
	}
	s.runes += utf8.RuneCountInString(text)
	if s.runes > probeMaxOutputRunes {
		return "response_too_large"
	}
	_, _ = s.text.WriteString(text)
	if s.first == nil {
		if answer, ready := s.visibleText(false); ready {
			s.markProbeFirstText(answer)
		}
	}
	return ""
}

func (s *probeTextStream) markProbeFirstText(text string) {
	if s.first == nil && probeHasVisibleText(text) {
		ms := time.Since(s.started).Milliseconds()
		s.first = &ms
	}
}

func probeHasVisibleText(text string) bool {
	return strings.ContainsFunc(text, func(r rune) bool { return unicode.IsGraphic(r) && !unicode.IsSpace(r) })
}

// A few Chat relays put the leading reasoning block inside content. A tag
// can be split over several deltas. Don't mark TTFT on an undecided prefix;
// leave malformed or nested tags for the fail-closed output check.
func (s *probeTextStream) visibleText(final bool) (string, bool) {
	text := s.text.String()
	start := strings.TrimLeftFunc(text, func(r rune) bool { return unicode.IsSpace(r) || probePadding(r) })
	if s.chat && strings.HasPrefix(start, "<") {
		for _, tag := range []string{"think", "thinking", "reasoning", "analysis"} {
			open := "<" + tag + ">"
			if strings.HasPrefix(start, open) {
				_, answer, ok := strings.Cut(start[len(open):], "</"+tag+">")
				return answer, ok
			}
			if !final && strings.HasPrefix(open, start) {
				return "", false
			}
		}
	}
	return text, true
}

func (s *probeTextStream) consumeChat(v gjson.Result) string {
	choices := v.Get("choices")
	if !choices.IsArray() {
		return "invalid_response"
	}
	if choices.Get("#").Int() == 0 && v.Get("usage").IsObject() {
		return ""
	}
	choice := choices.Get("0")
	if choices.Get("#").Int() != 1 || !choice.IsObject() || s.stopped || choice.Get("error").Type != gjson.Null ||
		(choice.Get("index").Exists() && choice.Get("index").Raw != "0") {
		return "invalid_response"
	}
	for _, key := range []string{"delta", "message"} {
		part := choice.Get(key)
		if part.Type == gjson.Null {
			continue
		}
		if !part.IsObject() || !probeAssistantText(part) {
			return "invalid_response"
		}
		// reasoning, reasoning_content and thinking are never visible deltas.
		switch part.Get("type").Str {
		case "reasoning", "reasoning_text", "thinking":
			continue
		case "", "message", "text":
		default:
			return "invalid_response"
		}
		if part.Get("phase").Str == "commentary" {
			continue
		}
		content := part.Get("content")
		if content.Type == gjson.Null {
			continue
		}
		if content.Type != gjson.String {
			return "invalid_response"
		}
		if code := s.add(content.Str, key == "message"); code != "" {
			return code
		}
	}
	if reason := choice.Get("finish_reason"); reason.Type != gjson.Null {
		if reason.Str != "stop" {
			return s.truncated()
		}
		s.stopped = true
	}
	return ""
}

func probeAssistantText(item gjson.Result) bool {
	if role := item.Get("role"); role.Exists() && role.Str != "assistant" {
		return false
	}
	for _, key := range []string{"error", "refusal", "tool_calls", "function_call", "audio", "images", "video"} {
		if item.Get(key).Type != gjson.Null {
			return false
		}
	}
	return true
}

func (s *probeTextStream) consumeResponses(kind string, v gjson.Result) (bool, string) {
	// Accept the same lifecycle, moderation metadata and heartbeat events
	// as ordinary gateway traffic, after error/status and response-ID checks.
	if openAIStreamEventIsMetadata(kind) {
		return false, ""
	}
	switch kind {
	case "response.output_text.annotation.added", "ping":
		return false, ""
	case "response.audio.done", "responsesapi.websocket_timing":
		// Some text-only relays emit a marker before the first output or
		// send websocket timing before completion. Neither is an answer or
		// a terminal. Do not silently ignore real audio or tool payloads.
		if !probeAssistantText(v) {
			return false, s.invalid("unexpected_payload")
		}
		for _, key := range []string{"data", "delta", "audio_delta", "transcript", "output", "output_text", "content", "text", "item", "part", "response", "tool_call", "arguments"} {
			if v.Get(key).Type != gjson.Null {
				return false, s.invalid("unexpected_payload")
			}
		}
		return false, ""
	case "response.output_item.added", "response.output_item.done":
		item := v.Get("item")
		if item.Get("type").Str == "reasoning" {
			return false, ""
		}
		if item.Get("type").Str != "message" || !probeAssistantText(item) {
			return false, "invalid_response"
		}
		if kind == "response.output_item.added" || item.Get("phase").Exists() {
			s.commentary = item.Get("phase").Str == "commentary"
		}
		if kind == "response.output_item.done" && s.commentary {
			s.commentary = false
			return false, ""
		}
		if kind == "response.output_item.done" && item.Get("content").Exists() {
			text, code := probeMessageText(item)
			if code != "" {
				return false, code
			}
			return false, s.add(text, true)
		}
	case "response.content_part.added", "response.content_part.done":
		part := v.Get("part")
		if part.Get("type").Str == "reasoning_text" {
			return false, ""
		}
		if part.Get("type").Str != "output_text" || !probeAssistantText(part) {
			return false, "invalid_response"
		}
		if kind == "response.content_part.done" && !s.commentary {
			if text := part.Get("text"); text.Type == gjson.String {
				return false, s.add(text.Str, true)
			}
			return false, "invalid_response"
		}
	case "response.output_text.delta", "response.output_text.done":
		if s.commentary || v.Get("phase").Str == "commentary" {
			return false, ""
		}
		if !probeAssistantText(v) {
			return false, "invalid_response"
		}
		snapshot := kind == "response.output_text.done"
		text := v.Get("delta")
		if snapshot {
			text = v.Get("text")
		}
		if text.Type != gjson.String {
			return false, "invalid_response"
		}
		return false, s.add(text.Str, snapshot)
	case "response.completed", "response.done":
		return true, s.completeResponses(v.Get("response"))
	default:
		if !strings.HasPrefix(kind, "response.reasoning") {
			return false, s.invalid("unsupported_event")
		}
	}
	return false, ""
}

func probeMessageText(item gjson.Result) (string, string) {
	content := item.Get("content")
	if item.Get("type").Str != "message" || !probeAssistantText(item) || !content.IsArray() || content.Get("#").Int() > 64 {
		return "", "invalid_response"
	}
	if status := item.Get("status"); status.Exists() && status.Str != "completed" {
		return "", "incomplete"
	}
	var text strings.Builder
	for _, block := range content.Array() {
		if block.Get("type").Str != "output_text" || block.Get("text").Type != gjson.String ||
			block.Get("error").Type != gjson.Null || block.Get("refusal").Type != gjson.Null {
			return "", "invalid_response"
		}
		_, _ = text.WriteString(block.Get("text").Str)
	}
	return text.String(), ""
}

func (s *probeTextStream) completeResponses(response gjson.Result) string {
	// Compatible relays sometimes omit the snapshot entirely.
	if response.Exists() && !response.IsObject() {
		return "invalid_response"
	}
	if status := response.Get("status"); status.Exists() && status.Str != "completed" {
		return "incomplete"
	}
	if output := response.Get("output"); output.Exists() {
		if !output.IsArray() || output.Get("#").Int() > 64 {
			return "invalid_response"
		}
		// As in the gateway's streaming normalizer, some relays send the
		// entire message in *.done but leave output empty at completion.
		// Never grade a delta alone against an explicitly empty snapshot.
		if output.Get("#").Int() == 0 && s.textDone {
			if summary := response.Get("output_text"); summary.Exists() &&
				(summary.Type != gjson.String || trimProbeAnswer(summary.Str) != trimProbeAnswer(s.text.String())) {
				return s.conflict("terminal_summary")
			}
			return ""
		}
		var text strings.Builder
		for _, item := range output.Array() {
			if item.Get("type").Str == "reasoning" || (item.Get("type").Str == "message" && item.Get("phase").Str == "commentary") {
				continue
			}
			part, code := probeMessageText(item)
			if code != "" {
				return code
			}
			_, _ = text.WriteString(part)
		}
		if code := s.add(text.String(), true); code != "" {
			return code
		}
		if summary := response.Get("output_text"); summary.Exists() && (summary.Type != gjson.String || trimProbeAnswer(summary.Str) != trimProbeAnswer(text.String())) {
			return s.conflict("terminal_summary")
		}
		return ""
	}
	if output := response.Get("output_text"); output.Exists() {
		if output.Type != gjson.String {
			return "invalid_response"
		}
		return s.add(output.Str, true)
	}
	return ""
}
