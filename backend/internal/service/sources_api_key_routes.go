package service

import (
	"context"
	"fmt"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	MaxAPIKeyRouteGroups  = 8
	APIKeyRouteModeNone   = "none"
	APIKeyRouteModeSingle = "single"
	APIKeyRouteModeSmart  = "smart"
)

func (k *APIKey) IsSmartRouting() bool {
	return k != nil && k.GroupID != nil && len(k.RouteGroupIDs) > 1 &&
		validateAPIKeyGroupIDs(k.GroupID, k.RouteGroupIDs) == nil
}

// CandidateGroupIDs returns the configured priority order without sharing cached slices.
// A forced rebind must never expose a previous primary's candidates.
func (k *APIKey) CandidateGroupIDs() []int64 {
	if k.IsSmartRouting() {
		return slices.Clone(k.RouteGroupIDs)
	}
	if k != nil && k.GroupID != nil && *k.GroupID > 0 {
		return []int64{*k.GroupID}
	}
	return nil
}

func (k *APIKey) RouteMode() string {
	if k.IsSmartRouting() {
		return APIKeyRouteModeSmart
	}
	if k != nil && k.GroupID != nil && *k.GroupID > 0 {
		return APIKeyRouteModeSingle
	}
	return APIKeyRouteModeNone
}

func validateAPIKeyGroupIDs(primary *int64, ids []int64) error {
	if primary != nil && *primary <= 0 {
		return infraerrors.BadRequest("API_KEY_GROUP_ID_INVALID", "group_id must be a positive integer")
	}
	if len(ids) > MaxAPIKeyRouteGroups {
		return infraerrors.BadRequest("API_KEY_GROUP_IDS_LIMIT", fmt.Sprintf("group_ids may contain at most %d groups", MaxAPIKeyRouteGroups))
	}
	for i, id := range ids {
		if id <= 0 {
			return infraerrors.BadRequest("API_KEY_GROUP_ID_INVALID", "group_ids must contain positive integers")
		}
		if slices.Contains(ids[:i], id) {
			return infraerrors.BadRequest("API_KEY_GROUP_IDS_DUPLICATE", "group_ids must not contain duplicates")
		}
	}
	if len(ids) > 0 && primary != nil && *primary != ids[0] {
		return infraerrors.BadRequest("API_KEY_GROUP_ID_MISMATCH", "group_id must match the first group_ids entry")
	}
	return nil
}

func validRouteOwner(userID int64, user *User) bool {
	return userID > 0 && user != nil && user.ID == userID && user.IsActive() && user.DeletedAt == nil
}

// bindAPIKeyGroups runs after request validation. An explicit write must be authorized
// for every group, even when the primary is unchanged.
func (s *APIKeyService) bindAPIKeyGroups(ctx context.Context, key *APIKey, user *User, primary *int64, ids []int64) error {
	if len(ids) > 0 {
		primary = &ids[0]
	}
	if primary == nil {
		return nil
	}
	if !validRouteOwner(key.UserID, user) || s.groupRepo == nil {
		return ErrGroupNotAllowed
	}

	var group *Group
	var routes []int64
	if len(ids) > 1 {
		groups, err := s.authorizedRouteGroups(ctx, user, ids)
		if err != nil {
			return err
		}
		if len(groups) != len(ids) {
			return ErrGroupNotAllowed
		}
		group = groups[0]
		routes = slices.Clone(ids)
	} else {
		var err error
		group, err = s.groupRepo.GetByID(ctx, *primary)
		if err != nil {
			return fmt.Errorf("get group: %w", err)
		}
		if !IsGroupContextValid(group) || group.ID != *primary || !group.IsActive() || !s.canUserBindGroup(ctx, user, group) {
			return ErrGroupNotAllowed
		}
		if isHubGroup(group.ID) && (!hubPersonalOwner(user) || key.IsTeamKey()) {
			return ErrGroupNotAllowed
		}
	}
	key.GroupID = cloneGroupValuePointer(primary)
	key.Group = group
	key.RouteGroupIDs = routes
	return nil
}

type smartToolPrimaryReader interface {
	// A nil result means the authenticated binding or grant no longer matches.
	GetSmartToolPrimary(context.Context, *APIKey, string) (*Group, error)
}

// SmartToolPrimary freezes a model-less tool on the current primary only.
// Rechecking the old candidates cannot distinguish a rebind from a price edit.
func (s *APIKeyService) SmartToolPrimary(ctx context.Context, key *APIKey) (*APIKey, error) {
	if s == nil || !key.IsSmartRouting() || key.ID <= 0 || key.Key == "" || !validRouteOwner(key.UserID, key.User) {
		return nil, ErrGroupNotAllowed
	}
	if owner, ok := ctx.Value(ctxkey.UserID).(int64); ok && owner != key.UserID {
		return nil, ErrGroupNotAllowed
	}
	reader, ok := s.groupRepo.(smartToolPrimaryReader)
	if !ok {
		return nil, ErrGroupNotAllowed
	}
	digest := s.authCacheKey(key.Key)
	current := key
	for attempt := range 2 {
		if attempt == 1 {
			// Bypass both cache layers and any older in-flight lookup once.
			s.invalidateLocalAuthCache(digest)
			entry, err := s.loadAuthCacheEntry(ctx, key.Key)
			if err != nil {
				return nil, err
			}
			fresh, used, err := s.applyAuthCacheEntry(key.Key, entry)
			// Middleware already checked the original identity and IP rules.
			if err != nil || !used || fresh == nil || fresh.ID != key.ID || fresh.UserID != key.UserID ||
				!validRouteOwner(key.UserID, fresh.User) || fresh.User.Role != key.User.Role ||
				!slices.Equal(fresh.IPWhitelist, key.IPWhitelist) || !slices.Equal(fresh.IPBlacklist, key.IPBlacklist) {
				return nil, ErrGroupNotAllowed
			}
			current = fresh
		}
		if !current.IsActive() || current.IsExpired() || current.IsQuotaExhausted() || current.GroupID == nil {
			return nil, ErrGroupNotAllowed
		}
		group, err := reader.GetSmartToolPrimary(ctx, current, digest)
		if err != nil {
			return nil, fmt.Errorf("verify smart tool primary: %w", err)
		}
		if group == nil || group.ID != *current.GroupID || !current.User.CanBindGroup(group.ID, group.IsExclusive) {
			continue
		}
		price := group.smartRoutePrice
		if !IsGroupContextValid(group) || isHubGroup(group.ID) || !group.IsActive() || group.SubscriptionType != SubscriptionTypeStandard ||
			price == nil || price.userID != current.UserID || price.groupID != group.ID {
			return nil, ErrGroupNotAllowed
		}
		if current.IsSmartRouting() {
			return current.ForSmartRoute(group)
		}
		// A fresh read may have confirmed a change to a single group.
		current.Group = group
		return current, nil
	}
	return nil, ErrGroupNotAllowed
}

// SmartRouteGroups filters the configured order against the authenticated owner
// and current group policies. No account selection or upstream requests occur here.
func (s *APIKeyService) SmartRouteGroups(ctx context.Context, key *APIKey) ([]*Group, error) {
	if s == nil || s.groupRepo == nil || !key.IsSmartRouting() || !validRouteOwner(key.UserID, key.User) {
		return nil, ErrGroupNotAllowed
	}
	// Selection can run before middleware attaches the owner. The batch reader
	// uses this identity to recheck current grants in the same statement.
	if owner, ok := ctx.Value(ctxkey.UserID).(int64); ok && owner != key.UserID {
		return nil, ErrGroupNotAllowed
	}
	ctx = context.WithValue(ctx, ctxkey.UserID, key.UserID)
	groups, err := s.authorizedRouteGroups(ctx, key.User, key.RouteGroupIDs)
	if err != nil {
		return nil, err
	}
	// Older group readers do not supply the joined price. Read all overrides
	// once instead of consulting a stale multiplier cache for every candidate.
	if len(groups) > 0 && groups[0].smartRoutePrice == nil && s.userGroupRateRepo != nil {
		rates, err := s.GetUserGroupRates(ctx, key.UserID)
		if err != nil {
			return nil, err
		}
		for _, g := range groups {
			price, ok := rates[g.ID]
			if !ok {
				price = g.RateMultiplier
			}
			if err := g.FreezeSmartRouteRate(key.UserID, price); err != nil {
				return nil, err
			}
		}
	}
	return groups, nil
}

// Prefer a bounded lookup without account aggregates. Older repositories can
// still provide all active groups in a single batch.
type apiKeyRouteGroupReader interface {
	GetByIDsLite(ctx context.Context, ids []int64) ([]Group, error)
}

func (s *APIKeyService) authorizedRouteGroups(ctx context.Context, user *User, ids []int64) ([]*Group, error) {
	var groups []Group
	var err error
	if reader, ok := s.groupRepo.(apiKeyRouteGroupReader); ok {
		groups, err = reader.GetByIDsLite(ctx, ids)
	} else {
		groups, err = s.groupRepo.ListActive(ctx)
	}
	if err != nil {
		return nil, fmt.Errorf("load API key route groups: %w", err)
	}

	byID := make(map[int64]*Group, len(ids))
	for i := range groups {
		g := &groups[i]
		if !slices.Contains(ids, g.ID) {
			continue
		}
		if _, duplicate := byID[g.ID]; duplicate {
			return nil, ErrGroupNotAllowed
		}
		byID[g.ID] = g
	}
	// A disabled primary can be a presence-only row from the batch reader.
	// A missing primary means the binding cannot be trusted, even on a cache hit.
	primary := byID[ids[0]]
	if !IsGroupContextValid(primary) ||
		(primary.Status != StatusActive && primary.Status != StatusDisabled && primary.Status != "inactive") {
		return nil, ErrGroupNotAllowed
	}
	ordered := make([]*Group, 0, len(ids))
	for _, id := range ids {
		g := byID[id]
		if !isHubGroup(id) && IsGroupContextValid(g) && g.IsActive() && g.SubscriptionType == SubscriptionTypeStandard &&
			user.CanBindGroup(id, g.IsExclusive) {
			ordered = append(ordered, g)
		}
	}
	if len(ordered) == 0 {
		return nil, ErrGroupNotAllowed
	}
	return ordered, nil
}
