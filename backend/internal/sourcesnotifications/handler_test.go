package sourcesnotifications

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const (
	userPath  = "/api/v1/notifications"
	adminPath = "/api/v1/admin/notifications"
)

func routes(h *Handler, id int64, role, method string) *gin.Engine {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if id != 0 {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: id})
		}
		c.Set(string(middleware.ContextKeyUserRole), role)
		c.Set("auth_method", method)
	})
	h.Register(r.Group("/api/v1"), nil)
	h.Register(nil, r.Group("/api/v1/admin"))
	return r
}

func request(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func TestRoutePermissions(t *testing.T) {
	h := New(nil)
	h.Register(nil, nil)
	for _, tc := range []struct {
		id           int64
		role, method string
		adminOnly    bool
		status       int
	}{
		{0, domain.RoleAdmin, "jwt", false, http.StatusUnauthorized},
		{-1, domain.RoleAdmin, "jwt", false, http.StatusUnauthorized},
		{1, domain.RoleUser, "jwt", true, http.StatusForbidden},
		{1, "", "jwt", true, http.StatusForbidden},
		{1, domain.RoleAdmin, "", true, http.StatusForbidden},
		{1, domain.RoleAdmin, "admin_api_key", false, http.StatusForbidden},
		{1, domain.RoleAdmin, "management_mcp", false, http.StatusForbidden},
	} {
		r := routes(h, tc.id, tc.role, tc.method)
		require.Len(t, r.Routes(), 6)
		for _, route := range r.Routes() {
			if tc.adminOnly && !strings.HasPrefix(route.Path, adminPath) {
				continue
			}
			w := request(r, route.Method, route.Path, `{"all":true}`)
			require.Equal(t, tc.status, w.Code)
			require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
			require.True(t, json.Valid(w.Body.Bytes()))
		}
	}
}

func TestRejectInvalidSelection(t *testing.T) {
	r := routes(New(nil), 1, domain.RoleAdmin, "jwt")
	for _, body := range []string{
		"", "null", "{}", "[]", `{"all":false}`, `{"all":"true"}`, `{"all":true}{}`,
		`{"all":true,"ids":[]}`, `{"all":true,"ids":null}`, `{"all":false,"all":true}`,
		`{"all":true,"user_id":1}`, `{"ids":null}`, `{"ids":[null]}`, `{"ids":[]}`,
		`{"ids":[""]}`, `{"ids":["private"]}`, `{"ids":["invoice_new:0"]}`,
		`{"ids":["invoice_new:9999999999999999999"]}`, `{"ids":["ticket_new:1"],"all":true}`,
		`{"ids":[` + strings.Repeat(`"ticket_new:1",`, 1000) + `"ticket_new:2"]}`,
		strings.Repeat(" ", 128<<10) + `{"all":true}`,
	} {
		w := request(r, "POST", adminPath+"/read", body)
		require.Equal(t, http.StatusBadRequest, w.Code)
		require.NotContains(t, w.Body.String(), "private")
	}
}

func TestDatabaseErrorsStayPrivate(t *testing.T) {
	// A closed handle fails locally, before the driver can make a connection.
	db, err := sql.Open("postgres", "")
	require.NoError(t, err)
	require.NoError(t, db.Close())
	r := routes(New(db), 1, domain.RoleAdmin, "jwt")
	for _, route := range r.Routes() {
		w := request(r, route.Method, route.Path, `{"all":true}`)
		require.Equal(t, http.StatusInternalServerError, w.Code)
		require.NotContains(t, w.Body.String(), "sql:")
		require.NotContains(t, w.Body.String(), "closed")
	}
}
