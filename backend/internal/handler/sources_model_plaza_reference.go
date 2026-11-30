package handler

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func applyModelPlazaReferences(groups []modelPlazaGroup, references *service.ModelPlazaReferencePrices) {
	byModel := make(map[string]service.ModelPlazaReferenceEntry)
	if references != nil {
		for _, entry := range references.Entries {
			byModel[strings.ToLower(entry.Platform)+"\x00"+strings.ToLower(entry.Model)] = entry
		}
	}
	for gi := range groups {
		for mi := range groups[gi].Models {
			model := &groups[gi].Models[mi]
			// Model rates debit the site's balance. A domestic model name does
			// not establish the currency of an inherited or configured price.
			model.PricingCurrency = "CREDIT"
			entry, ok := byModel[strings.ToLower(model.Platform)+"\x00"+strings.ToLower(model.Name)]
			if !ok {
				continue
			}
			// A replacement is complete: never mix old USD fields into a CNY card.
			model.OfficialPricing = &modelPlazaOfficialPricing{
				Currency: entry.Currency, SourceURL: entry.SourceURL, Basis: entry.Basis, VerifiedAt: entry.VerifiedAt,
				InputPrice: entry.InputPrice, OutputPrice: entry.OutputPrice,
				CacheWritePrice: entry.CacheWritePrice, CacheWrite1hPrice: entry.CacheWrite1hPrice,
				CacheWrite12hPrice: entry.CacheWrite12hPrice, CacheReadPrice: entry.CacheReadPrice,
				ImageInputPrice: entry.ImageInputPrice, ImageOutputPrice: entry.ImageOutputPrice,
			}
			for _, interval := range entry.Intervals {
				model.OfficialPricing.Intervals = append(model.OfficialPricing.Intervals, modelPlazaReferenceIntervalDTO{userPricingIntervalDTO: userPricingIntervalDTO{
					MinTokens: interval.MinTokens, MaxTokens: interval.MaxTokens, TierLabel: interval.TierLabel,
					InputPrice: interval.InputPrice, OutputPrice: interval.OutputPrice,
					CacheWritePrice: interval.CacheWritePrice, CacheWrite1hPrice: interval.CacheWrite1hPrice,
					CacheWrite12hPrice: interval.CacheWrite12hPrice, CacheReadPrice: interval.CacheReadPrice,
				}, ImageInputPrice: interval.ImageInputPrice, ImageOutputPrice: interval.ImageOutputPrice,
				})
			}
		}
	}
}
