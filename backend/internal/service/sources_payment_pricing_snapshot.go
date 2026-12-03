package service

import (
	"encoding/json"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/shopspring/decimal"
)

const rechargePricingSnapshotKey = "recharge_pricing"

// PaymentOrderRechargePricing projects only the public, versioned pricing
// fields. Legacy orders have no snapshot and keep their existing amount fields.
func PaymentOrderRechargePricing(order *dbent.PaymentOrder) *RechargePricing {
	if order == nil || order.OrderType != payment.OrderTypeBalance {
		return nil
	}
	raw, ok := order.ProviderSnapshot[rechargePricingSnapshotKey]
	if !ok {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var p RechargePricing
	if json.Unmarshal(b, &p) != nil || p.SchemaVersion != 1 || p.OrderType != payment.OrderTypeBalance || p.PaymentType != order.PaymentType {
		return nil
	}
	for _, pair := range []struct {
		value  string
		stored float64
	}{{p.PayAmount, order.PayAmount}, {p.CreditedAmount, order.Amount}, {p.BonusAmount, order.BonusAmount}, {p.FeeRate, order.FeeRate}} {
		d, err := decimal.NewFromString(pair.value)
		if err != nil || !d.Equal(decimal.NewFromFloat(pair.stored)) {
			return nil
		}
	}
	return &p
}

func attachRechargePricingSnapshot(snapshot map[string]any, pricing *RechargePricing) map[string]any {
	if pricing == nil {
		return snapshot
	}
	if snapshot == nil {
		snapshot = make(map[string]any)
	}
	// The immutable value avoids retaining a request-owned pointer in a snapshot.
	snapshot[rechargePricingSnapshotKey] = *pricing
	return snapshot
}
