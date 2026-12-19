package handler

import (
	"context"
	"slices"
	"strings"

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
		models = append(models, smartGroupModelIDs(ctx, h.gatewayService, group)...)
	}
	writeModelsList(c, platform, mergeModelIDs(models, nil))
}

func smartGroupModelIDs(ctx context.Context, gateway *service.GatewayService, group *service.Group) []string {
	if gateway == nil {
		return nil
	}
	platform := group.Platform
	var models []string
	switch {
	case platform == service.PlatformOpenAI && group.CodexModelsManifestConfig.Enabled:
		// Live pinned catalogues cannot be replaced by other accounts' mappings.
		return nil
	case platform == service.PlatformComposite:
		return smartCompositeModelIDs(ctx, gateway, group)
	case platform == service.PlatformDeepseek:
		models = deepSeekDiscoveryModelIDs(group, gateway.GetAvailableDeepSeekModels(ctx, &group.ID))
	default:
		models = gateway.GetAvailableModels(ctx, &group.ID, platform)
		// Apply defaults before permission filters. A filtered-empty catalogue
		// must stay empty, including when OpenAI explicitly retired every ID.
		if len(models) == 0 || (platform == service.PlatformAnthropic && group.ModelAllowlistEnabled()) {
			models = modelListingSource(platform, models, defaultModelIDsForPlatform(platform))
		}
		if platform == service.PlatformAnthropic {
			models = gateway.ExpandAnthropicLongContextModels(ctx, group, models)
		}
		models = group.ModelAllowlist.FilterForListing(models)
	}

	return slices.DeleteFunc(models, func(model string) bool {
		return !smartChannelAllowsModel(ctx, gateway, group.ID, platform, model)
	})
}

// The ordinary composite catalogue flattens platforms. Keep each source
// separate until its expanded public names pass that platform's pricing rules.
func smartCompositeModelIDs(ctx context.Context, gateway *service.GatewayService, group *service.Group) []string {
	var source []string
	visible := make(map[string]bool)
	add := func(platform string, ids []string) {
		if len(ids) == 0 {
			return
		}
		source = append(source, ids...)
		target := service.WithResolvedTargetPlatform(ctx, platform)
		for _, id := range group.ModelAllowlist.FilterForListing(ids) {
			if smartChannelAllowsModel(target, gateway, group.ID, platform, id) {
				visible[id] = true
			}
		}
	}

	linked := gateway.GetSchedulablePlatforms(ctx, &group.ID)
	_, mixed := linked[service.PlatformAntigravity]
	for _, platform := range domain.CompositePrecedencePlatformIDs() {
		_, present := linked[platform]
		if !present && !(platform == service.PlatformGemini && mixed) {
			continue
		}
		ids := gateway.GetAvailableModels(ctx, &group.ID, platform)
		if ids == nil && present && !service.IsMultiProtocolAPIKeyProvider(platform) {
			ids = defaultModelIDsForPlatform(platform)
		}
		add(platform, ids)
	}
	if routes, err := gateway.GetCompositeRouteModels(ctx, &group.ID, "", true); err == nil {
		add(service.PlatformComposite, routes)
	}
	// Linked accounts can have an explicitly empty catalogue (for example,
	// all mapped targets retired). Only an unconfigured group needs the full fallback.
	if len(linked) == 0 && len(source) == 0 {
		add(service.PlatformComposite, defaultModelIDsForPlatform(service.PlatformComposite))
	}
	// Restore configured order without letting another platform's price
	// authorize a name or an unpriced wildcard expansion.
	return slices.DeleteFunc(group.ModelAllowlist.FilterForListing(source), func(id string) bool {
		return !visible[id]
	})
}

func smartChannelAllowsModel(ctx context.Context, gateway *service.GatewayService, groupID int64, platform, model string) bool {
	model = strings.TrimSpace(model)
	if platform == service.PlatformAnthropic {
		// Dispatch strips the context selector before resolving channel prices.
		const suffix = "[1m]"
		for len(model) > len(suffix) && strings.EqualFold(model[len(model)-len(suffix):], suffix) {
			model = model[:len(model)-len(suffix)]
		}
	}
	mapping := gateway.ResolveChannelMapping(ctx, groupID, model)
	switch mapping.BillingModelSource {
	case service.BillingModelSourceUpstream:
		// Only the scheduler knows the account-specific target of this alias.
		return true
	case service.BillingModelSourceRequested:
		return !gateway.IsModelRestricted(ctx, groupID, model)
	default:
		// Response-based billing uses the mapped name for admission too.
		if mapping.Mapped && strings.TrimSpace(mapping.MappedModel) != "" {
			model = mapping.MappedModel
		}
		return !gateway.IsModelRestricted(ctx, groupID, model)
	}
}
