package service

import (
	"maps"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// ValidateSupportsNonStreamingExtra allows omission for legacy clients. An
// explicit true enables non-streaming again; null is not a valid boolean.
func ValidateSupportsNonStreamingExtra(extra map[string]any) error {
	if value, exists := extra[SupportsNonStreamingExtraKey]; exists {
		if _, ok := value.(bool); !ok {
			return infraerrors.BadRequest("SUPPORTS_NON_STREAMING_INVALID", "supports_non_streaming must be a boolean")
		}
	}
	return nil
}

// preserveSupportsNonStreamingExtra keeps this setting when an older client
// replaces the rest of extra without knowing about the new field.
func preserveSupportsNonStreamingExtra(current, next map[string]any) map[string]any {
	if _, submitted := next[SupportsNonStreamingExtraKey]; submitted {
		return next
	}
	if value, configured := current[SupportsNonStreamingExtraKey].(bool); configured {
		next = maps.Clone(next)
		if next == nil {
			next = make(map[string]any, 1)
		}
		next[SupportsNonStreamingExtraKey] = value
	}
	return next
}
