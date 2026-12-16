//go:build unit

package admin

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestUpdateSettingsTicketDailyLimit(t *testing.T) {
	const key = service.SettingKeyTicketDailyLimit
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	before, err := h.settingService.GetAllSettings(t.Context())
	require.NoError(t, err)
	require.Equal(t, 1, before.TicketDailyLimit)

	rec := doUpdateSettings(t, h, map[string]any{key: 0}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, map[string]string{key: "0"}, repo.lastUpdates)
	require.Equal(t, "0", gjson.GetBytes(rec.Body.Bytes(), "data.ticket_daily_limit").Raw)
	after, err := h.settingService.GetAllSettings(t.Context())
	require.NoError(t, err)
	require.Equal(t, []string{key}, diffSettings(before, after, nil, nil, UpdateSettingsRequest{}))
	require.Empty(t, diffSettings(after, after, nil, nil, UpdateSettingsRequest{}))

	rec = doUpdateSettings(t, h, map[string]any{key: 100, "compact_home_enabled": true}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "100", repo.lastUpdates[key])
	require.Equal(t, "true", repo.lastUpdates[service.SettingKeyCompactHomeEnabled])
	require.Equal(t, "100", gjson.GetBytes(rec.Body.Bytes(), "data.ticket_daily_limit").Raw)
}

func TestUpdateSettingsTicketDailyLimitOmittedOrNull(t *testing.T) {
	const key = service.SettingKeyTicketDailyLimit
	for _, body := range []map[string]any{
		{key: nil}, {"key_recommended_enabled": false},
		{"compact_home_enabled": true}, {"compact_home_enabled": true, key: nil},
	} {
		h, repo := newStepUpSwitchTestHandler(t, map[string]string{key: "0"})
		rec := doUpdateSettings(t, h, body, nil)
		require.Equal(t, http.StatusOK, rec.Code)
		require.NotContains(t, repo.lastUpdates, key)
		require.Equal(t, "0", repo.values[key])
		require.Equal(t, "0", gjson.GetBytes(rec.Body.Bytes(), "data.ticket_daily_limit").Raw)
		if _, sent := body[key]; sent && len(body) == 1 {
			require.Nil(t, repo.lastUpdates)
		}
	}
}

func TestUpdateSettingsTicketDailyLimitRejectsInvalidInput(t *testing.T) {
	const key = service.SettingKeyTicketDailyLimit
	for _, raw := range []string{`-1`, `101`, `1.5`, `"2"`, `true`, `[]`, `{}`, `9223372036854775808`} {
		t.Run(raw, func(t *testing.T) {
			h, repo := newStepUpSwitchTestHandler(t, map[string]string{key: "7"})
			for _, body := range []map[string]any{
				{key: json.RawMessage(raw)}, {key: json.RawMessage(raw), "compact_home_enabled": true},
			} {
				rec := doUpdateSettings(t, h, body, nil)
				require.Equal(t, http.StatusBadRequest, rec.Code)
				require.Nil(t, repo.lastUpdates)
				require.Equal(t, "7", repo.values[key])
			}
		})
	}
}
