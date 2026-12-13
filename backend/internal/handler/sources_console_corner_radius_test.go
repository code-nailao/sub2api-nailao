//go:build unit

package handler

import (
	"database/sql"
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

func TestSettingHandler_ConsoleCornerRadiusPersistence(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	t.Cleanup(func() { _ = client.Close() })
	_, err = db.Exec(`CREATE TABLE settings (id INTEGER PRIMARY KEY, key TEXT UNIQUE NOT NULL, value TEXT NOT NULL, updated_at DATETIME NOT NULL)`)
	require.NoError(t, err)
	repo := repository.NewSettingRepository(client)
	ctx := t.Context()
	// An existing site may have no radius and only a partial menu order.
	require.NoError(t, repo.Set(ctx, service.SettingKeyBillingMenuOrder, "orders,redeem"))
	request := func(method, path, body, want string, handle gin.HandlerFunc) {
		t.Helper()
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(method, path, strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		handle(c)
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, want, gjson.GetBytes(rec.Body.Bytes(), "data.console_corner_radius").Raw)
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
