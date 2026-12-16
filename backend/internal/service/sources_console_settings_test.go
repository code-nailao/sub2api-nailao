//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestConsoleThemeAllowlist(t *testing.T) {
	for _, color := range []string{"tide-blue", "ink", "sources-blue", "teal", "warm-natural", "forest-green", "orange", "yellow", "red", "slate"} {
		require.True(t, ValidConsoleThemeColor(color), color)
		require.False(t, ValidConsoleThemeNeutral(color), color)
	}
	for _, neutral := range []string{"auto", "fog", "neutral", "cool", "graphite", "warm"} {
		require.True(t, ValidConsoleThemeNeutral(neutral), neutral)
		require.False(t, ValidConsoleThemeColor(neutral), neutral)
	}
	for _, mode := range []string{"system", "light", "dark"} {
		require.True(t, ValidConsoleThemeMode(mode), mode)
	}
	for _, invalid := range []string{"", "blue", "auto", "dark ", " ink", "INK", "Dark", "#123456"} {
		require.False(t, ValidConsoleThemeColor(invalid), invalid)
		require.False(t, ValidConsoleThemeMode(invalid), invalid)
	}
}

func TestSettingService_ConsoleSettingsDefaults(t *testing.T) {
	repo := &forwardedIPMigrationRepoStub{values: map[string]string{}}
	svc := NewSettingService(repo, &config.Config{})
	ctx := t.Context()
	require.True(t, svc.IsConsoleThemeCustomizable(ctx)) // no key on existing sites
	require.NoError(t, svc.InitializeDefaultSettings(ctx))
	require.Equal(t, "tide-blue", repo.values[SettingKeyConsoleThemeColor])
	require.Equal(t, "auto", repo.values[SettingKeyConsoleThemeNeutral])
	require.Equal(t, "system", repo.values[SettingKeyConsoleThemeMode])
	require.Equal(t, "true", repo.values[SettingKeyConsoleThemeCustomizable])
	require.Equal(t, "{}", repo.values[SettingKeyUserSidebarOrder])
	require.Equal(t, "{}", repo.values[SettingKeyAdminSidebarOrder])
	repo.values[SettingKeyConsoleThemeCustomizable] = "false"
	repo.values[SettingKeyConsoleThemeNeutral] = "graphite"
	require.NoError(t, svc.InitializeDefaultSettings(ctx))
	require.Equal(t, "graphite", repo.values[SettingKeyConsoleThemeNeutral])
	require.False(t, svc.IsConsoleThemeCustomizable(ctx))

	failed := newMockSettingRepo()
	failed.getValueErr = errors.New("read failed")
	require.False(t, NewSettingService(failed, &config.Config{}).IsConsoleThemeCustomizable(ctx))
}

func TestSettingService_ConsoleSettingsLegacyRead(t *testing.T) {
	for _, stored := range []map[string]string{
		{},
		{
			SettingKeyConsoleThemeColor:        "arbitrary",
			SettingKeyConsoleThemeNeutral:      "retired-neutral",
			SettingKeyConsoleThemeMode:         "auto",
			SettingKeyConsoleThemeCustomizable: "invalid",
			SettingKeyUserSidebarOrder:         `{"items":{"tools":["/admin/users"]}}`,
			SettingKeyAdminSidebarOrder:        `broken`,
		},
		{
			SettingKeyConsoleThemeNeutral: "",
			SettingKeyUserSidebarOrder:    `{"children":{"/admin/orders":["/admin/orders/plans"]}}`,
			SettingKeyAdminSidebarOrder:   `{"sections":["workspace"]}`,
		},
	} {
		repo := newMockSettingRepo()
		require.NoError(t, repo.SetMultiple(t.Context(), stored))
		svc := NewSettingService(repo, &config.Config{})
		admin, err := svc.GetAllSettings(t.Context())
		require.NoError(t, err)
		require.Equal(t, "tide-blue", admin.ConsoleThemeColor)
		require.Equal(t, "auto", admin.ConsoleThemeNeutral)
		require.Equal(t, "system", admin.ConsoleThemeMode)
		require.True(t, admin.ConsoleThemeCustomizable)
		require.True(t, svc.IsConsoleThemeCustomizable(t.Context()))
		require.Equal(t, emptySidebarOrder(), admin.UserSidebarOrder)
		require.Equal(t, emptySidebarOrder(), admin.AdminSidebarOrder)
		payload, err := svc.GetPublicSettingsForInjection(t.Context())
		require.NoError(t, err)
		injected, err := json.Marshal(payload)
		require.NoError(t, err)
		require.Equal(t, "tide-blue", gjson.GetBytes(injected, "console_theme_color").String())
		require.Equal(t, "auto", gjson.GetBytes(injected, "console_theme_neutral").String())
		require.Equal(t, "system", gjson.GetBytes(injected, "console_theme_mode").String())
		require.Equal(t, "true", gjson.GetBytes(injected, "console_theme_customizable").Raw)
		require.JSONEq(t, `{"sections":[],"items":{},"children":{}}`, gjson.GetBytes(injected, "user_sidebar_order").Raw)
		require.NotContains(t, string(injected), "admin_sidebar_order")
		require.NotContains(t, string(injected), "/admin/")
		require.Equal(t, stored, repo.data)
	}
}

type publicConsoleSettingsRepo struct {
	settingPublicRepoStub
	keys []string
}

func (r *publicConsoleSettingsRepo) GetMultiple(ctx context.Context, keys []string) (map[string]string, error) {
	r.keys = append(r.keys, keys...)
	return r.settingPublicRepoStub.GetMultiple(ctx, keys)
}

func TestSidebarOrderSupportPaths(t *testing.T) {
	user := SidebarOrder{Items: map[string][]string{"billing": {"/orders", "/invoices"}, "personal": {"/tickets"}}}
	admin := SidebarOrder{
		Items:    map[string][]string{"adminBusiness": {"/admin/orders", "/admin/tickets"}},
		Children: map[string][]string{"/admin/orders": {"/admin/orders", "/admin/orders/invoices"}},
	}
	require.True(t, user.valid(false))
	require.True(t, admin.valid(true))
	for _, path := range []string{"/admin/tickets", "/admin/orders/invoices", "/tickets/new", "/invoices/headers"} {
		require.False(t, validSidebarItem(path, false), path)
	}
	require.False(t, validSidebarChild("/admin/channels", "/admin/orders/invoices"))
}

func TestSettingService_PublicSidebarOrderFollowsMenuVisibility(t *testing.T) {
	repo := &publicConsoleSettingsRepo{}
	repo.values = map[string]string{
		SettingKeyAdminSidebarOrder: `{"items":{"adminCore":["/admin/settings"]}}`,
		SettingKeyUserSidebarOrder:  `{"items":{"more":["/custom/user-link","/custom/hidden","/custom/gone","/orders"]}}`,
		SettingKeyCustomMenuItems:   `[{"id":"user-link","visibility":"user"},{"id":"hidden","visibility":"admin"}]`,
	}
	svc := NewSettingService(repo, &config.Config{})
	public, err := svc.GetPublicSettings(t.Context())
	require.NoError(t, err)
	require.Equal(t, []string{"/custom/user-link", "/orders"}, public.UserSidebarOrder.Items["more"])
	for _, raw := range []string{`[{"id":"user-link","visibility":"admin"}]`, `[{"id":"user-link"}]`, `broken`, `[]`} {
		repo.values[SettingKeyCustomMenuItems] = raw
		payload, err := svc.GetPublicSettingsForInjection(t.Context())
		require.NoError(t, err)
		require.Equal(t, []string{"/orders"}, payload.(*PublicSettingsInjectionPayload).UserSidebarOrder.Items["more"])
	}
	require.NotContains(t, repo.keys, SettingKeyAdminSidebarOrder)
}

func TestSettingService_ConsoleSettingsCustomMenuOmission(t *testing.T) {
	const old = `[{"id":"menu","visibility":"user","legacy":true}]`
	repo := newMockSettingRepo()
	svc := NewSettingService(repo, &config.Config{})
	ctx := t.Context()
	require.NoError(t, repo.Set(ctx, SettingKeyCustomMenuItems, old))
	// A Go caller predating the menu field has no list to write.
	require.NoError(t, svc.UpdateSettings(ctx, &SystemSettings{CompactHomeEnabled: true}))
	require.Equal(t, old, repo.data[SettingKeyCustomMenuItems])
	// A stale snapshot must not restore a menu another editor just changed.
	stale := &SystemSettings{CustomMenuItems: `[]`}
	omitted := OmittedSettingKeys{SettingKeyCustomMenuItems: {}}
	require.NoError(t, svc.UpdateSettingsOmitting(ctx, stale, omitted))
	require.Equal(t, old, repo.data[SettingKeyCustomMenuItems])
	require.NoError(t, svc.UpdateSettings(ctx, stale))
	require.Equal(t, "[]", repo.data[SettingKeyCustomMenuItems])
}

func TestSettingService_ConsoleSettingsWriteFailure(t *testing.T) {
	repo := &settingUpdateRepoStub{setMultipleErr: errors.New("write failed")}
	svc := NewSettingService(repo, &config.Config{})
	svc.SetOnUpdateCallback(func() { t.Fatal("unexpected cache invalidation") })
	for _, invalid := range []*SystemSettings{
		{ConsoleThemeColor: "blue"}, {ConsoleThemeNeutral: "ink"}, {ConsoleThemeMode: "auto"},
		{UserSidebarOrder: SidebarOrder{Items: map[string][]string{"tools": {"/admin/users"}}}},
		{AdminSidebarOrder: SidebarOrder{Sections: []string{"more"}}},
	} {
		require.True(t, infraerrors.IsBadRequest(svc.UpdateSettings(t.Context(), invalid)))
		require.Nil(t, repo.updates)
	}
	require.ErrorIs(t, svc.UpdateConsoleSettings(t.Context(), &SystemSettings{ConsoleThemeMode: "light", ConsoleThemeNeutral: "fog"}, nil), repo.setMultipleErr)
	require.Equal(t, "light", repo.updates[SettingKeyConsoleThemeMode])
	require.Equal(t, "fog", repo.updates[SettingKeyConsoleThemeNeutral])
}
