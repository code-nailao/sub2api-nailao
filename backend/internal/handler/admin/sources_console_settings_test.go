//go:build unit

package admin

import (
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestUpdateSettingsConsolePreferences(t *testing.T) {
	const userOrder = `{
		"sections":["tools","workspace","billing","personal","more"],
		"items":{"workspace":["/orders","/custom/link_ID-1"],"billing":["/profile"],"tools":["/keys","/model-plaza"]},
		"children":{}
	}`
	const adminOrder = `{
		"sections":["adminMore","adminBusiness","adminResources","adminSystem","adminCore"],
		"items":{"adminMore":["/admin/orders","/keys","/settings/mcp","/custom/admin-link"],"adminCore":["/admin/channels"]},
		"children":{
			"/admin/orders":["/admin/orders/plans","/admin/orders","/admin/orders/dashboard"],
			"/admin/channels":["/admin/channels/monitor","/admin/channels/pricing"],
			"/admin/affiliates":["/admin/affiliates/rebates"],
			"/admin/security-audit":["/admin/prompt-audit","/admin/risk-control"]
		}
	}`
	legacy := map[string]string{
		service.SettingKeySiteName:         "Example",
		service.SettingKeyBillingMenuOrder: "orders,redeem",
		service.SettingKeyCustomMenuItems:  `[{"id":"link_ID-1","visibility":"user"},{"id":"admin-link","visibility":"admin"}]`,
	}
	h, repo := newStepUpSwitchTestHandler(t, maps.Clone(legacy))
	var invalidations int
	h.settingService.SetOnUpdateCallback(func() { invalidations++ })
	before, err := h.settingService.GetAllSettings(t.Context())
	require.NoError(t, err)
	rec := doUpdateSettings(t, h, map[string]any{
		"console_theme_color": "forest-green", "console_theme_mode": "dark", "console_theme_customizable": false,
		"user_sidebar_order": json.RawMessage(userOrder), "admin_sidebar_order": json.RawMessage(adminOrder),
	}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 1, invalidations)
	require.Len(t, repo.lastUpdates, 5)
	for key, value := range legacy {
		require.Equal(t, value, repo.values[key])
	}
	data := gjson.GetBytes(rec.Body.Bytes(), "data")
	require.Equal(t, "forest-green", data.Get("console_theme_color").String())
	require.Equal(t, "dark", data.Get("console_theme_mode").String())
	require.Equal(t, "false", data.Get("console_theme_customizable").Raw)
	require.False(t, h.settingService.IsConsoleThemeCustomizable(t.Context()))
	require.JSONEq(t, userOrder, data.Get("user_sidebar_order").Raw)
	require.JSONEq(t, adminOrder, data.Get("admin_sidebar_order").Raw)
	after, err := h.settingService.GetAllSettings(t.Context())
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"console_theme_color", "console_theme_mode", "console_theme_customizable", "user_sidebar_order", "admin_sidebar_order"}, diffSettings(before, after, nil, nil, UpdateSettingsRequest{}))
	reloaded, err := h.settingService.GetAllSettings(t.Context())
	require.NoError(t, err)
	require.Empty(t, diffSettings(after, reloaded, nil, nil, UpdateSettingsRequest{}))

	// Combined save with both pre-existing console fields. {} resets just the named order.
	rec = doUpdateSettings(t, h, map[string]any{
		"console_corner_radius": 0, "billing_menu_order": []string{"redeem"},
		"console_theme_customizable": true, "user_sidebar_order": map[string]any{}, "admin_sidebar_order": nil,
	}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 2, invalidations)
	require.Len(t, repo.lastUpdates, 4)
	require.Equal(t, "0", repo.lastUpdates[service.SettingKeyConsoleCornerRadius])
	require.Equal(t, "redeem,purchase,vouchers,orders", repo.lastUpdates[service.SettingKeyBillingMenuOrder])
	require.True(t, h.settingService.IsConsoleThemeCustomizable(t.Context()))
	require.JSONEq(t, `{"sections":[],"items":{},"children":{}}`, gjson.GetBytes(rec.Body.Bytes(), "data.user_sidebar_order").Raw)
	require.JSONEq(t, adminOrder, repo.values[service.SettingKeyAdminSidebarOrder])
}

func TestUpdateSettingsConsoleThemeNeutralOnly(t *testing.T) {
	const key = "console_theme_neutral"
	stored := map[string]string{
		service.SettingKeyConsoleThemeColor:        "ink",
		service.SettingKeyConsoleThemeMode:         "dark",
		service.SettingKeyConsoleThemeCustomizable: "false",
		service.SettingKeyBillingMenuOrder:         "orders,redeem",
		service.SettingKeyAdminSidebarOrder:        `{"sections":["adminCore"]}`,
	}
	h, repo := newStepUpSwitchTestHandler(t, maps.Clone(stored))
	var invalidations int
	h.settingService.SetOnUpdateCallback(func() { invalidations++ })
	for i, value := range []string{"fog", "neutral", "cool", "graphite", "warm", "auto"} {
		before, err := h.settingService.GetAllSettings(t.Context())
		require.NoError(t, err)
		rec := doUpdateSettings(t, h, map[string]any{key: value}, nil)
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, value, gjson.GetBytes(rec.Body.Bytes(), "data.console_theme_neutral").String())
		require.Equal(t, map[string]string{key: value}, repo.lastUpdates)
		stored[key] = value
		require.Equal(t, stored, repo.values)
		require.Equal(t, i+1, invalidations)
		after, err := h.settingService.GetAllSettings(t.Context())
		require.NoError(t, err)
		require.Equal(t, []string{key}, diffSettings(before, after, nil, nil, UpdateSettingsRequest{}))
	}
}

func TestUpdateSettingsConsolePreferencesPreserveOmittedAndNull(t *testing.T) {
	stored := map[string]string{
		service.SettingKeyCustomMenuItems:     `[ {"id":"existing","visibility":"user","legacy":true} ]`,
		service.SettingKeyConsoleThemeNeutral: "graphite",
		service.SettingKeyConsoleThemeColor:   "ink", service.SettingKeyConsoleThemeMode: "light", service.SettingKeyConsoleThemeCustomizable: "false",
		service.SettingKeyUserSidebarOrder: `{"items":{"more":["/keys"]}}`, service.SettingKeyAdminSidebarOrder: `{"sections":["adminCore"]}`,
		service.SettingKeyConsoleCornerRadius: "0", service.SettingKeyBillingMenuOrder: "orders,redeem",
	}
	h, repo := newStepUpSwitchTestHandler(t, maps.Clone(stored))
	var invalidations int
	h.settingService.SetOnUpdateCallback(func() { invalidations++ })
	nulls := map[string]any{
		"console_theme_neutral": nil,
		"console_theme_color":   nil, "console_theme_mode": nil, "console_theme_customizable": nil,
		"user_sidebar_order": nil, "admin_sidebar_order": nil, "custom_menu_items": nil,
	}
	rec := doUpdateSettings(t, h, nulls, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Nil(t, repo.lastUpdates)
	require.Zero(t, invalidations)
	nulls["compact_home_enabled"] = true
	for _, body := range []map[string]any{nulls, {"site_name": "Example"}} {
		rec = doUpdateSettings(t, h, body, nil)
		require.Equal(t, http.StatusOK, rec.Code)
		for key, raw := range stored {
			require.NotContains(t, repo.lastUpdates, key)
			require.Equal(t, raw, repo.values[key])
		}
	}
	rec = doUpdateSettings(t, h, map[string]any{
		"site_name": "Updated", "console_theme_mode": "dark", "admin_sidebar_order": map[string]any{},
	}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 3, invalidations)
	require.Equal(t, "Updated", repo.values[service.SettingKeySiteName])
	require.Equal(t, "dark", repo.values[service.SettingKeyConsoleThemeMode])
	data := gjson.GetBytes(rec.Body.Bytes(), "data")
	require.Equal(t, "ink", data.Get("console_theme_color").String())
	require.Equal(t, "graphite", data.Get("console_theme_neutral").String())
	require.Equal(t, "dark", data.Get("console_theme_mode").String())
	require.Equal(t, "false", data.Get("console_theme_customizable").Raw)
	require.JSONEq(t, `["/keys"]`, data.Get("user_sidebar_order.items.more").Raw)
	require.JSONEq(t, `{"sections":[],"items":{},"children":{}}`, data.Get("admin_sidebar_order").Raw)
}

func TestUpdateSettingsConsolePreferencesKeepLegacyValues(t *testing.T) {
	legacy := map[string]string{
		service.SettingKeyConsoleThemeColor:        "retired-color",
		service.SettingKeyConsoleThemeNeutral:      "retired-neutral",
		service.SettingKeyConsoleThemeMode:         "auto",
		service.SettingKeyConsoleThemeCustomizable: "off",
		service.SettingKeyUserSidebarOrder:         `{"items":{"tools":["/admin/users"]}}`,
		service.SettingKeyAdminSidebarOrder:        `broken`,
		service.SettingKeyBillingMenuOrder:         "orders,redeem",
	}
	h, repo := newStepUpSwitchTestHandler(t, maps.Clone(legacy))
	for _, body := range []map[string]any{
		{"console_corner_radius": 10, "console_theme_customizable": nil},
		{"site_name": "Updated", "user_sidebar_order": nil},
	} {
		rec := doUpdateSettings(t, h, body, nil)
		require.Equal(t, http.StatusOK, rec.Code)
		data := gjson.GetBytes(rec.Body.Bytes(), "data")
		require.Equal(t, "tide-blue", data.Get("console_theme_color").String())
		require.Equal(t, "auto", data.Get("console_theme_neutral").String())
		require.Equal(t, "system", data.Get("console_theme_mode").String())
		require.Equal(t, "false", data.Get("console_theme_customizable").Raw)
		require.JSONEq(t, `{}`, data.Get("user_sidebar_order.items").Raw)
		for key, raw := range legacy {
			require.NotContains(t, repo.lastUpdates, key)
			require.Equal(t, raw, repo.values[key])
		}
	}
}

func TestUpdateSettingsConsoleCustomMenuOnly(t *testing.T) {
	legacy := map[string]string{
		service.SettingKeySiteName:         "Example",
		service.SettingKeyBillingMenuOrder: "orders,redeem",
		service.SettingKeyConsoleThemeMode: "dark",
		service.SettingKeyUserSidebarOrder: `{"items":{"more":["/keys"]}}`,
	}
	h, repo := newStepUpSwitchTestHandler(t, maps.Clone(legacy))
	var invalidations int
	h.settingService.SetOnUpdateCallback(func() { invalidations++ })
	before, err := h.settingService.GetAllSettings(t.Context())
	require.NoError(t, err)
	const key = service.SettingKeyCustomMenuItems
	rec := doUpdateSettings(t, h, map[string]any{key: json.RawMessage(`[
		{"id":"existing-1_A","label":"Help","visibility":"user","url":"md:help","icon_svg":"<svg/>"},
		{"label":"Guide","visibility":"admin","url":"https://example.invalid/guide","hide_open_button":true}
	]`)}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 1, invalidations)
	require.Equal(t, map[string]string{key: repo.values[key]}, repo.lastUpdates)
	menus := gjson.GetBytes(rec.Body.Bytes(), "data.custom_menu_items")
	require.JSONEq(t, repo.values[key], menus.Raw)
	require.Equal(t, "existing-1_A", menus.Get("0.id").String())
	require.Equal(t, "<svg/>", menus.Get("0.icon_svg").String())
	require.Regexp(t, `^[a-f0-9]{16}$`, menus.Get("1.id").String())
	require.True(t, menus.Get("1.hide_open_button").Bool())
	after, err := h.settingService.GetAllSettings(t.Context())
	require.NoError(t, err)
	require.Equal(t, []string{key}, diffSettings(before, after, nil, nil, UpdateSettingsRequest{}))

	// A null editor payload is a no-op. An explicit [] removes the final link.
	repo.lastUpdates = nil
	rec = doUpdateSettings(t, h, map[string]any{key: nil}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Nil(t, repo.lastUpdates)
	require.Equal(t, 1, invalidations)
	require.JSONEq(t, menus.Raw, gjson.GetBytes(rec.Body.Bytes(), "data.custom_menu_items").Raw)
	rec = doUpdateSettings(t, h, map[string]any{key: []any{}}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, map[string]string{key: "[]"}, repo.lastUpdates)
	require.Equal(t, 2, invalidations)
	legacy[key] = "[]"
	require.Equal(t, legacy, repo.values)
}

func TestUpdateSettingsConsolePreferencesMenuVisibilityChange(t *testing.T) {
	const userOrder = `{"items":{"tools":["/custom/moving","/profile","/custom/staying"]}}`
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{
		service.SettingKeyUserSidebarOrder: userOrder,
		service.SettingKeyCustomMenuItems:  `[{"id":"moving","visibility":"user"},{"id":"staying","visibility":"user"}]`,
	})
	// The appearance form can contain a stale order alongside a newly changed menu role.
	body := map[string]any{
		"console_theme_color": "ink", "console_theme_mode": "dark", "console_theme_customizable": false,
		"console_theme_neutral": "cool",
		"console_corner_radius": 0, "billing_menu_order": []string{"orders"},
		"custom_menu_items": []map[string]string{
			{"id": "moving", "visibility": "admin", "label": "Moved", "url": "md:moved"},
			{"id": "staying", "visibility": "user", "label": "Help", "url": "md:help"},
		},
		"user_sidebar_order":  json.RawMessage(userOrder),
		"admin_sidebar_order": json.RawMessage(`{"items":{"adminMore":["/custom/moving","/custom/staying","/admin/ops"]}}`),
	}
	rec := doUpdateSettings(t, h, body, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, repo.lastUpdates, len(body))
	for key := range body {
		require.Contains(t, repo.lastUpdates, key)
	}
	require.JSONEq(t, `["/profile","/custom/staying"]`, gjson.Get(repo.values[service.SettingKeyUserSidebarOrder], "items.tools").Raw)
	require.JSONEq(t, `["/custom/moving","/admin/ops"]`, gjson.Get(repo.values[service.SettingKeyAdminSidebarOrder], "items.adminMore").Raw)
	public, err := h.settingService.GetPublicSettings(t.Context())
	require.NoError(t, err)
	require.Equal(t, []string{"/profile", "/custom/staying"}, public.UserSidebarOrder.Items["tools"])
}

func TestUpdateSettingsConsoleCustomMenuMixedSave(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	rec := doUpdateSettings(t, h, map[string]any{
		"site_name":             "Updated",
		"console_theme_neutral": "warm",
		"custom_menu_items":     []map[string]string{{"label": "Help", "visibility": "user", "url": "md:help"}},
	}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "Updated", repo.values[service.SettingKeySiteName])
	require.Equal(t, "warm", repo.values[service.SettingKeyConsoleThemeNeutral])
	require.Equal(t, "warm", gjson.GetBytes(rec.Body.Bytes(), "data.console_theme_neutral").String())
	require.NotContains(t, repo.lastUpdates, service.SettingKeyConsoleThemeColor)
	stored := repo.values[service.SettingKeyCustomMenuItems]
	require.Regexp(t, `^[a-f0-9]{16}$`, gjson.Get(stored, "0.id").String())
	require.JSONEq(t, stored, gjson.GetBytes(rec.Body.Bytes(), "data.custom_menu_items").Raw)
}

func TestUpdateSettingsConsoleCustomMenuRejectInvalid(t *testing.T) {
	valid := map[string]string{"id": "help", "label": "Help", "visibility": "user", "url": "md:help"}
	for _, tc := range []struct{ name, field, value string }{
		{"blank label", "label", " "}, {"long label", "label", strings.Repeat("x", 51)},
		{"relative URL", "url", "/help"}, {"empty slug", "url", "md:"},
		{"long URL", "url", "https://example.invalid/" + strings.Repeat("x", 2048)},
		{"oversized icon", "icon_svg", strings.Repeat("x", 10*1024+1)},
		{"unknown role", "visibility", "all"}, {"invalid ID", "id", "invalid/path"},
		{"long ID", "id", strings.Repeat("x", 33)}, {"duplicate ID", "id", "help"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			invalid := maps.Clone(valid)
			invalid["id"] = "second"
			invalid[tc.field] = tc.value
			h, repo := newStepUpSwitchTestHandler(t, map[string]string{service.SettingKeyCustomMenuItems: "[]"})
			h.settingService.SetOnUpdateCallback(func() { t.Fatal("unexpected cache invalidation") })
			menus := []map[string]string{valid, invalid}
			for _, body := range []map[string]any{
				{"custom_menu_items": menus},
				{"custom_menu_items": menus, "console_theme_mode": "dark"},
				{"custom_menu_items": menus, "site_name": "Updated"},
			} {
				rec := doUpdateSettings(t, h, body, nil)
				require.Equal(t, http.StatusBadRequest, rec.Code)
				require.Nil(t, repo.lastUpdates)
			}
		})
	}
}

func TestUpdateSettingsConsoleCustomMenuCountLimit(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	items := make([]map[string]string, 21)
	for i := range items {
		items[i] = map[string]string{"label": "Help", "url": "md:help", "visibility": "user"}
	}
	rec := doUpdateSettings(t, h, map[string]any{"custom_menu_items": items}, nil)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Nil(t, repo.lastUpdates)
	rec = doUpdateSettings(t, h, map[string]any{"custom_menu_items": items[:20]}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, gjson.Parse(repo.lastUpdates[service.SettingKeyCustomMenuItems]).Array(), 20)
}

func TestUpdateSettingsConsolePreferencesRejectInvalid(t *testing.T) {
	for _, tc := range []struct{ key, raw string }{
		{"console_theme_color", `""`}, {"console_theme_color", `"#000"`}, {"console_theme_color", `5`},
		{"console_theme_neutral", `""`}, {"console_theme_neutral", `"ink"`}, {"console_theme_neutral", `"Warm"`},
		{"console_theme_neutral", `" fog "`}, {"console_theme_neutral", `false`}, {"console_theme_neutral", `[]`},
		{"console_theme_mode", `""`}, {"console_theme_mode", `"auto"`}, {"console_theme_mode", `false`},
		{"console_theme_customizable", `"false"`}, {"console_theme_customizable", `0`},
		{"user_sidebar_order", `[]`}, {"user_sidebar_order", `{"section":[]}`},
		{"user_sidebar_order", `{"items":null}`}, {"user_sidebar_order", `{"items":{"workspace":null}}`},
		{"user_sidebar_order", `{"sections":["tools","tools"]}`}, {"user_sidebar_order", `{"sections":["adminCore"]}`},
		{"user_sidebar_order", `{"items":{"adminCore":["/keys"]}}`}, {"user_sidebar_order", `{"items":{"tools":[null]}}`},
		{"user_sidebar_order", `{"items":{"tools":["/keys"],"billing":["/keys"]}}`},
		{"user_sidebar_order", `{"items":{"tools":["/admin/settings"]}}`},
		{"user_sidebar_order", `{"items":{"tools":["/model-plaza?embedded=1"]}}`},
		{"user_sidebar_order", `{"items":{"tools":["/custom/../admin"]}}`},
		{"user_sidebar_order", `{"items":{"tools":["/custom/` + strings.Repeat("x", 33) + `"]}}`},
		{"user_sidebar_order", `{"items":{"tools":["` + strings.Repeat("x", 16<<10) + `"]}}`},
		{"user_sidebar_order", `{"children":{"/admin/orders":["/admin/orders"]}}`},
		{"admin_sidebar_order", `{"sections":["tools"]}`}, {"admin_sidebar_order", `{"items":{"adminMore":["/orders"]}}`},
		{"admin_sidebar_order", `{"children":{"/orders":["/admin/orders"]}}`},
		{"admin_sidebar_order", `{"children":{"/admin/users":["/admin/users/other"]}}`},
		{"admin_sidebar_order", `{"children":{"/admin/orders":["/admin/channels/pricing"]}}`},
		{"admin_sidebar_order", `{"children":{"/admin/orders":["/admin/orders#bad"]}}`},
		{"admin_sidebar_order", `{"children":{"/admin/orders":["/admin/orders","/admin/orders"]}}`},
	} {
		t.Run(tc.key, func(t *testing.T) {
			h, repo := newStepUpSwitchTestHandler(t, map[string]string{service.SettingKeySiteName: "Example"})
			h.settingService.SetOnUpdateCallback(func() { t.Fatal("unexpected cache invalidation") })
			body := map[string]any{tc.key: json.RawMessage(tc.raw)}
			for range 2 {
				rec := doUpdateSettings(t, h, body, nil)
				require.Equal(t, http.StatusBadRequest, rec.Code)
				require.Nil(t, repo.lastUpdates)
				body["site_name"] = "Changed"
			}
		})
	}
}
