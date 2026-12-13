//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestBillingMenuOrderPublic(t *testing.T) {
	ctx := context.Background()
	for raw, expected := range map[string][]string{
		"":                             {"purchase", "vouchers", "redeem", "orders"},
		"redeem,orders,ignored,redeem": {"redeem", "orders", "purchase", "vouchers"},
	} {
		repo := &settingPublicRepoStub{values: map[string]string{SettingKeyBillingMenuOrder: raw}}
		svc := NewSettingService(repo, &config.Config{})
		settings, err := svc.GetPublicSettings(ctx)
		require.NoError(t, err)
		require.Equal(t, expected, settings.BillingMenuOrder)
		payload, err := svc.GetPublicSettingsForInjection(ctx)
		require.NoError(t, err)
		require.Equal(t, expected, payload.(*PublicSettingsInjectionPayload).BillingMenuOrder)
	}
}
