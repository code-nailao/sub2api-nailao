package service

import (
	"context"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight"
	"github.com/tidwall/gjson"
)

// Compare only while the selected account is in scope. No credentials or
// credential-derived lookup values enter an observer, log, cache or callback.
func inflightDisplayID(account *Account, id string) string {
	if account == nil || id == "" || len(id) > 128 {
		return ""
	}
	for _, key := range SensitiveCredentialKeys {
		value := strings.TrimSpace(account.GetCredential(key))
		if value != "" && strings.Contains(id, value) {
			return ""
		}
	}
	return id
}

// The native writer may resolve a different ID after the last WS event.
// Apply the same check before handing that ID to the detached observer.
func observeInflightBillingID(ctx context.Context, account *Account, usage *UsageLog, id string) {
	if account == nil || usage == nil || account.ID != usage.AccountID {
		return
	}
	sourcesinflight.ObserveBillingID(ctx, usage.UserID, usage.APIKeyID, usage.AccountID, inflightDisplayID(account, id))
}

// Only a nested response ID on the current turn's progress envelope is
// evidence. The envelope's own id often identifies an event or a tool.
func observeInflightResponseID(ctx context.Context, account *Account, turn int, event string, response gjson.Result) {
	switch event {
	case "response.created", "response.queued", "response.in_progress":
		id := response.Get("id")
		if id.Type == gjson.String && openAIResponseIDPattern.MatchString(id.Str) && inflightDisplayID(account, id.Str) != "" {
			sourcesinflight.TurnResponseID(ctx, turn, id.Str)
		}
	}
}

// Check content only until the first usable token of each turn. An event
// name alone cannot distinguish an empty delta from actual model output.
func inflightWSOutput(body []byte, event string) bool {
	return len(body) <= maxTimingFrameBytes && openAIStreamDataStartsVisibleOutput(openAIWSPayloadStringView(body), event)
}
