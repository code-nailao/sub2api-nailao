package service

import "context"

type memoryOnlyModerationKey struct{}

// WithMemoryOnlyModeration keeps the submitted content out of audit storage.
// Admission runs before account selection and has no later moderation stage.
func WithMemoryOnlyModeration(ctx context.Context) context.Context {
	return context.WithValue(ctx, memoryOnlyModerationKey{}, true)
}

func IsMemoryOnlyModeration(ctx context.Context) bool {
	return ctx != nil && ctx.Value(memoryOnlyModerationKey{}) == true
}

// Restrict diagnostics to local categories. Both the reported model and
// unexpected score keys can contain arbitrary text echoed by the scanner.
func moderationScoresOnly(result *moderationAPIResult) *moderationAPIResult {
	scores := make(map[string]float64, len(contentModerationCategoryOrder))
	for _, category := range contentModerationCategoryOrder {
		if score, ok := result.CategoryScores[category]; ok {
			scores[category] = score
		}
	}
	return &moderationAPIResult{Flagged: result.Flagged, CategoryScores: scores}
}
