package service

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight"
	"github.com/tidwall/gjson"
)

// Only a nested response ID on the current turn's progress envelope is
// evidence. The envelope's own id often identifies an event or a tool.
func observeInflightResponseID(ctx context.Context, turn int, event string, response gjson.Result) {
	switch event {
	case "response.created", "response.queued", "response.in_progress":
		id := response.Get("id")
		if id.Type == gjson.String && openAIResponseIDPattern.MatchString(id.Str) {
			sourcesinflight.TurnResponseID(ctx, turn, id.Str)
		}
	}
}

// Check content only until the first usable token of each turn. An event
// name alone cannot distinguish an empty delta from actual model output.
func inflightWSOutput(body []byte, event string) bool {
	return len(body) <= maxTimingFrameBytes && openAIStreamDataStartsVisibleOutput(openAIWSPayloadStringView(body), event)
}
