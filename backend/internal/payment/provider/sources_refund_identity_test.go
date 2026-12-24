//go:build unit

package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
	stripe "github.com/stripe/stripe-go/v85"
	"github.com/wechatpay-apiv3/wechatpay-go/services/refunddomestic"
)

type historicalRefundBackend struct {
	stripeRefundBackend
	list  []stripe.Refund
	calls int
}

func (b *historicalRefundBackend) Call(_ string, _ string, _ string, _ stripe.ParamsContainer, _ stripe.LastResponseSetter) error {
	b.calls++
	return nil
}
func (b *historicalRefundBackend) CallRaw(_ string, _ string, _ string, _ []byte, _ *stripe.Params, v stripe.LastResponseSetter) error {
	b.calls++
	if l, ok := v.(*stripe.RefundList); ok {
		for i := range b.list {
			l.Data = append(l.Data, &b.list[i])
		}
	}
	return nil
}

func TestSourcesRefundCannotSelectPaymentHistory(t *testing.T) {
	req := payment.RefundQueryRequest{OrderID: "order", AttemptID: "current", TradeNo: "intent", RequestedAt: time.Now(), Currency: payment.DefaultPaymentCurrency, Amount: "10.00"}
	old := stripe.Refund{ID: "old", PaymentIntent: &stripe.PaymentIntent{ID: req.TradeNo}, Amount: 1000, Currency: "cny", Status: stripe.RefundStatusSucceeded, Created: req.RequestedAt.Unix()}
	failed := old
	failed.ID = "earlier"
	failed.Status = stripe.RefundStatusFailed
	for _, history := range [][]stripe.Refund{nil, {old}, {failed}, {old, failed}, {failed, old}} {
		b := &historicalRefundBackend{list: history}
		client := stripe.NewClient("fixture", stripe.WithBackends(&stripe.Backends{API: b}))
		adapter := &Stripe{config: map[string]string{"currency": req.Currency}, initialized: true, sc: client}
		result, err := adapter.QueryRefund(context.Background(), req)
		require.NoError(t, err)
		require.Equal(t, payment.ProviderStatusPending, result.Status)
		require.Empty(t, result.RefundID)
		require.Zero(t, b.calls)
	}
}

func TestSourcesRefundOriginalCurrencyAndLegacyIdentity(t *testing.T) {
	p := &Stripe{config: map[string]string{"currency": payment.DefaultPaymentCurrency}}
	q := payment.RefundQueryRequest{OrderID: "order", TradeNo: "intent", RefundID: "original", Currency: payment.DefaultPaymentCurrency, Amount: "10.00", RequestedAt: time.Now()}
	r := stripe.Refund{ID: q.RefundID, PaymentIntent: &stripe.PaymentIntent{ID: q.TradeNo}, Amount: 1000, Currency: "cny", Status: stripe.RefundStatusSucceeded, Created: q.RequestedAt.Unix()}
	require.True(t, p.matchesRefund(&r, q))
	q.AttemptID = "other-attempt"
	require.False(t, p.matchesRefund(&r, q))
	r.Metadata = map[string]string{"refund_attempt": q.AttemptID, "order_id": q.OrderID}
	require.True(t, p.matchesRefund(&r, q))
	r.Metadata["order_id"] = "unrelated"
	require.False(t, p.matchesRefund(&r, q))
	q.AttemptID = ""
	require.False(t, p.matchesRefund(&r, q))
}

func TestSourcesRefundMerchantStatusRequiresConsistentEvidence(t *testing.T) {
	now := time.Now()
	amount := int64(1000)
	q := payment.RefundQueryRequest{AttemptID: "attempt", RefundID: "attempt", OrderID: "order", TradeNo: "payment", Amount: "10.00", Currency: wxpayCurrency, RequestedAt: now}
	id := "provider-id"
	state := refunddomestic.STATUS_CLOSED
	r := &refunddomestic.Refund{RefundId: &id, OutRefundNo: &q.RefundID, OutTradeNo: &q.OrderID, TransactionId: &q.TradeNo,
		Amount: &refunddomestic.Amount{Refund: &amount, Currency: &q.Currency}, CreateTime: &now, Status: &state}
	require.Equal(t, payment.ProviderStatusFailed, wxpayRefundReceipt(r, q).Status)
	r.SuccessTime = &now
	require.Equal(t, payment.ProviderStatusPending, wxpayRefundReceipt(r, q).Status)
	state = refunddomestic.STATUS_SUCCESS
	require.Equal(t, payment.ProviderStatusSuccess, wxpayRefundReceipt(r, q).Status)
	for _, bad := range []string{"attempt", "amount", "trade", "currency", "created", "missing"} {
		v := r.Clone()
		switch bad {
		case "attempt":
			*v.OutRefundNo = "earlier"
		case "amount":
			*v.Amount.Refund++
		case "trade":
			*v.TransactionId = "other"
		case "currency":
			*v.Amount.Currency = "USD"
		case "created":
			old := now.Add(-time.Hour)
			v.CreateTime = &old
		case "missing":
			v.RefundId = nil
		}
		require.Equal(t, payment.ProviderStatusPending, wxpayRefundReceipt(v, q).Status, bad)
	}
}

func TestSourcesRefundRequestMustBelongToPayment(t *testing.T) {
	q := payment.RefundQueryRequest{AttemptID: "attempt", RefundID: "refund", OrderID: "order", TradeNo: "payment", Amount: "10.00", Currency: payment.DefaultPaymentCurrency}
	for _, tc := range []struct{ state, attempt, want string }{
		{"SETTLED", q.AttemptID, payment.ProviderStatusSuccess},
		{"FAILED", q.AttemptID, payment.ProviderStatusFailed},
		{"FAILED", "old", payment.ProviderStatusPending},
		{"SETTLED", "", payment.ProviderStatusPending},
	} {
		t.Run(tc.state+"_"+tc.attempt, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/authentication/login":
					_, _ = w.Write([]byte(`{"token":"fixture","expires_at":"2099-01-01T00:00:00Z"}`))
				case "/api/v1/pa/refunds/refund":
					_ = json.NewEncoder(w).Encode(map[string]any{"id": q.RefundID, "request_id": tc.attempt, "payment_intent_id": q.TradeNo, "currency": q.Currency, "amount": 10, "status": tc.state})
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			prov := mustTestAirwallexProvider(t, srv)
			resp, err := prov.QueryRefund(t.Context(), q)
			require.NoError(t, err)
			require.Equal(t, tc.want, resp.Status)
		})
	}
}
