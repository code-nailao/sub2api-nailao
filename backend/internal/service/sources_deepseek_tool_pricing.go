package service

import (
	"context"
	"math"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

const deepSeekToolBillingMode BillingMode = "tool"

func deepSeekToolUnit(op string) string {
	switch op {
	case DeepSeekToolSearch, DeepSeekToolFetch:
		return "per_1k_requests"
	case DeepSeekToolOCR:
		return "per_1k_pages"
	case DeepSeekToolASR:
		return "per_hour"
	case DeepSeekToolTTS:
		return "per_10k_chars"
	}
	return ""
}

func isToolPricingEntry(p ChannelModelPricing) bool {
	return p.BillingMode == deepSeekToolBillingMode || p.ToolUnit != "" || p.ToolPrice != nil
}

func hasToolPricing(g *Group) bool {
	for _, p := range g.ModelPricing {
		if isToolPricingEntry(p) {
			return true
		}
	}
	return false
}

// Separate tool IDs from the normal model pattern namespace. A group can price
// deepseek-* without changing any tool, including when the pattern is edited.
func validateDeepSeekToolEntries(platform string, entries []ChannelModelPricing) ([]ChannelModelPricing, error) {
	models := make([]ChannelModelPricing, 0, len(entries))
	seen := map[string]bool{}
	for i := range entries {
		p := &entries[i]
		if !isToolPricingEntry(*p) {
			if platform == PlatformDeepseek {
				for _, model := range p.Models {
					if DeepSeekToolOperationForModelLabel(model) != "" {
						return nil, infraerrors.BadRequest("INVALID_TOOL_PRICE", "reserved tool IDs require a metered tool price")
					}
				}
			}
			models = append(models, *p)
			continue
		}
		if platform != PlatformDeepseek || p.Platform != platform || p.BillingMode != deepSeekToolBillingMode || len(p.Models) != 1 {
			return nil, infraerrors.BadRequest("INVALID_TOOL_PRICE", "expected one DeepSeek tool per group pricing entry")
		}
		op := DeepSeekToolOperationForModelLabel(p.Models[0])
		if op == "" || seen[op] || p.ToolUnit != deepSeekToolUnit(op) || p.ToolPrice == nil || !validDeepSeekPrice(*p.ToolPrice) {
			return nil, infraerrors.BadRequest("INVALID_TOOL_PRICE", "duplicate or unknown tool, incorrect billing unit or missing/invalid base price")
		}
		if p.PerRequestPrice != nil || p.InputPrice != nil || p.OutputPrice != nil || p.CacheReadPrice != nil ||
			p.CacheWritePrice != nil || p.CacheWrite1hPrice != nil || p.CacheWrite12hPrice != nil ||
			p.ImageInputPrice != nil || p.ImageOutputPrice != nil || p.FastMultiplier != nil || p.FlexMultiplier != nil ||
			p.UltrafastMultiplier != nil || len(p.ReasoningEffortMultipliers) != 0 || len(p.Intervals) != 0 || p.TimePricing != nil {
			return nil, infraerrors.BadRequest("INVALID_TOOL_PRICE", "tool prices cannot include model prices, tiers or intervals")
		}
		p.Models[0] = strings.ToLower(strings.TrimSpace(p.Models[0]))
		seen[op] = true
	}
	return models, nil
}

func validateGroupTools(g *Group) error {
	c := g.DeepSeekTools
	search := g.SearchPricePer1k
	if hasToolPricing(g) {
		if g.Platform != PlatformDeepseek || g.SubscriptionType != SubscriptionTypeStandard ||
			search != nil || c.FetchPricePer1K != nil || c.OCRPricePer1KPages != nil || c.ASRPricePerHour != nil || c.TTSPricePer10KChars != nil {
			return infraerrors.BadRequest("INVALID_TOOL_PRICE", "use only group model prices for a DeepSeek standard group")
		}
		for _, entry := range g.ModelPricing {
			if isToolPricingEntry(entry) && (entry.ToolPrice == nil || !validDeepSeekPrice(*entry.ToolPrice*g.RateMultiplier)) {
				return infraerrors.BadRequest("INVALID_TOOL_PRICE", "invalid effective DeepSeek tool price")
			}
		}
		search = DeepSeekToolGroupPrice(g, DeepSeekToolSearch)
		c.FetchPricePer1K = DeepSeekToolGroupPrice(g, DeepSeekToolFetch)
		c.OCRPricePer1KPages = DeepSeekToolGroupPrice(g, DeepSeekToolOCR)
		c.ASRPricePerHour = DeepSeekToolGroupPrice(g, DeepSeekToolASR)
		c.TTSPricePer10KChars = DeepSeekToolGroupPrice(g, DeepSeekToolTTS)
	}
	if err := ValidateDeepSeekToolsConfig(g.Platform, g.SubscriptionType, c, search); err != nil {
		return infraerrors.BadRequest("INVALID_TOOL_PRICE", err.Error())
	}
	return nil
}

// Freeze the same selected-group/personal rate used by model tokens once per
// request. Tools are restricted to standard groups (no subscription peak).
func (s *OpenAIGatewayService) deepSeekToolRate(ctx context.Context, key *APIKey) *float64 {
	if !hasToolPricing(key.Group) {
		return nil
	}
	rate := groupRateForRequest(ctx, key.UserID, *key.GroupID, key.Group, s.ResolveUserGroupRateMultiplier)
	return &rate
}

func (u *DeepSeekToolUsage) rate() float64 {
	if u.RateMultiplier != nil {
		return *u.RateMultiplier
	}
	return 1
}

// PriceAt keeps the same units as the price card. Rounding is deferred until
// the billable quantity is known, including for tiny per-second prices.
func (p PlazaToolPricing) PriceAt(rate float64) (float64, bool) {
	if p.BasePrice == nil {
		return p.Price, validDeepSeekPrice(p.Price)
	}
	if !validDeepSeekPrice(rate) || !validDeepSeekPrice(*p.BasePrice) {
		return 0, false
	}
	v, _ := decimal.NewFromFloat(*p.BasePrice).Mul(decimal.NewFromFloat(rate)).Float64()
	return v, validDeepSeekPrice(v)
}

// Preserve the per-call projection for clients. It is never fed back into
// billing when the quote has a per-thousand price.
func toolPerCall(price float64) float64 {
	v, _ := decimal.NewFromFloat(price).Shift(-3).Float64()
	return v
}

// Divide only after applying the rate to the entire quantity. Per-hour
// speech is the only unit that cannot be scaled by a decimal shift.
func (u *DeepSeekToolUsage) ratedCost(rate float64) float64 {
	if !validDeepSeekPrice(rate) {
		return math.NaN()
	}
	quantity := func(units int, price float64) decimal.Decimal {
		return decimal.NewFromInt(int64(units)).Mul(decimal.NewFromFloat(price))
	}
	calls := func(units int, per1K *float64, perCall float64) decimal.Decimal {
		if per1K != nil {
			return quantity(units, *per1K).Shift(-3)
		}
		return quantity(units, perCall) // earlier snapshots only stored the per-call price
	}
	amount := calls(u.SearchCount, u.SearchPricePer1K, u.SearchPrice).Add(calls(u.FetchCount, u.FetchPricePer1K, u.FetchPrice))
	if u.OCRPages != 0 {
		amount = amount.Add(quantity(u.OCRPages, u.OCRPricePer1KPages).Shift(-3))
	}
	if u.TTSCharacters != 0 {
		amount = amount.Add(quantity(u.TTSCharacters, u.TTSPricePer10KChars).Shift(-4))
	}
	divisor := int64(1)
	if u.ASRSeconds != 0 {
		divisor = 3600
		amount = amount.Mul(decimal.NewFromInt(divisor)).Add(quantity(u.ASRSeconds, u.ASRPricePerHour))
	}
	v, _ := amount.Mul(decimal.NewFromFloat(rate)).DivRound(decimal.NewFromInt(divisor), UsageBillingMonetaryScale).Float64()
	return v
}
