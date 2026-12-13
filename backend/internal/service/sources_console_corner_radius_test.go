//go:build unit

package service

import (
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSettingService_ConsoleCornerRadiusInitialization(t *testing.T) {
	repo := &forwardedIPMigrationRepoStub{values: map[string]string{}}
	svc := NewSettingService(repo, &config.Config{})
	require.NoError(t, svc.InitializeDefaultSettings(t.Context()))
	require.Equal(t, "8", repo.values[SettingKeyConsoleCornerRadius])

	repo.values[SettingKeyConsoleCornerRadius] = "0"
	require.NoError(t, svc.InitializeDefaultSettings(t.Context()))
	require.Equal(t, "0", repo.values[SettingKeyConsoleCornerRadius])
}

func TestSettingService_ConsoleCornerRadiusRead(t *testing.T) {
	for raw, want := range map[string]int{
		"": 8, "0": 0, " 11 ": 11, "16": 16,
		"-1": 8, "17": 8, "2.5": 8, "1e1": 8, "bad": 8,
	} {
		t.Run(raw, func(t *testing.T) {
			repo := newMockSettingRepo()
			require.NoError(t, repo.Set(t.Context(), SettingKeyConsoleCornerRadius, raw))
			svc := NewSettingService(repo, &config.Config{})
			admin, err := svc.GetAllSettings(t.Context())
			require.NoError(t, err)
			require.Equal(t, want, admin.ConsoleCornerRadius)
			public, err := svc.GetPublicSettings(t.Context())
			require.NoError(t, err)
			require.Equal(t, want, public.ConsoleCornerRadius)
			payload, err := svc.GetPublicSettingsForInjection(t.Context())
			require.NoError(t, err)
			injected, err := json.Marshal(payload)
			require.NoError(t, err)
			require.Equal(t, strconv.Itoa(want), gjson.GetBytes(injected, "console_corner_radius").Raw)
		})
	}
}

func TestSettingService_ConsoleCornerRadiusRejectsInvalidWrite(t *testing.T) {
	repo := &settingUpdateRepoStub{}
	svc := NewSettingService(repo, &config.Config{})
	for _, radius := range []int{-1, 17} {
		err := svc.UpdateSettings(t.Context(), &SystemSettings{ConsoleCornerRadius: radius})
		require.True(t, infraerrors.IsBadRequest(err))
		require.Nil(t, repo.updates)
	}
}

func TestSettingService_ConsoleCornerRadiusWriteFailureKeepsCache(t *testing.T) {
	repo := &settingUpdateRepoStub{setMultipleErr: errors.New("write failed")}
	svc := NewSettingService(repo, &config.Config{})
	svc.SetOnUpdateCallback(func() { t.Fatal("unexpected cache invalidation") })
	require.ErrorIs(t, svc.UpdateConsoleCornerRadius(t.Context(), 0), repo.setMultipleErr)
	require.Equal(t, map[string]string{SettingKeyConsoleCornerRadius: "0"}, repo.updates)
}
