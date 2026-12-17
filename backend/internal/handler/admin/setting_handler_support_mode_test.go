//go:build unit

package admin

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestUpdateSettingsSupportModes(t *testing.T) {
	const invoice, ticket = service.SettingKeyInvoiceMode, service.SettingKeyTicketMode
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	invalidations := 0
	h.settingService.SetOnUpdateCallback(func() { invalidations++ })
	before, err := h.settingService.GetAllSettings(t.Context())
	require.NoError(t, err)

	rec := doUpdateSettings(t, h, map[string]any{invoice: "disabled", ticket: "paused"}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, map[string]string{invoice: "disabled", ticket: "paused"}, repo.lastUpdates)
	require.Equal(t, 1, invalidations)
	after, err := h.settingService.GetAllSettings(t.Context())
	require.NoError(t, err)
	require.ElementsMatch(t, []string{invoice, ticket}, diffSettings(before, after, nil, nil, UpdateSettingsRequest{}))
	require.Empty(t, diffSettings(after, after, nil, nil, UpdateSettingsRequest{}))

	rec = doUpdateSettings(t, h, map[string]any{ticket: "enabled", "compact_home_enabled": true}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "true", repo.lastUpdates[service.SettingKeyCompactHomeEnabled])
	require.Equal(t, "enabled", repo.lastUpdates[ticket])
	require.NotContains(t, repo.lastUpdates, invoice)
	require.Equal(t, "disabled", gjson.GetBytes(rec.Body.Bytes(), "data.invoice_mode").String())
	require.Equal(t, "enabled", gjson.GetBytes(rec.Body.Bytes(), "data.ticket_mode").String())
	require.Equal(t, 2, invalidations)
}

func TestUpdateSettingsSupportModesOmittedOrNull(t *testing.T) {
	const invoice, ticket = service.SettingKeyInvoiceMode, service.SettingKeyTicketMode
	for _, body := range []map[string]any{
		{invoice: nil, ticket: nil}, {"ticket_daily_limit": 0},
		{"compact_home_enabled": true, invoice: nil}, {"compact_home_enabled": false, ticket: nil},
	} {
		h, repo := newStepUpSwitchTestHandler(t, map[string]string{invoice: "paused", ticket: "disabled"})
		rec := doUpdateSettings(t, h, body, nil)
		require.Equal(t, http.StatusOK, rec.Code)
		require.NotContains(t, repo.lastUpdates, invoice)
		require.NotContains(t, repo.lastUpdates, ticket)
		require.Equal(t, "paused", gjson.GetBytes(rec.Body.Bytes(), "data.invoice_mode").String())
		require.Equal(t, "disabled", gjson.GetBytes(rec.Body.Bytes(), "data.ticket_mode").String())
	}
}

func TestUpdateSettingsSupportModesRejectInvalid(t *testing.T) {
	for _, key := range []string{service.SettingKeyInvoiceMode, service.SettingKeyTicketMode} {
		t.Run(key, func(t *testing.T) {
			h, repo := newStepUpSwitchTestHandler(t, map[string]string{key: "paused"})
			h.settingService.SetOnUpdateCallback(func() { t.Fatal("invalid write invalidated public settings") })
			for _, value := range []any{"", " disabled ", "PAUSED", "other", true, 1, []string{}, map[string]any{}} {
				for _, body := range []map[string]any{
					{key: value, "ticket_daily_limit": 0}, {key: value, "compact_home_enabled": true},
				} {
					rec := doUpdateSettings(t, h, body, nil)
					require.Equal(t, http.StatusBadRequest, rec.Code, "body %v", body)
					require.Nil(t, repo.lastUpdates)
				}
			}
		})
	}
}
