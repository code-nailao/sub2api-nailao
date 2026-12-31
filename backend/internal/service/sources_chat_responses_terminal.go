package service

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/tidwall/gjson"
)

var (
	errChatResponsesStreamFailed = errors.New("upstream chat stream returned an error")
	errChatResponsesInvalidEvent = errors.New("upstream chat stream returned an invalid event")
)

// Chat requests converted from Responses have one choice. A usage trailer or
// [DONE] ends the transport but cannot prove that the model finished its choice.
type chatResponsesTerminal struct {
	seen   bool
	index  int
	reason string
}

// parse accepts a complete SSE event. The caller still owns usage collection
// and must retain any error through end of stream, even if later frames parse.
func (t *chatResponsesTerminal) parse(event openAICompatSSEFrame) (*apicompat.ChatCompletionsChunk, bool, error) {
	payload := strings.TrimSpace(event.Data)
	if chatResponsesFailure(event.EventType) {
		return nil, false, errChatResponsesStreamFailed
	}
	if event.ambiguous {
		return nil, false, errChatResponsesInvalidEvent
	}
	if payload == "" {
		return nil, false, nil
	}
	control := event.EventType == "ping" || event.EventType == "keepalive"
	if control && payload[0] != '{' {
		return nil, false, nil
	}
	if payload == "[DONE]" {
		return nil, true, nil
	}

	var decoded struct {
		apicompat.ChatCompletionsChunk
		Type     string `json:"type"`
		Status   string `json:"status"`
		Response struct {
			Status string `json:"status"`
		} `json:"response"`
	}
	raw := streamEventBytes(payload)
	if payload[0] != '{' || json.Unmarshal(raw, &decoded) != nil {
		return nil, false, errChatResponsesInvalidEvent
	}
	if chatResponsesFailure(decoded.Type) || chatResponsesFailure(decoded.Status) || chatResponsesFailure(decoded.Response.Status) ||
		(streamMentionsError(payload) && openAIResponsesCompletedHasError(raw)) {
		return nil, false, errChatResponsesStreamFailed
	}
	if control {
		return nil, false, nil
	}
	chunk := &decoded.ChatCompletionsChunk
	if len(chunk.Choices) == 0 {
		return chunk, false, nil
	}
	if len(chunk.Choices) != 1 {
		return chunk, false, errChatResponsesInvalidEvent
	}
	choice := chunk.Choices[0]
	if t.seen && choice.Index != t.index {
		return chunk, false, errChatResponsesInvalidEvent
	}
	t.seen, t.index = true, choice.Index
	reason := ""
	if choice.FinishReason != nil {
		reason = *choice.FinishReason
	}
	if chatResponsesFailure(reason) {
		return chunk, false, errChatResponsesStreamFailed
	}
	if t.reason != "" && chatDeltaHasOutput(choice.Delta, payload) {
		return chunk, false, errChatResponsesInvalidEvent
	}

	switch reason {
	case "":
		return chunk, false, nil
	case "stop", "length", "content_filter", "tool_calls", "function_call":
		if _, duplicate := requestmodel.ConflictingField("", raw); duplicate || (t.reason != "" && t.reason != reason) {
			return nil, false, errChatResponsesInvalidEvent
		}
		t.reason = reason
		return chunk, false, nil
	default:
		return chunk, false, errChatResponsesInvalidEvent
	}
}

func chatDeltaHasOutput(delta apicompat.ChatDelta, payload string) bool {
	for _, text := range []*string{delta.Content, delta.ReasoningContent, delta.Reasoning, delta.Refusal} {
		if text != nil && *text != "" {
			return true
		}
	}
	if len(delta.ToolCalls) > 0 {
		return true
	}
	// ChatDelta omits the deprecated function_call field, but a late
	// legacy function delta still contradicts an earlier finish.
	return gjson.Get(payload, "choices.0.delta.function_call").Type != gjson.Null
}

func chatResponsesFailure(value string) bool {
	switch value {
	case "error", "failed", "canceled", "cancelled", "chat.completion.error", "response.failed", "response.cancelled", "response.canceled":
		return true
	}
	return false
}

func (t *chatResponsesTerminal) validate() error {
	if t.reason == "" {
		return ErrOpenAIUpstreamStreamTruncated
	}
	return nil
}
