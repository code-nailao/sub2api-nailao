package hub

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

// VideoSpec is extracted from the final prepared dispatch. Keep no prompt,
// media, URLs or caller-supplied prices in the admission metadata.
type VideoSpec struct {
	model, resolution, size string
	duration                int
	videoInput              bool
}

func PreparedVideoSpec(body []byte) *VideoSpec {
	var req struct {
		Model, Resolution, Size, Quality, Task string
		Duration                               int
		References                             []struct{ Type string } `json:"input_references"`
	}
	if json.Unmarshal(body, &req) != nil || req.Quality != "" || (req.Task != "" && req.Task != "generate") ||
		(req.Resolution == "") == (req.Size == "") {
		return nil
	}
	spec := &VideoSpec{model: req.Model, resolution: req.Resolution, size: req.Size, duration: req.Duration}
	for _, ref := range req.References {
		switch ref.Type {
		case "video_url":
			spec.videoInput = true
		case "image_url", "audio_url":
		default:
			return nil
		}
	}
	return spec
}

// Only the known pixel sets have a reviewed tier. An unfamiliar size makes
// the entire schedule ambiguous, so never approximate it by nearest size.
func videoHoldTier(w, h int64) string {
	if w < h {
		w, h = h, w
	}
	switch strconv.FormatInt(w, 10) + "x" + strconv.FormatInt(h, 10) {
	case "480x480", "640x480", "854x480", "1120x480", "640x640", "752x560", "992x432":
		return "480p"
	case "720x720", "960x720", "1280x720", "1680x720", "960x960", "1112x834", "1470x630":
		return "720p"
	case "1080x1080", "1440x1080", "1920x1080", "2520x1080":
		return "1080p"
	case "2160x2160", "2880x2160", "3840x2160", "5040x2160":
		return "4K"
	default:
		return ""
	}
}

// Frame-guided generation may adapt the aspect ratio. Use the largest
// discovered area in the requested tier, even for an exact pixel request.
func (s *VideoSpec) pixels(m Model) (string, int64) {
	if s.size != "" && !slices.Contains(m.Params.Sizes, s.size) ||
		s.resolution != "" && !slices.Contains(m.Params.Resolutions, s.resolution) {
		return "", 0
	}
	res := s.resolution
	areas := make(map[string]int64)
	for _, size := range m.discovered().Sizes {
		if !catalogDimensions(size) {
			return "", 0
		}
		x, y, _ := strings.Cut(size, "x")
		w, _ := strconv.ParseInt(x, 10, 64)
		h, _ := strconv.ParseInt(y, 10, 64)
		tier := videoHoldTier(w, h)
		if tier == "" {
			return "", 0
		}
		areas[tier] = max(areas[tier], w*h)
		if s.size == size {
			res = tier
		}
	}
	return res, areas[res]
}

func videoHoldSchedule(pricing map[string]string) map[string]decimal.Decimal {
	rates := make(map[string]decimal.Decimal)
	for key, raw := range pricing {
		if key == "_digest" {
			continue
		}
		if !catalogNumber.MatchString(raw) {
			return nil
		}
		v, err := decimal.NewFromString(raw)
		if err != nil {
			return nil
		}
		switch key {
		case "prompt", "completion":
			if !v.IsZero() {
				return nil
			}
		case "video_tokens", "video_tokens_without_audio", "video_tokens_with_video_input",
			"video_tokens_1080p", "video_tokens_1080p_with_video_input", "video_tokens_4k", "video_tokens_4k_with_video_input":
			if !v.IsPositive() {
				return nil
			}
			rates[key] = v
		default:
			return nil
		}
	}
	if !rates["video_tokens"].IsPositive() || !rates["video_tokens_without_audio"].Equal(rates["video_tokens"]) {
		return nil
	}
	return rates
}

// VideoCeiling bounds a single known video-token request. Unknown pricing
// or parameters retain the reviewed whole-model ceiling. Only the upstream
// receipt determines the eventual charge.
func VideoCeiling(m Model, s *VideoSpec) string {
	if s == nil || m.ID != s.model || m.ID == "" || m.Capability != Video ||
		!m.Enabled || !m.Verified || !m.Available || !ValidCeiling(m.MaxCost) ||
		!slices.Contains(m.Params.Durations, s.duration) || len(m.discovered().Durations) == 0 {
		return m.MaxCost
	}
	res, area := s.pixels(m)
	if area == 0 {
		return m.MaxCost
	}
	seconds := s.duration
	longest := slices.Max(m.discovered().Durations)
	if seconds == -1 {
		seconds = longest
	}
	if seconds <= 0 || seconds > longest || longest > 120 {
		return m.MaxCost
	}
	rates := videoHoldSchedule(m.Pricing)
	key := "video_tokens"
	if res == "1080p" || res == "4K" {
		key += "_" + strings.ToLower(res)
	}
	if !rates[key].IsPositive() {
		return m.MaxCost
	}
	// The listed schedule uses 24 fps and 1024 pixel-frames per token.
	// Keep a 20% margin above whole tokens for rounding and frame padding.
	bound := func(duration int, rate decimal.Decimal) decimal.Decimal {
		tokens := (area*24*int64(duration) + 1023) / 1024
		return rate.Mul(decimal.NewFromInt(tokens)).Mul(decimal.New(12, -1))
	}
	estimate := bound(seconds, rates[key])
	if s.videoInput {
		// The input duration isn't trusted or fetched. The reviewed schedules
		// cap total input at the original output limit, even when the operator
		// only offers shorter outputs. Also cover the no-input charge floor.
		withInput := rates[key+"_with_video_input"]
		if !withInput.IsPositive() || !slices.Contains(m.Params.Inputs, Video) || (longest != 15 && longest != 30) {
			return m.MaxCost
		}
		estimate = decimal.Max(estimate, bound(seconds+longest, withInput))
	}
	limit, _ := decimal.NewFromString(m.MaxCost)
	estimate = estimate.RoundCeil(12)
	if !estimate.LessThan(limit) || !ValidCeiling(estimate.String()) {
		return m.MaxCost
	}
	return estimate.String()
}
