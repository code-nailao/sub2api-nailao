package hub

import (
	"slices"
	"strings"

	"github.com/shopspring/decimal"
)

// Display estimates use a representative landscape frame at 24 fps. The
// upstream's measured token count can differ with aspect ratio and timing.
func referencePixels(resolution string) int64 {
	switch resolution {
	case "480p":
		return 854 * 480
	case "720p":
		return 1280 * 720
	case "1080p":
		return 1920 * 1080
	case "4K":
		return 3840 * 2160
	}
	return 0
}

func (b *referenceBuilder) videoTokens(m Model) {
	// Keep per-second estimates ahead of the corresponding token prices.
	tokens := referenceBuilder{rate: b.rate}
	for _, resolution := range referenceResolutions(m.Params) {
		pixels := referencePixels(resolution)
		add := func(variant, raw string) {
			if pixels > 0 && (len(m.Params.AspectRatios) == 0 || slices.Contains(m.Params.AspectRatios, "16:9")) {
				scale := decimal.NewFromInt(pixels*24).DivRound(decimal.NewFromInt(1024), 10)
				b.quote("second", variant, resolution, "", raw, scale, true)
			}
			tokens.add("million_tokens", variant, resolution, "", raw, 1_000_000, false)
		}
		// Prefer a resolution-specific audio option, then the resolution
		// tariff, then the generic option. Only a missing key permits fallback.
		lookup := func(suffix string) string {
			if resolution != "" {
				tier := "video_tokens_" + strings.ToLower(resolution)
				if value, ok := m.Pricing[tier+suffix]; ok {
					return value
				}
				if value, ok := m.Pricing[tier]; ok && suffix != "_with_video_input" {
					return value
				}
			}
			if value, ok := m.Pricing["video_tokens"+suffix]; ok || suffix == "_with_video_input" {
				return value
			}
			return m.Pricing["video_tokens"]
		}
		if !slices.Contains(m.Params.RequiredInputs, Video) {
			if m.Params.GenerateAudio && !m.DisableAudio {
				add("video_with_audio", lookup("_with_audio"))
			}
			add("video_without_audio", lookup("_without_audio"))
		}
		if slices.Contains(m.Params.Inputs, Video) {
			add("video_input", lookup("_with_video_input"))
		}
	}
	b.rows = append(b.rows, tokens.rows...)
}
