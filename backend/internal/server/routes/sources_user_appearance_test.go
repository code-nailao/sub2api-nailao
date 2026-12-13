//go:build unit

package routes

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	_ "modernc.org/sqlite"
)

type appearanceSiteSettings struct {
	service.SettingRepository
	customizable string
}

func (s *appearanceSiteSettings) GetValue(_ context.Context, key string) (string, error) {
	if key == service.SettingKeyConsoleThemeCustomizable && s.customizable != "" {
		return s.customizable, nil
	}
	return "", service.ErrSettingNotFound
}

type appearanceAPI struct {
	router *gin.Engine
	site   *appearanceSiteSettings
	db     *sql.DB
	id     int64
	role   string
}

func newAppearanceAPI(t *testing.T) *appearanceAPI {
	t.Helper()
	gin.SetMode(gin.TestMode)
	// Separate connections can exercise simultaneous saves without sharing an in-memory handle.
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "appearance.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY);
INSERT INTO users (id) VALUES (1), (2);`)
	require.NoError(t, err)
	ddl, err := migrations.FS.ReadFile("279_sources_user_appearance.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(ddl))
	require.NoError(t, err)

	f := &appearanceAPI{router: gin.New(), site: &appearanceSiteSettings{}, db: db, id: 1, role: service.RoleUser}
	settings := service.NewSettingService(f.site, &config.Config{})
	users := service.NewUserService(repository.NewUserRepository(nil, db), f.site, nil, nil)
	h := &handler.Handlers{User: handler.NewUserHandler(users, nil, nil, nil, nil, nil)}
	jwt := middleware.JWTAuthMiddleware(func(c *gin.Context) {
		if f.id == 0 {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: f.id})
		c.Set(string(middleware.ContextKeyUserRole), f.role)
		c.Next()
	})
	audit := middleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() })
	RegisterUserRoutes(f.router.Group("/api/v1"), h, jwt, audit, settings, nil)
	return f
}

func (f *appearanceAPI) request(t *testing.T, method, body string, status int) string {
	t.Helper()
	// A query parameter must never select a different account, including for admins.
	req := httptest.NewRequest(method, "/api/v1/user/appearance?user_id=1", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	require.Equal(t, status, w.Code, "%s %s: %s", method, body, w.Body.String())
	if status == http.StatusBadRequest || status == http.StatusForbidden || status == http.StatusInternalServerError {
		require.Equal(t, int64(status), gjson.GetBytes(w.Body.Bytes(), "code").Int())
		require.False(t, gjson.GetBytes(w.Body.Bytes(), "data").Exists())
	}
	return w.Body.String()
}

func (f *appearanceAPI) expect(t *testing.T, method, body, color, mode string, configured bool) {
	t.Helper()
	got := f.request(t, method, body, http.StatusOK)
	require.JSONEq(t, fmt.Sprintf(`{"code":0,"message":"success","data":{"color":%q,"mode":%q,"configured":%t}}`, color, mode, configured), got)
}

func TestUserAppearancePartialUpdatesAndExplicitInheritance(t *testing.T) {
	f := newAppearanceAPI(t)
	f.expect(t, "GET", "", "", "", false)
	var rows int
	require.NoError(t, f.db.QueryRow(`SELECT count(*) FROM sources_user_appearance`).Scan(&rows))
	require.Zero(t, rows)
	f.expect(t, "PUT", `{"mode":"system"}`, "", "system", true)
	f.expect(t, "PUT", `{"color":"ink"}`, "ink", "system", true)
	f.expect(t, "PUT", `{"mode":"dark"}`, "ink", "dark", true)
	f.expect(t, "GET", "", "ink", "dark", true)
	f.expect(t, "PUT", `{"color":""}`, "", "dark", true)
	f.expect(t, "PUT", `{"color":"tide-blue","mode":"light"}`, "tide-blue", "light", true)
	f.expect(t, "PUT", `{"mode":""}`, "tide-blue", "", true)
	f.expect(t, "PUT", `{"color":"","mode":""}`, "", "", true)
	f.expect(t, "GET", "", "", "", true)

	f.id = 2
	f.expect(t, "GET", "", "", "", false)
	f.expect(t, "PUT", `{"color":"","mode":""}`, "", "", true)
	f.expect(t, "GET", "", "", "", true)
}

func TestUserAppearanceConcurrentPartialUpdates(t *testing.T) {
	f := newAppearanceAPI(t)
	t.Run("first saves", func(t *testing.T) {
		for field, body := range map[string]string{"color": `{"color":"ink"}`, "mode": `{"mode":"dark"}`} {
			t.Run(field, func(t *testing.T) {
				t.Parallel()
				f.request(t, "PUT", body, http.StatusOK)
			})
		}
	})
	// Drop idle connections so the read has to reopen the persisted account record.
	f.db.SetMaxIdleConns(0)
	f.expect(t, "GET", "", "ink", "dark", true)
}

func TestUserAppearanceAccessAndSitePolicy(t *testing.T) {
	f := newAppearanceAPI(t)
	f.id = 0
	f.request(t, "GET", "", http.StatusUnauthorized)
	f.request(t, "PUT", `{"mode":"dark"}`, http.StatusUnauthorized)
	f.id = 1
	f.expect(t, "PUT", `{"color":"teal"}`, "teal", "", true)
	f.site.customizable = "false"
	f.request(t, "PUT", `{"mode":"dark"}`, http.StatusForbidden)
	f.request(t, "PUT", `{"color":""}`, http.StatusForbidden)
	f.expect(t, "GET", "", "teal", "", true)

	f.id, f.role = 2, service.RoleAdmin
	f.expect(t, "GET", "", "", "", false)
	f.request(t, "PUT", `{"user_id":1,"mode":"dark"}`, http.StatusBadRequest)
	f.expect(t, "PUT", `{"mode":"light"}`, "", "light", true)
	f.expect(t, "GET", "", "", "light", true)
	f.id, f.role = 1, service.RoleUser
	f.expect(t, "GET", "", "teal", "", true)
	f.site.customizable = "true"
	f.expect(t, "PUT", `{"mode":"system"}`, "teal", "system", true)
}

func TestUserAppearanceInvalidWritesAreAtomic(t *testing.T) {
	f := newAppearanceAPI(t)
	for _, body := range []string{
		``, `{}`, `null`, `[]`, `{"mode":`, `{"mode":"light"}{}`, `{"mode":"light","mode":"dark"}`,
		`{"color":null}`, `{"color":"ink","mode":null}`, `{"mode":false}`, `{"color":1}`,
		`{"color":"ink","mode":"auto"}`, `{"color":"#ffffff","mode":"light"}`, `{"mode":" dark"}`,
		`{"color":"INK"}`, `{"Mode":"dark"}`, `{"mode":"dark","configured":true}`, `{"role":"admin","mode":"dark"}`,
	} {
		f.request(t, "PUT", body, http.StatusBadRequest)
	}
	f.expect(t, "GET", "", "", "", false)
	f.expect(t, "PUT", `{"color":"ink","mode":"dark"}`, "ink", "dark", true)
	f.request(t, "PUT", `{"color":"","mode":"invalid"}`, http.StatusBadRequest)
	f.expect(t, "GET", "", "ink", "dark", true)
}

func TestUserAppearanceStorageFailureIsNotAnUnsetPreference(t *testing.T) {
	f := newAppearanceAPI(t)
	require.NoError(t, f.db.Close())
	f.request(t, "GET", "", http.StatusInternalServerError)
	f.request(t, "PUT", `{"mode":"dark"}`, http.StatusInternalServerError)
}
