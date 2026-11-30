package handler

import (
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func deepSeekDiscoveryModelIDs(group *service.Group, source []string) []string {
	models := withoutDeepSeekToolModelIDs(source)
	if group.ModelAllowlistEnabled() {
		// A broad account mapping can match an exact allowlist entry that names a tool.
		models = withoutDeepSeekToolModelIDs(group.ModelAllowlist.FilterForListing(models))
	}
	return models
}

// withoutDeepSeekToolModelIDs filters an owned slice in place.
func withoutDeepSeekToolModelIDs(modelIDs []string) []string {
	return slices.DeleteFunc(modelIDs, func(id string) bool {
		return service.DeepSeekToolOperationForModelLabel(id) != ""
	})
}
