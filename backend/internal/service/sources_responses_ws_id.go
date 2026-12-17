package service

import (
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// The HTTP bridge removes generate, so forwarding an empty WS handshake
// would start inference. Acknowledge connection setup locally without
// recording a model turn, inventing usage or enabling continuation.
func sourcesCodexBridgePrewarm(c *gin.Context, body []byte) bool {
	req := parseRawJSONView(body)
	if !isSourcesCodexClient(c) || req.Get("store").Type != gjson.False ||
		req.Get("background").Bool() || req.Get("conversation").Exists() ||
		req.Get("generate").Type != gjson.False || req.Get("previous_response_id").Exists() ||
		req.Get("prompt").Exists() || req.Get("prompt_cache_options").Exists() {
		return false
	}
	input := req.Get("input")
	return input.IsArray() && input.Get("#").Int() == 0
}

const sourcesCodexBridgeReady = `{"type":"response.completed","sequence_number":0,"response":{"object":"response","id":"","status":"completed","output":[]}}`

// The storage policy comes from the client. Only the effective upstream
// request can opt a turn into ID verification. A replayed configuration_update
// must never opt in a turn that didn't request persistent mode itself.
func sourcesWSResponseMode(model string, body []byte, mode sourcesResponseMode) sourcesResponseMode {
	if mode == sourcesSkipResponseID || !sourcesVerifyAstraStreamID(model, body) {
		return sourcesSkipResponseID
	}
	return mode
}

// Owned by the upstream reader. Only passthrough reuses the reader across turns.
type sourcesResponsesWSID struct {
	stream    sourcesResponsesStreamID
	created   responsesCreatedAtStamper
	withoutID bool
}

// Run after observing upstream usage, before committing a completion to the
// client or storing a continuation. A malformed success is already submitted.
func (s *sourcesResponsesWSID) normalize(eventType string, data []byte, responseID string) (string, []byte, string) {
	s.withoutID = false
	if s.stream.mode == sourcesSkipResponseID {
		id := s.stream.observeBinding(eventType, data)
		if isOpenAIWSTerminalEvent(eventType) || eventType == "error" {
			s.stream = sourcesResponsesStreamID{mode: sourcesSkipResponseID}
			if data != nil && sourcesResponsesCompletion(eventType) {
				// Leave the client frame intact even when local affinity is unsafe.
				responseID = id
				s.withoutID = id == ""
			}
		}
		return eventType, data, responseID
	}
	if !isOpenAIWSTerminalEvent(eventType) && eventType != "error" {
		s.stream.observe(eventType, data)
		switch eventType {
		case "response.created", "response.queued", "response.in_progress":
			s.created.Observe(data, eventType)
		}
		return eventType, data, responseID
	}

	// Passthrough also reports opaque binary terminals with nil data.
	stream, created := s.stream, s.created
	*s = sourcesResponsesWSID{}
	if data == nil || !sourcesResponsesCompletion(eventType) {
		return eventType, data, responseID
	}
	fixed, err := stream.complete(data)
	s.withoutID = err != nil || stream.id == ""
	if err != nil {
		created.Observe(data, eventType)
		typ, wire := stream.failure(data, created.Value())
		return typ, wire, ""
	}
	if fixed != nil {
		data = fixed
	}
	return eventType, data, stream.id
}

// A client socket shares its HTTP request context across turns. Assign once,
// before handing off to async billing, and never expose this as a response ID.
func (s *sourcesResponsesWSID) billingID() string {
	if !s.withoutID {
		return ""
	}
	return "generated:" + generateRequestID()
}
