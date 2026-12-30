package service

import (
	"slices"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var errHubDedicated = infraerrors.BadRequest("MODEL_HUB_DEDICATED", "model hub groups and accounts require a dedicated binding")

func isHubGroup(id int64) bool {
	_, bound := HubGroup(id)
	return bound
}

func hubPersonalOwner(u *User) bool {
	return u != nil && (u.Role == RoleUser || u.Role == RoleAdmin)
}

func rejectHubGroups(ids []int64) error {
	if slices.ContainsFunc(ids, isHubGroup) {
		return errHubDedicated
	}
	return nil
}

// A normal account cannot join a dedicated group. A bound account can only
// retain its exact membership, including during bulk edits and imports.
func validateHubAccountGroups(accountID int64, ids []int64) error {
	if !HubAccount(accountID) {
		return rejectHubGroups(ids)
	}
	if len(ids) == 1 {
		if group, ok := HubGroup(ids[0]); ok && slices.Contains(group.AccountIDs, accountID) {
			return nil
		}
	}
	return errHubDedicated
}

func validateHubGroupEdit(group *Group, copyFrom []int64) error {
	if isHubGroup(group.ID) && (group.Platform != PlatformOpenAI ||
		group.SubscriptionType != SubscriptionTypeStandard || group.RequireOAuthOnly || group.RequestSpeedSelectionEnabled ||
		group.FallbackGroupID != nil || group.FallbackGroupIDOnInvalidRequest != nil || len(copyFrom) > 0) {
		return errHubDedicated
	}
	return rejectHubGroups(copyFrom)
}
