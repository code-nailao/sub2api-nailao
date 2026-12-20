package service

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// ModelCatalogPolicy is an immutable view of one group's active channel.
// Resolve it once per catalogue, after authentication. Raw account catalogs
// remain available to scheduling and are never cached with viewer filters.
type ModelCatalogPolicy struct {
	groupID int64
	lookup  *channelLookup
	smart   bool
}

func (s *GatewayService) ModelCatalogPolicy(ctx context.Context, id int64) (ModelCatalogPolicy, error) {
	if s == nil {
		return ModelCatalogPolicy{}, nil
	}
	return s.channelService.modelCatalogPolicy(ctx, id)
}

func (s *ChannelService) modelCatalogPolicy(ctx context.Context, id int64) (ModelCatalogPolicy, error) {
	if s == nil || id <= 0 {
		return ModelCatalogPolicy{}, nil
	}
	cache, err := s.loadCache(ctx)
	if err != nil {
		return ModelCatalogPolicy{}, err
	}
	if cache == nil || cache.isErrorFallback {
		// The short negative cache represents a failed read, not an open channel.
		return ModelCatalogPolicy{}, errors.New("model catalog policy unavailable")
	}
	ch := cache.channelByGroupID[id]
	if ch == nil || !ch.IsActive() {
		return ModelCatalogPolicy{}, nil
	}
	return ModelCatalogPolicy{groupID: id, lookup: &channelLookup{cache: cache, channel: ch, platform: channelLookupPlatform(ctx, cache.groupPlatform[id])}}, nil
}

// A display catalogue is local to one group, even when several groups share a channel.
type displayModelCatalog struct {
	group  *Group
	policy ModelCatalogPolicy
}

func displayCatalog(ch *Channel, g *Group) displayModelCatalog {
	return displayModelCatalog{group: g, policy: plazaCatalogPolicy(ch, g)}
}

func (d displayModelCatalog) allows(m SupportedModel) bool {
	return isPlatformPricingMatch(d.group.Platform, m.Platform) &&
		d.group.ModelAllowlist.Allows(m.Name) && d.policy.Allows(m.Platform, m.Name)
}

// A plaza query already read the active channel and its groups together.
// Reuse the dispatch indexes for mapping and pricing without a second DB read
// or allowing a global reference price to authorize a channel model.
func plazaCatalogPolicy(ch *Channel, group *Group) ModelCatalogPolicy {
	if ch == nil || !ch.IsActive() || !ch.RestrictModels || group == nil {
		return ModelCatalogPolicy{}
	}
	cache := newEmptyChannelCache()
	expandPricingToCache(cache, ch, group.ID, group.Platform)
	expandMappingToCache(cache, ch, group.ID, group.Platform)
	return ModelCatalogPolicy{groupID: group.ID, lookup: &channelLookup{cache: cache, channel: ch, platform: group.Platform}}
}

func (p ModelCatalogPolicy) Restricted() bool {
	return p.lookup != nil && (p.lookup.channel.RestrictModels || p.smart)
}

// Allows follows the same billing source and normalized exact/wildcard
// checks as dispatch. An upstream-billed alias needs an actual account;
// the scheduler still checks its mapped supplier model before admission.
func (p ModelCatalogPolicy) Allows(platform, model string) bool {
	_, allowed := p.resolve(platform, model)
	return allowed
}

// Lookup and restriction must use the same mapping and platform. In
// particular the display-only global pricing fallback never enters here.
func (p ModelCatalogPolicy) resolve(platform, model string) (string, bool) {
	if !p.Restricted() {
		return model, true
	}
	lk := *p.lookup
	if lk.platform == PlatformComposite && isConcreteRequestPlatform(platform) {
		lk.platform = platform
	}
	model = strings.TrimSpace(model)
	if lk.platform == PlatformAnthropic {
		model = normalizeClaudeCodeLongContextModel(model)
	}
	if model == "" {
		return "", false
	}
	mapping := resolveMapping(&lk, p.groupID, model)
	if p.smart && !exactChannelModel(&lk, p.groupID, model, mapping) {
		return "", false
	}
	billed := billingModelForRestriction(mapping.BillingModelSource, model, mapping.MappedModel)
	return strings.TrimSpace(mapping.MappedModel), billed == "" || !checkRestricted(&lk, p.groupID, billed)
}

// Filter never mutates its input. A non-nil empty result is authoritative:
// a caller must not refill it from the platform defaults.
func (p ModelCatalogPolicy) Filter(platform string, ids []string) []string {
	if !p.Restricted() || len(ids) == 0 {
		return ids
	}
	var visible []string
	for i, id := range ids {
		if !p.Allows(platform, id) {
			if visible == nil {
				visible = make([]string, 0, len(ids)-1)
				visible = append(visible, ids[:i]...)
			}
		} else if visible != nil {
			visible = append(visible, id)
		}
	}
	if visible == nil {
		return ids
	}
	return visible
}

// A composite catalog has to remember which platform owns each public
// alias until the channel decision is made. A price on a different platform
// does not authorize an alias. Load the routes once, not once per model.
type CompositeCatalog struct {
	routes   []CompositeModelRoute
	endpoint string
}

func (s *GatewayService) CompositeCatalog(ctx context.Context, groupID int64, endpoint string) (CompositeCatalog, error) {
	c := CompositeCatalog{endpoint: endpoint}
	if s == nil || s.compositeResolver == nil || s.compositeResolver.repo == nil || groupID <= 0 {
		return c, nil
	}
	entries, err := s.compositeResolver.repo.ListByGroup(ctx, groupID, false)
	if err != nil {
		return c, err
	}
	for _, r := range entries {
		if !r.Enabled {
			continue
		}
		target := normalizeCompositeRouteEndpoint(r.Endpoint)
		if endpoint != "" && target != CompositeRouteEndpointAny && target != endpoint {
			continue
		}
		c.routes = append(c.routes, r)
	}
	return c, nil
}

func (c CompositeCatalog) PublicModels() []string {
	var out []string
	for _, r := range c.routes {
		name := strings.TrimSpace(r.PublicModel)
		if r.MatchType == CompositeRouteMatchExact && name != "" {
			out = append(out, name)
		}
	}
	return out
}

func (c CompositeCatalog) Allows(policy ModelCatalogPolicy, platform, model string) bool {
	// Explicit routes rewrite the body before the channel pricing check.
	allowed := func(r CompositeModelRoute) bool {
		if c.endpoint == CompositeRouteEndpointResponses && r.TargetPlatform == PlatformTypeSafe {
			return false
		}
		name := strings.TrimSpace(r.UpstreamModel)
		if name == "" {
			name = model
		}
		if policy.smart && !sameSmartModel(model, name) && normalizeCompositeRouteMatchType(r.MatchType) != CompositeRouteMatchExact {
			return false
		}
		return policy.Allows(r.TargetPlatform, name)
	}
	if routed, ok := matchCompositeRoute(c.routes, model, normalizeCompositeRouteEndpoint(c.endpoint)); ok {
		return allowed(routed)
	}
	if platform == PlatformComposite && c.endpoint == "" {
		// Standard discovery spans all endpoints. Only an enabled explicit
		// route can contribute these entries when a target was configured.
		present := false
		for _, r := range c.routes {
			if r.MatchType == CompositeRouteMatchExact && strings.TrimSpace(r.PublicModel) == model {
				present = true
				if allowed(r) {
					return true
				}
			}
		}
		if present {
			return false
		}
	}
	return policy.Allows(platform, model)
}

// A model ID may come from several accounts. Exclude it from smart
// discovery only if every declaration requires implicit substitution.
func (c *availableModelCatalog) noteAccountMapping(a *Account, name, target string, seen map[string]struct{}) {
	if sameSmartModel(name, target) || smartExactAlias(a, "model_mapping", name, target) {
		delete(c.implicitOnly, name)
		return
	}
	if _, exists := seen[name]; exists {
		return
	}
	if c.implicitOnly == nil {
		c.implicitOnly = make(map[string]bool)
	}
	c.implicitOnly[name] = true
}

// ForSmartKey returns a private view over the shared read-only indexes.
func (p ModelCatalogPolicy) ForSmartKey() ModelCatalogPolicy {
	p.smart = true
	return p
}

// AccountModels retains the distinction between no configured catalogue
// and an explicit empty set, without a second database pass per model.
func (p ModelCatalogPolicy) AccountModels(ctx context.Context, gateway *GatewayService, group *Group, platform string) []string {
	c := gateway.getAvailableModelCatalog(ctx, &group.ID, platform)
	ids := c.modelIDs
	if group.Platform == PlatformDeepseek {
		ids = c.deepSeekModels()
	}
	if !p.smart || len(c.implicitOnly) == 0 {
		return ids
	}
	return slices.DeleteFunc(ids, func(name string) bool { return c.implicitOnly[name] })
}
