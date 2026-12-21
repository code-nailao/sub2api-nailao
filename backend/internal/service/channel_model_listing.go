package service

import (
	"context"
	"slices"
	"strings"
)

// ChannelModelFilter 按渠道的调度前规则筛选公开模型，nil 表示不限制。
type ChannelModelFilter func(string) bool

func allowsChannelListingModel(lk *channelLookup, groupID int64, platform, id string) bool {
	if platform == PlatformAnthropic {
		id = normalizeClaudeCodeLongContextModel(id)
	}
	mapping := resolveMappingForPlatform(lk, groupID, platform, id)
	billed := billingModelForRestriction(mapping.BillingModelSource, id, mapping.MappedModel)
	return billed == "" || !checkRestrictedForPlatform(lk, groupID, platform, billed)
}

// CompositeListingFilter applies endpoint and account ownership after expansion.
// Reuse the exact policy and route snapshots used to build the catalogue. Smart
// keys need the stricter exact-alias rules of CompositeCatalog.Allows instead.
func (s *GatewayService) CompositeListingFilter(ctx context.Context, catalog CompositeCatalog, policy ModelCatalogPolicy) (ChannelModelFilter, error) {
	if policy.smart || !policy.Restricted() || policy.lookup.channel.BillingModelSource == BillingModelSourceUpstream {
		return nil, nil
	}
	lk, groupID := policy.lookup, policy.groupID
	enabledRoutes, endpoint := catalog.routes, catalog.endpoint
	var accounts []Account
	if s != nil && s.accountRepo != nil {
		var err error
		accounts, err = s.accountRepo.ListModelAvailabilityCandidates(ctx, &groupID, compositeOwnershipQueryPlatforms(), false)
		if err != nil {
			return nil, err
		}
	}
	return func(id string) bool {
		id = strings.TrimSpace(id)
		if id == "" {
			return false
		}
		if endpoint != "" {
			if route, ok := matchCompositeRoute(enabledRoutes, id, normalizeCompositeRouteEndpoint(endpoint)); ok {
				return allowsCompositeRouteTarget(lk, groupID, route, id)
			}
			return allowsCompositeNonRouteModel(lk, groupID, accounts, id, false)
		}
		hasAnyRoute, specificEndpoints := matchingCompositeRouteEndpoints(enabledRoutes, id)
		if hasAnyRoute {
			if route, ok := matchCompositeRoute(enabledRoutes, id, CompositeRouteEndpointAny); ok &&
				allowsCompositeRouteTarget(lk, groupID, route, id) {
				return true
			}
		}
		for _, ep := range specificEndpoints {
			if route, ok := matchCompositeRoute(enabledRoutes, id, ep); ok &&
				allowsCompositeRouteTarget(lk, groupID, route, id) {
				return true
			}
		}
		if hasAnyRoute {
			return false
		}
		return allowsCompositeNonRouteModel(lk, groupID, accounts, id, len(specificEndpoints) > 0)
	}, nil
}

func matchingCompositeRouteEndpoints(routes []CompositeModelRoute, model string) (bool, []string) {
	hasAny := false
	var specific []string
	for _, route := range routes {
		publicModel := strings.TrimSpace(route.PublicModel)
		if publicModel == "" {
			continue
		}
		matched := false
		switch normalizeCompositeRouteMatchType(route.MatchType) {
		case CompositeRouteMatchPrefix:
			matched = strings.HasPrefix(model, publicModel)
		case CompositeRouteMatchExact:
			matched = model == publicModel
		}
		if !matched {
			continue
		}
		ep := normalizeCompositeRouteEndpoint(route.Endpoint)
		if ep == CompositeRouteEndpointAny {
			hasAny = true
			continue
		}
		if !slices.Contains(specific, ep) {
			specific = append(specific, ep)
		}
	}
	return hasAny, specific
}

func allowsCompositeRouteTarget(lk *channelLookup, groupID int64, route CompositeModelRoute, publicModel string) bool {
	upstreamModel := strings.TrimSpace(route.UpstreamModel)
	if upstreamModel == "" {
		upstreamModel = publicModel
	}
	targetPlatform := strings.TrimSpace(route.TargetPlatform)
	if isConcreteRequestPlatform(targetPlatform) {
		return allowsChannelListingModel(lk, groupID, targetPlatform, upstreamModel)
	}
	if detected, ok := DetectModelPlatform(upstreamModel); ok {
		return allowsChannelListingModel(lk, groupID, detected, upstreamModel)
	}
	return allowsChannelListingModel(lk, groupID, PlatformComposite, upstreamModel)
}

func allowsCompositeNonRouteModel(
	lk *channelLookup,
	groupID int64,
	accounts []Account,
	id string,
	requireServable bool,
) bool {
	claimed := compositeAccountClaimPlatforms(accounts, id)
	if len(claimed) > 0 {
		for _, platform := range claimed {
			if allowsChannelListingModel(lk, groupID, platform, id) {
				return true
			}
		}
		return false
	}

	detected, ok := DetectModelPlatform(id)
	if !ok {
		return false
	}
	if requireServable && !compositeHasFallbackDetectorAccount(accounts, detected, id) {
		return false
	}
	return allowsChannelListingModel(lk, groupID, detected, id)
}

func compositeAccountClaimPlatforms(accounts []Account, model string) []string {
	var strong []string
	var wildcard []string
	for i := range accounts {
		account := &accounts[i]
		platform := strings.TrimSpace(account.Platform)
		if !isConcreteRequestPlatform(platform) {
			continue
		}
		switch CompositeAccountClaimStrength(account, model) {
		case CompositeClaimExplicit:
			if !slices.Contains(strong, platform) {
				strong = append(strong, platform)
			}
		case CompositeClaimWildcard:
			if !slices.Contains(wildcard, platform) {
				wildcard = append(wildcard, platform)
			}
		}
	}
	if len(strong) > 0 {
		return normalizeCompositeCandidatePlatforms(strong)
	}
	return normalizeCompositeCandidatePlatforms(wildcard)
}

func compositeHasFallbackDetectorAccount(accounts []Account, detectedPlatform, model string) bool {
	if len(accounts) == 0 {
		return true
	}
	if detectedPlatform != PlatformAnthropic && detectedPlatform != PlatformGemini {
		return false
	}
	for i := range accounts {
		account := &accounts[i]
		if account.Platform == PlatformAntigravity && account.IsMixedSchedulingEnabled() && account.IsModelSupported(model) {
			return true
		}
	}
	return false
}
