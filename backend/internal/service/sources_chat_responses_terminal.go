package service

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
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
	if choice.FinishReason == nil || *choice.FinishReason == "" {
		if t.reason != "" && chatDeltaHasOutput(choice.Delta) {
			return chunk, false, errChatResponsesInvalidEvent
		}
		return chunk, false, nil
	}
	reason := *choice.FinishReason
	switch reason {
	case "stop", "length", "content_filter", "tool_calls", "function_call":
		if _, duplicate := requestmodel.ConflictingField("", raw); duplicate || (t.reason != "" && t.reason != reason) {
			return nil, false, errChatResponsesInvalidEvent
		}
		t.reason = reason
		return chunk, false, nil
	case "error", "canceled", "cancelled":
		return chunk, false, errChatResponsesStreamFailed
	default:
		return chunk, false, errChatResponsesInvalidEvent
	}
}

func chatDeltaHasOutput(delta apicompat.ChatDelta) bool {
	for _, text := range []*string{delta.Content, delta.ReasoningContent, delta.Reasoning, delta.Refusal} {
		if text != nil && *text != "" {
			return true
		}
	}
	return len(delta.ToolCalls) > 0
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
