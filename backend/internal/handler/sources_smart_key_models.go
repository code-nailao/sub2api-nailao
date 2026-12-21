package handler

import (
	"context"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const smartModelGroupsKey = "sources.smart_key.model_groups"

// Only the ordinary discovery entry point supplies these groups, in key order
// after authorization. An explicitly empty set must not fall back to the key's group.
func setSmartModelGroups(c *gin.Context, groups []*service.Group) {
	c.Set(smartModelGroupsKey, append([]*service.Group{}, groups...))
}

func smartModelGroups(c *gin.Context) []*service.Group {
	value, _ := c.Get(smartModelGroupsKey)
	groups, _ := value.([]*service.Group)
	return groups
}

func smartRouteModels(c *gin.Context, h *GatewayHandler, groups []*service.Group) {
	ctx := c.Request.Context()
	var platform string
	var models []string
	for _, group := range groups {
		if group == nil || group.ID <= 0 || !domain.IsGroupPlatform(group.Platform) {
			continue
		}
		// Detail admission can bind the request to a later group. Keep the same
		// wire format as the list, based on the first authorized group.
		if platform == "" {
			platform = group.Platform
		}
		policy, err := h.gatewayService.ModelCatalogPolicy(ctx, group.ID)
		if err != nil {
			writeCatalogUnavailable(c)
			return
		}
		ids, err := smartGroupModelIDs(ctx, h.gatewayService, group, policy.ForSmartKey())
		if err != nil {
			writeCatalogUnavailable(c)
			return
		}
		models = append(models, ids...)
	}
	writeModelsList(c, platform, mergeModelIDs(models, nil))
}

func smartGroupModelIDs(ctx context.Context, gateway *service.GatewayService, group *service.Group, policy service.ModelCatalogPolicy) ([]string, error) {
	if gateway == nil {
		return nil, nil
	}
	platform := group.Platform
	var models []string
	switch {
	case platform == service.PlatformOpenAI && group.CodexModelsManifestConfig.Enabled:
		// Live pinned catalogues cannot be replaced by other accounts' mappings.
		return nil, nil
	case platform == service.PlatformComposite:
		return compositeCatalogIDs(ctx, gateway, group, policy, "")
	case platform == service.PlatformDeepseek:
		models = deepSeekDiscoveryModelIDs(group, policy.AccountModels(ctx, gateway, group, platform))
	default:
		models = policy.AccountModels(ctx, gateway, group, platform)
		// Apply defaults before permission filters. A filtered-empty catalogue
		// must stay empty, including when OpenAI explicitly retired every ID.
		if models == nil || (len(models) > 0 && platform == service.PlatformAnthropic && group.ModelAllowlistEnabled()) {
			models = modelListingSource(platform, models, defaultModelIDsForPlatform(platform))
		}
		if platform == service.PlatformAnthropic {
			models = gateway.ExpandAnthropicLongContextModels(ctx, group, models)
		}
		models = group.ModelAllowlist.FilterForListing(models)
	}

	return policy.Filter(platform, models), nil
}

// Keep platform ownership until after allowlist expansion and channel checks.
// Return an authoritative empty slice if every candidate was rejected.
func compositeCatalogIDs(ctx context.Context, gateway *service.GatewayService, group *service.Group, policy service.ModelCatalogPolicy, endpoint string) ([]string, error) {
	routes, err := gateway.CompositeCatalog(ctx, group.ID, endpoint)
	if err != nil && policy.Restricted() {
		return nil, err
	}
	// Ordinary discovery uses the upstream account ownership and endpoint-aware
	// channel filter. The snapshot policy still checks lookup availability,
	// and retains the exact-alias restriction for smart keys.
	channelFilter, err := gateway.CompositeListingFilter(ctx, routes, policy)
	if err != nil {
		return nil, err
	}
	listingPolicy := policy
	if channelFilter != nil {
		listingPolicy = service.ModelCatalogPolicy{}
	}
	var source []string
	visible := make(map[string]bool)
	add := func(platform string, ids []string) {
		if len(ids) == 0 {
			return
		}
		source = append(source, ids...)
		for _, id := range group.ModelAllowlist.FilterForListing(ids) {
			if routes.Allows(listingPolicy, platform, id) && (channelFilter == nil || channelFilter(id)) {
				visible[id] = true
			}
		}
	}
	linked := gateway.GetSchedulablePlatforms(ctx, &group.ID)
	_, mixed := linked[service.PlatformAntigravity]
	for _, platform := range domain.CompositePrecedencePlatformIDs() {
		if endpoint == service.CompositeRouteEndpointResponses && platform == service.PlatformTypeSafe {
			continue
		}
		_, present := linked[platform]
		if !present && (platform != service.PlatformGemini || !mixed) {
			continue
		}
		ids := policy.AccountModels(ctx, gateway, group, platform)
		if ids == nil && present && !service.IsMultiProtocolAPIKeyProvider(platform) {
			ids = defaultModelIDsForPlatform(platform)
		}
		add(platform, ids)
	}
	add(service.PlatformComposite, routes.PublicModels())
	if len(linked) == 0 && len(source) == 0 {
		for _, platform := range domain.CompositePrecedencePlatformIDs() {
			if platform != service.PlatformTypeSafe {
				add(platform, defaultModelIDsForPlatform(platform))
			}
		}
	}
	ordered := group.ModelAllowlist.FilterForListing(source)
	out := slices.DeleteFunc(ordered, func(id string) bool { return !visible[id] })
	return mergeModelIDs(out, nil), nil
}

func (h *GatewayHandler) nativeModelCatalog(c *gin.Context, key *service.APIKey) (service.ModelCatalogPolicy, error) {
	if key == nil || key.Group == nil {
		return service.ModelCatalogPolicy{}, nil
	}
	return h.gatewayService.ModelCatalogPolicy(c.Request.Context(), key.Group.ID)
}
