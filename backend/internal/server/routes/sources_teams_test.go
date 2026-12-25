//go:build unit

package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSourcesTeamsConsoleBoundary(t *testing.T) {
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
		c.Set("auth_method", c.GetHeader("X-Fixture-Method"))
	})
	step := func(c *gin.Context) { c.AbortWithStatus(http.StatusPreconditionRequired) }
	h := &handler.SourcesTeamsHandler{}
	registerTeams(router.Group("/api/v1"), h, false, step, nil)
	registerTeams(router.Group("/api/v1/admin"), h, true, step, nil)
	for _, route := range []struct{ method, path string }{
		{"POST", "/teams/1/wallet/deposit"}, {"POST", "/teams/1/wallet/withdraw"},
		{"POST", "/teams/1/transfer-ownership"}, {"DELETE", "/teams/1"},
		{"POST", "/teams/1/api-keys"}, {"POST", "/teams/1/api-keys/1/rotate"},
		{"DELETE", "/admin/teams/1"}, {"PATCH", "/admin/teams/settings"}, {"PATCH", "/admin/teams/1"}, {"POST", "/admin/teams/1/holds/fixture/reconcile"},
	} {
		for _, auth := range []string{"admin_api_key", "mcp_oauth", "jwt"} {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(route.method, "/api/v1"+route.path, nil)
			req.Header.Set("X-Fixture-Method", auth)
			router.ServeHTTP(w, req)
			want := http.StatusForbidden
			if auth == "jwt" {
				want = http.StatusPreconditionRequired
			}
			require.Equal(t, want, w.Code, route.path)
			require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
		}
	}
}
