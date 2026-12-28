package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/tidwall/gjson"
)

// PrepareMiniMaxResponsesBody runs before HTTP owner lookup and sticky routing.
// Only a single-platform pool with unanimous native opt-in can ignore history.
// The handler rechecks the selected account after slot admission on each attempt.
func (s *OpenAIGatewayService) PrepareMiniMaxResponsesBody(ctx context.Context, key *APIKey, body []byte) ([]byte, bool, error) {
	if key == nil || key.Group == nil || key.Group.Platform != PlatformMiniMax ||
		key.GroupID == nil || *key.GroupID <= 0 || *key.GroupID != key.Group.ID || key.IsTeamKey() ||
		key.SmartRoutePrimaryID != 0 || len(key.RouteGroupIDs) != 0 || openAICompositePoolActive(ctx) {
		return body, false, nil
	}
	if platform, ok := ResolvedTargetPlatformFromContext(ctx); ok && platform != PlatformMiniMax {
		return body, false, nil
	}

	edits, err := miniMaxResponseStateEdits(body)
	if len(edits) == 0 && err == nil {
		return body, false, nil
	}
	if !s.miniMaxResponsesPoolPreservesBody(ctx, *key.GroupID) {
		return body, false, nil
	}
	if err != nil {
		return body, false, err
	}
	patched, ok := applyJSONSpanEdits(body, edits)
	if !ok {
		return body, false, errors.New("invalid response state fields")
	}
	return patched, true, nil
}

// Read the scheduler snapshot without running selection, thresholds or slot
// acquisition. Unknown pools retain the usual ownership and outbound checks.
func (s *OpenAIGatewayService) miniMaxResponsesPoolPreservesBody(ctx context.Context, groupID int64) bool {
	var accounts []Account
	var err error
	switch {
	case s.schedulerSnapshot != nil:
		accounts, _, err = s.schedulerSnapshot.ListSchedulableAccounts(ctx, &groupID, PlatformMiniMax, false)
	case s.accountRepo == nil:
		return false
	case s.cfg.UsesSharedSimpleModePool():
		accounts, err = s.accountRepo.ListSchedulableByPlatform(ctx, PlatformMiniMax)
	default:
		accounts, err = s.accountRepo.ListSchedulableByGroupIDAndPlatform(ctx, groupID, PlatformMiniMax)
	}
	if err != nil || len(accounts) == 0 {
		return false
	}
	for i := range accounts {
		if !accounts[i].PreservesMiniMaxBody(APIProtocolResponses) {
			return false
		}
	}
	return true
}

// Replace explicit state requests in one copy. Omitted fields, nulls,
// store=false and all nested data retain their original bytes.
func miniMaxResponseStateEdits(body []byte) ([]jsonSpanEdit, error) {
	var edits []jsonSpanEdit
	var err error
	seen := make(map[string]bool, 3)
	parseRawJSONView(body).ForEach(func(k, v gjson.Result) bool {
		replacement := "null"
		var valid bool
		switch k.Str {
		case "previous_response_id":
			valid = v.Type == gjson.String
		case "conversation":
			valid = v.Type == gjson.String || v.IsObject()
		case "store":
			valid = v.Type == gjson.True || v.Type == gjson.False
			replacement = "false"
		default:
			return true
		}
		if seen[k.Str] {
			err = fmt.Errorf("duplicate %s in request body", k.Str)
			return false
		}
		seen[k.Str] = true
		if v.Type == gjson.Null {
			return true
		}
		if !valid {
			err = fmt.Errorf("invalid value for %s", k.Str)
			return false
		}
		if v.Type == gjson.False {
			return true
		}
		edit, ok := newJSONSpanEdit(v, replacement)
		if !ok {
			err = fmt.Errorf("invalid %s in request body", k.Str)
			return false
		}
		edits = append(edits, edit)
		return true
	})
	return edits, err
}
