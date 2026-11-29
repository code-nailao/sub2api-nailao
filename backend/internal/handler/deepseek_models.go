package handler

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type deepSeekModelListItem struct {
	claude.Model
	Endpoint string `json:"endpoint,omitempty"`
	Method   string `json:"method,omitempty"`
}

// writeDeepSeekToolModelsList extends ordinary discovery only. These entries
// describe standalone tool endpoints, not models accepted by chat or Codex.
func writeDeepSeekToolModelsList(c *gin.Context, group *service.Group, platform string, availableModels []string) bool {
	if group == nil || group.Platform != service.PlatformDeepseek || platform != service.PlatformDeepseek {
		return false
	}
	prices := service.ConfiguredDeepSeekToolPricing(group)
	if len(prices) == 0 {
		return false
	}

	// Preserve the existing fallback objects, including their names and dates.
	// The allowlisted path has always rebuilt entries from the filtered IDs.
	ordinary := claude.DefaultModels
	if len(availableModels) > 0 || group.ModelAllowlistEnabled() {
		ids := availableModels
		if group.ModelAllowlistEnabled() {
			ids = modelListingSource(platform, availableModels, defaultModelIDsForPlatform(platform))
		}
		ordinary = make([]claude.Model, 0, len(ids))
		for _, id := range ids {
			ordinary = append(ordinary, deepSeekDiscoveryModel(id))
		}
	}

	ids := make([]string, 0, len(ordinary)+len(prices))
	originals := make(map[string]claude.Model, len(ordinary))
	seen := make(map[string]bool, len(ordinary)+len(prices))
	for _, model := range ordinary {
		ids = append(ids, model.ID)
		originals[model.ID] = model
		seen[strings.ToLower(model.ID)] = true
	}
	for _, price := range prices {
		id := "deepseek-tools-" + price.Tool
		if !seen[strings.ToLower(id)] {
			ids = append(ids, id)
			seen[strings.ToLower(id)] = true
		}
	}
	if group.ModelAllowlistEnabled() {
		ids = group.ModelAllowlist.FilterForListing(ids)
	}

	models := make([]deepSeekModelListItem, 0, len(ids))
	for _, id := range ids {
		model := deepSeekDiscoveryModel(id)
		if !group.ModelAllowlistEnabled() {
			if original, ok := originals[id]; ok {
				model = original
			}
		}
		item := deepSeekModelListItem{Model: model}
		// Reuse listing semantics to retain metadata when an allowlist entry
		// changes case or uses an already-supported normalized spelling.
		selector := service.GroupModelAllowlist{Enabled: true, Models: []string{id}}
		for _, price := range prices {
			matches := selector.FilterForListing([]string{"deepseek-tools-" + price.Tool})
			if len(matches) == 1 && strings.EqualFold(matches[0], id) {
				item.Type = "tool"
				item.Endpoint = "/v1/tools/" + price.Tool
				item.Method = http.MethodPost
				break
			}
		}
		models = append(models, item)
	}
	writeModelsListResponse(c, models)
	return true
}

func deepSeekDiscoveryModel(id string) claude.Model {
	return claude.Model{ID: id, Type: "model", DisplayName: id, CreatedAt: "2024-01-01T00:00:00Z"}
}
