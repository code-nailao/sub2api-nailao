package service

// ConfiguredDeepSeekToolPricing publishes configured prices, not live supplier availability.
// Model discovery and the plaza share this projection of the billing configuration.
// Reuse the billing configuration gate and price lookup so an unpriced tool is
// omitted while an explicitly free tool remains visible.
func ConfiguredDeepSeekToolPricing(group *Group) []PlazaToolPricing {
	if group == nil || !group.DeepSeekTools.Enabled {
		return nil
	}
	if err := ValidateDeepSeekToolsConfig(group.Platform, group.SubscriptionType, group.DeepSeekTools, group.SearchPricePer1k); err != nil {
		return nil
	}
	var prices []PlazaToolPricing
	for _, item := range []struct{ tool, unit string }{
		{DeepSeekToolSearch, "per_1k_requests"},
		{DeepSeekToolFetch, "per_1k_requests"},
		{DeepSeekToolOCR, "per_1k_pages"},
		{DeepSeekToolASR, "per_hour"},
		{DeepSeekToolTTS, "per_10k_chars"},
	} {
		if price := DeepSeekToolGroupPrice(group, item.tool); price != nil {
			prices = append(prices, PlazaToolPricing{
				Tool: item.tool, Price: *price, Unit: item.unit, Currency: "CNY",
			})
		}
	}
	return prices
}
