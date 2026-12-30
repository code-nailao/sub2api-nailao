package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

// SmartRouteRequest contains only admission facts. Do not put a prompt, raw
// request, user-supplied group identifier or credentials in the route cache.
type SmartRouteRequest struct {
	Model              string
	Endpoint           string
	Session            string
	PreviousResponseID string
	Compact            bool
	NativeCompact      bool
	WebSocket          bool
	RequiresResponses  bool
	Image              bool
	Stream             bool
	Text               bool
	Pinned             bool
	ClaudeCode         bool
}

var (
	ErrSmartRouteModel = errors.New("model or endpoint unavailable for this key")
	ErrSmartRouteState = errors.New("the original route for this conversation is unavailable")
)

type SmartKeyRouter struct {
	gateway  *GatewayService
	openai   *OpenAIGatewayService
	resolver *CompositeRouteResolver
	ranker   *SmartRouteRanker
	cache    GatewayCache
}

func NewSmartKeyRouter(g *GatewayService, oa *OpenAIGatewayService, resolver *CompositeRouteResolver, monitor *ChannelMonitorV2Service) *SmartKeyRouter {
	router := &SmartKeyRouter{gateway: g, openai: oa, resolver: resolver, ranker: NewSmartRouteRanker(monitor)}
	if g != nil {
		router.cache = g.cache
	}
	if router.cache == nil && oa != nil {
		router.cache = oa.cache
	}
	return router
}

// The chosen group travels with the asynchronous usage job. Keep a snapshot
// on this request-local group rather than in a context that workers can drop.
type smartRoutePrice struct {
	userID, groupID int64
	multiplier      float64
}

func (g *Group) FreezeSmartRouteRate(userID int64, price float64) error {
	if g == nil || g.ID <= 0 || userID <= 0 || price < 0 || math.IsNaN(price) || math.IsInf(price, 0) {
		return ErrGroupNotAllowed
	}
	g.smartRoutePrice = &smartRoutePrice{userID: userID, groupID: g.ID, multiplier: price}
	return nil
}

// Only a matching owner and route may use the captured effective multiplier.
// For ordinary keys the original resolver and cache remain authoritative.
func groupRateForRequest(ctx context.Context, userID, groupID int64, g *Group, resolve func(context.Context, int64, int64, float64) float64) float64 {
	if price := g.smartRoutePrice; price != nil && price.userID == userID && price.groupID == groupID && g.ID == groupID {
		return price.multiplier
	}
	return resolve(ctx, userID, groupID, g.RateMultiplier)
}

// ForSmartRoute freezes one candidate for the entire attempt. A cached API key
// may be shared between requests. In particular, do not carry a primary-only
// request speed or per-user RPM override into a different group.
func (key *APIKey) ForSmartRoute(group *Group) (*APIKey, error) {
	if !key.IsSmartRouting() || key.UserID <= 0 || key.User == nil || key.User.ID != key.UserID ||
		!IsGroupContextValid(group) || isHubGroup(group.ID) || !group.IsActive() || group.SubscriptionType != SubscriptionTypeStandard ||
		!slices.Contains(key.RouteGroupIDs, group.ID) || !key.User.CanBindGroup(group.ID, group.IsExclusive) {
		return nil, ErrGroupNotAllowed
	}
	routed := *key
	user := *key.User
	id := group.ID
	routed.GroupID, routed.Group, routed.User = &id, group, &user
	routed.RouteGroupIDs = nil
	routed.SmartRoutePrimaryID = *key.GroupID
	if id != *key.GroupID {
		user.UserGroupRPMOverride = nil
		user.UserGroupRPMOverrideGroupID = 0
		routed.RequestSpeedTier = nil
		if group.RequestSpeedSelectionEnabled {
			tier := group.DefaultRequestSpeedTier
			if tier == "" {
				tier = RequestSpeedUltrafast
			}
			routed.RequestSpeedTier = &tier
		}
	}
	if _, err := ResolveAPIKeyRequestSpeed(&routed); err != nil {
		return nil, err
	}
	return &routed, nil
}

// A distinct prefix prevents a group binding from being interpreted as a
// scheduler account. Only a digest is persisted, scoped by both key and model.
func smartRouteBinding(keyID int64, model, session string) string {
	if keyID <= 0 || session == "" || model == "" {
		return ""
	}
	return fmt.Sprintf("key_route:v1:%d:%x", keyID, sha256.Sum256([]byte(fmt.Sprintf("%d:%s%s", len(model), model, session))))
}

func (r *SmartKeyRouter) binding(ctx context.Context, keyID int64, req SmartRouteRequest) int64 {
	digest := smartRouteBinding(keyID, req.Model, req.Session)
	if digest == "" || r.cache == nil {
		return 0
	}
	read, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	id, err := r.cache.GetSessionAccountID(read, keyID, digest)
	if err != nil {
		return 0
	}
	return id
}

// Record only an observed upstream outcome. Invalid requests, local limits,
// cancellations and unknown outcomes neither bind sessions nor poison health.
func (r *SmartKeyRouter) Observe(ctx context.Context, chosen *APIKey, req SmartRouteRequest, success bool) {
	if r == nil || chosen == nil || chosen.GroupID == nil || req.Model == "" {
		return
	}
	r.ranker.Observe(*chosen.GroupID, req.Model, success)
	if !success || r.cache == nil {
		return
	}
	digest := smartRouteBinding(chosen.ID, req.Model, req.Session)
	if digest == "" {
		return
	}
	ttl := stickySessionTTL
	if domain.UsesOpenAIGateway(chosen.Group.Platform) {
		ttl = openaiStickySessionTTL
		if r.openai != nil && r.openai.cfg != nil && r.openai.cfg.Gateway.OpenAIWS.StickySessionTTLSeconds > 0 {
			ttl = time.Duration(r.openai.cfg.Gateway.OpenAIWS.StickySessionTTLSeconds) * time.Second
		}
	}
	write, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	_ = r.cache.SetSessionAccountID(write, chosen.ID, digest, *chosen.GroupID, ttl)
}

// Previous responses belong to a particular upstream account. A different
// authorized route is still the wrong place to send a provider-owned handle.
func (r *SmartKeyRouter) previousGroup(ctx context.Context, key *APIKey, groups []*Group, id string) (int64, error) {
	if r.openai == nil {
		return 0, ErrSmartRouteState
	}
	store := r.openai.getOpenAIWSStateStore()
	if store == nil {
		return 0, ErrSmartRouteState
	}
	lookup, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	var pinned int64
	for _, g := range groups {
		if g == nil || (!domain.UsesOpenAIGateway(g.Platform) && g.Platform != PlatformComposite) {
			continue
		}
		account, err := store.GetResponseAccount(lookup, g.ID, id)
		if err != nil && !errors.Is(err, ErrStickySessionNotFound) {
			return 0, ErrSmartRouteState
		}
		if account <= 0 {
			continue
		}
		owner, ownerKey, known, err := store.GetHTTPResponseOwner(lookup, g.ID, id)
		if err != nil && !errors.Is(err, ErrStickySessionNotFound) {
			return 0, ErrSmartRouteState
		}
		if known && (owner != key.UserID || ownerKey != key.ID) {
			continue
		}
		if pinned != 0 {
			return 0, ErrSmartRouteState
		}
		pinned = g.ID
	}
	if pinned <= 0 {
		return 0, ErrSmartRouteState
	}
	return pinned, nil
}

// Select runs once before the normal, group-specific authorization and
// scheduling chain. Never call a handler twice: no trial upstream calls,
// speculative concurrency leases or duplicate billing on failover.
func (r *SmartKeyRouter) Select(ctx context.Context, key *APIKey, groups []*Group, req SmartRouteRequest) (*APIKey, error) {
	if !key.IsSmartRouting() || len(groups) == 0 {
		return nil, ErrGroupNotAllowed
	}
	if r == nil || r.gateway == nil {
		return nil, ErrNoAvailableAccounts
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bound := r.binding(ctx, key.ID, req)
	var pinned int64
	if req.PreviousResponseID != "" {
		var err error
		pinned, err = r.previousGroup(ctx, key, groups, req.PreviousResponseID)
		if err != nil {
			return nil, err
		}
	} else if req.Pinned {
		pinned = bound
		if pinned <= 0 {
			return nil, ErrSmartRouteState
		}
	}
	choices := make([]*Group, 0, len(groups))
	rates := make(map[int64]float64, len(groups))
	now := time.Now()
	for _, g := range groups {
		if g == nil || (pinned != 0 && pinned != g.ID) {
			continue
		}
		routed, err := key.ForSmartRoute(g)
		if err != nil {
			continue
		}
		if !g.ModelAllowlist.AllowsRequestModel(req.Model, true) || g.ClaudeCodeOnly && !req.ClaudeCode {
			continue
		}
		if req.Image && !GroupAllowsImageGeneration(g) {
			continue
		}
		if req.WebSocket && g.UpstreamRejectionBillingEnabled {
			continue
		}
		if req.Text && !req.Stream && g.DisableNonStreaming {
			continue
		}
		choices = append(choices, g)
		base := groupRateForRequest(ctx, key.UserID, g.ID, g, r.gateway.ResolveUserGroupRateMultiplier)
		text, image := computePeakAwareMultipliers(routed, base, now)
		rates[g.ID] = text
		if req.Endpoint == CompositeRouteEndpointImages {
			rates[g.ID] = image
		}
	}
	var fallback *APIKey
	var unavailable bool
	// Filter by model family before fetching unrelated account pools. A
	// direct match always beats an alias, regardless of price or stickiness.
	for _, tier := range smartRouteTiers(choices, req.Model) {
		for _, g := range r.ranker.Rank(ctx, tier, req.Model, rates, bound) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			routed, err := key.ForSmartRoute(g)
			if err != nil {
				continue
			}
			fit, err := r.checkCandidate(ctx, routed, req)
			if err != nil {
				if errors.Is(err, ErrNoAvailableAccounts) || errors.Is(err, ErrSchedulerCacheNotReady) || errors.Is(err, ErrGroupNotFound) || errors.Is(err, ErrNoAvailableCompactAccounts) {
					unavailable = true
					continue
				}
				return nil, err
			}
			routed.smartModelSelection = req.selection(fit)
			switch fit {
			case routeExact:
				return routed, nil
			case routeAlias, routePossible:
				if fallback == nil || fit > fallback.smartModelSelection.tier {
					fallback = routed
				}
			case routeUnavailable:
				unavailable = true
			}
		}
	}
	if fallback != nil {
		return fallback, nil
	}
	if pinned != 0 {
		return nil, ErrSmartRouteState
	}
	if unavailable {
		return nil, ErrNoAvailableAccounts
	}
	return nil, ErrSmartRouteModel
}

type smartRouteMatch int

const (
	routeMismatch smartRouteMatch = iota
	routeUnavailable
	routePossible
	routeAlias
	routeExact
)

func (r *SmartKeyRouter) checkCandidate(ctx context.Context, key *APIKey, req SmartRouteRequest) (smartRouteMatch, error) {
	group := key.Group
	// Eligibility can consider direct matches and exact aliases. The final
	// scheduler is narrowed to the tier actually selected for this request.
	ctx = context.WithValue(ctx, smartModelContextKey{}, req.selection(routeAlias))
	ctx = context.WithValue(ctx, ctxkey.Group, group)
	ctx = context.WithValue(ctx, ctxkey.UserID, key.UserID)
	speed, err := ResolveAPIKeyRequestSpeed(key)
	if err != nil {
		return routeMismatch, err
	}
	ctx = WithRequestSpeed(ctx, group.ID, speed)
	if req.Text {
		ctx = WithTextGenerationStream(ctx, req.Stream)
	}
	platforms := []string{group.Platform}
	model := req.Model
	explicit := false
	if group.Platform == PlatformComposite {
		decision, err := r.resolver.Resolve(ctx, group.ID, req.Model, req.Endpoint)
		if err != nil {
			return routeMismatch, err
		}
		if !decision.Matched || decision.OAuthAmbiguous() {
			return routeMismatch, nil
		}
		ctx = WithCompositeRouteDecision(ctx, decision)
		if len(decision.CandidatePlatforms) > 0 {
			platforms = decision.CandidatePlatforms
		} else {
			platforms = []string{decision.TargetPlatform}
			if decision.UpstreamModel != "" && !sameSmartModel(model, decision.UpstreamModel) {
				if decision.Route == nil || normalizeCompositeRouteMatchType(decision.Route.MatchType) != CompositeRouteMatchExact || strings.Contains(decision.Route.PublicModel, "*") {
					return routeMismatch, nil
				}
				model = decision.UpstreamModel
			}
		}
		explicit = decision.Source != CompositeRouteSourceDetector
	}
	best := routeMismatch
	for _, platform := range platforms {
		match, err := r.checkPlatform(ctx, group, platform, model, explicit, req)
		if err != nil {
			return routeMismatch, err
		}
		if match == routeExact {
			return match, nil
		}
		if match > best {
			best = match
		}
	}
	return best, nil
}

func (r *SmartKeyRouter) checkPlatform(ctx context.Context, g *Group, platform, model string, explicit bool, req SmartRouteRequest) (smartRouteMatch, error) {
	openai := domain.UsesOpenAIGateway(platform)
	if req.WebSocket && !openai || (req.Compact || req.NativeCompact) && !openai {
		return routeMismatch, nil
	}
	if req.Endpoint == CompositeRouteEndpointGemini && platform != PlatformGemini && platform != PlatformAntigravity {
		return routeMismatch, nil
	}
	if req.Endpoint == CompositeRouteEndpointEmbeddings && platform != PlatformOpenAI {
		return routeMismatch, nil
	}
	if req.Endpoint == CompositeRouteEndpointImages && platform != PlatformOpenAI && platform != PlatformGrok {
		return routeMismatch, nil
	}
	if req.Endpoint == CompositeRouteEndpointMessages || req.Endpoint == CompositeRouteEndpointCountTokens {
		if platform == PlatformOpenAI && !g.AllowMessagesDispatch {
			return routeMismatch, nil
		}
	}
	channel, err := r.gateway.ModelCatalogPolicy(ctx, g.ID)
	if err != nil {
		return routeUnavailable, err
	}
	if platform == PlatformAnthropic {
		// [1m] selects a context length, not a different public model.
		model = normalizeClaudeCodeLongContextModel(model)
		req.Model = normalizeClaudeCodeLongContextModel(req.Model)
	}
	target, ok := channel.ForSmartKey().resolve(platform, model)
	if !ok {
		return routeMismatch, nil
	}
	if !sameSmartModel(target, model) {
		model, explicit = target, true
	}
	if platform == PlatformOpenAI && (req.Endpoint == CompositeRouteEndpointMessages || req.Endpoint == CompositeRouteEndpointCountTokens) {
		if mapped := g.SmartMessagesAlias(req.Model); mapped != "" {
			if !sameSmartModel(model, req.Model) && !sameSmartModel(model, mapped) {
				return routeMismatch, nil
			}
			if !channel.ForSmartKey().Allows(platform, mapped) {
				return routeMismatch, nil
			}
			model, explicit = mapped, true
		}
		// Normalizing a supported effort suffix is still a direct match.
		if sameSmartModel(model, req.Model) {
			model = smartMessagesModel(model)
			req.Model = model
		} else {
			model = smartMessagesModel(model)
		}
	}
	if openai && r.openai != nil {
		if r.openai.schedulerSnapshot == nil && r.openai.accountRepo == nil {
			return routeUnavailable, nil
		}
		ctx = r.openai.withOpenAIQuotaAutoPauseContext(ctx)
		ctx = WithOpenAIForwardModel(ctx, model, req.Compact)
		ctx = r.openai.withOpenAIProfitControlGate(ctx, &g.ID)
		accounts, err := r.openai.listSchedulableAccountsSinglePlatform(ctx, &g.ID, platform)
		if err != nil || len(accounts) == 0 {
			return routeUnavailable, err
		}
		return r.matchAccounts(ctx, accounts, g, platform, model, false, explicit, req), nil
	}
	if openai || r.gateway.schedulerSnapshot == nil && r.gateway.accountRepo == nil {
		return routeUnavailable, nil
	}
	if req.Text && !req.Image {
		ctx, _ = WithGatewayTokenRequestPricing(ctx)
		ctx = r.gateway.withGatewayProfitControlGate(ctx, &g.ID)
	}
	accounts, mixed, err := r.gateway.listSchedulableAccounts(ctx, &g.ID, platform, false)
	if err != nil || len(accounts) == 0 {
		return routeUnavailable, err
	}
	ctx = r.gateway.withWindowCostPrefetch(ctx, accounts)
	ctx = r.gateway.withRPMPrefetch(ctx, accounts)
	return r.matchAccounts(ctx, accounts, g, platform, model, mixed, explicit, req), nil
}

func (r *SmartKeyRouter) matchAccounts(ctx context.Context, accounts []Account, g *Group, platform, model string, mixed, explicit bool, req SmartRouteRequest) smartRouteMatch {
	// Use the scheduler's full compatibility test without acquiring a slot.
	// It includes the model-scoped runtime breaker, shadow parent health and
	// stream quarantine, which may change sooner than group health does.
	scheduler := defaultOpenAIAccountScheduler{service: r.openai}
	schedule := OpenAIAccountScheduleRequest{
		GroupID: &g.ID, Platform: platform, RequestedModel: model, RequirePrivacySet: g.RequirePrivacySet,
		RequireCompact: req.Compact, RequiredCapability: OpenAIEndpointCapabilityChatCompletions,
		RequiredTransport: OpenAIUpstreamTransportAny,
	}
	if req.WebSocket {
		schedule.RequiredTransport = OpenAIUpstreamTransportResponsesWebsocketV2Ingress
	}
	switch req.Endpoint {
	case CompositeRouteEndpointEmbeddings:
		schedule.RequiredCapability = OpenAIEndpointCapabilityEmbeddings
	case CompositeRouteEndpointImages:
		schedule.RequiredCapability = ""
		if platform == PlatformOpenAI {
			schedule.RequiredImageCapability = OpenAIImagesCapabilityBasic
		}
	case CompositeRouteEndpointResponses:
		if platform == PlatformOpenAI && (req.RequiresResponses || req.Compact || req.NativeCompact) {
			schedule.RequiredCapability = OpenAIEndpointCapabilityResponses
		}
	}
	family, recognized := DetectModelPlatform(model)
	best := routeMismatch
	for i := range accounts {
		a := &accounts[i]
		if !a.matchesSchedulingGroup(&g.ID) {
			continue
		}
		native := recognized && smartNativePlatform(a.Platform, family)
		claimed := CompositeAccountClaimStrength(a, model) == CompositeClaimExplicit
		if recognized && !native && !claimed && !explicit {
			continue
		}
		fit := req.selection(routeAlias).accountMatch(a, model, req.Compact)
		if fit == routeMismatch {
			continue
		}
		if !sameSmartModel(model, req.Model) {
			fit = routeAlias
		}
		if fit == routeExact && !explicit && !claimed && !native {
			fit = routePossible
		}
		if domain.UsesOpenAIGateway(platform) {
			if !a.IsOpenAICompatible() || !openAISchedulingPlatformMatchesAccount(ctx, a, platform) {
				continue
			}
			compatible, reason := scheduler.isAccountRequestCompatibleReason(ctx, a, schedule)
			if !compatible && (reason == "model_not_supported" || reason == "account_model_not_owned") {
				continue
			}
			if !compatible || !a.IsSchedulableForModelWithContext(ctx, model) ||
				!scheduler.isAccountTransportCompatible(a, schedule.RequiredTransport) ||
				req.Compact && openAICompactSupportTier(a) == 0 {
				if best == routeMismatch {
					best = routeUnavailable
				}
				continue
			}
		} else {
			if !r.gateway.isAccountAllowedForPlatform(a, platform, mixed) || !r.gateway.gatewaySchedulingModelSupported(ctx, a, model) {
				continue
			}
			if !r.gateway.isAccountSchedulableForModelSelection(ctx, a, model) || !r.gateway.isAccountSchedulableForQuota(a) ||
				!r.gateway.isGatewayAccountProfitEligible(ctx, a) ||
				!r.gateway.isAccountSchedulableForWindowCost(ctx, a, false) ||
				!r.gateway.isAccountSchedulableForRPM(ctx, a, false) ||
				r.gateway.isUpstreamModelRestrictedByChannel(ctx, g.ID, a, model) {
				if best == routeMismatch {
					best = routeUnavailable
				}
				continue
			}
		}
		if fit == routeExact {
			return fit
		}
		if fit > best {
			best = fit
		}
	}
	return best
}
