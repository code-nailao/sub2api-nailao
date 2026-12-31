package hub

import (
	"math"

	"github.com/shopspring/decimal"
)

// ReferencePrice is a public display quote for a single reviewed unit. Credit
// uses the caller's effective multiplier. Neither field authorizes a charge.
type ReferencePrice struct {
	Unit       string `json:"unit"`
	Variant    string `json:"variant,omitempty"`
	Resolution string `json:"resolution,omitempty"`
	Quality    string `json:"quality,omitempty"`
	USD        string `json:"usd"`
	Credit     string `json:"credit"`
	Estimated  bool   `json:"estimated,omitempty"`
}

type referenceBuilder struct {
	rate decimal.Decimal
	rows []ReferencePrice
}

// ReferencePrices projects only recognized public dimensions from the original
// catalog. Never substitute the reservation ceiling for a missing unit price.
func ReferencePrices(m Model, rate float64) []ReferencePrice {
	if !m.Available || !m.Enabled || !m.Verified || len(m.Pricing) == 0 ||
		rate < 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return nil
	}
	b := referenceBuilder{rate: decimal.NewFromFloat(rate)}
	if m.Capability != Video {
		b.nonVideo(m)
	} else if _, ok := m.Pricing["video_tokens"]; ok {
		b.videoTokens(m)
	} else {
		b.seconds(m)
	}
	return b.rows
}

func (b *referenceBuilder) add(unit, variant, resolution, quality, raw string, factor int64, estimated bool) {
	b.quote(unit, variant, resolution, quality, raw, decimal.NewFromInt(factor), estimated)
}

func (b *referenceBuilder) addCents(unit, variant, resolution, quality, raw string) {
	b.quote(unit, variant, resolution, quality, raw, decimal.New(1, -2), false)
}

func (b *referenceBuilder) quote(unit, variant, resolution, quality, raw string, scale decimal.Decimal, estimated bool) {
	if !catalogNumber.MatchString(raw) {
		return
	}
	value, err := decimal.NewFromString(raw)
	if err != nil || !value.IsPositive() {
		return
	}
	usd := value.Mul(scale)
	b.rows = append(b.rows, ReferencePrice{
		Unit: unit, Variant: variant, Resolution: resolution, Quality: quality,
		USD: usd.String(), Credit: usd.Mul(b.rate).String(), Estimated: estimated,
	})
}
