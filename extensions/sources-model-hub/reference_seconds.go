package hub

import (
	"slices"
	"strings"
)

// Prices are selected from the published options. A catalog may contain
// additional prices for disabled tiers, inputs or entirely different tasks.
func referenceResolutions(p Params) []string {
	if len(p.Resolutions) == 0 {
		return []string{""}
	}
	var out []string
	for _, name := range p.Resolutions {
		res := strings.ToLower(name)
		switch res {
		case "1k", "2k", "4k", "8k":
			res = strings.ToUpper(res)
		case "360p", "480p", "540p", "720p", "768p", "1080p", "1440p", "2160p":
		default:
			continue
		}
		if !slices.Contains(out, res) {
			out = append(out, res)
		}
	}
	return out
}

func (b *referenceBuilder) seconds(m Model) {
	p := m.Params
	image := slices.Contains(p.Inputs, Image) || slices.Contains(p.Frames, "first_frame")
	video := slices.Contains(p.Inputs, Video)
	reference := image || video || slices.Contains(p.Inputs, "audio")
	qualities := catalogSubset(p.Qualities, "low", "high", "hdr", "creative", "precise")

	// Each family is a set of aliases for the same charge. Never add a
	// generic price on top of a more specific price for the same operation.
	for _, res := range referenceResolutions(p) {
		b.secondTier(m, res, qualities, "video", "duration_seconds", "video_output_seconds",
			"cents_per_video_output_second", "cents_per_second_output")
		if p.GenerateAudio && !m.DisableAudio {
			b.secondTier(m, res, nil, "video_with_audio", "duration_seconds_with_audio")
		}
		b.secondTier(m, res, nil, "video_without_audio", "duration_seconds_without_audio")
		if video {
			b.secondTier(m, res, nil, "video_input", "input_video_seconds", "video_input_seconds")
		}
		if reference {
			b.secondTier(m, res, qualities, "reference", "reference_duration_seconds", "cents_per_second_reference")
		}
	}
	if image {
		b.secondTier(m, "", nil, "reference_image", "reference_input_images", "reference_images", "cents_per_image_input")
	}
	b.addCents("request", "minimum", "", "", m.Pricing["minimum_cents_per_generation"])
}

func (b *referenceBuilder) secondTier(m Model, res string, qualities []string, variant string, prefixes ...string) {
	unit := "second"
	if variant == "reference_image" {
		unit = "image"
	}
	emit := func(quality string, suffixes ...string) bool {
		for _, suffix := range suffixes {
			for _, prefix := range prefixes {
				if raw, exists := m.Pricing[prefix+suffix]; exists {
					if strings.HasPrefix(prefix, "cents_per_") {
						b.addCents(unit, variant, res, quality, raw)
					} else {
						b.add(unit, variant, res, quality, raw, 1, false)
					}
					return true
				}
			}
		}
		return false
	}
	suffix := ""
	if res != "" {
		suffix = "_" + strings.ToLower(res)
	}
	tiered := false
	for _, quality := range qualities {
		if emit(quality, "_"+quality+suffix, suffix+"_"+quality, "_"+quality) {
			tiered = true
		}
	}
	if !tiered {
		emit("", suffix, "")
	}
}
