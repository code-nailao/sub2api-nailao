//go:build integration

package acceptance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/payment/proof"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// Use the V1 adapter to exercise recovery shared with V2, including actual
// order persistence, merchant lookup and balance fulfillment.
func newEasyPayCheckoutRecoveryFixture(t *testing.T, createReply func(http.ResponseWriter, *http.Request, string)) (*fixture, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	ctx := context.Background()
	f := newPaymentPostgresFixture(t)
	var creates, queries atomic.Int32
	var createRef atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mapi.php":
			creates.Add(1)
			if r.Method != http.MethodPost || r.ParseForm() != nil || r.Form.Get("pid") != v1Merchant || r.Form.Get("type") != payment.TypeAlipay || r.Form.Get("money") != "100.00" || r.Form.Get("out_trade_no") == "" {
				t.Error("unexpected create request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			ref := r.Form.Get("out_trade_no")
			createRef.Store(ref)
			createReply(w, r, ref)
		case "/api.php":
			queries.Add(1)
			q := r.URL.Query()
			if r.Method != http.MethodGet || q.Get("act") != "order" || q.Get("out_trade_no") == "" || q.Get("out_trade_no") != createRef.Load() || q.Has("trade_no") || q.Get("pid") != v1Merchant || q.Get("key") != v1Key {
				t.Error("checkout recovery did not query the original merchant and order")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 1, "status": 1, "money": "100.00", "trade_no": v1Trade,
				"out_trade_no": q.Get("out_trade_no"), "pid": v1Merchant, "type": payment.TypeAlipay,
			})
		default:
			t.Error("unexpected merchant endpoint")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	settings := repository.NewSettingRepository(f.client)
	require.NoError(t, settings.SetMultiple(ctx, map[string]string{
		service.SettingPaymentEnabled: "true", service.SettingOrderTimeoutMinutes: "10",
		service.SettingMaxPendingOrders: "10", service.SettingEnabledPaymentTypes: `["alipay"]`,
		service.SettingBalanceRechargeMult: "1", service.SettingMinRechargeAmount: "1",
	}))
	cfg := service.NewPaymentConfigService(f.client, settings, nil)
	_, err := cfg.CreateProviderInstance(ctx, service.CreateProviderInstanceRequest{
		ProviderKey: payment.TypeEasyPay, Name: "Synthetic checkout recovery", SupportedTypes: []string{payment.TypeAlipay},
		Enabled: true, PaymentMode: "qrcode", Config: map[string]string{
			"apiBase": server.URL, "pid": v1Merchant, "pkey": v1Key,
			"notifyUrl": "https://main.example/api/v1/payment/webhook/easypay", "returnUrl": "https://main.example/payment/result",
		},
	})
	require.NoError(t, err)
	u, err := f.client.User.Create().SetEmail("checkout-recovery@test.invalid").SetUsername("synthetic").SetPasswordHash("test-only").SetBalance(5).SetStatus("active").Save(ctx)
	require.NoError(t, err)
	f.userID = u.ID
	f.services()
	return f, &creates, &queries
}

func easyPayCheckoutRecoveryRequest(userID int64) service.CreateOrderRequest {
	return service.CreateOrderRequest{UserID: userID, Amount: 100, PaymentType: payment.TypeAlipay, OrderType: payment.OrderTypeBalance, SrcHost: "main.example"}
}

func TestEasyPayPostgresAcceptedCheckoutSaveFailureKeepsOriginalOrder(t *testing.T) {
	f, creates, queries := newEasyPayCheckoutRecoveryFixture(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "trade_no": v1Trade, "payurl": "/synthetic-checkout"})
	})
	ctx := context.Background()
	_, err := f.db.Exec(`CREATE FUNCTION reject_checkout_details() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'injected checkout detail write failure'; END $$;
CREATE TRIGGER reject_checkout_details BEFORE UPDATE OF pay_url ON payment_orders
FOR EACH ROW EXECUTE FUNCTION reject_checkout_details();`)
	require.NoError(t, err)

	f.order, err = f.svc.CreateOrder(ctx, easyPayCheckoutRecoveryRequest(f.userID))
	require.NoError(t, err)
	require.True(t, f.order.VerificationPending)
	require.Positive(t, f.order.OrderID)
	require.Empty(t, f.order.PayURL)
	require.EqualValues(t, 1, creates.Load())
	require.Zero(t, queries.Load())
	order, err := f.client.PaymentOrder.Query().Only(ctx)
	require.NoError(t, err)
	require.Equal(t, f.order.OrderID, order.ID)
	require.Equal(t, f.order.OutTradeNo, order.OutTradeNo)
	require.Equal(t, service.OrderStatusPending, order.Status)
	require.Empty(t, order.PaymentTradeNo)
	require.Equal(t, "5.00000000", f.balance(t))

	confirmed, err := f.svc.VerifyOrderByOutTradeNo(ctx, order.OutTradeNo, f.userID)
	require.NoError(t, err)
	require.Equal(t, service.OrderStatusCompleted, confirmed.Status)
	require.Equal(t, v1Trade, confirmed.PaymentTradeNo)
	require.EqualValues(t, 1, creates.Load())
	require.EqualValues(t, 1, queries.Load())
	f.assertSettled(t)
}

func TestEasyPayPostgresLateCheckoutRejectionKeepsConfirmedState(t *testing.T) {
	for _, status := range []string{service.OrderStatusPaid, service.OrderStatusCompleted} {
		t.Run(status, func(t *testing.T) {
			createRef, release := make(chan string, 1), make(chan struct{})
			f, creates, queries := newEasyPayCheckoutRecoveryFixture(t, func(w http.ResponseWriter, r *http.Request, ref string) {
				createRef <- ref
				select {
				case <-release:
					_ = json.NewEncoder(w).Encode(map[string]any{"code": -1, "msg": "synthetic late rejection"})
				case <-r.Context().Done():
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if status == service.OrderStatusPaid {
				// Leave durable payment confirmation committed, but prevent the
				// next transaction from starting balance fulfillment.
				_, err := f.db.ExecContext(ctx, `CREATE FUNCTION reject_fulfillment_start() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN IF NEW.status='RECHARGING' THEN RAISE EXCEPTION 'injected fulfillment start failure'; END IF; RETURN NEW; END $$;
CREATE TRIGGER reject_fulfillment_start BEFORE UPDATE OF status ON payment_orders
FOR EACH ROW EXECUTE FUNCTION reject_fulfillment_start();`)
				require.NoError(t, err)
			}
			finished := make(chan error, 1)
			go func() {
				_, err := f.svc.CreateOrder(ctx, easyPayCheckoutRecoveryRequest(f.userID))
				finished <- err
			}()
			var ref string
			select {
			case ref = <-createRef:
			case err := <-finished:
				t.Fatalf("checkout finished before sending a merchant request: %v", err)
			case <-ctx.Done():
				t.Fatal("checkout did not reach the merchant")
			}
			_, err := f.svc.VerifyOrderByOutTradeNo(ctx, ref, f.userID)
			require.NoError(t, err)
			before, err := f.client.PaymentOrder.Query().Where(paymentorder.OutTradeNoEQ(ref)).Only(ctx)
			require.NoError(t, err)
			require.Equal(t, status, before.Status)
			close(release)
			select {
			case err := <-finished:
				require.Error(t, err)
			case <-ctx.Done():
				t.Fatal("late checkout response did not finish")
			}
			after, err := f.client.PaymentOrder.Get(ctx, before.ID)
			require.NoError(t, err)
			require.Equal(t, status, after.Status)
			require.Equal(t, before.PaidAt, after.PaidAt)
			r, err := proof.Load(ctx, f.client, before.ID)
			require.NoError(t, err)
			require.Equal(t, v1Trade, r.TradeID)
			require.EqualValues(t, 1, creates.Load())
			require.EqualValues(t, 1, queries.Load())
			if status == service.OrderStatusCompleted {
				require.Equal(t, "105.00000000", f.balance(t))
			} else {
				require.Equal(t, "5.00000000", f.balance(t))
			}
		})
	}
}
