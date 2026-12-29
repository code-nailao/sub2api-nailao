//go:build unit

package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPaymentResponseProjectsFrozenRechargePricing(t *testing.T) {
	pricing := service.RechargePricing{
		SchemaVersion: 1, OrderType: "balance", PaymentType: "alipay",
		PayAmount: "10.15", CreditedAmount: "10.00", BonusAmount: "0.00", FeeRate: "1.5",
	}
	order := &dbent.PaymentOrder{
		OrderType: "balance", PaymentType: "alipay", PayAmount: 10.15, Amount: 10, FeeRate: 1.5,
		ProviderSnapshot: map[string]any{"recharge_pricing": pricing, "merchant_id": "private-merchant", "secret": "private-secret"},
	}
	got := sanitizePaymentOrderForResponse(order)
	require.Equal(t, &pricing, got.RechargePricing)
	body, err := json.Marshal(got)
	require.NoError(t, err)
	require.NotContains(t, string(body), "private-")
	require.NotContains(t, string(body), "provider_snapshot")
	// Signed checkout recovery has the same public pricing whitelist. The
	// anonymous order-number lookup intentionally remains status-only.
	resumed := buildPublicOrderResult(order)
	require.Equal(t, &pricing, resumed.RechargePricing)
	body, err = json.Marshal(resumed)
	require.NoError(t, err)
	require.NotContains(t, string(body), "private-")
	anonymous, err := json.Marshal(buildPublicOrderVerifyResult(order))
	require.NoError(t, err)
	require.NotContains(t, string(anonymous), "recharge_pricing")
	order.PayAmount = 10.14
	require.Nil(t, sanitizePaymentOrderForResponse(order).RechargePricing)
	order.ProviderSnapshot = nil
	require.Nil(t, sanitizePaymentOrderForResponse(order).RechargePricing)
}

func TestUSDTReferenceRequiresAuthentication(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/payment/usdt-reference?payment_type=usdt_bsc", nil)
	NewPaymentHandler(nil, nil).GetUSDTReference(c)
	require.Equal(t, http.StatusUnauthorized, recorder.Code)
}

func TestRechargeQuoteRequiresAuthenticationBeforeParsing(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/payment/recharge-quote", strings.NewReader(`{"payment_type":"alipay","amount":10}`))
	c.Request.Header.Set("Content-Type", "application/json")
	NewPaymentHandler(nil, nil).GetRechargeQuote(c)
	require.Equal(t, http.StatusUnauthorized, recorder.Code)
}
