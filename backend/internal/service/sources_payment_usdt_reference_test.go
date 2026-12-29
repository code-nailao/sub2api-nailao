//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestUSDTReferenceUsesOnlyUnambiguousActiveMethods(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	repo := &paymentConfigSettingRepoStub{values: map[string]string{
		SettingPaymentEnabled: "true", SettingOrderTimeoutMinutes: "17",
	}}
	svc := &PaymentService{configService: NewPaymentConfigService(client, repo, nil)}
	add := func(name, key, methods, cfg string, enabled bool) {
		_, err := client.PaymentProviderInstance.Create().SetName(name).SetProviderKey(key).
			SetSupportedTypes(methods).SetConfig(cfg).SetEnabled(enabled).Save(ctx)
		require.NoError(t, err)
	}
	const native = `{"rateSource":"binance_reference","apiToken":"fixture-private"}`
	add("native", payment.TypeBEPusdt, "usdt_bsc,usdt_arbitrum,usdt_tron,usdt_polygon", native, true)
	add("disabled", payment.TypeBEPusdt, "usdt_bsc", "{}", false)
	add("gateway", payment.TypeBEPusdt, "usdt_ethereum,usdt_tron", "{}", true)
	add("other", payment.TypeEasyPay, "usdt_polygon", native, true)
	var calls atomic.Int32
	fetch := func(context.Context) (string, string, error) {
		calls.Add(1)
		return "7.12345678", "https://example.invalid/reference", nil
	}
	unavailable := func(method string) {
		ref, err := svc.usdtReference(ctx, method, fetch)
		require.NoError(t, err)
		require.Nil(t, ref)
	}
	for _, m := range []string{"alipay", "usdt_tron", "usdt_ethereum", "usdt_polygon", "usdt_other"} {
		unavailable(m)
	}
	repo.values[SettingPausedUSDTNetworks] = "usdt-bep20"
	unavailable("usdt_bsc")
	delete(repo.values, SettingPausedUSDTNetworks)
	repo.values[SettingBalancePayDisabled] = "true"
	unavailable("usdt_bsc")
	delete(repo.values, SettingBalancePayDisabled)
	require.Zero(t, calls.Load())
	ref, err := svc.usdtReference(ctx, "usdt_bsc", fetch)
	require.NoError(t, err)
	require.NotNil(t, ref)
	require.Equal(t, "7.12345678", ref.Rate)
	require.Equal(t, payment.BEPusdtRateBinance, ref.Source)
	require.Equal(t, "https://example.invalid/reference", ref.SourceURL)
	require.Equal(t, 17, ref.OrderTimeoutMinutes)
	require.Empty(t, ref.TransferNotice)
	require.Positive(t, ref.RefreshAfterMS)
	require.LessOrEqual(t, ref.RefreshAfterMS, usdtPreviewLifetime.Milliseconds())
	raw, err := json.Marshal(ref)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "fixture-private")
	notice := "Pay in {minutes} minutes"
	timeout := 23
	require.NoError(t, svc.configService.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{
		USDTTransferNotice: &notice, OrderTimeoutMin: &timeout,
	}))
	other, err := svc.usdtReference(ctx, "usdt_arbitrum", fetch)
	require.NoError(t, err)
	require.NotNil(t, other)
	require.Equal(t, "usdt_arbitrum", other.PaymentType)
	require.Equal(t, 23, other.OrderTimeoutMinutes)
	require.Equal(t, notice, other.TransferNotice)
	require.Equal(t, ref.FetchedAt, other.FetchedAt)
	// Even with a warm sample, a new gateway candidate must suppress the reference.
	add("new", payment.TypeBEPusdt, "usdt_bsc", "{}", true)
	unavailable("usdt_bsc")
	require.Equal(t, int32(1), calls.Load())
	count, err := client.PaymentOrder.Query().Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
}

func TestUSDTTransferNoticePartialUpdate(t *testing.T) {
	ctx := context.Background()
	repo := &paymentConfigSettingRepoStub{values: map[string]string{SettingOrderTimeoutMinutes: "17"}}
	cfg := NewPaymentConfigService(nil, repo, nil)
	save := func(text string) error {
		return cfg.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{USDTTransferNotice: &text})
	}
	require.NoError(t, save("  Use the exact quantity.  "))
	require.Equal(t, map[string]string{SettingUSDTTransferNotice: "Use the exact quantity."}, repo.updates)
	require.NoError(t, cfg.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{}))
	require.NotContains(t, repo.updates, SettingUSDTTransferNotice)
	for _, invalid := range []string{"{minute}", "{{minutes}}", "line\nbreak", strings.Repeat("字", 201)} {
		require.Error(t, save(invalid))
	}
	require.Equal(t, "Use the exact quantity.", repo.values[SettingUSDTTransferNotice])
	require.NoError(t, save("  "))
	require.Equal(t, "", repo.values[SettingUSDTTransferNotice])
	require.Equal(t, "17", repo.values[SettingOrderTimeoutMinutes])
}

func TestUSDTReferenceCacheExpiryAndFailure(t *testing.T) {
	var cache usdtReferenceCache
	var calls atomic.Int32
	fetch := func(context.Context) (string, string, error) {
		if calls.Add(1) == 2 {
			return "", "", errors.New("unavailable")
		}
		return "7", "https://example.invalid/reference", nil
	}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := cache.read(context.Background(), fetch)
			if err != nil || r.rate != "7" {
				t.Error("missing shared observation")
			}
		}()
	}
	wg.Wait()
	require.Equal(t, int32(1), calls.Load())
	cache.retryAt = time.Now().Add(-time.Second)
	for i := 0; i < 2; i++ {
		r, err := cache.read(context.Background(), fetch)
		require.NoError(t, err)
		require.Empty(t, r, "a failed refresh cannot present the expired observation")
	}
	require.Equal(t, int32(2), calls.Load())
	cache.retryAt = time.Now().Add(-time.Second)
	r, err := cache.read(context.Background(), fetch)
	require.NoError(t, err)
	require.Equal(t, "7", r.rate)
	require.Equal(t, int32(3), calls.Load())
}

func TestUSDTReferenceCanceledViewerDoesNotPoisonCache(t *testing.T) {
	var cache usdtReferenceCache
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	fetch := func(inner context.Context) (string, string, error) {
		close(started)
		<-release
		return "7", "https://example.invalid/reference", inner.Err()
	}
	done := make(chan error, 1)
	go func() {
		_, err := cache.read(ctx, fetch)
		done <- err
	}()
	<-started
	cancel()
	err := <-done
	close(release)
	require.ErrorIs(t, err, context.Canceled)
	r, err := cache.read(context.Background(), fetch)
	require.NoError(t, err)
	require.Equal(t, "7", r.rate)
}
