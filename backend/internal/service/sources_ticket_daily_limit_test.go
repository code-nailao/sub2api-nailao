//go:build unit

package service

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestTicketDailyLimitInitializationAndVisibility(t *testing.T) {
	repo := &forwardedIPMigrationRepoStub{values: map[string]string{}}
	svc := NewSettingService(repo, &config.Config{})
	require.NoError(t, svc.InitializeDefaultSettings(t.Context()))
	require.Equal(t, "1", repo.values[SettingKeyTicketDailyLimit])
	repo.values[SettingKeyTicketDailyLimit] = "0"
	require.NoError(t, svc.InitializeDefaultSettings(t.Context()))
	require.Equal(t, "0", repo.values[SettingKeyTicketDailyLimit])

	public, err := svc.GetPublicSettings(t.Context())
	require.NoError(t, err)
	injected, err := svc.GetPublicSettingsForInjection(t.Context())
	require.NoError(t, err)
	for _, payload := range []any{public, injected} {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		require.False(t, gjson.GetBytes(raw, SettingKeyTicketDailyLimit).Exists())
	}
}

func TestTicketDailyLimitFallbackOnlyOnRead(t *testing.T) {
	for raw, want := range map[string]int{
		"": 1, "0": 0, " 7 ": 7, "100": 100, "-1": 1, "101": 1, "2.5": 1, "bad": 1,
	} {
		require.Equal(t, want, ParseTicketDailyLimit(raw), "stored %q", raw)
	}
	repo := &settingUpdateRepoStub{}
	svc := NewSettingService(repo, &config.Config{})
	for _, limit := range []int{-1, 101} {
		settings := &SystemSettings{TicketDailyLimit: limit}
		require.True(t, infraerrors.IsBadRequest(svc.UpdateConsoleSettings(t.Context(), settings, nil)))
		require.True(t, infraerrors.IsBadRequest(svc.UpdateSettings(t.Context(), settings)))
		require.Nil(t, repo.updates)
	}
}
