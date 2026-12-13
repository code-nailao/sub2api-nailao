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

func TestUpdateSettingsConsoleCornerRadius(t *testing.T) {
	const order = "orders,redeem,purchase,vouchers"
	for _, tc := range []struct {
		name, stored string
		body         map[string]any
		want         string
	}{
		{"old client and no stored key", "", map[string]any{}, "8"},
		{"maximum", "0", map[string]any{"console_corner_radius": 16}, "16"},
		{"square corners", "16", map[string]any{"console_corner_radius": 0}, "0"},
		{"null alone", "0", map[string]any{"console_corner_radius": nil}, "0"},
		{"omitted keeps zero", "0", map[string]any{"compact_home_enabled": true}, "0"},
		{"null keeps custom", "11", map[string]any{"console_corner_radius": nil, "compact_home_enabled": true}, "11"},
		{"mixed save", "16", map[string]any{"console_corner_radius": 0, "compact_home_enabled": true}, "0"},
		{"custom", "", map[string]any{"console_corner_radius": 11}, "11"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, repo := newStepUpSwitchTestHandler(t, map[string]string{
				service.SettingKeyBillingMenuOrder: order,
				service.SettingKeySiteName:         "Example",
			})
			if tc.stored != "" {
				repo.values[service.SettingKeyConsoleCornerRadius] = tc.stored
			}
			var invalidations int
			h.settingService.SetOnUpdateCallback(func() { invalidations++ })
			rec := doUpdateSettings(t, h, tc.body, nil)
			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, tc.want, gjson.GetBytes(rec.Body.Bytes(), "data.console_corner_radius").Raw)
			if tc.body["console_corner_radius"] == nil {
				require.NotContains(t, repo.lastUpdates, service.SettingKeyConsoleCornerRadius)
				require.Equal(t, tc.stored, repo.values[service.SettingKeyConsoleCornerRadius])
			} else {
				require.Equal(t, tc.want, repo.values[service.SettingKeyConsoleCornerRadius])
				require.Equal(t, 1, invalidations)
			}
			if tc.body["compact_home_enabled"] == true {
				require.Equal(t, "true", repo.values[service.SettingKeyCompactHomeEnabled])
			}
			require.Equal(t, order, repo.values[service.SettingKeyBillingMenuOrder])
			require.Equal(t, "Example", repo.values[service.SettingKeySiteName])
		})
	}
}

func TestUpdateSettingsConsoleCornerRadiusRejectsInvalidLiterals(t *testing.T) {
	for _, raw := range []string{`-1`, `17`, `1.5`, `8.0`, `1e1`, `"8"`, `true`, `[]`, `{}`, `9223372036854775808`} {
		t.Run(raw, func(t *testing.T) {
			h, repo := newStepUpSwitchTestHandler(t, map[string]string{service.SettingKeyConsoleCornerRadius: "0"})
			h.settingService.SetOnUpdateCallback(func() { t.Fatal("unexpected cache invalidation") })
			for _, body := range []map[string]any{
				{"console_corner_radius": json.RawMessage(raw)},
				{"console_corner_radius": json.RawMessage(raw), "site_name": "Example"},
			} {
				rec := doUpdateSettings(t, h, body, nil)
				require.Equal(t, http.StatusBadRequest, rec.Code)
				require.Nil(t, repo.lastUpdates)
				require.Equal(t, "0", repo.values[service.SettingKeyConsoleCornerRadius])
			}
		})
	}
}

func TestDiffSettingsConsoleCornerRadius(t *testing.T) {
	before := &service.SystemSettings{ConsoleCornerRadius: 8}
	after := &service.SystemSettings{ConsoleCornerRadius: 0}
	require.Equal(t, []string{"console_corner_radius"}, diffSettings(before, after, nil, nil, UpdateSettingsRequest{}))
	require.Empty(t, diffSettings(after, after, nil, nil, UpdateSettingsRequest{}))
}
