package portal

import (
	"context"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const mainGroupRatesPath = "/api/v1/groups/rates"

// A non-nil model_hub reserves the group for Main's published protocols,
// even if Main is paused or no models are currently on sale.
type canvasModelHub struct {
	Icon   string           `json:"icon,omitempty"`
	Models []canvasHubModel `json:"models"`
}

// Accept only the public options understood by the managed Canvas protocols.
// Catalog prices, account metadata and arbitrary upstream fields stay in Main.
type canvasHubOptions struct {
	MinSpeed       float64  `json:"min_speed,omitempty"`
	MaxSpeed       float64  `json:"max_speed,omitempty"`
	RequiredInputs []string `json:"required_inputs,omitempty"`
	Qualities      []string `json:"qualities,omitempty"`
	MinImages      int      `json:"min_images,omitempty"`
	AllowSize      bool     `json:"allow_size,omitempty"`
	Durations      []int    `json:"durations,omitempty"`
	Resolutions    []string `json:"resolutions,omitempty"`
	AspectRatios   []string `json:"aspect_ratios,omitempty"`
	Frames         []string `json:"frames,omitempty"`
	Inputs         []string `json:"inputs,omitempty"`
	GenerateAudio  bool     `json:"generate_audio,omitempty"`
	Voices         []string `json:"voices,omitempty"`
	Formats        []string `json:"formats,omitempty"`
	Sizes          []string `json:"sizes,omitempty"`
	MaxImages      int      `json:"max_images,omitempty"`
	MaxVideos      int      `json:"max_videos,omitempty"`
	MaxAudios      int      `json:"max_audios,omitempty"`
	MaxInput       int      `json:"max_input,omitempty"`
}

type canvasHubModel struct {
	AllowAdaptiveAspect bool             `json:"allow_adaptive_aspect,omitempty"`
	ID                  string           `json:"id"`
	Name                string           `json:"name,omitempty"`
	Capability          string           `json:"capability"`
	Enabled             bool             `json:"enabled"`
	Verified            bool             `json:"verified"`
	Available           bool             `json:"available"`
	Params              canvasHubOptions `json:"params"`
	MaxCost             string           `json:"max_cost"`
	MaxCredits          string           `json:"max_credits,omitempty"`
}

type canvasHubParameters struct {
	AllowAdaptiveAspect bool `json:"allow_adaptive_aspect,omitempty"`
	canvasHubOptions
	MaxCost    string `json:"max_cost"`
	MaxCredits string `json:"max_credits,omitempty"`
}

// The catalog permits longer identifiers than the original Studio registry.
var canvasHubID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,191}$`)
var canvasHubDecimal = regexp.MustCompile(`^[0-9]{1,24}(\.[0-9]{1,12})?$`)

// Avoid binary floating point rounding at eight decimal places. Main provides
// rates as JSON numbers. A zero personal rate is an explicit override.
func canvasCreditPreview(cost *big.Rat, rate *float64) string {
	if rate == nil || *rate < 0 {
		return ""
	}
	multiplier, ok := new(big.Rat).SetString(strconv.FormatFloat(*rate, 'g', -1, 64))
	if !ok {
		return ""
	}
	units := big.NewRat(100000000, 1)
	product := new(big.Rat).Mul(cost, multiplier)
	product.Mul(product, units)
	whole, remainder := new(big.Int).QuoRem(product.Num(), product.Denom(), new(big.Int))
	if remainder.Sign() != 0 {
		whole.Add(whole, big.NewInt(1))
	}
	value := new(big.Rat).Quo(new(big.Rat).SetInt(whole), units).FloatString(8)
	return strings.TrimRight(strings.TrimRight(value, "0"), ".")
}

// Use the same ceiling and rounding as the gateway. This read only enriches
// the preview. An unavailable personal rate must never imply a base-rate quote.
func (s *Server) canvasGroupRates(r *http.Request, available []StudioGroup, requested *studioConnectionRequest) map[int64]*float64 {
	switch r.URL.Path {
	case "/api/canvas/guide", "/api/canvas/connection", "/api/studio/guide", "/api/studio/connection":
	default:
		return nil
	}
	if requested != nil && (requested.RestoreOnly || requested.MediaType == "text") {
		return nil
	}
	for _, group := range available {
		if group.ModelHub == nil || group.Status != "active" || len(group.ModelHub.Models) == 0 ||
			requested != nil && group.ID != requested.GroupID {
			continue
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		var rates map[int64]*float64
		if s.mainAPI(r.WithContext(ctx), http.MethodGet, mainGroupRatesPath, nil, "", &rates) != nil {
			return nil
		}
		if rates == nil {
			return map[int64]*float64{}
		}
		return rates
	}
	return nil
}

func (g StudioGroup) canvasHubCapability(kind string, rates map[int64]*float64) StudioCapability {
	c := StudioCapability{GroupID: g.ID, DisplayName: g.Name, Engine: "sub2api", Models: []string{}, modelHub: &canvasModelHub{Icon: g.ModelHub.Icon, Models: []canvasHubModel{}}}
	capability := kind
	if kind == "audio" {
		capability = "speech"
	}
	c.Protocol = "hub_" + capability
	if g.Status != "active" || g.ID < 1 || g.ID >= studioReservedGroupID || g.Platform != "openai" ||
		!g.AllowImages && kind != "audio" {
		return c
	}
	rate, override := rates[g.ID]
	if rates != nil && !override {
		rate = g.RateMultiplier
	}
	for _, m := range g.ModelHub.Models {
		if m.Capability != capability || !m.Enabled || !m.Verified || !m.Available ||
			!canvasHubID.MatchString(m.ID) || strings.Contains(m.ID, "..") || !canvasHubDecimal.MatchString(m.MaxCost) || slices.Contains(c.Models, m.ID) {
			continue
		}
		cost, ok := new(big.Rat).SetString(m.MaxCost)
		if !ok || cost.Sign() <= 0 {
			continue
		}
		m.MaxCredits = canvasCreditPreview(cost, rate)
		c.Models = append(c.Models, m.ID)
		c.modelHub.Models = append(c.modelHub.Models, m)
		if len(c.Models) == 256 { // Canvas per-capability limit
			break
		}
	}
	return c
}

func (catalog *studioCatalog) addCanvasHub(g StudioGroup, kind string, rates map[int64]*float64, restore bool) {
	c := g.canvasHubCapability(kind, rates)
	if len(c.Models) > 0 {
		g.ModelHub = c.modelHub
		g.RateMultiplier = nil
		catalog.Groups = append(catalog.Groups, g)
	} else if !restore {
		return
	}
	// Queries use the original key even when the last model was delisted.
	// An empty restore grant has no selectable default and never enters a guide.
	catalog.ByID[g.ID] = c
}

func (c StudioCapability) canvasHubModels() ([]map[string]any, []string) {
	models := make([]map[string]any, 0, len(c.Models))
	inputs := []string{"text"}
	for i, m := range c.modelHub.Models {
		label := m.Name
		if label == "" {
			label = m.ID
		}
		if m.Capability != "speech" {
			for _, input := range []string{"image", "video", "audio"} {
				if (slices.Contains(m.Params.Inputs, input) || input == "image" && len(m.Params.Frames) > 0) && !slices.Contains(inputs, input) {
					inputs = append(inputs, input)
				}
			}
		}
		params := canvasHubParameters{
			canvasHubOptions: m.Params, MaxCost: m.MaxCost, MaxCredits: m.MaxCredits,
			AllowAdaptiveAspect: m.Capability == "video" && m.AllowAdaptiveAspect,
		}
		models = append(models, map[string]any{"id": m.ID, "label": label, "isDefault": i == 0, "parameters": []canvasHubParameters{params}})
	}
	return models, inputs
}
