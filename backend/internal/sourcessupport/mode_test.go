package sourcessupport_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinvoices"
	"github.com/Wei-Shaw/sub2api/internal/sourcestickets"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func supportRouter(t *testing.T, auth gin.HandlerFunc) (*gin.Engine, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		mock.ExpectClose()
		require.NoError(t, db.Close())
		require.NoError(t, mock.ExpectationsWereMet())
	})
	r := gin.New()
	r.Use(auth)
	user, admin := r.Group(""), r.Group("/admin")
	sourcestickets.New(db).Register(user, admin)
	sourcesinvoices.New(db).Register(user, admin)
	return r, mock
}

func TestSupportUserRoutes(t *testing.T) {
	// Even an administrator using a personal route is subject to the setting.
	r, mock := supportRouter(t, func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
		c.Set(string(middleware.ContextKeyUserRole), domain.RoleAdmin)
	})

	for _, tc := range []struct {
		route, key, disabled, paused string
	}{
		{"GET /tickets", "ticket_mode", "TICKET_DISABLED", ""},
		{"GET /tickets/1", "ticket_mode", "TICKET_DISABLED", ""},
		{"GET /tickets/1/attachments/1", "ticket_mode", "TICKET_DISABLED", ""},
		{"POST /tickets/1/read", "ticket_mode", "TICKET_DISABLED", ""},
		{"POST /tickets/1/messages", "ticket_mode", "TICKET_DISABLED", ""},
		{"PATCH /tickets/1", "ticket_mode", "TICKET_DISABLED", ""},
		{"POST /tickets", "ticket_mode", "TICKET_DISABLED", "TICKET_PAUSED"},
		{"GET /invoices", "invoice_mode", "INVOICE_DISABLED", ""},
		{"GET /invoices/1/pictures/1", "invoice_mode", "INVOICE_DISABLED", ""},
		{"GET /invoices/1/attachments/1", "invoice_mode", "INVOICE_DISABLED", ""},
		{"GET /invoices/orders", "invoice_mode", "INVOICE_DISABLED", ""},
		{"GET /invoices/headers", "invoice_mode", "INVOICE_DISABLED", ""},
		{"POST /invoices/preview", "invoice_mode", "INVOICE_DISABLED", "INVOICE_PAUSED"},
		{"POST /invoices", "invoice_mode", "INVOICE_DISABLED", "INVOICE_PAUSED"},
		{"POST /invoices/headers", "invoice_mode", "INVOICE_DISABLED", "INVOICE_PAUSED"},
		{"PUT /invoices/headers/1", "invoice_mode", "INVOICE_DISABLED", "INVOICE_PAUSED"},
		{"DELETE /invoices/headers/1", "invoice_mode", "INVOICE_DISABLED", "INVOICE_PAUSED"},
	} {
		t.Run(tc.route, func(t *testing.T) {
			method, path, _ := strings.Cut(tc.route, " ")
			check := func(mode, reason string) {
				t.Helper()
				mock.ExpectQuery("SELECT value FROM settings").WithArgs(tc.key).
					WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(mode))
				rec := httptest.NewRecorder()
				r.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
				require.Equal(t, http.StatusForbidden, rec.Code)
				var reply response.Response
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &reply))
				require.Equal(t, http.StatusForbidden, reply.Code)
				require.Equal(t, reason, reply.Reason)
				require.Nil(t, reply.Data)
				require.NoError(t, mock.ExpectationsWereMet())
			}
			check("disabled", tc.disabled)
			if tc.paused != "" {
				check("paused", tc.paused)
			}
		})
	}
}

func TestSupportModeLookupAfterAuthentication(t *testing.T) {
	r, mock := supportRouter(t, func(c *gin.Context) {
		if role := c.GetHeader("X-Test-Role"); role != "" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
			c.Set(string(middleware.ContextKeyUserRole), role)
			if role == domain.RoleAdmin {
				// Mirror the admin console middleware before testing request validation.
				c.Set("auth_method", "jwt")
			}
		}
	})
	get := func(path, role string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path+"?status=invalid", nil)
		req.Header.Set("X-Test-Role", role)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	for _, path := range []string{"/tickets", "/invoices"} {
		mock.ExpectQuery("SELECT value FROM settings").WillReturnError(errors.New("lookup failure"))
		require.Equal(t, http.StatusUnauthorized, get(path, "").Code)
		require.Equal(t, http.StatusForbidden, get("/admin"+path, domain.RoleUser).Code)
		require.Equal(t, http.StatusBadRequest, get("/admin"+path, domain.RoleAdmin).Code)
		rec := get(path, domain.RoleUser)
		require.Equal(t, http.StatusInternalServerError, rec.Code)
		require.NotContains(t, rec.Body.String(), "lookup failure")
	}
}
