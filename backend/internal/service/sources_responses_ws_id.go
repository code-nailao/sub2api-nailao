package service

// Owned by the upstream reader. Only passthrough reuses the reader across turns.
type sourcesResponsesWSID struct {
	stream  sourcesResponsesStreamID
	created responsesCreatedAtStamper
	invalid bool
}

// Run after observing upstream usage, before committing a completion to the
// client or storing a continuation. A malformed success is already submitted.
func (s *sourcesResponsesWSID) normalize(eventType string, data []byte, responseID string) (string, []byte, string) {
	s.invalid = false
	if !isOpenAIWSTerminalEvent(eventType) && eventType != "error" {
		switch eventType {
		case "response.created", "response.queued", "response.in_progress":
			s.stream.observe(eventType, data)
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
	if err != nil {
		s.invalid = true
		created.Observe(data, eventType)
		return "response.failed", sourcesResponseIDFailure(data, created.Value()), ""
	}
	if fixed != nil {
		data = fixed
	}
	return eventType, data, stream.id
}

// A client socket shares its HTTP request context across turns. Assign once,
// before handing off to async billing, and never expose this as a response ID.
func (s *sourcesResponsesWSID) billingID() string {
	if !s.invalid {
		return ""
	}
	return "generated:" + generateRequestID()
}
