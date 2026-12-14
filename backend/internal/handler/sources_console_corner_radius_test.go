//go:build unit

package handler

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	_ "modernc.org/sqlite"
)

func newConsoleSettingsClient(t *testing.T) *ent.Client {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	t.Cleanup(func() { _ = client.Close() })
	_, err = db.Exec(`CREATE TABLE settings (id INTEGER PRIMARY KEY, key TEXT UNIQUE NOT NULL, value TEXT NOT NULL, updated_at DATETIME NOT NULL)`)
	require.NoError(t, err)
	return client
}

func consoleSettingsRequest(t *testing.T, method, path, body string, handle gin.HandlerFunc) gjson.Result {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(method, path, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	handle(c)
	require.Equal(t, http.StatusOK, rec.Code)
	return gjson.GetBytes(rec.Body.Bytes(), "data")
}

func TestSettingHandler_ConsoleCornerRadiusPersistence(t *testing.T) {
	client := newConsoleSettingsClient(t)
	repo := repository.NewSettingRepository(client)
	ctx := t.Context()
	// An existing site may have no radius and only a partial menu order.
	require.NoError(t, repo.Set(ctx, service.SettingKeyBillingMenuOrder, "orders,redeem"))
	request := func(method, path, body, want string, handle gin.HandlerFunc) {
		t.Helper()
		data := consoleSettingsRequest(t, method, path, body, handle)
		require.Equal(t, want, data.Get("console_corner_radius").Raw)
	}
	svc := service.NewSettingService(repo, &config.Config{})
	request(http.MethodGet, "/api/v1/settings/public", "", "8", NewSettingHandler(svc, "").GetPublicSettings)
	writer := admin.NewSettingHandler(svc, nil, nil, nil, nil, nil, nil)
	request(http.MethodPut, "/api/v1/admin/settings", `{"console_corner_radius":16}`, "16", writer.UpdateSettings)
	request(http.MethodPut, "/api/v1/admin/settings", `{"console_corner_radius":0}`, "0", writer.UpdateSettings)
	request(http.MethodPut, "/api/v1/admin/settings", `{"console_corner_radius":null}`, "0", writer.UpdateSettings)
	stored, err := repo.GetAll(ctx)
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		service.SettingKeyConsoleCornerRadius: "0",
		service.SettingKeyBillingMenuOrder:    "orders,redeem",
	}, stored)

	reader := service.NewSettingService(repository.NewSettingRepository(client), &config.Config{})
	adminReader := admin.NewSettingHandler(reader, nil, nil, nil, nil, nil, nil)
	request(http.MethodGet, "/api/v1/admin/settings", "", "0", adminReader.GetSettings)
	request(http.MethodGet, "/api/v1/settings/public", "", "0", NewSettingHandler(reader, "").GetPublicSettings)
}

func TestSettingHandler_ConsolePreferencesPersistenceAndPublicIsolation(t *testing.T) {
	client := newConsoleSettingsClient(t)
	repo := repository.NewSettingRepository(client)
	ctx := t.Context()
	require.NoError(t, repo.SetMultiple(ctx, map[string]string{
		service.SettingKeyCustomMenuItems:  `[{"id":"visible","visibility":"user"},{"id":"private","visibility":"admin"}]`,
		service.SettingKeyBillingMenuOrder: "redeem,orders",
	}))
	svc := service.NewSettingService(repo, &config.Config{})
	writer := admin.NewSettingHandler(svc, nil, nil, nil, nil, nil, nil)
	const body = `{
		"console_theme_color":"ink","console_theme_neutral":"fog","console_theme_mode":"light","console_theme_customizable":false,
		"user_sidebar_order":{"sections":["tools"],"items":{"tools":["/custom/visible","/orders"]}},
		"admin_sidebar_order":{"items":{"adminMore":["/admin/channels","/custom/private"]},"children":{"/admin/channels":["/admin/channels/pricing"]}}
	}`
	consoleSettingsRequest(t, http.MethodPut, "/api/v1/admin/settings", body, writer.UpdateSettings)
	stored, err := repo.GetAll(ctx)
	require.NoError(t, err)
	require.Len(t, stored, 8)
	require.Equal(t, "fog", stored[service.SettingKeyConsoleThemeNeutral])
	require.Equal(t, "redeem,orders", stored[service.SettingKeyBillingMenuOrder])

	reader := service.NewSettingService(repository.NewSettingRepository(client), &config.Config{})
	adminReader := admin.NewSettingHandler(reader, nil, nil, nil, nil, nil, nil)
	settings := consoleSettingsRequest(t, http.MethodGet, "/api/v1/admin/settings", "", adminReader.GetSettings)
	require.Equal(t, "fog", settings.Get("console_theme_neutral").String())
	require.JSONEq(t, `["/admin/channels","/custom/private"]`, settings.Get("admin_sidebar_order.items.adminMore").Raw)
	require.JSONEq(t, `["/admin/channels/pricing"]`, settings.Get("admin_sidebar_order.children./admin/channels").Raw)
	require.False(t, reader.IsConsoleThemeCustomizable(ctx))
	public := consoleSettingsRequest(t, http.MethodGet, "/api/v1/settings/public", "", NewSettingHandler(reader, "").GetPublicSettings)
	payload, err := reader.GetPublicSettingsForInjection(ctx)
	require.NoError(t, err)
	injected, err := json.Marshal(payload)
	require.NoError(t, err)
	for _, data := range []gjson.Result{public, gjson.ParseBytes(injected)} {
		require.Equal(t, "ink", data.Get("console_theme_color").String())
		require.Equal(t, "fog", data.Get("console_theme_neutral").String())
		require.Equal(t, "light", data.Get("console_theme_mode").String())
		require.Equal(t, "false", data.Get("console_theme_customizable").Raw)
		require.JSONEq(t, `{"sections":["tools"],"items":{"tools":["/custom/visible","/orders"]},"children":{}}`, data.Get("user_sidebar_order").Raw)
		require.NotContains(t, data.Raw, "admin_sidebar_order")
		require.NotContains(t, data.Raw, "/admin/")
		require.NotContains(t, data.Raw, `"private"`)
		require.NotContains(t, data.Raw, "/custom/private")
	}
}
