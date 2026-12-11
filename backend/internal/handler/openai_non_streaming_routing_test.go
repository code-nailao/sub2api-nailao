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
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/testutil"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestOpenAIResponses_NonStreamingOwnerVetoDoesNotSwitchAccounts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	groupID := int64(81)
	const responseID = "resp_test_owner"
	owner := service.Account{
		ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true, Concurrency: 1,
		GroupIDs:    []int64{groupID},
		Credentials: map[string]any{"api_key": "synthetic", "base_url": "https://example.invalid"},
		Extra:       map[string]any{"openai_passthrough": true},
	}
	backup := owner
	backup.ID, backup.Priority = 2, 1
	repo := &openAIWSFailoverHandlerAccountRepoStub{accounts: []service.Account{owner, backup}}
	cache := &nonStreamingContinuationCache{bindings: make(map[string]int64)}
	cache.onRelease = func() {
		// Re-enable the owner before any subsequent scheduler lookup. This must
		// not convert the in-flight continuation into a request to the backup.
		repo.accounts[0].Extra = owner.Extra
	}
	var accountSlots []int64
	cache.acquireAccountSlotFn = func(_ context.Context, accountID int64, _ int, _ string) (bool, error) {
		accountSlots = append(accountSlots, accountID)
		if accountID != owner.ID {
			return true, nil
		}
		if len(accountSlots) < 3 {
			return false, nil
		}
		repo.accounts[0].Extra = map[string]any{service.SupportsNonStreamingExtraKey: false}
		return true, nil
	}
	ctx := context.Background()
	state := service.NewOpenAIWSStateStore(cache)
	require.NoError(t, state.BindResponseAccount(ctx, groupID, responseID, owner.ID, time.Minute))

	cfg := &config.Config{RunMode: config.RunModeSimple}
	cfg.Gateway.Scheduling.StickySessionWaitTimeout = time.Second
	cfg.Gateway.Scheduling.StickySessionMaxWaiting = 2
	cfg.Gateway.MaxAccountSwitches = 2
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	slots := service.NewConcurrencyService(cache)
	upstream := &openAIHTTPPassthroughFailoverUpstream{}
	gw := service.NewOpenAIGatewayService(repo, nil, nil, nil, nil, nil, cache, cfg, nil, slots,
		service.NewBillingService(cfg, nil), nil, billing, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
	apiKey := &service.APIKey{
		ID: 902, GroupID: &groupID,
		User:  &service.User{ID: 903, Status: service.StatusActive},
		Group: &service.Group{ID: groupID, Platform: service.PlatformOpenAI, Status: service.StatusActive},
	}
	require.NoError(t, gw.BindOpenAIHTTPResponseOwner(ctx, groupID, responseID, apiKey.User.ID, apiKey.ID))
	h := NewOpenAIGatewayHandler(gw, slots, billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
	w := serveNonStreamingTestResponses(h, apiKey, `{"model":"gpt-5.1","input":"hello","stream":false,"previous_response_id":"resp_test_owner"}`)

	require.Equal(t, http.StatusBadRequest, w.Code)
	require.JSONEq(t, `{"error":{"type":"invalid_request_error","code":"non_streaming_not_supported","message":"该响应所属账号不支持非流式请求"}}`, w.Body.String())
	require.Equal(t, []int64{owner.ID, owner.ID, owner.ID}, accountSlots)
	require.EqualValues(t, 1, cache.releaseAccountCalled)
	require.Empty(t, upstream.calls())
	require.True(t, gw.HasPreviousResponseBinding(ctx, &groupID, responseID))
}

func TestOpenAIResponses_ImageToolDoesNotBypassNonStreamingPolicy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	groupID := int64(81)
	streamOnly := service.Account{
		ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true, Concurrency: 1,
		GroupIDs: []int64{groupID},
		Extra: map[string]any{
			service.SupportsNonStreamingExtraKey:     false,
			openai_compat.ExtraKeyResponsesSupported: true,
		},
	}
	chatOnly := streamOnly
	chatOnly.ID = 2
	chatOnly.Extra = map[string]any{openai_compat.ExtraKeyResponsesSupported: false}
	repo := &openAINonStreamingPoolRepo{openAIWSFailoverHandlerAccountRepoStub{accounts: []service.Account{streamOnly, chatOnly}}}
	cfg := &config.Config{RunMode: config.RunModeSimple}
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	cache := &concurrencyCacheMock{
		acquireAccountSlotFn: func(context.Context, int64, int, string) (bool, error) {
			t.Error("an incompatible account was selected for a non-streaming Responses request")
			return true, nil
		},
	}
	slots := service.NewConcurrencyService(cache)
	upstream := &openAIHTTPPassthroughFailoverUpstream{}
	gw := service.NewOpenAIGatewayService(repo, nil, nil, nil, nil, nil, nil, cfg, nil, slots,
		service.NewBillingService(cfg, nil), nil, billing, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
	h := NewOpenAIGatewayHandler(gw, slots, billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
	apiKey := &service.APIKey{
		ID: 902, GroupID: &groupID,
		User:  &service.User{ID: 903, Status: service.StatusActive},
		Group: &service.Group{ID: groupID, Platform: service.PlatformOpenAI, Status: service.StatusActive, AllowImageGeneration: true},
	}
	w := serveNonStreamingTestResponses(h, apiKey, `{"model":"gpt-5.1","input":"draw a circle","tools":[{"type":"image_generation"}]}`)

	require.Equal(t, http.StatusBadRequest, w.Code)
	require.JSONEq(t, `{"error":{"type":"invalid_request_error","code":"non_streaming_not_supported","message":"当前分组暂无支持非流式请求的账号"}}`, w.Body.String())
	require.Empty(t, upstream.calls())
}

func TestOpenAICompatible_NonStreamingRetryPreservesUpstreamError(t *testing.T) {
	for _, tc := range []struct {
		path  string
		body  string
		serve func(*OpenAIGatewayHandler, *gin.Context)
	}{
		{"/v1/responses", `{"model":"gpt-5.1","input":"hello","stream":false}`, (*OpenAIGatewayHandler).Responses},
		{"/v1/chat/completions", `{"model":"gpt-5.1","messages":[{"role":"user","content":"hello"}],"stream":false}`, (*OpenAIGatewayHandler).ChatCompletions},
		{"/v1/messages", `{"model":"gpt-5.1","max_tokens":32,"messages":[{"role":"user","content":"hello"}],"stream":false}`, (*OpenAIGatewayHandler).Messages},
	} {
		t.Run(tc.path, func(t *testing.T) {
			groupID := int64(81)
			account := service.Account{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
				Status: service.StatusActive, Schedulable: true, GroupIDs: []int64{groupID},
				Credentials: map[string]any{"api_key": "synthetic", "base_url": "https://example.invalid", "pool_mode": true,
					"pool_mode_retry_count": float64(1), "pool_mode_retry_status_codes": []any{float64(http.StatusTooManyRequests)}},
				Extra: map[string]any{"openai_passthrough": true},
			}
			repo := &openAINonStreamingPoolRepo{openAIWSFailoverHandlerAccountRepoStub{accounts: []service.Account{account}}}
			upstream := &nonStreamingRetryUpstream{disable: func() {
				repo.accounts[0].Extra = map[string]any{service.SupportsNonStreamingExtraKey: false}
			}}
			cfg := &config.Config{RunMode: config.RunModeSimple}
			cfg.Gateway.MaxAccountSwitches = 2
			billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billing.Stop)
			gw := service.NewOpenAIGatewayService(repo, nil, nil, nil, nil, nil, nil, cfg, nil, nil,
				service.NewBillingService(cfg, nil), nil, billing, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
			h := NewOpenAIGatewayHandler(gw, service.NewConcurrencyService(nil), billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
			apiKey := &service.APIKey{ID: 902, GroupID: &groupID, User: &service.User{ID: 903, Status: service.StatusActive},
				Group: &service.Group{ID: groupID, Platform: service.PlatformOpenAI, Status: service.StatusActive, AllowMessagesDispatch: true}}
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			c.Set(string(middleware.ContextKeyAPIKey), apiKey)
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: apiKey.User.ID})

			tc.serve(h, c)

			require.Equal(t, http.StatusTooManyRequests, w.Code, w.Body.String())
			require.Equal(t, "2", w.Header().Get("Retry-After"))
			require.Contains(t, w.Body.String(), "Upstream rate limit exceeded")
			require.NotContains(t, w.Body.String(), nonStreamingUnsupportedCode)
			require.Equal(t, 1, upstream.hits)
		})
	}
}

type nonStreamingRetryUpstream struct {
	service.HTTPUpstream
	disable func()
	hits    int
}

func (u *nonStreamingRetryUpstream) Do(*http.Request, string, int64, int) (*http.Response, error) {
	u.hits++
	u.disable()
	return &http.Response{
		StatusCode: http.StatusTooManyRequests,
		Header:     http.Header{"Content-Type": []string{"application/json"}, "Retry-After": []string{"2"}},
		Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"Upstream rate limit"}}`)),
	}, nil
}

func serveNonStreamingTestResponses(h *OpenAIGatewayHandler, apiKey *service.APIKey, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
	c.Set(string(middleware.ContextKeyAPIKey), apiKey)
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: apiKey.User.ID})
	h.Responses(c)
	return w
}

type openAINonStreamingPoolRepo struct {
	openAIWSFailoverHandlerAccountRepoStub
}

func (r *openAINonStreamingPoolRepo) ListModelAvailabilityCandidates(context.Context, *int64, []string, bool) ([]service.Account, error) {
	return r.accounts, nil
}

type nonStreamingContinuationCache struct {
	testutil.StubGatewayCache
	concurrencyCacheMock
	bindings  map[string]int64
	onRelease func()
}

func (c *nonStreamingContinuationCache) GetSessionAccountID(_ context.Context, _ int64, key string) (int64, error) {
	if id := c.bindings[key]; id != 0 {
		return id, nil
	}
	return 0, service.ErrStickySessionNotFound
}

func (c *nonStreamingContinuationCache) SetSessionAccountID(_ context.Context, _ int64, key string, id int64, _ time.Duration) error {
	c.bindings[key] = id
	return nil
}

func (c *nonStreamingContinuationCache) ReleaseAccountSlot(ctx context.Context, accountID int64, requestID string) error {
	c.onRelease()
	return c.concurrencyCacheMock.ReleaseAccountSlot(ctx, accountID, requestID)
}
