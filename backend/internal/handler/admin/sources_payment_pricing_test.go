package admin

import (
	"encoding/json"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAdminPaymentResponseProjectsFrozenRechargePricing(t *testing.T) {
	pricing := service.RechargePricing{
		SchemaVersion: 1, OrderType: "balance", PaymentType: "alipay",
		PayAmount: "10.15", CreditedAmount: "10.00", BonusAmount: "0.00", FeeRate: "1.5",
	}
	order := &dbent.PaymentOrder{
		OrderType: "balance", PaymentType: "alipay", PayAmount: 10.15, Amount: 10, FeeRate: 1.5,
		ProviderSnapshot: map[string]any{"recharge_pricing": pricing, "merchant_id": "private-merchant", "secret": "private-secret"},
	}
	got := sanitizeAdminPaymentOrderForResponse(order)
	require.Equal(t, &pricing, got.RechargePricing)
	body, err := json.Marshal(got)
	require.NoError(t, err)
	require.NotContains(t, string(body), "private-")
	require.NotContains(t, string(body), "provider_snapshot")
	order.ProviderSnapshot = nil
	require.Nil(t, sanitizeAdminPaymentOrderForResponse(order).RechargePricing)
}
