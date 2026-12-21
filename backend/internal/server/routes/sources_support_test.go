//go:build unit

package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/sourcesbilling"
	"github.com/Wei-Shaw/sub2api/internal/sourcescredits"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinvoices"
	"github.com/Wei-Shaw/sub2api/internal/sourcesnotifications"
	"github.com/Wei-Shaw/sub2api/internal/sourcesrebates"
	"github.com/Wei-Shaw/sub2api/internal/sourcesstatus"
	"github.com/Wei-Shaw/sub2api/internal/sourcestickets"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestConsoleSupportRoutes(t *testing.T) {
	h := &handler.Handlers{
		Billing: sourcesbilling.New(nil), Diagnostics: sourcesdiagnostics.New(nil), Rebates: sourcesrebates.New(nil),
		OfficialStatus: sourcesstatus.New(""), Notifications: sourcesnotifications.New(nil), Tickets: sourcestickets.New(nil), Invoices: sourcesinvoices.New(nil), InvoiceCredits: sourcescredits.New(nil)}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
		c.Set("auth_method", "admin_api_key")
	})
	registerConsoleSupport(h, r.Group("/api/v1"), false)
	registerConsoleSupport(h, r.Group("/api/v1/admin"), true)
	for _, path := range []string{"/billing", "/user/aff/records", "/admin/connections", "/admin/connections/test", "/admin/connections/collection", "/official-status", "/admin/official-status", "/tickets", "/tickets/1", "/tickets/1/attachments/1", "/admin/tickets/1/attachments/1", "/invoices", "/invoices/orders", "/invoices/headers", "/admin/invoices", "/admin/invoices/credits", "/admin/tickets", "/notifications", "/notifications/unread", "/admin/notifications", "/admin/notifications/unread", "/invoices/1/attachments/1", "/admin/invoices/1/attachments/1"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1"+path, nil))
		require.Equal(t, http.StatusForbidden, w.Code, path)
		require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	}
	put := httptest.NewRecorder()
	r.ServeHTTP(put, httptest.NewRequest(http.MethodPut, "/api/v1/admin/connections/collection", nil))
	require.Equal(t, http.StatusForbidden, put.Code)
	require.Contains(t, put.Header().Get("Cache-Control"), "no-store")
	for _, misplaced := range []string{"/connections", "/connections/collection", "/connections/test", "/admin/billing", "/admin/user/aff/records"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1"+misplaced, nil))
		require.Equal(t, http.StatusNotFound, w.Code, misplaced)
	}
}

func TestConsoleSupportSessions(t *testing.T) {
	for _, tc := range []struct {
		admin  bool
		method string
		id     int64
		status int
	}{
		{false, "", 1, 204}, {true, "jwt", 1, 204}, {true, "", 1, 403}, {true, "jwt", 0, 403}, {false, "", 0, 403}, {false, "management_mcp", 1, 403},
	} {
		r := gin.New()
		r.GET("/", func(c *gin.Context) {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: tc.id})
			c.Set("auth_method", tc.method)
		}, consoleSession(tc.admin), func(c *gin.Context) { c.Status(204) })
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		require.Equal(t, tc.status, w.Code)
	}
}
