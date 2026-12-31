// Package hub implements protocol validation and normalization without access
// to user accounts, credentials, the gateway or its balance ledger.
package hub

import (
	"errors"
	"math"
	"time"

	"github.com/shopspring/decimal"
)

const (
	Image         = "image"
	Video         = "video"
	Decisions     = "decisions"
	Embeddings    = "embeddings"
	Rerank        = "rerank"
	Speech        = "speech"
	Transcription = "transcription"
	Text          = "text"
)

type Params struct {
	MinSpeed       float64  `json:"min_speed,omitempty"`
	MaxSpeed       float64  `json:"max_speed,omitempty"`
	RequiredInputs []string `json:"required_inputs,omitempty"`
	Qualities      []string `json:"qualities,omitempty"`
	MinImages      int      `json:"min_images,omitempty"`
	AllowSize      bool     `json:"allow_size,omitempty"`

	Durations     []int    `json:"durations,omitempty"`
	Resolutions   []string `json:"resolutions,omitempty"`
	AspectRatios  []string `json:"aspect_ratios,omitempty"`
	Frames        []string `json:"frames,omitempty"`
	Inputs        []string `json:"inputs,omitempty"`
	GenerateAudio bool     `json:"generate_audio,omitempty"`
	Voices        []string `json:"voices,omitempty"`
	Formats       []string `json:"formats,omitempty"`
	Sizes         []string `json:"sizes,omitempty"`
	MaxImages     int      `json:"max_images,omitempty"`
	MaxVideos     int      `json:"max_videos,omitempty"`
	MaxAudios     int      `json:"max_audios,omitempty"`
	MaxTokens     int      `json:"max_tokens,omitempty"`
	MaxInput      int      `json:"max_input,omitempty"`
	Stream        bool     `json:"stream,omitempty"`
}
type Model struct {
	// Omitting an aspect ratio is safe only when every source ratio was approved.
	AllowAdaptiveAspect bool `json:"allow_adaptive_aspect,omitempty"`
	// Only the plaza DTO may serialize a viewer-specific quote. It must
	// never be stored in the catalog or accepted as an operator edit.
	ReferencePrices  []ReferencePrice `json:"-"`
	DisableAudio     bool             `json:"-"`
	DiscoveredParams *Params          `json:"discovered_params,omitempty"`

	ID         string            `json:"id"`
	Name       string            `json:"name,omitempty"`
	Capability string            `json:"capability"`
	Enabled    bool              `json:"enabled"`
	Verified   bool              `json:"verified"`
	Available  bool              `json:"available"`
	MaxCost    string            `json:"max_cost"`
	Params     Params            `json:"params"`
	Pricing    map[string]string `json:"pricing,omitempty"`
}
type Public struct {
	Icon   string  `json:"icon,omitempty"`
	Models []Model `json:"models"`
}
type Catalog struct {
	GroupID  int64     `json:"group_id"`
	Revision int64     `json:"revision"`
	Name     string    `json:"name,omitempty"`
	Icon     string    `json:"icon,omitempty"`
	Models   []Model   `json:"models"`
	SyncedAt time.Time `json:"synced_at"`
	Paused   bool      `json:"paused"`
}

func MaxCredits(maxCost string, rate float64) (float64, error) {
	if rate < 0 || math.IsNaN(rate) || math.IsInf(rate, 0) || !ValidCeiling(maxCost) {
		return 0, errors.New("invalid reservation")
	}
	d, _ := decimal.NewFromString(maxCost)
	n, _ := d.Mul(decimal.NewFromFloat(rate)).RoundCeil(8).Float64()
	if n >= 1e12 {
		return 0, errors.New("reservation exceeds limit")
	}
	return n, nil
}
func ValidCeiling(s string) bool {
	if len(s) == 0 || len(s) > 24 {
		return false
	}
	dot := -1
	for i, r := range s {
		if r == '.' && dot < 0 {
			dot = i
			continue
		}
		if r < '0' || r > '9' {
			return false
		}
	}
	if dot == 0 || dot == len(s)-1 || (dot >= 0 && len(s)-dot > 13) {
		return false
	}
	n, err := decimal.NewFromString(s)
	return err == nil && n.IsPositive() && n.LessThanOrEqual(decimal.NewFromInt(1_000_000))
}
