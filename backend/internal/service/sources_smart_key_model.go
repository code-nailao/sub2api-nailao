package service

import (
	"context"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
)

// Smart keys switch groups, not models. A provider's native protocol is a
// useful hint, never evidence that it can serve every name on that protocol.
func smartNativePlatform(platform, family string) bool {
	return platform == family || platform == PlatformAntigravity && (family == PlatformAnthropic || family == PlatformGemini)
}

// A direct match in the native tier avoids visiting unrelated account pools.
// Only explicit candidates (or unknown public names) need wider discovery.
func smartRouteTiers(groups []*Group, model string) [2][]*Group {
	family, known := DetectModelPlatform(model)
	if !known || len(groups) < 2 {
		return [2][]*Group{groups, nil}
	}
	var tiers [2][]*Group
	for _, g := range groups {
		tier := 1
		if smartNativePlatform(g.Platform, family) || g.Platform == PlatformComposite {
			tier = 0
		}
		tiers[tier] = append(tiers[tier], g)
	}
	return tiers
}

// SmartMessagesAlias deliberately excludes the legacy Messages family
// defaults. Only the configured public name can authorize a substitution.
func (g *Group) SmartMessagesAlias(model string) string {
	if g == nil || (g.Platform != PlatformOpenAI && g.Platform != PlatformComposite) {
		return ""
	}
	model = strings.TrimSpace(model)
	if model == "" || strings.Contains(model, "*") {
		return ""
	}
	return smartMessagesModel(g.MessagesDispatchModelConfig.ExactModelMappings[model])
}

func sameSmartModel(source, target string) bool {
	return strings.EqualFold(strings.TrimSpace(source), strings.TrimSpace(target))
}

// The index distinguishes an operator-defined exact alias from a wildcard
// which happens to resolve to the same target. Check the billing gate against
// the same snapshot and the actual candidate platform (including pools).
func exactChannelModel(lk *channelLookup, groupID int64, model string, result ChannelMappingResult) bool {
	if !result.Mapped || sameSmartModel(model, result.MappedModel) {
		return true
	}
	exact := lk.cache.mappingByGroupModel[channelModelKey{groupID: groupID, platform: lk.platform, model: strings.ToLower(model)}]
	return !strings.Contains(model, "*") && strings.TrimSpace(exact) != "" && exact == result.MappedModel
}

// A raw key matters here: GetModelMapping may contain automatic mappings
// injected for legacy clients, even if the operator never configured one.
func smartExactAlias(a *Account, field, source, target string) bool {
	if source == "" || target == "" || strings.Contains(source, "*") {
		return false
	}
	var declared string
	switch rules := a.Credentials[field].(type) {
	case map[string]any:
		declared, _ = rules[source].(string)
	case map[string]string:
		declared = rules[source]
	}
	return declared != "" && strings.TrimSpace(declared) == strings.TrimSpace(target)
}

// Only the actual HTTP Responses path can ignore leftover account
// mappings in passthrough mode. Socket, count and Chat paths may still
// translate them. Keep this metadata request-local and independent of bodies.
type smartModelSelection struct {
	tier          smartRouteMatch
	httpResponses bool
}

func (r SmartRouteRequest) selection(tier smartRouteMatch) smartModelSelection {
	return smartModelSelection{tier: tier, httpResponses: r.Endpoint == CompositeRouteEndpointResponses && r.Text && !r.WebSocket}
}

func (s smartModelSelection) accountMatch(a *Account, model string, compact bool) smartRouteMatch {
	if a == nil || model == "" {
		return routeMismatch
	}
	if a.IsOpenAI() && (compact || s.httpResponses) {
		// Use the real transport's mapping order. Compact targets can be
		// verbatim, unlike the default normalization on a regular request.
		upstream := resolveOpenAIAccountUpstreamModelForRequest(a, model, compact)
		if !smartOpenAIResponsesModelAllowed(a, model, upstream, compact) {
			return routeMismatch
		}
		if sameSmartCodexModel(model, upstream) {
			return routeExact
		}
		return routeAlias
	}
	if a.Platform == PlatformAntigravity {
		model = strings.TrimPrefix(model, "models/")
	}
	target := a.GetMappedModel(model)
	if strings.TrimSpace(target) == "" || !smartCodexModelAllowed(a, target) {
		return routeMismatch
	}
	if sameSmartModel(model, target) {
		return routeExact
	}
	if smartExactAlias(a, "model_mapping", model, target) {
		return routeAlias
	}
	return routeMismatch
}

type smartModelContextKey struct{}

// WithSmartModelSelection carries only the match tier and transport into the original
// scheduler. A sticky pick, retry or fresh account read cannot downgrade an
// exact request to a catch-all. Ordinary keys never install this guard.
func WithSmartModelSelection(ctx context.Context, key *APIKey) context.Context {
	if key == nil || key.SmartRoutePrimaryID == 0 {
		return ctx
	}
	return context.WithValue(ctx, smartModelContextKey{}, key.smartModelSelection)
}

func smartScheduledModelAllowed(ctx context.Context, a *Account, model string, compact bool) bool {
	if ctx == nil || model == "" {
		return true
	}
	selection, ok := ctx.Value(smartModelContextKey{}).(smartModelSelection)
	if !ok {
		return true
	}
	match := selection.accountMatch(a, model, compact)
	if match == routeMismatch || (match == routeAlias && selection.tier != routeAlias) {
		return false
	}
	if family, recognized := DetectModelPlatform(model); recognized && !smartNativePlatform(a.Platform, family) {
		return smartExactAlias(a, "model_mapping", model, a.GetMappedModel(model))
	}
	return true
}

// IsSmartModelSelection reports whether this inference request went through
// smart selection. A key with multiple groups can also use ordinary endpoints.
func IsSmartModelSelection(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	_, ok := ctx.Value(smartModelContextKey{}).(smartModelSelection)
	return ok
}

// Validate the selected platform's real mapping, including later frames
// on an established socket and composite attempts selected after routing.
func CheckSmartModelForward(ctx context.Context, groupID int64, account *Account, model string, mapping ChannelMappingResult, compact bool, channels *ChannelService) bool {
	if !IsSmartModelSelection(ctx) {
		return true
	}
	if account == nil || groupID <= 0 || strings.TrimSpace(model) == "" {
		return false
	}
	p, err := channels.modelCatalogPolicy(ctx, groupID)
	if err != nil {
		return false
	}
	target, ok := p.ForSmartKey().resolve(account.Platform, model)
	if !ok || strings.TrimSpace(target) == "" {
		return false
	}
	actual := model
	if mapping.Mapped {
		actual = mapping.MappedModel
	}
	if !sameSmartModel(target, actual) {
		return false
	}
	return smartScheduledModelAllowed(ctx, account, target, compact)
}

func (s *OpenAIGatewayService) SmartModelForwardAllowed(ctx context.Context, groupID int64, account *Account, model string, mapping ChannelMappingResult, compact bool) bool {
	return CheckSmartModelForward(ctx, groupID, account, model, mapping, compact, s.channelService)
}

// Preserve a literal family when the old effort parser would substitute a
// different model. Keep provider spelling and effort handling otherwise.
func smartMessagesModel(model string) string {
	normalized := NormalizeOpenAICompatRequestedModel(model)
	return smartMessagesName(model, normalized)
}

func smartMessagesName(model, normalized string) string {
	if sameSmartModel(model, normalized) || sameSmartCodexModel(model, normalized) {
		return normalized
	}
	canonical := canonicalizeOpenAIModelAliasSpelling(model)
	if i := strings.LastIndexByte(canonical, '-'); i > 0 {
		suffix := canonical[i+1:]
		if isOpenAIGPT6EffortSuffix(suffix) || suffix == "extrahigh" {
			return canonical[:i]
		}
	}
	return strings.TrimSpace(model)
}

func MessagesRoutingModel(ctx context.Context, model string) string {
	if IsSmartModelSelection(ctx) {
		return smartMessagesModel(model)
	}
	return NormalizeOpenAICompatRequestedModel(model)
}

func applyMessagesModelNormalization(ctx context.Context, req *apicompat.AnthropicRequest) {
	original := req.Model
	applyOpenAICompatModelNormalization(req)
	if IsSmartModelSelection(ctx) {
		req.Model = smartMessagesName(original, req.Model)
	}
}

// AllowsRequestModel keeps an old cross-model normalization from authorizing
// an unrelated name. The original allowlist is still the contract for singles.
func (a GroupModelAllowlist) AllowsRequestModel(model string, smart bool) bool {
	if !a.Enabled || !smart || strings.TrimSpace(model) == "" {
		return a.Allows(model)
	}
	normalized := NormalizeOpenAICompatRequestedModel(model)
	safe := smartMessagesName(model, normalized)
	if safe == normalized {
		return a.Allows(model)
	}
	for _, pattern := range a.Models {
		pattern = strings.TrimSpace(pattern)
		if pattern != "" && (groupAllowlistPatternMatches(pattern, strings.TrimSpace(model)) || groupAllowlistPatternMatches(pattern, safe)) {
			return true
		}
	}
	return false
}
