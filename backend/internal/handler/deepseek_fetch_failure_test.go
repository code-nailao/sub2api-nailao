//go:build unit

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Only Begin is legal on this path. A save, settlement or direct charge
// would reach an unimplemented method and fail the test.
type fetchFailureJournal struct {
	service.UsageBillingRepository
	service.DeepSeekUsageJournal
	begins int
}

func (j *fetchFailureJournal) BeginDeepSeekUsage(context.Context, string, int64, int64, int64, time.Time) error {
	j.begins++
	return nil
}

const fetchHTTPFailure = `{"error":{"type":"not_found_error","message":"failed to fetch URL"}}`

type fetchFailureUpstream struct {
	service.HTTPUpstream
	t     *testing.T
	calls int
}

func (u *fetchFailureUpstream) Do(r *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.calls++
	require.Equal(u.t, "/v1/tools/fetch", r.URL.Path)
	require.True(u.t, service.HTTPUpstreamRedirectsDisabled(r.Context()))
	if r.GetBody != nil {
		u.t.Error("Fetch transport can replay the body")
	}
	_ = r.Body.Close()
	return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(fetchHTTPFailure))}, nil
}

func TestDeepSeekFetchFailureHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{RunMode: config.RunModeStandard}
	cfg.Billing.InflightReservation.Enabled = true
	price := 1.0
	group := &service.Group{ID: 1, Platform: service.PlatformDeepseek, Status: service.StatusActive, Hydrated: true, SubscriptionType: service.SubscriptionTypeStandard, SearchPricePer1k: &price,
		DeepSeekTools: service.DeepSeekToolsConfig{Enabled: true, FetchPricePer1K: &price}}
	key := &service.APIKey{ID: 1, UserID: 1, User: &service.User{ID: 1, Balance: 1, Status: service.StatusActive}, GroupID: &group.ID, Group: group}
	repo := &openAIWSFailoverHandlerAccountRepoStub{}
	for _, id := range []int64{1, 2} {
		repo.accounts = append(repo.accounts, service.Account{ID: id, Platform: service.PlatformDeepseek, Type: service.AccountTypeAPIKey, Status: service.StatusActive,
			Schedulable: true, GroupIDs: []int64{group.ID}, Concurrency: 1, Extra: map[string]any{"deepseek_tools_enabled": true},
			Credentials: map[string]any{"api_key": "fixture-only", "base_url": "https://upstream.example/v1"}})
	}
	upstream := &fetchFailureUpstream{t: t}
	cache := newHandlerInflightCache(1)
	billing := service.NewBillingCacheService(cache, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	slots := service.NewConcurrencyService(&fakeConcurrencyCache{})
	ledger := &fetchFailureJournal{}
	gateway := service.NewOpenAIGatewayService(repo, nil, ledger, nil, nil, nil, nil, cfg, nil, slots, service.NewBillingService(cfg, nil), nil, billing, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
	h := NewOpenAIGatewayHandler(gateway, slots, billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
	router := gin.New()
	rec := httptest.NewRecorder()
	router.POST("/v1/tools/fetch", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyAPIKey), key)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: key.UserID, Concurrency: 1})
		c.Next()
		t.Logf("downstream=1 upstream=%d HTTP=%d journals=%d", upstream.calls, rec.Code, ledger.begins)
		_, observed := smartHTTPOutcome(c)
		require.False(t, observed)
		body := gjson.Parse(rec.Body.String())
		phase, _, owner, source := classifyOpsErrorLog(c, body.Get("error.type").Str, body.Get("error.message").Str, "", c.Writer.Status())
		require.Equal(t, "request", phase)
		require.Equal(t, "client", owner)
		require.Equal(t, "client_request", source)
	}, h.AdmitDeepSeekToolBody, middleware.RejectConflictingRequestFields(), h.DeepSeekTool)
	req := httptest.NewRequest(http.MethodPost, "/v1/tools/fetch", strings.NewReader(`{"url":"https://page.example/private"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Equal(t, "false", rec.Header().Get("X-Should-Retry"))
	require.JSONEq(t, fetchHTTPFailure, rec.Body.String())
	require.Equal(t, 1, upstream.calls)
	require.Equal(t, 1, ledger.begins)
	require.Zero(t, cache.count())
	require.Empty(t, repo.rateLimitedIDs)
	metrics := gateway.SnapshotOpenAIAccountSchedulerMetrics()
	require.Zero(t, metrics.AccountSwitchTotal)
	require.Zero(t, metrics.RuntimeStatsAccountCount)
}
