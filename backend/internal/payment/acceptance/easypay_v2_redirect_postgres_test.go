//go:build integration

package acceptance

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/payment/proof"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// Compute the fixture's signature independently of the provider implementation.
func v2RedirectTestDigest(form url.Values) [32]byte {
	parts := make([]string, 0, len(form))
	for key := range form {
		if value := form.Get(key); key != "sign" && key != "sign_type" && strings.TrimSpace(value) != "" {
			parts = append(parts, key+"="+value)
		}
	}
	sort.Strings(parts)
	return sha256.Sum256([]byte(strings.Join(parts, "&")))
}

func v2RedirectTestVerify(form url.Values, merchant *rsa.PublicKey) bool {
	if form.Get("sign_type") != "RSA" {
		return false
	}
	for _, values := range form {
		if len(values) != 1 {
			return false
		}
	}
	timestamp, err := strconv.ParseInt(form.Get("timestamp"), 10, 64)
	if err != nil || time.Since(time.Unix(timestamp, 0)).Abs() > 5*time.Minute {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(form.Get("sign"))
	if err != nil {
		return false
	}
	digest := v2RedirectTestDigest(form)
	return rsa.VerifyPKCS1v15(merchant, crypto.SHA256, digest[:], sig) == nil
}

func TestEasyPayV2PostgresHostedRedirectRequiresVerifiedOriginalQuery(t *testing.T) {
	const (
		merchantID  = "1001"
		tradeID     = "synthetic-v2-redirect-trade"
		frozenMoney = "101.50"
		notifyURL   = "https://main.example/api/v1/payment/webhook/easypay"
		returnURL   = "https://main.example/payment/result"
	)
	ctx := context.Background()
	f := newPaymentPostgresFixture(t)
	merchant, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	platform, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	platformDER, err := x509.MarshalPKIXPublicKey(&platform.PublicKey)
	require.NoError(t, err)

	const (
		unpaid int32 = iota
		invalidSignature
		wrongAmount
		paid
	)
	var requests atomic.Int32
	var mode atomic.Int32
	var orderRef atomic.Pointer[string]
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		ref := orderRef.Load()
		if req.Method != http.MethodPost || req.URL.Path != "/api/pay/query" || req.URL.RawQuery != "" ||
			req.ParseForm() != nil || ref == nil || len(req.PostForm) != 5 || req.PostForm.Get("pid") != merchantID ||
			req.PostForm.Get("out_trade_no") != *ref || !v2RedirectTestVerify(req.PostForm, &merchant.PublicKey) {
			t.Error("expected only a signed V2 query for the original merchant order")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fields := url.Values{
			"code": {"0"}, "pid": {merchantID}, "out_trade_no": {*ref}, "trade_no": {tradeID},
			"type": {payment.TypeAlipay}, "status": {"1"}, "money": {frozenMoney},
			"sign_type": {"RSA"}, "timestamp": {strconv.FormatInt(time.Now().Unix(), 10)},
		}
		signer := platform
		switch mode.Load() {
		case unpaid:
			fields.Set("status", "0")
		case invalidSignature:
			signer = merchant
		case wrongAmount:
			fields.Set("money", "101.49")
		}
		digest := v2RedirectTestDigest(fields)
		sig, err := rsa.SignPKCS1v15(nil, signer, crypto.SHA256, digest[:])
		if err != nil {
			t.Error("cannot sign synthetic query response")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		fields.Set("sign", base64.StdEncoding.EncodeToString(sig))
		body := make(map[string]string, len(fields))
		for key := range fields {
			body[key] = fields.Get(key)
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(gateway.Close)

	settings := repository.NewSettingRepository(f.client)
	require.NoError(t, settings.SetMultiple(ctx, map[string]string{
		service.SettingPaymentEnabled: "true", service.SettingEnabledPaymentTypes: `["alipay"]`,
		service.SettingOrderTimeoutMinutes: "10", service.SettingMaxPendingOrders: "10",
		service.SettingBalanceRechargeMult: "1", service.SettingMinRechargeAmount: "1",
		service.SettingRechargeFeeRate: "1.5",
	}))
	cfg := service.NewPaymentConfigService(f.client, settings, nil)
	_, err = cfg.CreateProviderInstance(ctx, service.CreateProviderInstanceRequest{
		ProviderKey: payment.TypeEasyPay, Name: "Synthetic hosted checkout", SupportedTypes: []string{payment.TypeAlipay},
		Enabled: true, PaymentMode: "redirect", Config: map[string]string{
			"apiVersion": "v2", "pid": merchantID, "apiBase": gateway.URL,
			"merchantPrivateKey": base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(merchant)),
			"platformPublicKey":  base64.StdEncoding.EncodeToString(platformDER),
			"notifyUrl":          notifyURL, "returnUrl": returnURL,
		},
	})
	require.NoError(t, err)
	user, err := f.client.User.Create().SetEmail("v2-redirect@test.invalid").SetUsername("synthetic").
		SetPasswordHash("test-only").SetBalance(5).SetStatus("active").Save(ctx)
	require.NoError(t, err)
	f.userID = user.ID
	f.services()
	f.order, err = f.svc.CreateOrder(ctx, service.CreateOrderRequest{
		UserID: user.ID, Amount: 100, PaymentType: payment.TypeAlipay, OrderType: payment.OrderTypeBalance,
		SrcHost: "main.example", ClientIP: "192.0.2.10",
	})
	require.NoError(t, err)
	require.Equal(t, "redirect", f.order.PaymentMode)
	require.False(t, f.order.VerificationPending)
	require.Empty(t, f.order.QRCode)
	require.Zero(t, requests.Load(), "creating a local order only prepares a browser submission")

	order, err := f.client.PaymentOrder.Get(ctx, f.order.OrderID)
	require.NoError(t, err)
	require.NotEmpty(t, order.OutTradeNo)
	require.Equal(t, f.order.OutTradeNo, order.OutTradeNo)
	require.Equal(t, service.OrderStatusPending, order.Status)
	require.Equal(t, 101.50, order.PayAmount)
	require.Empty(t, order.PaymentTradeNo)
	orderRef.Store(&order.OutTradeNo)
	checkout, err := url.Parse(f.order.PayURL)
	require.NoError(t, err)
	require.Equal(t, gateway.URL+"/api/pay/submit", checkout.Scheme+"://"+checkout.Host+checkout.Path)
	form, err := url.ParseQuery(checkout.RawQuery)
	require.NoError(t, err)
	require.True(t, v2RedirectTestVerify(form, &merchant.PublicKey))
	require.Equal(t, merchantID, form.Get("pid"))
	require.Equal(t, order.OutTradeNo, form.Get("out_trade_no"))
	require.Equal(t, payment.TypeAlipay, form.Get("type"))
	require.Equal(t, frozenMoney, form.Get("money"))
	require.Equal(t, "0", form.Get("fee_mode"))
	require.Equal(t, notifyURL, form.Get("notify_url"))
	require.NotContains(t, form, "clientip")

	assertUncredited := func(t *testing.T) {
		t.Helper()
		stored, err := f.client.PaymentOrder.Get(ctx, order.ID)
		require.NoError(t, err)
		require.Equal(t, service.OrderStatusPending, stored.Status)
		require.Empty(t, stored.PaymentTradeNo)
		require.Equal(t, "5.00000000", f.balance(t))
		_, err = proof.Load(ctx, f.client, order.ID)
		require.ErrorIs(t, err, sql.ErrNoRows)
	}
	assertUncredited(t)
	for _, tc := range []struct {
		name string
		mode int32
	}{
		{"unpaid", unpaid}, {"invalid platform signature", invalidSignature}, {"wrong amount", wrongAmount},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := requests.Load()
			mode.Store(tc.mode)
			got, err := f.svc.VerifyOrderByOutTradeNo(ctx, order.OutTradeNo, user.ID)
			require.NoError(t, err)
			require.Equal(t, before+1, requests.Load())
			require.Equal(t, service.OrderStatusPending, got.Status)
			assertUncredited(t)
		})
	}

	mode.Store(paid)
	before := requests.Load()
	confirmed, err := f.svc.VerifyOrderByOutTradeNo(ctx, order.OutTradeNo, user.ID)
	require.NoError(t, err)
	require.Equal(t, before+1, requests.Load())
	require.Equal(t, service.OrderStatusCompleted, confirmed.Status)
	require.Equal(t, tradeID, confirmed.PaymentTradeNo)
	receipt, err := proof.Load(ctx, f.client, order.ID)
	require.NoError(t, err)
	require.Equal(t, tradeID, receipt.TradeID)
	require.Equal(t, "101.5", receipt.Amount)
	require.Equal(t, payment.TypeEasyPay, receipt.ProviderKey)
	f.assertSettled(t)

	_, err = f.svc.VerifyOrderByOutTradeNo(ctx, order.OutTradeNo, user.ID)
	require.NoError(t, err)
	require.Equal(t, before+1, requests.Load(), "a completed order must not make another payment query")
	f.assertSettled(t)
}
