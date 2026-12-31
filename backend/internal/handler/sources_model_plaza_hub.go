package handler

import (
	"context"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	hub "sources.local/modelhub"
)

// Keep actual-cost models separate from the token and fixed-price catalog.
// Legacy consumers see an empty array, never an estimate labeled as a price.
type modelPlazaHub struct {
	Icon   string               `json:"icon,omitempty"`
	Models []modelPlazaHubModel `json:"models"`
}

type modelPlazaHubModel struct {
	ReferencePrices    []hub.ReferencePrice `json:"reference_prices,omitempty"`
	ID                 string               `json:"id"`
	Name               string               `json:"name,omitempty"`
	Capability         string               `json:"capability"`
	Enabled            bool                 `json:"enabled"`
	Verified           bool                 `json:"verified"`
	Available          bool                 `json:"available"`
	MaxCost            string               `json:"max_cost"`
	EstimatedMaxCredit float64              `json:"estimated_max_credit"`
	Units              []string             `json:"units,omitempty"`
}

// Only the already authorized groups reach this lookup. A bound group never
// falls back to channel models or tools, even if every model was withdrawn.
func projectModelPlazaHubs(ctx context.Context, groups []modelPlazaGroup, visible func(context.Context, int64, float64) (*hub.Public, error), ratesUnavailable bool) ([]modelPlazaGroup, error) {
	out := make([]modelPlazaGroup, 0, len(groups))
	for _, group := range groups {
		rate := group.RateMultiplier
		if group.UserRateMultiplier != nil {
			rate = *group.UserRateMultiplier
		}
		catalog, err := visible(ctx, group.ID, rate)
		if err != nil {
			return nil, err
		}
		if catalog == nil {
			out = append(out, group)
			continue
		}
		// The standard catalog retains its historical rate fallback. A hub
		// reservation ceiling must agree with the authenticated rate.
		if ratesUnavailable {
			continue
		}
		list := modelPlazaHub{Icon: catalog.Icon}
		for _, model := range catalog.Models {
			if !model.Enabled || !model.Available || !model.Verified || model.ID == "" {
				continue
			}
			switch model.Capability {
			case hub.Image, hub.Video, hub.Decisions, hub.Embeddings, hub.Rerank, hub.Speech, hub.Transcription, hub.Text:
			default:
				continue
			}
			estimate, err := service.HubHold(model.MaxCost, rate)
			if err != nil {
				continue
			}
			list.Models = append(list.Models, modelPlazaHubModel{
				ID: model.ID, Name: model.Name, Capability: model.Capability,
				Enabled: true, Available: true, Verified: true, MaxCost: model.MaxCost,
				EstimatedMaxCredit: estimate, Units: modelPlazaHubUnits(model),
				ReferencePrices: model.ReferencePrices,
			})
		}
		if len(list.Models) == 0 {
			continue
		}
		out = append(out, modelPlazaGroup{
			ID: group.ID, Name: group.Name, Description: group.Description, Platform: group.Platform,
			SubscriptionType: group.SubscriptionType, IsExclusive: group.IsExclusive,
			RateMultiplier: group.RateMultiplier, UserRateMultiplier: group.UserRateMultiplier,
			Models: []modelPlazaModel{}, ModelHub: &list,
		})
	}
	return out, nil
}

// Pricing describes metering dimensions only. Never publish raw prices,
// unknown field names or a guessed unit based on the model's capability.
func modelPlazaHubUnits(model hub.Model) []string {
	if model.Capability == hub.Speech || model.Capability == hub.Transcription {
		for _, row := range model.ReferencePrices {
			if row.Unit == "million_characters" || row.Unit == "second" {
				return []string{"audio"}
			}
		}
	}
	var units []string
	for key := range model.Pricing {
		var unit string
		switch key {
		case "prompt", "completion", "input_cache_read", "input_cache_write", "input_cache_write_1h", "internal_reasoning":
			unit = "token"
		case "image", "image_output":
			unit = "image"
		case "image_token":
			unit = "image_token"
		case "audio", "audio_output", "input_audio_cache":
			unit = "audio"
		case "request":
			if model.Capability == hub.Rerank {
				unit = "search_unit"
			}
		}
		if model.Capability == hub.Video {
			switch {
			case strings.HasPrefix(key, "video_tokens"):
				unit = "video_token"
			case strings.HasPrefix(key, "cents_per_megapixel_second"):
				unit = "megapixel_second"
			case strings.Contains(key, "duration_seconds"), strings.HasPrefix(key, "input_video_seconds"),
				strings.HasPrefix(key, "video_output_seconds"), strings.HasPrefix(key, "video_input_seconds"),
				strings.HasPrefix(key, "cents_per_video_output_second"), strings.HasPrefix(key, "cents_per_second_"):
				unit = "video_second"
			case strings.HasPrefix(key, "reference_images"), strings.HasPrefix(key, "reference_input_images"), strings.HasPrefix(key, "cents_per_image_input"):
				unit = "image"
			}
		}
		if unit != "" && !slices.Contains(units, unit) {
			units = append(units, unit)
		}
	}
	slices.Sort(units)
	return units
}
