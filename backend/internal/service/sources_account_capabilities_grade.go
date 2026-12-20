package service

import (
	"bytes"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/tidwall/gjson"
)

// A result describes just this one question. Never call the gateway's
// rejection memory or infer a media rejection from authentication or quota.
func (q capabilityChallenge) grade(status int, body []byte) string {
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
	for line := range bytes.SplitSeq(body, []byte("\n")) {
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(line) > 0 && line[0] != ':' && !bytes.HasPrefix(line, []byte("data:")) &&
			!bytes.HasPrefix(line, []byte("event:")) && !bytes.HasPrefix(line, []byte("id:")) {
			return "unknown"
		}
		// An error event without data, a duplicate event field or truncated
		// framing must not disappear behind an otherwise valid completion.
		if (len(line) == 0 && parser.eventType != "" && len(parser.dataLines) == 0) ||
			(parser.eventType != "" && bytes.HasPrefix(line, []byte("event:"))) {
			return "unknown"
		}
		frame, ok := parser.AddLine(string(line))
		if !ok {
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
		return q.kind == "audio_wav" && (param == "" || param == "input_audio" || param == "messages[0].content[0].type") ||
			q.kind == "image_wav" && (param == "" || param == "input_audio" || param == "messages[0].content[1].type")
	}
	return false
}

type capabilityStream struct {
	id                        string
	text                      strings.Builder
	textDone, completed, done bool
	output, finalItem         gjson.Result
	partText                  gjson.Result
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

func (s *capabilityStream) responses(event string, item gjson.Result, model string) bool {
	typ := item.Get("type").Str
	if event != "" && event != "message" && event != typ {
		return false
	}
	response := item.Get("response")
	if !s.matches(response, model) || item.Get("status").Exists() || item.Get("choices").Exists() {
		return false
	}
	switch typ {
	case "response.created", "response.in_progress", "response.queued":
		return response.IsObject() && (response.Get("status").Str == "in_progress" || response.Get("status").Str == "queued")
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
		if !s.output.IsArray() {
			return false
		}
		s.completed = true
	case "response.output_item.added", "response.output_item.done":
		switch item.Get("item.type").Str {
		case "reasoning":
		case "message", "clock_call", "video_read_call":
			if typ == "response.output_item.done" {
				if s.finalItem.Exists() || item.Get("item.error").Type != gjson.Null {
					return false
				}
				s.finalItem = item.Get("item")
			}
		default:
			return false
		}
	case "response.content_part.added", "response.content_part.done":
		if typ == "response.content_part.done" {
			if s.partText.Exists() || item.Get("part.text").Type != gjson.String {
				return false
			}
			s.partText = item.Get("part.text")
		}
		return item.Get("part.type").Str == "output_text"
	default:
		return strings.HasPrefix(typ, "response.reasoning_")
	}
	return true
}

func (q capabilityChallenge) scoreOutput(s *capabilityStream) string {
	var answer gjson.Result
	for _, item := range s.output.Array() {
		if status := item.Get("status"); status.Exists() && status.Str != "completed" {
			return "unknown"
		}
		if item.Get("type").Str == "reasoning" {
			continue
		}
		if answer.Exists() || !item.IsObject() {
			return "unknown"
		}
		answer = item
	}
	if !answer.Exists() || answer.Get("error").Type != gjson.Null {
		return "unknown"
	}
	// A completed output item can carry an answer even without text deltas.
	// Compare content and call fields, allowing additional terminal metadata.
	if s.finalItem.Exists() {
		for _, field := range []string{"type", "role", "id", "call_id", "video_id", "execution", "start_seconds", "end_seconds", "modalities", "content.0.type", "content.0.text", "content.#"} {
			if s.finalItem.Get(field).Raw != answer.Get(field).Raw {
				return "unknown"
			}
		}
		if status := s.finalItem.Get("status"); status.Exists() && status.Str != "completed" {
			return "unknown"
		}
	}
	if q.kind == "clock_call" || q.kind == "video_read_call" {
		if s.partText.Exists() || s.text.Len() != 0 || answer.Get("type").Str != q.kind || strings.TrimSpace(answer.Get("call_id").Str) == "" {
			return "wrong_answer"
		}
		if q.kind == "video_read_call" && (answer.Get("execution").Str != "client" || answer.Get("video_id").Str != q.videoID ||
			answer.Get("start_seconds").Type != gjson.Number || answer.Get("start_seconds").Float() != 0 ||
			answer.Get("end_seconds").Type != gjson.Number || answer.Get("end_seconds").Float() != 1 ||
			!answer.Get(`modalities.#(=="frames")`).Exists()) {
			return "wrong_answer"
		}
		return "passed"
	}
	content := answer.Get("content")
	if answer.Get("type").Str != "message" || answer.Get("role").Str != "assistant" ||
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
