package service

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/tidwall/gjson"
)

// A result describes just this one question. Never call the gateway's
// rejection memory or infer a media rejection from authentication or quota.
func (q *capabilityChallenge) grade(status int, body []byte) string {
	if status != http.StatusOK {
		switch {
		case status == http.StatusBadRequest && q.rejected(body):
			return "rejected"
		case status >= 400 && status < 500 && status != http.StatusRequestTimeout:
			return "error"
		default:
			return "unknown"
		}
	}
	if !utf8.Valid(body) {
		return "unknown"
	}
	if gjson.ValidBytes(body) {
		// A JSON error envelope can arrive in place of the requested stream.
		// No standalone JSON response proves stream completion.
		if parseRawJSONView(body).Get("error").Type != gjson.Null {
			return "error"
		}
		return "unknown"
	}
	var parser openAICompatSSEFrameParser
	var stream capabilityStream
	// Reuse the gateway's identity checks for actual persistent requests,
	// but never retain the ID, repair the stream or create an affinity.
	verifyID := q.kind == "persistent" || q.kind == "persistent_disabled"
	identity := sourcesResponsesStreamID{mode: sourcesStatelessSDK}
	// EOF is not an extra blank line: a partial last event cannot authorize a follow-up.
	for line := range bytes.SplitSeq(bytes.TrimSuffix(body, []byte("\n")), []byte("\n")) {
		line = bytes.TrimSuffix(line, []byte("\r"))
		if bytes.IndexByte(line, '\r') >= 0 {
			return "unknown"
		}
		if len(line) > 0 && line[0] != ':' && !bytes.HasPrefix(line, []byte("data:")) &&
			!bytes.HasPrefix(line, []byte("event:")) && !bytes.HasPrefix(line, []byte("id:")) {
			return "unknown"
		}
		// An error event without data, a duplicate event field or truncated
		// framing must not disappear behind an otherwise valid completion.
		if parser.eventType != "" && bytes.HasPrefix(line, []byte("event:")) {
			return "unknown"
		}
		hasEvent := parser.eventType != ""
		frame, ok := parser.AddLine(string(line))
		if !ok {
			if len(line) == 0 && hasEvent {
				return "unknown"
			}
			continue
		}
		if stream.done {
			return "unknown"
		}
		if frame.Data == "[DONE]" {
			if frame.EventType != "" && frame.EventType != "message" {
				return "unknown"
			}
			stream.done = true
			continue
		}
		data := []byte(frame.Data)
		if !gjson.ValidBytes(data) {
			return "unknown"
		}
		if _, duplicate := requestmodel.ConflictingField("", data); duplicate {
			return "unknown"
		}
		item := gjson.Parse(frame.Data)
		if !item.IsObject() {
			return "unknown"
		}
		if frame.EventType == "error" || item.Get("error").Type != gjson.Null || item.Get("response.error").Type != gjson.Null ||
			item.Get("type").Str == "error" || item.Get("type").Str == "response.failed" || item.Get("response.status").Str == "failed" {
			return "error"
		}
		if stream.completed && q.protocol == APIProtocolResponses {
			return "unknown"
		}
		if q.protocol == APIProtocolChatCompletions {
			if frame.EventType != "" && frame.EventType != "message" || !stream.chat(item, q.model) {
				return "unknown"
			}
		} else if !stream.responses(frame.EventType, item, q.model) {
			return "unknown"
		} else if verifyID {
			if stream.completed {
				if _, err := identity.complete(data); err != nil {
					return "unknown"
				}
			} else {
				identity.observe(item.Get("type").Str, data)
			}
		}
	}
	if len(parser.dataLines) != 0 || parser.eventType != "" || !stream.completed {
		return "unknown"
	}
	if q.protocol == APIProtocolChatCompletions {
		if !stream.done {
			return "unknown"
		}
		return q.score(stream.text.String())
	}
	return q.scoreOutput(&stream)
}

func (q capabilityChallenge) rejected(body []byte) bool {
	if !utf8.Valid(body) || !gjson.ValidBytes(body) {
		return false
	}
	if q.protocol == APIProtocolResponses && rejectedResponsesCapability(http.StatusBadRequest, body, declaredResponsesCapabilities(q.body), q.body) != 0 {
		return true
	}
	root := parseRawJSONView(body)
	e := root.Get("error")
	if !responsesCapabilityEnvelope(root, e) || e.Get("type").Str != "invalid_request_error" {
		return false
	}
	switch e.Get("code").Str {
	case "", "invalid_request_error", "unsupported_input_type", "unsupported_parameter":
	default:
		return false
	}
	msg := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(e.Get("message").Str)), ".")
	param := e.Get("param").Str
	if q.protocol == APIProtocolResponses {
		return (q.kind == "image" || q.kind == "image_wav") && matchesResponsesInputParam(param, "input_image", q.body) &&
			(msg == "unsupported input type: input_image" || msg == "input_image is not supported on this model" || msg == "this model does not support image input")
	}
	switch msg {
	case "unsupported content type: image_url", "this model does not support image input", "image_url is not supported on this model":
		return (q.kind == "image" || q.kind == "image_wav") && (param == "" || param == "image_url" || param == "messages[0].content[0].type")
	case "unsupported content type: input_audio", "this model does not support audio input", "input_audio is not supported on this model":
		return (q.kind == "audio_wav" || q.kind == "audio_mp3") && (param == "" || param == "input_audio" || param == "messages[0].content[0].type") ||
			q.kind == "image_wav" && (param == "" || param == "input_audio" || param == "messages[0].content[1].type")
	}
	return false
}

type capabilityStream struct {
	id                        string
	text                      strings.Builder
	textDone, completed, done bool
	output, partText          gjson.Result
	added, finished           []gjson.Result
	sawText                   bool
	textIndex, textID         string
}

func (s *capabilityStream) matches(item gjson.Result, model string) bool {
	if m := item.Get("model"); m.Exists() && m.Str != model {
		return false
	}
	if id := item.Get("id"); id.Exists() {
		if id.Str == "" || s.id != "" && s.id != id.Str {
			return false
		}
		s.id = id.Str
	}
	return true
}

func (s *capabilityStream) chat(chunk gjson.Result, model string) bool {
	choices := chunk.Get("choices")
	if !s.matches(chunk, model) || !choices.IsArray() || chunk.Get("type").Exists() || chunk.Get("status").Exists() {
		return false
	}
	if choices.Get("#").Int() == 0 {
		return s.completed && chunk.Get("usage").IsObject()
	}
	choice := choices.Get("0")
	delta := choice.Get("delta")
	if s.completed || choices.Get("#").Int() != 1 || choice.Get("index").Raw != "0" || !delta.IsObject() ||
		delta.Get("tool_calls").Type != gjson.Null || delta.Get("function_call").Type != gjson.Null || delta.Get("refusal").Type != gjson.Null ||
		(delta.Get("role").Exists() && delta.Get("role").Str != "assistant") {
		return false
	}
	if data := delta.Get("content"); data.Type != gjson.Null {
		if data.Type != gjson.String {
			return false
		}
		_, _ = s.text.WriteString(data.Str)
	}
	if finish := choice.Get("finish_reason"); finish.Type != gjson.Null {
		s.completed = finish.Str == "stop"
		return s.completed
	}
	return true
}

func capabilityUnboundResponse(response gjson.Result) bool {
	for _, key := range []string{"previous_response_id", "conversation", "conversation_id", "session_id", "project_id", "organization_id", "turn_state"} {
		if response.Get(key).Type != gjson.Null {
			return false
		}
	}
	for _, key := range []string{"store", "background"} {
		if value := response.Get(key); value.Exists() && value.Type != gjson.False {
			return false
		}
	}
	return true
}

func (s *capabilityStream) responses(event string, item gjson.Result, model string) bool {
	typ := item.Get("type").Str
	if event != "" && event != "message" && event != typ {
		return false
	}
	response := item.Get("response")
	if !s.matches(response, model) || item.Get("status").Exists() || item.Get("choices").Exists() || !capabilityUnboundResponse(response) {
		return false
	}
	if id := item.Get("response_id"); id.Exists() {
		if id.Str == "" || s.id != "" && id.Str != s.id {
			return false
		}
		s.id = id.Str
	}
	switch typ {
	case "response.output_text.delta", "response.output_text.done", "response.content_part.added", "response.content_part.done":
		s.sawText = true
		if index := item.Get("content_index"); index.Exists() && index.Raw != "0" {
			return false
		}
		if index := item.Get("output_index"); index.Exists() {
			if s.textIndex != "" && s.textIndex != index.Raw {
				return false
			}
			s.textIndex = index.Raw
		}
		if id := item.Get("item_id"); id.Exists() {
			if id.Str == "" || s.textID != "" && id.Str != s.textID {
				return false
			}
			s.textID = id.Str
		}
	}
	switch typ {
	case "response.created", "response.in_progress", "response.queued":
		output := response.Get("output")
		return response.IsObject() && (!output.Exists() || output.IsArray() && output.Get("#").Int() == 0) &&
			(response.Get("status").Str == "in_progress" || response.Get("status").Str == "queued")
	case "response.output_text.delta":
		if s.textDone || item.Get("delta").Type != gjson.String {
			return false
		}
		_, _ = s.text.WriteString(item.Get("delta").Str)
	case "response.output_text.done":
		if s.textDone || item.Get("text").Type != gjson.String || s.text.Len() > 0 && s.text.String() != item.Get("text").Str {
			return false
		}
		s.textDone = true
		if s.text.Len() == 0 {
			_, _ = s.text.WriteString(item.Get("text").Str)
		}
	case "response.completed":
		if response.Get("status").Str != "completed" || response.Get("incomplete_details").Type != gjson.Null {
			return false
		}
		s.output = response.Get("output")
		if !s.output.IsArray() || s.output.Get("#").Int() > capabilityMaxItems {
			return false
		}
		s.completed = true
	case "response.output_item.added", "response.output_item.done":
		if !item.Get("item").IsObject() || item.Get("item.error").Type != gjson.Null {
			return false
		}
		if typ == "response.output_item.done" {
			s.finished = append(s.finished, item)
		} else {
			s.added = append(s.added, item)
		}
		return len(s.added) <= capabilityMaxItems && len(s.finished) <= capabilityMaxItems
	case "response.content_part.added", "response.content_part.done":
		if item.Get("part.error").Type != gjson.Null || item.Get("part.refusal").Type != gjson.Null {
			return false
		}
		if typ == "response.content_part.added" && item.Get("part.text").Str != "" {
			return false
		}
		if typ == "response.content_part.done" {
			if s.partText.Exists() || item.Get("part.text").Type != gjson.String {
				return false
			}
			s.partText = item.Get("part.text")
		}
		return item.Get("part.type").Str == "output_text"
	case "response.reasoning_summary_part.added", "response.reasoning_summary_part.done",
		"response.reasoning_summary_text.delta", "response.reasoning_summary_text.done",
		"response.reasoning_text.delta", "response.reasoning_text.done":
	default:
		return false
	}
	return true
}

const capabilityMaxItems = 8

// A stream may omit item events, but they cannot contradict or add calls
// to the terminal sequence. Match by output_index or in delivery order.
func capabilityEventsMatch(events, output []gjson.Result, done bool) bool {
	next := 0
	for _, event := range events {
		item := event.Get("item")
		for next < len(output) && output[next].Get("type").Str != item.Get("type").Str {
			next++
		}
		if next == len(output) {
			return false
		}
		if index := event.Get("output_index"); index.Exists() && index.Raw != strconv.Itoa(next) {
			return false
		}
		if status := item.Get("status"); status.Exists() && status.Str != "completed" && (done || status.Str != "in_progress") {
			return false
		}
		terminal := output[next]
		for _, field := range []string{"type", "role", "id", "call_id", "video_id", "file_id", "execution", "arguments", "url", "name",
			"start_seconds", "end_seconds", "modalities", "frames", "compression", "output", "deadline", "reason",
			"current_time", "content.0.type", "content.0.text", "content.#"} {
			value := item.Get(field)
			if !done && (!value.Exists() || field == "content.#" && value.Raw == "0") {
				continue
			}
			if value.Raw != terminal.Get(field).Raw {
				return false
			}
		}
		next++
	}
	return true
}

func (q *capabilityChallenge) scoreOutput(s *capabilityStream) string {
	output := s.output.Array()
	if !capabilityEventsMatch(s.added, output, false) || !capabilityEventsMatch(s.finished, output, true) {
		return "unknown"
	}
	var items []gjson.Result
	seen := make(map[string]bool)
	for i, item := range output {
		if !item.IsObject() || item.Get("error").Type != gjson.Null || item.Get("status").Exists() && item.Get("status").Str != "completed" {
			return "unknown"
		}
		if id := item.Get("id"); id.Exists() {
			if id.Str == "" || seen[id.Str] {
				return "unknown"
			}
			seen[id.Str] = true
		}
		if item.Get("type").Str == "message" && (s.textID != "" && s.textID != item.Get("id").Str ||
			s.textIndex != "" && s.textIndex != strconv.Itoa(i)) {
			return "unknown"
		}
		if item.Get("type").Str != "reasoning" {
			items = append(items, item)
		}
	}
	if len(items) == 0 || s.sawText && items[len(items)-1].Get("type").Str != "message" {
		return "unknown"
	}
	switch q.kind {
	case "clock_call", "video_read_call":
		if len(items) != 1 {
			return "unknown"
		}
		if items[0].Get("type").Str != q.kind || !q.validCall(items[0]) {
			return "wrong_answer"
		}
		return "passed"
	case "clock", "video", "video_audio":
		if q.answer == "" {
			if q.kind == "clock" && len(items) == 3 && q.hostedClock(items[0], items[1]) {
				items = items[2:]
			} else if len(items) == 1 && !s.sawText {
				return q.toolReceipt(items[0])
			} else {
				return "unknown"
			}
		}
	case "persistent", "persistent_disabled":
		markers := items
		if items[len(items)-1].Get("type").Str == "message" {
			markers = items[:len(items)-1]
		}
		if !q.activated(markers) {
			q.stage = "no_activation"
			return "unknown"
		}
		q.stage = "activated"
		items = items[len(markers):]
	}
	if len(items) != 1 {
		return "unknown"
	}
	answer := items[0]
	content := answer.Get("content")
	if answer.Get("type").Str != "message" || answer.Get("role").Str != "assistant" || answer.Get("refusal").Type != gjson.Null ||
		content.Get("0.error").Type != gjson.Null || content.Get("0.refusal").Type != gjson.Null ||
		!content.IsArray() || content.Get("#").Int() != 1 || content.Get("0.type").Str != "output_text" {
		return "unknown"
	}
	text := content.Get("0.text").Str
	if s.partText.Exists() && s.partText.Str != text || (s.textDone || s.text.Len() > 0) && s.text.String() != text {
		return "unknown"
	}
	return q.score(text)
}

func (q capabilityChallenge) score(text string) string {
	text = strings.TrimSpace(text)
	if text == "" || q.answer == "" {
		return "unknown"
	}
	if text != q.answer {
		return "wrong_answer"
	}
	return "passed"
}
