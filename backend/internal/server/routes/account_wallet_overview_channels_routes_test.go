package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	servermiddleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestWalletOverviewChannelMetricsRouteRequiresFullAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handlers := &handler.Handlers{Admin: &handler.AdminHandlers{Account: &adminhandler.AccountHandler{}}}
	adminAuth := servermiddleware.AdminAuthMiddleware(func(c *gin.Context) {
		switch c.GetHeader("Authorization") {
		case "":
			servermiddleware.AbortWithError(c, http.StatusUnauthorized, "UNAUTHORIZED", "Authorization required")
		case "Bearer user-fixture":
			servermiddleware.AbortWithError(c, http.StatusForbidden, "FORBIDDEN", "Admin access required")
		case "Bearer restricted-fixture":
			principal := &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{{Permissions: []string{"accounts.stats.read"}}}}}
			if !adminaccess.RouteAllowed(principal.Policy, c.Request.Method, c.FullPath()) {
				servermiddleware.AbortWithError(c, http.StatusForbidden, "FORBIDDEN", "Full administrator access required")
				return
			}
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), principal))
			c.Next()
		default:
			c.Next()
		}
	})
	RegisterAdminRoutes(router.Group("/api/v1"), handlers, adminAuth,
		func(c *gin.Context) { c.Next() }, func(c *gin.Context) { c.Next() }, nil, nil)

	for _, tc := range []struct {
		name   string
		auth   string
		status int
	}{
		{name: "anonymous", status: http.StatusUnauthorized},
		{name: "non admin", auth: "Bearer user-fixture", status: http.StatusForbidden},
		// Raw usage permission must not grant access to this full-admin route.
		{name: "restricted admin", auth: "Bearer restricted-fixture", status: http.StatusForbidden},
		{name: "full admin reaches handler", auth: "Bearer full-admin-fixture", status: http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, route := range []struct{ method, path, body string }{
				{http.MethodPost, "/api/v1/admin/accounts/wallet-overview/channels", `{"account_ids":[1]}`},
				{http.MethodPut, "/api/v1/admin/accounts/wallet-settings/name", `{"id":"sub:fixture","name":"After","expected_name":"Before"}`},
				{http.MethodPost, "/api/v1/admin/accounts/wallet-settings/cleanup", `{"id":"sub:fixture","revision":3,"expected_name":"Before","member_revisions":{}}`},
			} {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(route.method, route.path, strings.NewReader(route.body))
				req.Header.Set("Authorization", tc.auth)
				router.ServeHTTP(rec, req)
				require.Equal(t, tc.status, rec.Code, route.path)
			}
		})
	}
}
