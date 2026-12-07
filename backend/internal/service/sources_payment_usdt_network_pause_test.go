package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestUSDTNetworkPauseDoesNotReinterpretLegacySettings(t *testing.T) {
	ctx := context.Background()
	repo := &paymentConfigSettingRepoStub{values: map[string]string{
		SettingEnabledPaymentTypes: "alipay,usdt_bsc",
	}}
	svc := NewPaymentConfigService(newPaymentConfigServiceTestClient(t), repo, nil)
	_, err := svc.entClient.PaymentProviderInstance.Create().SetName("fixture").
		SetProviderKey(payment.TypeBEPusdt).SetEnabled(true).SetConfig("{}").
		SetSupportedTypes("usdt_bsc,usdt_arbitrum,usdt_tron").Save(ctx)
	require.NoError(t, err)
	_, err = svc.entClient.PaymentProviderInstance.Create().SetName("legacy fixture").
		SetProviderKey(payment.TypeEasyPay).SetEnabled(true).SetConfig("{}").
		SetSupportedTypes("usdt_trc20,ldc").Save(ctx)
	require.NoError(t, err)

	getMethods := func() *MethodLimitsResponse {
		limits, err := svc.GetAvailableMethodLimits(ctx)
		require.NoError(t, err)
		return limits
	}
	require.Contains(t, getMethods().Methods, "usdt_arbitrum", "legacy display list never restricted checkout")
	require.NoError(t, svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{
		PausedUSDTNetworks: []string{"usdt_bsc", "usdt-trc20", "usdt_tron"},
	}))
	limits := getMethods()
	require.NotContains(t, limits.Methods, "usdt_bsc")
	require.NotContains(t, limits.Methods, "usdt_tron")
	require.NotContains(t, limits.Methods, "usdt_trc20")
	require.Contains(t, limits.Methods, "usdt_arbitrum")
	require.Contains(t, limits.Methods, "ldc")
	typedLimits, err := svc.GetMethodLimits(ctx, []string{"usdt_bsc", "usdt_arbitrum", "usdt_trc20"})
	require.NoError(t, err)
	require.Len(t, typedLimits, 1)
	require.Equal(t, "usdt_arbitrum", typedLimits[0].PaymentType)

	cfg, err := svc.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"usdt_bsc", "usdt_tron"}, cfg.PausedUSDTNetworks)
	require.Equal(t, []string{"alipay", "usdt_bsc"}, cfg.EnabledTypes)

	// Saving older settings clients or a different form leaves the pause in place.
	require.NoError(t, svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{EnabledTypes: []string{}}))
	require.NotContains(t, getMethods().Methods, "usdt_bsc")
	err = svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{PausedUSDTNetworks: []string{"alipay"}})
	require.Equal(t, "INVALID_USDT_NETWORK", infraerrors.Reason(err))
	require.NotContains(t, getMethods().Methods, "usdt_bsc")

	require.NoError(t, svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{PausedUSDTNetworks: []string{}}))
	require.Contains(t, getMethods().Methods, "usdt_bsc")
	require.Contains(t, getMethods().Methods, "usdt_trc20")
}
