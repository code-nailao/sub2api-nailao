//go:build unit

package handler

import (
	"context"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Video opt-in looks at persistent candidates, including accounts temporarily
// cooling down. It is not an account selection or an upstream attempt.
func failoverModelCandidates(accounts []service.Account, groupID *int64, platforms []string, includeGrouped bool) []service.Account {
	var out []service.Account
	for _, account := range accounts {
		if !account.IsActive() || !account.Schedulable || !slices.Contains(platforms, account.Platform) {
			continue
		}
		if groupID != nil {
			if !slices.Contains(account.GroupIDs, *groupID) && !slices.ContainsFunc(account.AccountGroups, func(binding service.AccountGroup) bool {
				return binding.GroupID == *groupID
			}) {
				continue
			}
		} else if !includeGrouped && (len(account.GroupIDs) > 0 || len(account.AccountGroups) > 0) {
			continue
		}
		out = append(out, account)
	}
	return out
}

func (r *grokCredentialHandlerRepo) ListModelAvailabilityCandidates(_ context.Context, groupID *int64, platforms []string, includeGrouped bool) ([]service.Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return failoverModelCandidates(r.accounts, groupID, platforms, includeGrouped), nil
}

func (r openAIImagesFailoverAccountRepo) ListModelAvailabilityCandidates(_ context.Context, groupID *int64, platforms []string, includeGrouped bool) ([]service.Account, error) {
	return failoverModelCandidates(r.accounts, groupID, platforms, includeGrouped), nil
}
