//go:build unit

package routes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type dailyWalletAccounts struct {
	service.AccountRepository
	account service.Account
}

func (r dailyWalletAccounts) ListAllWithFilters(context.Context, string, string, string, string, int64, string) ([]service.Account, error) {
	return []service.Account{r.account}, nil
}

type dailyWalletRegistry struct {
	service.WalletRegistryRepository
}

func (dailyWalletRegistry) Read(context.Context) (service.WalletRegistry, error) {
	return service.WalletRegistry{}, nil
}

type dailyWalletSnapshots struct {
	service.AccountWalletSnapshotRepository
	row service.AccountWalletSnapshot
}

func (r dailyWalletSnapshots) List(context.Context) ([]service.AccountWalletSnapshot, error) {
	return []service.AccountWalletSnapshot{r.row}, nil
}

func TestWalletDailyUsageFullAdminRoute(t *testing.T) {
	gin.SetMode(gin.TestMode)
	a := service.Account{ID: 1, Type: service.AccountTypeAPIKey, Platform: service.PlatformOpenAI,
		Credentials: map[string]any{"base_url": "https://wallet.example", "api_key": "YOUR_API_KEY"}}
	checked := time.Now().UTC().Add(-time.Minute)
	day := checked.AddDate(0, 0, -2).Format(time.DateOnly)
	wallet := service.AccountWallet{Status: "ready", Unit: "USD", Remaining: "0", CheckedAt: &checked}
	wallet.DailyUsage = &service.WalletDailyUsage{
		Scope: "business_key", TimezoneConfirmed: true, Timezone: "Asia/Shanghai", Unit: "USD",
		Days: []service.WalletUsageDay{{Date: day, ActualCost: "0.1234567890123456789"}},
	}
	snap := service.AccountWalletSnapshot{AccountID: a.ID, Identity: service.AccountWalletIdentity(&a), Value: wallet}
	h := &adminhandler.AccountHandler{}
	h.SetWalletOverviewService(service.NewWalletOverviewService(dailyWalletAccounts{account: a}, dailyWalletRegistry{}, dailyWalletSnapshots{row: snap}, nil, nil))
	settings := service.NewSettingService(nil, nil)
	settings.SetScopedAdminKeyRepository(&scopedRouteKeys{})
	auth := middleware.NewAdminAuthMiddleware(nil, service.NewUserService(&scopedRouteUsers{}, nil, nil, nil), settings, nil)
	router := gin.New()
	RegisterAdminRoutes(router.Group("/api/v1"), &handler.Handlers{Admin: &handler.AdminHandlers{Account: h}},
		auth, func(c *gin.Context) { c.Next() }, func(c *gin.Context) { c.Next() }, nil, nil)

	const path = "/api/v1/admin/accounts/wallet-overview"
	request := func(key, query string, status int) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path+query, nil)
		if key != "" {
			req.Header.Set("x-api-key", key)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code)
		require.NotContains(t, rec.Body.String(), "YOUR_API_KEY")
		return rec.Body.String()
	}
	const query = "?include_cost_reference=false"
	full, _, err := settings.CreateScopedAdminKey(t.Context(), service.ScopedAdminKeyInput{
		Name: "fixture", Enabled: true, ConfirmFullAccess: true, Policy: adminaccess.Policy{FullAccess: true},
	}, 9)
	require.NoError(t, err)
	body := request(full, query, http.StatusOK)
	var response struct {
		Data service.WalletOverview `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &response))
	require.False(t, response.Data.CostReferenceIncluded)
	require.Len(t, response.Data.Rows, 1)
	row := response.Data.Rows[0]
	require.NotNil(t, row.Balance.CheckedAt)
	require.NotNil(t, row.DailyUsage)
	require.True(t, row.DailyUsage.Usable)
	require.Contains(t, body, `"actual_cost":"0.1234567890123456789"`)
	require.NotContains(t, request(full, "", http.StatusOK), "daily_usage")
	require.NotContains(t, request("", query, http.StatusUnauthorized), "daily_usage")
	restricted, _, err := settings.CreateScopedAdminKey(t.Context(), service.ScopedAdminKeyInput{
		Name: "restricted", Enabled: true, Policy: adminaccess.Policy{GlobalPermissions: []string{"dashboard.read"}},
	}, 9)
	require.NoError(t, err)
	require.NotContains(t, request(restricted, query, http.StatusForbidden), "daily_usage")
}
