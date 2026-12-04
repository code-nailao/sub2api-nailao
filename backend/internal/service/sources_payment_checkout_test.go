//go:build unit

package service

import (
	"context"
	"strconv"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func rechargeCheckoutFixture(t *testing.T, client *dbent.Client) (*PaymentService, CreateOrderRequest, *User, *payment.InstanceSelection) {
	t.Helper()
	ctx := context.Background()
	for key, value := range map[string]string{SettingPaymentEnabled: "true", SettingBalanceRechargeMult: "1", SettingRechargeFeeRate: "1.5"} {
		_, err := client.Setting.Create().SetKey(key).SetValue(value).Save(ctx)
		require.NoError(t, err)
	}
	u, err := client.User.Create().SetEmail("checkout@example.com").SetPasswordHash("test-only").Save(ctx)
	require.NoError(t, err)
	i, err := client.PaymentProviderInstance.Create().SetName("checkout fixture").SetProviderKey("alipay").SetConfig(`{}`).SetSupportedTypes("alipay").SetEnabled(true).Save(ctx)
	require.NoError(t, err)
	svc := &PaymentService{entClient: client, configService: NewPaymentConfigService(client, &rechargeTransactionSettings{client: client}, nil)}
	cfg, err := svc.configService.GetPaymentConfig(ctx)
	require.NoError(t, err)
	q, err := QuoteRechargePricing(cfg, 100, "alipay", "CNY", []string{"alipay"})
	require.NoError(t, err)
	req := CreateOrderRequest{UserID: u.ID, Amount: 100, OrderType: "balance", PaymentType: "alipay", ClientIP: "127.0.0.1", SrcHost: "app.example.com", rechargePricing: q}
	sel := &payment.InstanceSelection{InstanceID: strconv.FormatInt(i.ID, 10), ProviderKey: "alipay", SupportedTypes: "alipay", Config: map[string]string{}}
	return svc, req, &User{ID: u.ID, Email: u.Email, Username: u.Username}, sel
}

func TestRechargeCheckoutUsesFinalPayableForDailyLimit(t *testing.T) {
	svc, req, user, sel := rechargeCheckoutFixture(t, newPaymentConfigServiceTestClient(t))
	_, err := svc.entClient.Setting.Create().SetKey(SettingDailyRechargeLimit).SetValue("101").Save(context.Background())
	require.NoError(t, err)
	order, err := svc.createOrderInTx(context.Background(), req, user, nil, &PaymentConfig{}, 100, 100, 1.5, 101.5, 0, sel)
	require.Error(t, err)
	require.Nil(t, order)
	count, err := svc.entClient.PaymentOrder.Query().Count(context.Background())
	require.NoError(t, err)
	require.Zero(t, count)
}

func TestRechargeCapacityDayBoundaryMatchesLoadBalancer(t *testing.T) {
	zone := time.FixedZone("test-east", 8*60*60)
	now := time.Date(2030, 4, 2, 0, 30, 0, 0, zone)
	start := payment.DailyUsageStart(now)
	require.Equal(t, time.Date(2030, 4, 1, 16, 0, 0, 0, time.UTC), start.UTC())
	require.True(t, now.After(start))
	require.Equal(t, zone, start.Location())
}
