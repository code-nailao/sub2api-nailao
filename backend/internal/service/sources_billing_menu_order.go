package service

import "strings"

const SettingKeyBillingMenuOrder = "billing_menu_order"

// These are presentation slots, never URLs, permissions or payment methods.
func NormalizeBillingMenuOrder(values []string) []string {
	defaults := []string{"purchase", "vouchers", "redeem", "orders"}
	pending := make(map[string]bool, len(defaults))
	for _, slot := range defaults {
		pending[slot] = true
	}
	out := make([]string, 0, len(defaults))
	for _, list := range [][]string{values, defaults} {
		for _, slot := range list {
			slot = strings.TrimSpace(slot)
			if pending[slot] {
				out = append(out, slot)
				delete(pending, slot)
			}
		}
	}
	return out
}
