//go:build unit

package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestDashboardActivityRouteRequiresDashboardRead(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	agg := struct {
		service.DashboardAggregationRepository
	}{}
	svc := service.NewDashboardService(repository.NewUsageLogRepository(nil, db), agg, nil, nil)
	h := &handler.Handlers{Admin: &handler.AdminHandlers{Dashboard: adminhandler.NewDashboardHandler(svc, nil)}}
	settings := service.NewSettingService(nil, nil)
	settings.SetScopedAdminKeyRepository(&scopedRouteKeys{})
	auth := middleware.NewAdminAuthMiddleware(nil, service.NewUserService(&scopedRouteUsers{}, nil, nil, nil), settings, nil)
	router := gin.New()
	RegisterAdminRoutes(router.Group("/api/v1"), h, auth, func(c *gin.Context) { c.Next() }, func(c *gin.Context) { c.Next() }, nil, nil)

	request := func(method, permission string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/admin/dashboard/activity", nil)
		if permission != "" {
			key, _, err := settings.CreateScopedAdminKey(context.Background(), service.ScopedAdminKeyInput{
				Name: "activity", Enabled: true, Policy: adminaccess.Policy{GlobalPermissions: []string{permission}},
			}, 9)
			require.NoError(t, err)
			req.Header.Set("x-api-key", key)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, want, rec.Code, rec.Body.String())
		return rec.Body.String()
	}
	mock.ExpectQuery("FROM usage_dashboard_daily").WillReturnRows(sqlmock.NewRows([]string{"date"}))
	body := request(http.MethodGet, "dashboard.read", http.StatusOK)
	require.Equal(t, "0", gjson.Get(body, "code").Raw)
	require.Equal(t, "[]", gjson.Get(body, "data.trend").Raw)
	// Authorization must still run on a warm cache.
	request(http.MethodGet, "", http.StatusUnauthorized)
	request(http.MethodGet, "users.read", http.StatusForbidden)
	request(http.MethodPost, "dashboard.read", http.StatusNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}
