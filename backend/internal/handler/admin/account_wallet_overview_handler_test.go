package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type walletOverviewHandlerAccounts struct{ service.AccountRepository }

func (walletOverviewHandlerAccounts) ListAllWithFilters(context.Context, string, string, string, string, int64, string) ([]service.Account, error) {
	return []service.Account{{ID: 1, Name: "fixture", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": "https://wallet.example", "api_key": "example-key"}}}, nil
}

type walletOverviewHandlerRegistry struct {
	service.WalletRegistryRepository
}

func (walletOverviewHandlerRegistry) Read(context.Context) (service.WalletRegistry, error) {
	return service.WalletRegistry{}, nil
}

type walletOverviewHandlerSnapshots struct {
	service.AccountWalletSnapshotRepository
}

func (walletOverviewHandlerSnapshots) List(context.Context) ([]service.AccountWalletSnapshot, error) {
	return nil, nil
}

type walletOverviewHandlerUsage struct {
	service.UsageLogRepository
	empty, failed bool
	queries       int
}

func (s *walletOverviewHandlerUsage) GetAccountHourlyCosts(_ context.Context, _ []int64, _, end time.Time) ([]service.WalletHourlyCost, error) {
	s.queries++
	// Return data alongside an error to verify the partial result is not used.
	if s.empty {
		return nil, nil
	}
	data := []service.WalletHourlyCost{{AccountID: 1, Bucket: end.Add(-time.Hour), Cost: 2, Requests: 3}}
	if s.failed {
		return data, errors.New("fixture usage unavailable")
	}
	return data, nil
}

func TestWalletOverviewHandlerCostReferenceAvailability(t *testing.T) {
	for _, tc := range []struct {
		name, query       string
		empty, failed     bool
		included          bool
		queries, response int
		cost              float64
		requests          int64
		wantRateSource    string
	}{
		{name: "legacy default", included: true, queries: 1, response: http.StatusOK, cost: 2, requests: 3, wantRateSource: "estimated"},
		{name: "explicit true", query: "&include_cost_reference=true", included: true, queries: 1, response: http.StatusOK, cost: 2, requests: 3, wantRateSource: "estimated"},
		{name: "opt out", query: "&include_cost_reference=false", response: http.StatusOK, wantRateSource: "none"},
		{name: "failed lookup", failed: true, queries: 1, response: http.StatusOK, wantRateSource: "none"},
		{name: "known zero", empty: true, included: true, queries: 1, response: http.StatusOK, wantRateSource: "none"},
		{name: "invalid flag", query: "&include_cost_reference=off", response: http.StatusBadRequest},
		{name: "missing flag value", query: "&include_cost_reference=", response: http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			usage := &walletOverviewHandlerUsage{empty: tc.empty, failed: tc.failed}
			svc := service.NewWalletOverviewService(walletOverviewHandlerAccounts{}, walletOverviewHandlerRegistry{}, walletOverviewHandlerSnapshots{}, usage, nil)
			h := &AccountHandler{walletOverview: svc}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodGet, "/wallet-overview?rate_hours=1"+tc.query, nil)
			h.GetWalletOverview(c)
			require.Equal(t, tc.queries, usage.queries)
			require.Equal(t, tc.response, rec.Code)
			if tc.response != http.StatusOK {
				return
			}
			var payload struct {
				Data struct {
					CostReferenceIncluded *bool                       `json:"cost_reference_included"`
					Rows                  []service.WalletOverviewRow `json:"rows"`
				} `json:"data"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload))
			require.NotNil(t, payload.Data.CostReferenceIncluded)
			require.Equal(t, tc.included, *payload.Data.CostReferenceIncluded)
			require.Len(t, payload.Data.Rows, 1)
			row := payload.Data.Rows[0]
			require.Equal(t, tc.cost, row.Cost72h)
			require.Equal(t, tc.requests, row.Requests24h)
			require.Equal(t, tc.wantRateSource, row.RateSource)
			require.Nil(t, row.HoursRemaining)
		})
	}
}
