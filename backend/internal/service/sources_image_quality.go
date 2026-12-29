package service

import (
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/tidwall/gjson"
)

// SourcesImagePricingRequest carries only request-side image attributes. The
// response dimensions and text reasoning effort remain separate audit fields.
type SourcesImagePricingRequest struct {
	Quality    string
	Size       string
	Explicit4K bool
}

const sourcesLargeImageTier = "size>2560"

func (r *OpenAIImagesRequest) ImagePricingRequest() SourcesImagePricingRequest {
	return SourcesImagePricingRequest{Quality: r.Quality, Size: r.Size, Explicit4K: r.explicit4K}
}

func sourcesExplicit4K(body []byte) bool {
	for _, k := range []string{"image_size", "resolution", "output_resolution"} {
		if strings.EqualFold(strings.TrimSpace(gjson.GetBytes(body, k).String()), "4k") {
			return true
		}
	}
	return false
}

var sourcesImageSizeSeparator = strings.NewReplacer("×", "x", "*", "x")

func (p SourcesImagePricingRequest) large() bool {
	if p.Explicit4K || strings.EqualFold(strings.TrimSpace(p.Size), "4k") {
		return true
	}
	size := sourcesImageSizeSeparator.Replace(p.Size)
	w, h, ok := parseImageBillingDimensions(size)
	return ok && max(w, h) > 2560
}

func sourcesImageCondition(label string) bool {
	switch label {
	case "quality=high", "quality=xhigh", "quality=max", sourcesLargeImageTier:
		return true
	}
	return false
}

// The explicit size rule wins over quality, independently of row order.
// A condition selects one absolute per-image price, never an effort multiplier.
func (p SourcesImagePricingRequest) tier(resolved *ResolvedPricing) string {
	if resolved == nil || resolved.Mode != BillingModeImage || resolved.channelPricing == nil || resolved.channelPricing.Platform != PlatformOpenAI {
		return ""
	}
	matched := ""
	for _, iv := range resolved.RequestTiers {
		if iv.PerRequestPrice == nil || !sourcesImageCondition(iv.TierLabel) {
			continue
		}
		if iv.TierLabel == sourcesLargeImageTier {
			if p.large() {
				return sourcesLargeImageTier
			}
		} else if iv.TierLabel == "quality="+p.Quality {
			matched = iv.TierLabel
		}
	}
	return matched
}

func validateSourcesImageConditions(p ChannelModelPricing) error {
	if p.Platform != PlatformOpenAI || p.BillingMode != BillingModeImage {
		return nil
	}
	seen := map[string]bool{}
	for _, iv := range p.Intervals {
		if !sourcesImageCondition(iv.TierLabel) {
			label := strings.ToLower(strings.TrimSpace(iv.TierLabel))
			if strings.HasPrefix(label, "quality=") || strings.HasPrefix(label, "size>") {
				return infraerrors.BadRequest("INVALID_IMAGE_PRICE_CONDITION", "use quality=high, quality=xhigh, quality=max or size>2560")
			}
			continue
		}
		if seen[iv.TierLabel] || iv.PerRequestPrice == nil || !validCost(*iv.PerRequestPrice) || p.PerRequestPrice == nil || !validCost(*p.PerRequestPrice) {
			return infraerrors.BadRequest("INVALID_IMAGE_PRICE_CONDITION", "image price conditions require unique labels and positive base and tier prices")
		}
		seen[iv.TierLabel] = true
	}
	return nil
}

// Reserve against the matching condition, otherwise the most expensive
// ordinary resolution. The final output size is not yet known.
func (p SourcesImagePricingRequest) reservedPrice(resolved *ResolvedPricing) float64 {
	if resolved == nil || resolved.Mode != BillingModeImage || resolved.channelPricing == nil || resolved.channelPricing.Platform != PlatformOpenAI {
		return maxPerRequestPrice(resolved)
	}
	price := resolved.DefaultPerRequestPrice
	selected := p.tier(resolved)
	for _, iv := range resolved.RequestTiers {
		if iv.PerRequestPrice == nil {
			continue
		}
		if selected != "" && iv.TierLabel == selected {
			return *iv.PerRequestPrice
		}
		if !sourcesImageCondition(iv.TierLabel) && *iv.PerRequestPrice > price {
			price = *iv.PerRequestPrice
		}
	}
	return price
}
