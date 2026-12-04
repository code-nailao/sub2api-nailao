package service

import (
	"encoding/json"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestPaymentOrderRechargePricingOnlyReturnsConsistentSnapshot(t *testing.T) {
	pricing := &RechargePricing{
		SchemaVersion: 1, PaymentType: "alipay", OrderType: payment.OrderTypeBalance,
		InputAmount: "80.00", BaseCredit: "80.00", BonusAmount: "0.00",
		PayBase: "80.00", FeeRate: "2", FeeAmount: "1.60", PayAmount: "81.60",
		CreditedAmount: "80.00", Currency: "CNY", Fingerprint: "synthetic-pricing",
	}
	order := &dbent.PaymentOrder{
		OrderType: payment.OrderTypeBalance, PaymentType: "alipay", Amount: 80,
		PayAmount: 81.6, BonusAmount: 0, FeeRate: 2,
		ProviderSnapshot: attachRechargePricingSnapshot(map[string]any{
			"merchant_id": "private-merchant", "provider_version_id": "private-version",
		}, pricing),
	}
	// Reproduce JSON persistence, including unknown fields from a newer writer.
	raw, err := json.Marshal(order.ProviderSnapshot)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &order.ProviderSnapshot))
	persisted, ok := order.ProviderSnapshot[rechargePricingSnapshotKey].(map[string]any)
	require.True(t, ok, "persisted pricing snapshot must decode to a JSON object")
	persisted["private_extension"] = "do-not-return"
	got := PaymentOrderRechargePricing(order)
	require.Equal(t, pricing, got)
	public, err := json.Marshal(got)
	require.NoError(t, err)
	require.NotContains(t, string(public), "private-")
	require.NotContains(t, string(public), "do-not-return")

	t.Run("legacy order has no invented breakdown", func(t *testing.T) {
		legacy := *order
		legacy.ProviderSnapshot = map[string]any{"merchant_id": "private-merchant"}
		require.Nil(t, PaymentOrderRechargePricing(&legacy))
	})
	t.Run("corrupt snapshot cannot contradict charged amount", func(t *testing.T) {
		changed := *order
		changed.PayAmount = 82
		require.Nil(t, PaymentOrderRechargePricing(&changed))
	})
	t.Run("subscription cannot inherit recharge policy", func(t *testing.T) {
		changed := *order
		changed.OrderType = payment.OrderTypeSubscription
		require.Nil(t, PaymentOrderRechargePricing(&changed))
	})
	t.Run("future schema is not guessed", func(t *testing.T) {
		changed := *order
		future := *pricing
		future.SchemaVersion = 2
		changed.ProviderSnapshot = attachRechargePricingSnapshot(nil, &future)
		require.Nil(t, PaymentOrderRechargePricing(&changed))
	})
}

func TestAttachRechargePricingSnapshotCopiesValue(t *testing.T) {
	pricing := &RechargePricing{SchemaVersion: 1, FeeRate: "2"}
	snapshot := attachRechargePricingSnapshot(nil, pricing)
	pricing.FeeRate = "9"
	frozen, ok := snapshot[rechargePricingSnapshotKey].(RechargePricing)
	require.True(t, ok, "snapshot must store a pricing value")
	require.Equal(t, "2", frozen.FeeRate)
}
