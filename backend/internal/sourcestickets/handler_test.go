package sourcestickets

import (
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

func routes(h *Handler, id int64, role string) *gin.Engine {
	return routesWithMethod(h, id, role, "jwt")
}

func routesWithMethod(h *Handler, id int64, role, method string) *gin.Engine {
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		if id != 0 {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: id})
		}
		c.Set(string(middleware.ContextKeyUserRole), role)
		c.Set("auth_method", method)
	})
	h.Register(engine.Group(""), nil)
	h.Register(nil, engine.Group("/admin"))
	return engine
}

func request(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	return rec
}

func TestAuthRequired(t *testing.T) {
	h := New(nil)
	h.Register(nil, nil)
	for _, method := range []string{"", "admin_api_key", "management_mcp"} {
		router := routesWithMethod(h, 1, domain.RoleAdmin, method)
		require.Equal(t, http.StatusForbidden, request(router, "GET", "/admin/tickets?q=fixture", "").Code)
	}
	for _, id := range []int64{0, -1} {
		router := routes(h, id, domain.RoleAdmin)
		for _, r := range router.Routes() {
			rec := request(router, r.Method, strings.ReplaceAll(r.Path, ":id", "1"), "")
			require.Equal(t, http.StatusUnauthorized, rec.Code)
		}
	}
	for _, role := range []string{"", domain.RoleUser} {
		router := routes(h, 1, role)
		for _, r := range router.Routes() {
			if strings.HasPrefix(r.Path, "/admin/") {
				rec := request(router, r.Method, strings.ReplaceAll(r.Path, ":id", "1"), "")
				require.Equal(t, http.StatusForbidden, rec.Code)
			}
		}
	}
}

func TestRejectInvalidInputBeforeDB(t *testing.T) {
	router := routes(New(nil), 1, domain.RoleAdmin)
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/tickets/0", "", 400},
		{"GET", "/tickets/invalid", "", 400},
		{"GET", "/tickets?scope=invalid", "", 400},
		{"GET", "/tickets?scope=closed", "", 400},
		{"GET", "/admin/tickets?scope=unread", "", 400},
		{"GET", "/admin/tickets?scope=open", "", 400},
		{"GET", "/tickets?category=invalid", "", 400},
		{"GET", "/tickets?status=invalid", "", 400},
		{"GET", "/tickets?q=%00", "", 400},
		{"POST", "/tickets", `{"title":"hidden","body":"hidden","category":"api","user_id":2}`, 400},
		{"POST", "/tickets", `{"title":" ","body":"hidden","category":"api"}`, 400},
		{"POST", "/tickets", `{"title":"hidden","body":"hidden","category":"bad"}`, 400},
		{"POST", "/tickets/1/messages", `{"body":"hidden","author_id":2}`, 400},
		{"POST", "/tickets/1/messages", `{"body":"hidden","is_staff":true}`, 400},
		{"POST", "/tickets/1/messages", `{"body":"hidden","internal":true}`, 403},
		{"POST", "/tickets/1/messages", `{"body":"hidden"}{}`, 400},
		{"POST", "/tickets/1/messages", `{"body":"\u0000hidden"}`, 400},
		{"POST", "/tickets/1/messages", `{"body":"` + strings.Repeat("字", 2001) + `"}`, 400},
		{"POST", "/tickets/1/messages", strings.Repeat(" ", 1<<16) + `{"body":"hidden"}`, 400},
		{"PATCH", "/tickets/1", `{"assignee_id":0}`, 403},
		{"PATCH", "/admin/tickets/1", `{"assignee_id":2}`, 403},
		{"PATCH", "/admin/tickets/1", `{"status":"hidden"}`, 400},
		{"PATCH", "/admin/tickets/1", `{}`, 400},
	} {
		rec := request(router, tc.method, tc.path, tc.body)
		require.Equal(t, tc.status, rec.Code, "%s %s", tc.method, tc.path)
		require.True(t, json.Valid(rec.Body.Bytes()))
		require.NotContains(t, rec.Body.String(), "hidden")
	}
}
