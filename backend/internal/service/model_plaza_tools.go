package service

// ConfiguredDeepSeekToolPricing publishes configured prices, not live supplier availability.
// Model discovery and the plaza share this projection of the billing configuration.
// Reuse the billing configuration gate and price lookup so an unpriced tool is
// omitted while an explicitly free tool remains visible.
func ConfiguredDeepSeekToolPricing(group *Group) []PlazaToolPricing {
	if group == nil || !group.DeepSeekTools.Enabled {
		return nil
	}
	if err := validateGroupTools(group); err != nil {
		return nil
	}
	var prices []PlazaToolPricing
	for _, op := range []string{DeepSeekToolSearch, DeepSeekToolFetch, DeepSeekToolOCR, DeepSeekToolASR, DeepSeekToolTTS} {
		if price := DeepSeekToolGroupPrice(group, op); price != nil {
			item := PlazaToolPricing{Tool: op, Price: *price, Unit: deepSeekToolUnit(op), Currency: "CNY"}
			if hasToolPricing(group) {
				item.BasePrice = cloneGroupValuePointer(price)
				var valid bool
				item.Price, valid = item.PriceAt(group.RateMultiplier)
				if !valid {
					continue
				}
			}
			prices = append(prices, item)
		}
	}
	return prices
}
