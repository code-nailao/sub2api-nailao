//go:build unit

package service

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestSupportModeDefaultsAndLegacyUpdates(t *testing.T) {
	for raw, want := range map[string]string{
		"": "enabled", "unknown": "enabled", "enabled": "enabled",
		"paused": "paused", " disabled ": "disabled",
	} {
		require.Equal(t, want, ParseSupportMode(raw), "stored %q", raw)
	}

	ctx := t.Context()
	repo := &forwardedIPMigrationRepoStub{values: map[string]string{}}
	svc := NewSettingService(repo, &config.Config{})
	require.NoError(t, svc.InitializeDefaultSettings(ctx))
	require.Equal(t, "enabled", repo.values[SettingKeyInvoiceMode])
	require.Equal(t, "enabled", repo.values[SettingKeyTicketMode])

	repo.values[SettingKeyInvoiceMode] = "disabled"
	repo.values[SettingKeyTicketMode] = "paused"
	require.NoError(t, svc.InitializeDefaultSettings(ctx))
	require.NoError(t, svc.UpdateSettings(ctx, &SystemSettings{CompactHomeEnabled: true}))
	require.NotContains(t, repo.updates, SettingKeyInvoiceMode)
	require.NotContains(t, repo.updates, SettingKeyTicketMode)
	require.Equal(t, "disabled", repo.values[SettingKeyInvoiceMode])
	require.Equal(t, "paused", repo.values[SettingKeyTicketMode])
}

func TestSupportModeValidationOnWrite(t *testing.T) {
	repo := &settingUpdateRepoStub{}
	svc := NewSettingService(repo, &config.Config{})
	for _, settings := range []*SystemSettings{
		{InvoiceMode: "invalid", TicketMode: "disabled"},
		{InvoiceMode: "paused", TicketMode: " paused "},
	} {
		require.True(t, infraerrors.IsBadRequest(svc.UpdateConsoleSettings(t.Context(), settings, nil)))
		require.True(t, infraerrors.IsBadRequest(svc.UpdateSettings(t.Context(), settings)))
		require.Nil(t, repo.updates)
	}
}
