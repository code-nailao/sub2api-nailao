//go:build integration

package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	servermiddleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v85"
	"github.com/stripe/stripe-go/v85/webhook"
)

func TestProviderPausePostgresAPIAndOriginalPayment(t *testing.T) {
	f := newEasyPayPostgresFixture(t)
	ctx := context.Background()
	userRepo := repository.NewUserRepository(f.client, f.db)
	config := service.NewPaymentConfigService(f.client, repository.NewSettingRepository(f.client), nil)
	svc := service.NewPaymentService(f.client, payment.NewRegistry(), payment.NewDefaultLoadBalancer(f.client, nil), nil, nil,
		config, userRepo, repository.NewGroupRepository(f.client, f.db), nil)
	group, err := f.client.Group.Create().SetName("synthetic subscription").SetStatus(service.StatusActive).
		SetSubscriptionType(service.SubscriptionTypeSubscription).Save(ctx)
	require.NoError(t, err)
	plan, err := config.CreatePlan(ctx, service.CreatePlanRequest{
		GroupID: group.ID, Name: "synthetic subscription", Price: 100, Currency: "CNY", ValidityDays: 1, ValidityUnit: "day", ForSale: true,
	})
	require.NoError(t, err)

	before, err := f.client.PaymentProviderInstance.Get(ctx, f.instanceID)
	require.NoError(t, err)
	order, err := f.client.PaymentOrder.Get(ctx, f.order.OrderID)
	require.NoError(t, err)
	api := handler.NewPaymentHandler(svc, config)
	adminAPI := admin.NewPaymentHandler(svc, config)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(servermiddleware.ContextKeyUser), servermiddleware.AuthSubject{UserID: f.userID})
	})
	router.PUT("/admin/payment/providers/:id", adminAPI.UpdateProvider)
	router.DELETE("/admin/payment/providers/:id", adminAPI.DeleteProvider)
	router.GET("/payment/checkout-info", api.GetCheckoutInfo)
	router.POST("/payment/recharge-quote", api.GetRechargeQuote)
	router.POST("/payment/orders", api.CreateOrder)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, req)
		return w
	}
	providerPath := "/admin/payment/providers/" + strconv.FormatInt(f.instanceID, 10)
	balanceRequest := `{"payment_type":"alipay","order_type":"balance","amount":100}`
	subscriptionRequest := fmt.Sprintf(`{"payment_type":"alipay","order_type":"subscription","plan_id":%d}`, plan.ID)

	w := request(http.MethodPut, providerPath, `{"enabled":false,"config":{"pkey":"replacement-fixture"}}`)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	stillEnabled, err := f.client.PaymentProviderInstance.Get(ctx, f.instanceID)
	require.NoError(t, err)
	require.True(t, stillEnabled.Enabled)
	w = request(http.MethodPut, providerPath, `{"enabled":false}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	paused, err := f.client.PaymentProviderInstance.Get(ctx, f.instanceID)
	require.NoError(t, err)
	require.False(t, paused.Enabled)
	require.Equal(t, before.Config, paused.Config)
	require.Equal(t, before.SupportedTypes, paused.SupportedTypes)
	unchanged, err := f.client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, order.Status, unchanged.Status)
	require.Equal(t, order.ProviderSnapshot, unchanged.ProviderSnapshot)

	checkout := request(http.MethodGet, "/payment/checkout-info", "")
	require.Equal(t, http.StatusOK, checkout.Code, checkout.Body.String())
	require.Contains(t, checkout.Body.String(), `"methods":{}`)
	for _, input := range []string{balanceRequest, subscriptionRequest} {
		w := request(http.MethodPost, "/payment/orders", input)
		require.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "PAYMENT_GATEWAY_ERROR")
	}
	w = request(http.MethodPost, "/payment/recharge-quote", `{"payment_type":"alipay","amount":100}`)
	require.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
	count, err := f.client.PaymentOrder.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	require.Zero(t, f.queries.Load())

	w = request(http.MethodPut, providerPath, `{"config":{"pkey":"replacement-fixture"}}`)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	w = request(http.MethodPut, providerPath, `{"supported_types":[]}`)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	w = request(http.MethodDelete, providerPath, "")
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())

	// Failed verification must not finish this order or reopen checkout. Once
	// the original gateway responds authoritatively, concurrent callbacks still
	// complete the old order once while the provider remains paused.
	f.mode.Store(3)
	require.GreaterOrEqual(t, f.webhookEvent(order.OutTradeNo, true).Code, 400)
	require.Equal(t, "5.00000000", f.balance(t))
	f.mode.Store(1)
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() { _ = f.webhookEvent(order.OutTradeNo, true) })
	}
	wg.Wait()
	require.Equal(t, "success", f.webhookEvent(order.OutTradeNo, true).Body.String())
	f.assertSettled(t)

	w = request(http.MethodPut, providerPath, `{"enabled":true}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	checkout = request(http.MethodGet, "/payment/checkout-info", "")
	require.Equal(t, http.StatusOK, checkout.Code, checkout.Body.String())
	require.Contains(t, checkout.Body.String(), `"alipay":{"payment_type":"alipay"`)
	w = request(http.MethodPost, "/payment/orders", balanceRequest)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	count, err = f.client.PaymentOrder.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, count)
	f.assertSettled(t)
}

func TestProviderPausePostgresStripeOrderUsesOriginalMerchant(t *testing.T) {
	f := newPaymentPostgresFixture(t)
	ctx := context.Background()
	cfg := service.NewPaymentConfigService(f.client, repository.NewSettingRepository(f.client), nil)
	svc := service.NewPaymentService(f.client, payment.NewRegistry(), payment.NewDefaultLoadBalancer(f.client, nil), nil, nil, cfg, nil, nil, nil)
	const oldSigner = "original-fixture-webhook"
	const newSigner = "other-fixture-webhook"
	addMerchant := func(name, key, signer string) int64 {
		t.Helper()
		inst, err := cfg.CreateProviderInstance(ctx, service.CreateProviderInstanceRequest{
			Name: name, ProviderKey: payment.TypeStripe, Enabled: true, SupportedTypes: []string{"card"},
			Config: map[string]string{"secretKey": "server-only-fixture", "publishableKey": key, "webhookSecret": signer},
		})
		require.NoError(t, err)
		return inst.ID
	}
	oldMerchant := addMerchant("original fixture", "pk_test_original", oldSigner)
	otherMerchant := addMerchant("other fixture", "pk_test_other", newSigner)
	u, err := f.client.User.Create().SetEmail("stripe@example.test").SetPasswordHash("test-only").Save(ctx)
	require.NoError(t, err)
	const externalOrder = "fixture_stripe_order"
	const tradeID = "fixture_payment_intent"
	oldMerchantRef := strconv.FormatInt(oldMerchant, 10)
	snapshot := map[string]any{
		"schema_version": 2, "provider_key": payment.TypeStripe, "provider_instance_id": oldMerchantRef, "stripe_publishable_key": "pk_test_at_acceptance",
	}
	order, err := f.client.PaymentOrder.Create().SetUserID(u.ID).SetUserEmail(u.Email).SetUserName(u.Username).
		SetAmount(100).SetPayAmount(100).SetRechargeCode("fixture-stripe-recharge").SetOutTradeNo(externalOrder).
		SetPaymentType(payment.TypeStripe).SetPaymentTradeNo(tradeID).SetProviderInstanceID(oldMerchantRef).SetProviderKey(payment.TypeStripe).
		SetOrderType(payment.OrderTypeBalance).SetStatus(service.OrderStatusPending).SetProviderSnapshot(snapshot).
		SetExpiresAt(time.Now().Add(time.Minute)).SetClientIP("127.0.0.1").SetSrcHost("main.example").Save(ctx)
	require.NoError(t, err)
	pause := false
	_, err = cfg.UpdateProviderInstance(ctx, oldMerchant, service.UpdateProviderInstanceRequest{Enabled: &pause})
	require.NoError(t, err)
	_, err = cfg.UpdateProviderInstance(ctx, oldMerchant, service.UpdateProviderInstanceRequest{Config: map[string]string{"publishableKey": "pk_test_replaced"}})
	require.Error(t, err, "do not replace an old order's merchant config while payment is pending")
	current, err := cfg.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, "pk_test_other", current.StripePublishableKey)

	r := gin.New()
	api := handler.NewPaymentHandler(svc, cfg)
	r.GET("/orders/:id", func(c *gin.Context) {
		c.Set(string(servermiddleware.ContextKeyUser), servermiddleware.AuthSubject{UserID: u.ID})
		api.GetOrder(c)
	})
	orderAPI := func() string {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/orders/%d", order.ID), nil))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "server-only-fixture")
		require.NotContains(t, w.Body.String(), "pk_test_other")
		return w.Body.String()
	}
	require.Contains(t, orderAPI(), `"stripe_publishable_key":"pk_test_at_acceptance"`)
	delete(snapshot, "stripe_publishable_key")
	_, err = f.client.PaymentOrder.UpdateOneID(order.ID).SetProviderSnapshot(snapshot).Save(ctx)
	require.NoError(t, err)
	require.Contains(t, orderAPI(), `"stripe_publishable_key":"pk_test_original"`)
	_, err = f.client.PaymentOrder.UpdateOneID(order.ID).SetProviderInstanceID(strconv.FormatInt(otherMerchant, 10)).Save(ctx)
	require.NoError(t, err)
	require.NotContains(t, orderAPI(), "stripe_publishable_key")
	_, err = f.client.PaymentOrder.UpdateOneID(order.ID).SetProviderInstanceID(oldMerchantRef).Save(ctx)
	require.NoError(t, err)

	// Stripe put the order ID in metadata, and only the original merchant can
	// validate a signed notification for it after new checkouts are stopped.
	providers, err := svc.GetWebhookProviders(ctx, payment.TypeStripe, externalOrder)
	require.NoError(t, err)
	require.Len(t, providers, 1)
	body, err := json.Marshal(map[string]any{
		"object": "event", "type": "payment_intent.succeeded", "api_version": stripe.APIVersion,
		"data": map[string]any{"object": map[string]any{"id": tradeID, "amount": 10000, "currency": "cny", "metadata": map[string]string{"orderId": externalOrder}}},
	})
	require.NoError(t, err)
	verify := func(signer string) (*payment.PaymentNotification, error) {
		signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: body, Secret: signer})
		return providers[0].VerifyNotification(ctx, string(body), map[string]string{"stripe-signature": signed.Header})
	}
	_, err = verify(newSigner)
	require.Error(t, err)
	n, err := verify(oldSigner)
	require.NoError(t, err)
	require.Equal(t, externalOrder, n.OrderID)
}
