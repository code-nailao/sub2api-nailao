//go:build unit

package handler

import (
	"context"
	"encoding/json"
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
	body  string
}

func (u *fetchFailureUpstream) Do(r *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.calls++
	require.Equal(u.t, "/v1/tools/fetch", r.URL.Path)
	require.True(u.t, service.HTTPUpstreamRedirectsDisabled(r.Context()))
	if r.GetBody != nil {
		u.t.Error("Fetch transport can replay the body")
	}
	_ = r.Body.Close()
	if u.body == "" {
		return nil, io.ErrUnexpectedEOF
	}
	return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(u.body))}, nil
}

func TestDeepSeekFetchFailureHTTP(t *testing.T) {
	const target = `{"url":"https://page.example/private?token=fixture-target"}`
	for _, tc := range []struct {
		name, upstream, response, category string
	}{
		{"target", `{"error":{"type":"not_found_error","message":"failed to fetch URL","param":"fixture-private"},"request_id":"fixture-receipt"}`,
			fetchHTTPFailure, "fetch_target_failed"},
		{"other", `{"error":{"type":"not_found_error","message":"failed to fetch URL: fixture-private"}}`,
			`{"error":{"type":"deepseek_tool_error","message":"Fetch returned HTTP 404."}}`, "fetch_http_404"},
		{"truncated", `{"error":{"message":"fixture-private"`,
			`{"error":{"type":"deepseek_tool_error","message":"Fetch returned HTTP 404. The outcome is unknown."}}`, "fetch_http_404"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec, entry := serveFetchFailureHTTP(t, "/v1/tools/fetch", target, tc.upstream, 1)
			require.Equal(t, http.StatusNotFound, rec.Code)
			require.Equal(t, "false", rec.Header().Get("X-Should-Retry"))
			require.JSONEq(t, tc.response, rec.Body.String())
			require.NotNil(t, entry.UpstreamStatusCode)
			require.Equal(t, http.StatusNotFound, *entry.UpstreamStatusCode)
			require.NotNil(t, entry.UpstreamErrorMessage)
			require.Equal(t, tc.category, *entry.UpstreamErrorMessage)
			if tc.category == "fetch_target_failed" {
				require.Equal(t, "not_found_error", entry.ErrorType)
				require.Equal(t, "request", entry.ErrorPhase)
				require.Equal(t, "client", entry.ErrorOwner)
				require.Equal(t, "client_request", entry.ErrorSource)
			} else {
				require.Equal(t, "upstream", entry.ErrorPhase)
				require.Equal(t, "provider", entry.ErrorOwner)
				require.Equal(t, "upstream_http", entry.ErrorSource)
			}
		})
	}
	for _, tc := range []struct {
		name, path, input string
		status, calls     int
	}{
		{"invalid_target", "/v1/tools/fetch", `{"url":"fixture-invalid"}`, http.StatusBadRequest, 0},
		{"local_404", "/v1/tools/unsupported", target, http.StatusNotFound, 0},
		{"no_response", "/v1/tools/fetch", target, http.StatusBadGateway, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec, entry := serveFetchFailureHTTP(t, tc.path, tc.input, "", tc.calls)
			require.Equal(t, tc.status, rec.Code)
			require.Nil(t, entry.UpstreamStatusCode)
			require.Nil(t, entry.UpstreamErrorMessage)
		})
	}
}

func serveFetchFailureHTTP(t *testing.T, path, input, upstreamBody string, wantCalls int) (*httptest.ResponseRecorder, *service.OpsInsertErrorLogInput) {
	t.Helper()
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
	upstream := &fetchFailureUpstream{t: t, body: upstreamBody}
	cache := newHandlerInflightCache(1)
	billing := service.NewBillingCacheService(cache, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	slots := service.NewConcurrencyService(&fakeConcurrencyCache{})
	ledger := &fetchFailureJournal{}
	gateway := service.NewOpenAIGatewayService(repo, nil, ledger, nil, nil, nil, nil, cfg, nil, slots, service.NewBillingService(cfg, nil), nil, billing, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
	h := NewOpenAIGatewayHandler(gateway, slots, billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
	setupOpsErrorLogTestQueue(t, 2)
	t.Cleanup(func() { resetOpsErrorLoggerStateForTest(t) })
	logs := &ingressRejectOpsRepo{}
	ops := service.NewOpsService(logs, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	router := gin.New()
	router.Use(OpsErrorLoggerMiddleware(ops))
	rec := httptest.NewRecorder()
	router.POST(path, func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyAPIKey), key)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: key.UserID, Concurrency: 1})
		c.Next()
		_, observed := smartHTTPOutcome(c)
		require.False(t, observed)
	}, h.AdmitDeepSeekToolBody, middleware.RejectConflictingRequestFields(), h.DeepSeekTool)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(input))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, wantCalls, upstream.calls)
	require.Equal(t, wantCalls, ledger.begins)
	require.Zero(t, cache.count())
	require.Empty(t, repo.rateLimitedIDs)
	metrics := gateway.SnapshotOpenAIAccountSchedulerMetrics()
	require.Zero(t, metrics.AccountSwitchTotal)
	require.Zero(t, metrics.RuntimeStatsAccountCount)

	require.Len(t, opsErrorLogQueue, 1)
	job := <-opsErrorLogQueue
	opsErrorLogQueueLen.Add(-1)
	opsErrorLogQueueBytes.Add(-job.queuedBytes)
	flushOpsErrorLogBatch([]opsErrorLogJob{job})
	require.Len(t, logs.entries, 1)
	entry := logs.entries[0]
	require.Equal(t, rec.Code, entry.StatusCode)
	require.Nil(t, entry.UpstreamErrorDetail)
	require.Nil(t, entry.UpstreamErrorsJSON)
	data, err := json.Marshal(entry)
	require.NoError(t, err)
	require.NotContains(t, string(data), "fixture-")
	require.NotContains(t, string(data), ".example")
	return rec, entry
}
