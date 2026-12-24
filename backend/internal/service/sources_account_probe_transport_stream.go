package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/tidwall/gjson"
)

type probeTextStream struct {
	started    time.Time
	chat       bool
	stopped    bool
	id         string
	first      *int64
	text       strings.Builder
	runes      int
	commentary bool
	textDone   bool // a final visible text/item snapshot was received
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
		if bytesRead == len(line) {
			line = strings.TrimPrefix(line, "\uFEFF")
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if !utf8.ValidString(line) || strings.ContainsRune(line, '\r') ||
			(parser.eventType != "" && strings.HasPrefix(line, "event:")) {
			return "invalid_response"
		}
		if line == "" {
			switch parser.eventType {
			case "error", "response.failed":
				return "upstream_error"
			case "response.incomplete":
				return "incomplete"
			}
			if parser.eventType != "" && len(parser.dataLines) == 0 {
				return "invalid_response"
			}
		} else if line[0] != ':' && !strings.HasPrefix(line, "data:") && !strings.HasPrefix(line, "event:") &&
			!strings.HasPrefix(line, "id:") && !strings.HasPrefix(line, "retry:") {
			return "invalid_response"
		}
		frame, ok := parser.AddLine(line)
		if !ok {
			continue
		}
		done, code := s.consume(frame)
		if done || code != "" {
			return code
		}
	}
}

func (s *probeTextStream) consume(frame openAICompatSSEFrame) (bool, string) {
	if strings.TrimSpace(frame.Data) == "[DONE]" {
		if !s.chat || !s.stopped || (frame.EventType != "" && frame.EventType != "message") {
			return false, "incomplete"
		}
		return true, ""
	}
	raw := []byte(frame.Data)
	if !json.Valid(raw) {
		return false, "invalid_response"
	}
	if _, duplicate := requestmodel.ConflictingField("", raw); duplicate {
		return false, "invalid_response"
	}
	v := gjson.Parse(frame.Data)
	kind := v.Get("type").Str
	if kind == "" && !s.chat {
		kind = frame.EventType
	}
	if !v.IsObject() || (frame.EventType != "" && frame.EventType != "message" && frame.EventType != kind) {
		return false, "invalid_response"
	}
	if kind == "error" || kind == "response.failed" || v.Get("status").Str == "failed" || v.Get("error").Type != gjson.Null ||
		v.Get("response.error").Type != gjson.Null || v.Get("response.status").Str == "failed" {
		return false, "upstream_error"
	}
	if kind == "response.incomplete" || v.Get("status").Str == "incomplete" || v.Get("response.incomplete_details").Type != gjson.Null ||
		v.Get("response.status").Str == "incomplete" {
		return false, "incomplete"
	}
	if s.chat {
		if !s.acceptID(v.Get("id")) {
			return false, "invalid_response"
		}
		return false, s.consumeChat(v)
	}
	if !s.acceptID(v.Get("response.id")) || !s.acceptID(v.Get("response_id")) {
		return false, "invalid_response"
	}
	return s.consumeResponses(kind, v)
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
	if !s.chat && !snapshot && s.textDone && text != "" {
		// Don't append a second item or a late delta to a complete answer.
		return "invalid_response"
	}
	if snapshot && text != "" {
		s.textDone = true
	}
	if snapshot && s.text.Len() != 0 {
		if s.text.String() != text {
			return "invalid_response"
		}
		return ""
	}
	s.runes += utf8.RuneCountInString(text)
	if s.runes > probeMaxOutputRunes {
		return "response_too_large"
	}
	_, _ = s.text.WriteString(text)
	if s.first == nil {
		if answer, ready := s.visibleText(false); ready && probeHasVisibleText(answer) {
			ms := time.Since(s.started).Milliseconds()
			s.first = &ms
		}
	}
	return ""
}

func probeHasVisibleText(text string) bool {
	return strings.ContainsFunc(text, func(r rune) bool { return unicode.IsGraphic(r) && !unicode.IsSpace(r) })
}

// A few Chat relays put the leading reasoning block inside content. A tag
// can be split over several deltas. Don't mark TTFT on an undecided prefix;
// leave malformed or nested tags for the fail-closed output check.
func (s *probeTextStream) visibleText(final bool) (string, bool) {
	text := s.text.String()
	start := strings.TrimLeftFunc(text, unicode.IsSpace)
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
			return "incomplete"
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
			return false, "invalid_response"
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
				(summary.Type != gjson.String || summary.Str != s.text.String()) {
				return "invalid_response"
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
		if summary := response.Get("output_text"); summary.Exists() && (summary.Type != gjson.String || summary.Str != text.String()) {
			return "invalid_response"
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
