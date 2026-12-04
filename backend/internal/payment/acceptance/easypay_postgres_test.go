//go:build integration

package acceptance

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/payment/proof"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

const (
	v1Merchant = "test-merchant"
	v1Key      = "test-verification-key"
	v1Trade    = "test-gateway-trade"
)

type easyPayPostgresFixture struct {
	*fixture
	gatewayURL string
	instanceID int64
	queries    atomic.Int32
	mode       atomic.Int32
}

func newEasyPayPostgresFixture(t *testing.T) *easyPayPostgresFixture {
	t.Helper()
	ctx := context.Background()
	f := &easyPayPostgresFixture{fixture: newPaymentPostgresFixture(t)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.queries.Add(1)
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/api.php" || q.Get("act") != "order" || q.Get("out_trade_no") == "" || q.Has("trade_no") || q.Get("pid") != v1Merchant || q.Get("key") != v1Key {
			t.Error("gateway did not receive a V1 lookup for the original order and merchant")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		status, amount := "0", "100.00"
		switch f.mode.Load() {
		case 1:
			status = "1"
		case 2:
			status, amount = "1", "99.999"
		case 3:
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "status": status, "money": amount, "trade_no": v1Trade, "out_trade_no": q.Get("out_trade_no"), "pid": v1Merchant, "type": "alipay"})
	}))
	t.Cleanup(server.Close)
	f.gatewayURL = server.URL
	settings := repository.NewSettingRepository(f.client)
	require.NoError(t, settings.SetMultiple(ctx, map[string]string{
		service.SettingPaymentEnabled: "true", service.SettingOrderTimeoutMinutes: "10",
		service.SettingMaxPendingOrders: "10", service.SettingEnabledPaymentTypes: `["alipay"]`,
		service.SettingBalanceRechargeMult: "1", service.SettingMinRechargeAmount: "1",
	}))
	f.instanceID = f.createMerchant(t)
	u, err := f.client.User.Create().SetEmail("v1-money@test.invalid").SetUsername("synthetic").SetPasswordHash("test-only").SetBalance(5).SetStatus("active").Save(ctx)
	require.NoError(t, err)
	f.userID = u.ID
	f.services()
	f.order = f.createOrder(t)
	return f
}

func (f *easyPayPostgresFixture) createMerchant(t *testing.T) int64 {
	t.Helper()
	ctx := context.Background()
	cfg := service.NewPaymentConfigService(f.client, repository.NewSettingRepository(f.client), nil)
	inst, err := cfg.CreateProviderInstance(ctx, service.CreateProviderInstanceRequest{
		ProviderKey: payment.TypeEasyPay, Name: "V1 synthetic merchant", SupportedTypes: []string{payment.TypeAlipay},
		PaymentMode: "popup", Config: map[string]string{
			"apiBase": f.gatewayURL, "pid": v1Merchant, "pkey": v1Key,
			"notifyUrl": "https://main.example/api/v1/payment/webhook/easypay", "returnUrl": "https://main.example/payment/result",
		},
	})
	require.NoError(t, err)
	_, err = f.client.PaymentProviderInstance.UpdateOneID(inst.ID).SetEnabled(true).Save(ctx)
	require.NoError(t, err)
	return inst.ID
}

func (f *easyPayPostgresFixture) createOrder(t *testing.T) *service.CreateOrderResponse {
	t.Helper()
	o, err := f.svc.CreateOrder(context.Background(), service.CreateOrderRequest{UserID: f.userID, Amount: 100, PaymentType: payment.TypeAlipay, OrderType: payment.OrderTypeBalance, SrcHost: "main.example"})
	require.NoError(t, err)
	return o
}

func (f *easyPayPostgresFixture) webhookEvent(orderRef string, valid bool) *httptest.ResponseRecorder {
	q := url.Values{
		"pid": {v1Merchant}, "trade_no": {v1Trade}, "out_trade_no": {orderRef}, "type": {payment.TypeAlipay},
		"name": {"Synthetic checkout"}, "money": {"100.00"}, "trade_status": {"TRADE_SUCCESS"}, "gateway_trace": {"signed-test-value"},
	}
	fields := make([]string, 0, len(q))
	for field, vals := range q {
		fields = append(fields, field+"="+vals[0])
	}
	sort.Strings(fields)
	sig := md5.Sum([]byte(strings.Join(fields, "&") + v1Key))
	q.Set("sign", hex.EncodeToString(sig[:]))
	q.Set("sign_type", "MD5")
	if !valid {
		q.Set("gateway_trace", "modified-test-value")
	}
	w := httptest.NewRecorder()
	f.webhook.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/notify/easypay?"+q.Encode(), nil))
	return w
}

func TestEasyPayPostgresSignedLookupAndOneCredit(t *testing.T) {
	f := newEasyPayPostgresFixture(t)
	ctx := context.Background()
	order, err := f.client.PaymentOrder.Get(ctx, f.order.OrderID)
	require.NoError(t, err)
	require.Equal(t, http.StatusBadRequest, f.webhookEvent(order.OutTradeNo, false).Code)
	require.Zero(t, f.queries.Load())
	for _, mode := range []int32{0, 2, 3} {
		f.mode.Store(mode)
		before := f.queries.Load()
		require.GreaterOrEqual(t, f.webhookEvent(order.OutTradeNo, true).Code, 400)
		require.Equal(t, before+1, f.queries.Load())
		got, err := f.client.PaymentOrder.Get(ctx, order.ID)
		require.NoError(t, err)
		require.Equal(t, service.OrderStatusPending, got.Status)
		require.Empty(t, got.PaymentTradeNo)
		require.Equal(t, "5.00000000", f.balance(t))
	}
	// The persisted version remains authoritative after rotating and disabling the row.
	_, err = f.client.PaymentProviderInstance.UpdateOneID(f.instanceID).SetEnabled(false).SetConfig(`{"pid":"rotated"}`).Save(ctx)
	require.NoError(t, err)
	f.mode.Store(1)
	before := f.queries.Load()
	require.Equal(t, "success", f.webhookEvent(order.OutTradeNo, true).Body.String())
	require.Equal(t, before+1, f.queries.Load())

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = f.webhookEvent(order.OutTradeNo, true) }()
	}
	wg.Wait()
	require.Equal(t, before+1, f.queries.Load())
	f.assertSettled(t)
	r, err := proof.Load(ctx, f.client, order.ID)
	require.NoError(t, err)
	require.Equal(t, v1Trade, r.TradeID)
	require.Equal(t, payment.TypeEasyPay, r.ProviderKey)
}

func TestEasyPayPostgresReceiptRecoveryAndMerchantUniqueness(t *testing.T) {
	f := newEasyPayPostgresFixture(t)
	ctx := context.Background()
	f.mode.Store(1)
	order, err := f.client.PaymentOrder.Get(ctx, f.order.OrderID)
	require.NoError(t, err)
	_, err = f.db.Exec(`CREATE FUNCTION block_v1_test_credit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.balance>OLD.balance THEN RAISE EXCEPTION 'injected balance failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER block_v1_credit BEFORE UPDATE ON users FOR EACH ROW EXECUTE FUNCTION block_v1_test_credit();`)
	require.NoError(t, err)
	require.GreaterOrEqual(t, f.webhookEvent(order.OutTradeNo, true).Code, 400)
	require.Equal(t, "5.00000000", f.balance(t))
	_, err = proof.Load(ctx, f.client, order.ID)
	require.NoError(t, err, "authoritative proof precedes the credit attempt")
	_, err = f.db.Exec("DROP TRIGGER block_v1_credit ON users")
	require.NoError(t, err)
	f.mode.Store(3)
	before := f.queries.Load()
	f.restart(t)
	require.NoError(t, f.svc.RetryFulfillment(ctx, order.ID))
	require.Equal(t, before, f.queries.Load(), "local receipt retry must not need the gateway")
	f.assertSettled(t)

	// A distinct configured instance of the same merchant cannot claim the same trade.
	_, err = f.client.PaymentProviderInstance.UpdateOneID(f.instanceID).SetEnabled(false).Save(ctx)
	require.NoError(t, err)
	require.NotEqual(t, f.instanceID, f.createMerchant(t))
	second := f.createOrder(t)
	other, err := f.client.PaymentOrder.Get(ctx, second.OrderID)
	require.NoError(t, err)
	f.mode.Store(1)
	require.GreaterOrEqual(t, f.webhookEvent(other.OutTradeNo, true).Code, 400)
	require.Equal(t, "105.00000000", f.balance(t))
	other, err = f.client.PaymentOrder.Get(ctx, other.ID)
	require.NoError(t, err)
	require.Equal(t, service.OrderStatusPending, other.Status)
	require.Empty(t, other.PaymentTradeNo)
}
