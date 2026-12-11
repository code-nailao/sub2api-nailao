//go:build unit

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func noNonStreamingSlots(t *testing.T) *concurrencyCacheMock {
	t.Helper()
	return &concurrencyCacheMock{
		acquireUserSlotFn: func(context.Context, int64, int, string) (bool, error) {
			t.Error("blocked group attempted to acquire a user slot")
			return true, nil
		},
		acquireAccountSlotFn: func(context.Context, int64, int, string) (bool, error) {
			t.Error("blocked group attempted to acquire an account slot")
			return true, nil
		},
	}
}

func requireGroupNonStreamingResponse(t *testing.T, rec *httptest.ResponseRecorder, gemini bool) {
	t.Helper()
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	body := rec.Body.String()
	require.Equal(t, nonStreamingGroupUnsupportedMessage, gjson.Get(body, "error.message").String())
	if gemini {
		require.Equal(t, int64(http.StatusBadRequest), gjson.Get(body, "error.code").Int())
		require.Equal(t, nonStreamingUnsupportedCode, gjson.Get(body, "error.details.0.reason").String())
	} else {
		require.Equal(t, nonStreamingUnsupportedCode, gjson.Get(body, "error.code").String())
	}
}

func TestOpenAIGroupNonStreamingRejectsBeforeAnySlot(t *testing.T) {
	for _, tc := range []struct {
		path, body string
		serve      func(*OpenAIGatewayHandler, *gin.Context)
	}{
		{"/v1/responses", `{"model":"gpt-5.1","input":"test"}`, (*OpenAIGatewayHandler).Responses},
		{"/v1/chat/completions", `{"model":"gpt-5.1","messages":[{"role":"user","content":"test"}],"stream":false}`, (*OpenAIGatewayHandler).ChatCompletions},
		{"/v1/messages", `{"model":"gpt-5.1","max_tokens":16,"messages":[{"role":"user","content":"test"}]}`, (*OpenAIGatewayHandler).Messages},
	} {
		t.Run(tc.path, func(t *testing.T) {
			cfg := &config.Config{RunMode: config.RunModeSimple}
			slots := service.NewConcurrencyService(noNonStreamingSlots(t))
			billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billing.Stop)
			group := &service.Group{ID: 1, Hydrated: true, Platform: service.PlatformOpenAI, Status: service.StatusActive, AllowMessagesDispatch: true, DisableNonStreaming: true}
			upstream := &openAIHTTPPassthroughFailoverUpstream{}
			gw := service.NewOpenAIGatewayService(&openAINonStreamingPoolRepo{}, nil, nil, nil, nil, nil, nil, cfg, nil, slots,
				service.NewBillingService(cfg, nil), nil, billing, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
			h := NewOpenAIGatewayHandler(gw, slots, billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
			c, rec := newGenericNonStreamingContext(group, tc.path, tc.body)

			tc.serve(h, c)

			requireGroupNonStreamingResponse(t, rec, false)
			require.Empty(t, upstream.calls())
		})
	}
}

type nonStreamingRoutingGroupRepo struct {
	service.GroupRepository
	groups  map[int64]*service.Group
	lookups []int64
}

func (r *nonStreamingRoutingGroupRepo) GetByIDLite(_ context.Context, id int64) (*service.Group, error) {
	r.lookups = append(r.lookups, id)
	if group := r.groups[id]; group != nil {
		copy := *group
		return &copy, nil
	}
	return nil, service.ErrGroupNotFound
}

func TestGenericGroupNonStreamingVetoBeforeOrAfterFallbackSelection(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		blockAuth, blockTarget bool
		blockAfterWait         bool
	}{
		{name: "authenticated group cannot bypass its setting via fallback", blockAuth: true},
		{name: "effective fallback group explicitly blocks", blockTarget: true},
		{name: "effective fallback group blocks during account wait", blockAfterWait: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fallback := &service.Group{ID: 3, Hydrated: true, Platform: service.PlatformAnthropic, Status: service.StatusActive, DisableNonStreaming: tc.blockTarget}
			auth := &service.Group{ID: 1, Hydrated: true, Platform: service.PlatformAnthropic, Status: service.StatusActive,
				ClaudeCodeOnly: true, FallbackGroupID: &fallback.ID, DisableNonStreaming: tc.blockAuth}
			groups := &nonStreamingRoutingGroupRepo{groups: map[int64]*service.Group{auth.ID: auth, fallback.ID: fallback}}
			first := service.Account{ID: 2, Platform: fallback.Platform, Type: service.AccountTypeAPIKey, Status: service.StatusActive,
				Schedulable: true, Priority: 1, Concurrency: 1, GroupIDs: []int64{fallback.ID},
				Credentials: map[string]any{"api_key": "synthetic", "base_url": "https://example.invalid"}}
			backup := first
			backup.ID, backup.Priority = 4, 2
			repo := &genericNonStreamingRepo{accounts: []service.Account{first, backup}}
			cache := &genericNonStreamingWaitCache{onAcquire: func() { fallback.DisableNonStreaming = true }}
			upstream := &compositePoolFakeUpstream{}
			h := newGenericNonStreamingHandlerWithGroupRepo(t, groups, repo, []*service.Account{&first, &backup}, upstream, cache)
			c, rec := newGenericNonStreamingContext(auth, "/v1/responses", `{"model":"claude-test","input":"test"}`)

			h.Responses(c)

			requireGroupNonStreamingResponse(t, rec, false)
			require.Empty(t, upstream.snapshot())
			if tc.blockAfterWait {
				require.Equal(t, []int64{first.ID, first.ID}, cache.attempted)
				require.Equal(t, []int64{first.ID}, cache.released)
			} else {
				require.Empty(t, cache.attempted)
				require.Empty(t, cache.released)
			}
		})
	}
}

func TestOpenAIGroupNonStreamingVetoPreservesPriorUpstreamFailure(t *testing.T) {
	group := &service.Group{ID: 1, Hydrated: true, Platform: service.PlatformOpenAI, Status: service.StatusActive}
	stored := *group
	groups := &nonStreamingRoutingGroupRepo{groups: map[int64]*service.Group{group.ID: &stored}}
	account := service.Account{ID: 2, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true, Concurrency: 1, GroupIDs: []int64{group.ID},
		Credentials: map[string]any{"api_key": "synthetic", "base_url": "https://example.invalid", "pool_mode": true,
			"pool_mode_retry_count": float64(1), "pool_mode_retry_status_codes": []any{float64(http.StatusTooManyRequests)}},
		Extra: map[string]any{"openai_passthrough": true},
	}
	repo := &openAINonStreamingPoolRepo{openAIWSFailoverHandlerAccountRepoStub{accounts: []service.Account{account}}}
	upstream := &nonStreamingRetryUpstream{disable: func() { stored.DisableNonStreaming = true }}
	cfg := &config.Config{RunMode: config.RunModeSimple}
	cfg.Gateway.MaxAccountSwitches = 2
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	snapshot := service.NewSchedulerSnapshotService(&fakeSchedulerCache{accounts: []*service.Account{&account}}, nil, repo, groups, cfg)
	slots := service.NewConcurrencyService(&fakeConcurrencyCache{})
	gw := service.NewOpenAIGatewayService(repo, nil, nil, nil, nil, nil, nil, cfg, snapshot, slots,
		service.NewBillingService(cfg, nil), nil, billing, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
	h := NewOpenAIGatewayHandler(gw, slots, billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
	c, rec := newGenericNonStreamingContext(group, "/v1/responses", `{"model":"gpt-5.1","input":"hello","stream":false}`)

	h.Responses(c)

	require.Equal(t, 1, upstream.hits, "lookups %v, response %s", groups.lookups, rec.Body.String())
	require.Equal(t, http.StatusTooManyRequests, rec.Code, rec.Body.String())
	require.Equal(t, "2", rec.Header().Get("Retry-After"))
	require.NotContains(t, rec.Body.String(), nonStreamingUnsupportedCode)
	require.Equal(t, []int64{group.ID, group.ID}, groups.lookups, "group was checked for both upstream attempts")
}

func TestGenericGroupNonStreamingFallbackWaitPreservesPromptTooLong(t *testing.T) {
	for _, tc := range []struct {
		name       string
		blockGroup bool
	}{
		{name: "group disables non-streaming", blockGroup: true},
		{name: "only eligible account disables non-streaming with a stale diagnosis"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fallback := &service.Group{ID: 3, Hydrated: true, Platform: service.PlatformAnthropic, Status: service.StatusActive}
			group := &service.Group{ID: 1, Hydrated: true, Platform: service.PlatformAntigravity, Status: service.StatusActive,
				FallbackGroupIDOnInvalidRequest: &fallback.ID}
			groups := &nonStreamingRoutingGroupRepo{groups: map[int64]*service.Group{group.ID: group, fallback.ID: fallback}}
			original := service.Account{ID: 4, Platform: group.Platform, Type: service.AccountTypeOAuth,
				Status: service.StatusActive, Schedulable: true, Concurrency: 1, GroupIDs: []int64{group.ID},
				Credentials: map[string]any{"access_token": "synthetic", "project_id": "test-project"}}
			backup := service.Account{ID: 2, Platform: fallback.Platform, Type: service.AccountTypeAPIKey,
				Status: service.StatusActive, Schedulable: true, Concurrency: 1, GroupIDs: []int64{fallback.ID},
				Credentials: map[string]any{"api_key": "synthetic", "base_url": "https://example.invalid"}}
			repo := &genericNonStreamingRepo{accounts: []service.Account{original, backup}}
			cache := &genericNonStreamingWaitCache{}
			upstream := &compositePoolFakeUpstream{respond: func(_ compositePoolUpstreamCall, _ int) *http.Response {
				return &http.Response{
					StatusCode: http.StatusBadRequest,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"Prompt is too long"}}`)),
				}
			}}
			h := newGenericNonStreamingHandlerWithGroupRepo(t, groups, repo, []*service.Account{&original, &backup}, upstream, cache)
			h.antigravityGatewayService = service.NewAntigravityGatewayService(repo, nil, nil, &service.AntigravityTokenProvider{}, nil, upstream, nil, nil)
			c, rec := newGenericNonStreamingContext(group, "/v1/messages", `{"model":"claude-opus-4-6","max_tokens":16,"messages":[{"role":"user","content":"test"}]}`)
			cache.onAcquire = func() {
				if tc.blockGroup {
					fallback.DisableNonStreaming = true
					return
				}
				// Warm the diagnosis for the same scope the retry will use, then
				// change the authoritative account without replacing that entry.
				ctx, effectiveGroup, model, platform := h.gatewayService.ResolveNonStreamingDiagnosisScope(c.Request.Context(), &fallback.ID, "claude-opus-4-6", fallback.Platform)
				require.NotNil(t, effectiveGroup)
				require.Equal(t, fallback.ID, effectiveGroup.ID)
				diagnosis := h.gatewayService.DiagnoseModelAvailabilityForPlatform(ctx, &fallback.ID, model, platform)
				require.True(t, diagnosis.HasModelSupport)
				require.False(t, diagnosis.NonStreamingUnsupported)
				repo.accounts[1].Extra = map[string]any{service.SupportsNonStreamingExtraKey: false}
			}

			h.Messages(c)

			var forwarded []int64
			for _, call := range upstream.snapshot() {
				forwarded = append(forwarded, call.AccountID)
			}
			require.Equal(t, []int64{original.ID}, forwarded, rec.Body.String())
			require.Equal(t, []int64{original.ID, backup.ID, backup.ID}, cache.attempted)
			require.Equal(t, []int64{original.ID, backup.ID}, cache.released)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.JSONEq(t, `{"type":"error","error":{"type":"invalid_request_error","message":"Prompt is too long"}}`, rec.Body.String())
		})
	}
}
