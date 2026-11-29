package service

import (
	"context"
	"strings"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestPaymentMethodDisplayNamesNativeProviderLifecycle(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	svc := &PaymentConfigService{entClient: client}
	create := CreateProviderInstanceRequest{
		ProviderKey:    payment.TypeBEPusdt,
		Name:           "USDT provider",
		SupportedTypes: []string{payment.TypeUSDTArbitrum},
		Config: map[string]string{
			"apiBase":                      "https://gateway.example.test",
			"apiToken":                     "test-only",
			"notifyUrl":                    "https://merchant.example.test/notify",
			"returnUrl":                    "https://merchant.example.test/return",
			paymentMethodDisplayNamesField: `{"usdt_bsc":"BSC"}`,
		},
		Enabled: true,
	}
	_, err := svc.CreateProviderInstance(ctx, create)
	require.ErrorContains(t, err, "keys must be supported payment methods")

	create.Config[paymentMethodDisplayNamesField] = `{"usdt_arbitrum":"  USDT-Arbitrum  "}`
	instance, err := svc.CreateProviderInstance(ctx, create)
	require.NoError(t, err)
	require.False(t, instance.Enabled, "the native provider still starts disabled")

	response, err := svc.GetAvailableMethodLimits(ctx)
	require.NoError(t, err)
	require.Empty(t, response.Methods)

	enabled := true
	instance, err = svc.UpdateProviderInstance(ctx, instance.ID, UpdateProviderInstanceRequest{
		Enabled: &enabled,
		Config:  map[string]string{"returnUrl": "https://merchant.example.test/payment"},
	})
	require.NoError(t, err)
	readback, err := svc.ListProviderInstancesWithConfig(ctx)
	require.NoError(t, err)
	require.Len(t, readback, 1)
	require.Equal(t, create.Config[paymentMethodDisplayNamesField], readback[0].Config[paymentMethodDisplayNamesField])
	require.NotContains(t, readback[0].Config, "apiToken")

	response, err = svc.GetAvailableMethodLimits(ctx)
	require.NoError(t, err)
	require.Len(t, response.Methods, 1)
	method, ok := response.Methods[payment.TypeUSDTArbitrum]
	require.True(t, ok)
	require.Equal(t, payment.TypeUSDTArbitrum, method.PaymentType)
	require.Equal(t, "USDT-Arbitrum", method.DisplayName)

	_, err = svc.UpdateProviderInstance(ctx, instance.ID, UpdateProviderInstanceRequest{
		Config: map[string]string{paymentMethodDisplayNamesField: `{"usdt_bsc":"BSC"}`},
	})
	require.ErrorContains(t, err, "keys must be supported payment methods")

	_, err = svc.UpdateProviderInstance(ctx, instance.ID, UpdateProviderInstanceRequest{
		Config: map[string]string{paymentMethodDisplayNamesField: `{}`},
	})
	require.NoError(t, err)
	response, err = svc.GetAvailableMethodLimits(ctx)
	require.NoError(t, err)
	require.Len(t, response.Methods, 1)
	require.Equal(t, payment.TypeUSDTArbitrum, response.Methods[payment.TypeUSDTArbitrum].PaymentType)
	require.Empty(t, response.Methods[payment.TypeUSDTArbitrum].DisplayName)
}

func TestPaymentMethodDisplayNamesValidation(t *testing.T) {
	for _, tc := range []struct {
		name, raw, provider, supported, wantErr string
	}{
		{"empty string", "", payment.TypeStripe, "card", "JSON object"},
		{"top-level null", `null`, payment.TypeStripe, "card", "JSON object"},
		{"array", `[]`, payment.TypeStripe, "card", "JSON object"},
		{"null label", `{"stripe":null}`, payment.TypeStripe, "card", "string values"},
		{"number label", `{"stripe":5}`, payment.TypeStripe, "card", "string values"},
		{"Stripe sub-method", `{"card":"Cards"}`, payment.TypeStripe, "card", "keys must be supported"},
		{"Stripe aggregate", `{"stripe":"Cards"}`, payment.TypeStripe, "card", ""},
		{"too many runes", `{"stripe":"` + strings.Repeat("名", 61) + `"}`, payment.TypeStripe, "card", "at most 60 characters"},
		{"maximum runes", `{"stripe":"` + strings.Repeat("名", 60) + `"}`, payment.TypeStripe, "card", ""},
		{"empty object", `{}`, payment.TypeBEPusdt, "usdt_bsc", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validatePaymentMethodDisplayNames(map[string]string{paymentMethodDisplayNamesField: tc.raw}, tc.provider, tc.supported)
			if tc.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantErr)
			}
		})
	}
}

func TestPaymentMethodDisplayNamesAggregateWithStablePrecedence(t *testing.T) {
	svc := &PaymentConfigService{}
	const method = "test_method"
	legacy, err := svc.encryptConfig(map[string]string{"customMethods": `[{"type":"test_method","displayName":"Legacy"}]`})
	require.NoError(t, err)
	instance := func(id int64, priority int, label string) *dbent.PaymentProviderInstance {
		cfg, err := svc.encryptConfig(map[string]string{paymentMethodDisplayNamesField: `{"test_method":"` + label + `"}`})
		require.NoError(t, err)
		return &dbent.PaymentProviderInstance{
			ID: id, SortOrder: priority, ProviderKey: payment.TypeEasyPay, SupportedTypes: method, Config: cfg,
		}
	}
	fallback := &dbent.PaymentProviderInstance{ID: 1, ProviderKey: payment.TypeEasyPay, SupportedTypes: method, Config: legacy}
	laterID := instance(4, 2, "Later ID")
	laterOrder := instance(2, 3, "Later order")
	winner := instance(3, 2, "Earlier")
	unsupported := instance(5, 1, "Unsupported")
	unsupported.SupportedTypes = "different_method"

	instances := []*dbent.PaymentProviderInstance{laterID, unsupported, fallback, laterOrder, winner}
	originalOrder := append([]*dbent.PaymentProviderInstance(nil), instances...)
	require.Equal(t, "Earlier", svc.pcAggregateMethodDisplayName(method, instances))
	require.Equal(t, originalOrder, instances)
	require.Equal(t, "Legacy", svc.pcAggregateMethodDisplayName(method, []*dbent.PaymentProviderInstance{unsupported, fallback}))
}
