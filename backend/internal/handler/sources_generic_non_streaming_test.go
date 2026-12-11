//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type genericNonStreamingRepo struct {
	service.AccountRepository
	accounts []service.Account
}

func (r *genericNonStreamingRepo) GetByID(_ context.Context, id int64) (*service.Account, error) {
	for i := range r.accounts {
		if r.accounts[i].ID == id {
			return &r.accounts[i], nil
		}
	}
	return nil, nil
}

func (r *genericNonStreamingRepo) ListModelAvailabilityCandidates(_ context.Context, groupID *int64, platforms []string, includeGrouped bool) ([]service.Account, error) {
	var accounts []service.Account
	for _, account := range r.accounts {
		if !slices.Contains(platforms, account.Platform) {
			continue
		}
		if groupID != nil && !slices.Contains(account.GroupIDs, *groupID) || groupID == nil && !includeGrouped && len(account.GroupIDs) > 0 {
			continue
		}
		accounts = append(accounts, account)
	}
	return accounts, nil
}

func TestGenericNonStreamingHandlersPreserveProtocol(t *testing.T) {
	for _, tc := range []struct {
		name, path, body, platform string
		handle                     func(*GatewayHandler, *gin.Context)
	}{
		{"responses omitted", "/v1/responses", `{"model":"claude-test","input":"test"}`, service.PlatformAnthropic, (*GatewayHandler).Responses},
		{"responses with image tool", "/v1/responses", `{"model":"claude-test","input":"test","tools":[{"type":"image_generation"}]}`, service.PlatformAnthropic, (*GatewayHandler).Responses},
		{"chat explicit false", "/v1/chat/completions", `{"model":"claude-test","messages":[{"role":"user","content":"test"}],"stream":false}`, service.PlatformAnthropic, (*GatewayHandler).ChatCompletions},
		{"messages omitted", "/v1/messages", `{"model":"claude-test","max_tokens":16,"messages":[{"role":"user","content":"test"}]}`, service.PlatformAnthropic, (*GatewayHandler).Messages},
		{"native Gemini", "/v1beta/models/gemini-test:generateContent", `{"contents":[{"role":"user","parts":[{"text":"test"}]}]}`, service.PlatformGemini, (*GatewayHandler).GeminiV1BetaModels},
		{"native System One", "/v1/systemone", validSystemOneHandlerBody, service.PlatformTypeSafe, (*GatewayHandler).SystemOne},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group := &service.Group{ID: 1, Hydrated: true, Platform: tc.platform, Status: service.StatusActive}
			makeContext := func(group *service.Group) (*gin.Context, *httptest.ResponseRecorder) {
				c, rec := newGenericNonStreamingContext(group, tc.path, tc.body)
				if tc.platform == service.PlatformGemini {
					c.Params = gin.Params{{Key: "modelAction", Value: "/gemini-test:generateContent"}}
				}
				return c, rec
			}
			t.Run("group blocks before any slot", func(t *testing.T) {
				blocked := *group
				blocked.DisableNonStreaming = true
				upstream := &compositePoolFakeUpstream{}
				h := newGenericNonStreamingHandler(t, &blocked, &genericNonStreamingRepo{}, nil, upstream, noNonStreamingSlots(t))
				c, rec := makeContext(&blocked)
				tc.handle(h, c)
				require.Empty(t, upstream.snapshot())
				requireGroupNonStreamingResponse(t, rec, tc.platform == service.PlatformGemini)
			})
			unsupported := service.Account{ID: 2, Platform: tc.platform, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, Concurrency: 1, GroupIDs: []int64{group.ID}, Extra: map[string]any{service.SupportsNonStreamingExtraKey: false}}
			for _, compatibleCooling := range []bool{false, true} {
				name := "all explicitly unsupported"
				accounts := []service.Account{unsupported}
				if compatibleCooling {
					name = "supporting account cooling down"
					until := time.Now().Add(time.Minute)
					cooling := unsupported
					cooling.ID++
					cooling.Extra = nil
					cooling.RateLimitResetAt = &until
					accounts = append(accounts, cooling)
				}
				t.Run(name, func(t *testing.T) {
					upstream := &compositePoolFakeUpstream{}
					var snapshots []*service.Account
					for i := range accounts {
						snapshots = append(snapshots, &accounts[i])
					}
					h := newGenericNonStreamingHandler(t, group, &genericNonStreamingRepo{accounts: accounts}, snapshots, upstream, &fakeConcurrencyCache{})
					c, rec := makeContext(group)
					tc.handle(h, c)
					require.Empty(t, upstream.snapshot())
					if compatibleCooling {
						require.Equal(t, http.StatusServiceUnavailable, rec.Code, rec.Body.String())
						require.NotContains(t, rec.Body.String(), nonStreamingUnsupportedCode)
						return
					}
					require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
					require.Equal(t, nonStreamingUnsupportedMessage, gjson.Get(rec.Body.String(), "error.message").String())
					if tc.platform == service.PlatformGemini {
						require.Equal(t, int64(400), gjson.Get(rec.Body.String(), "error.code").Int())
						require.Equal(t, nonStreamingUnsupportedCode, gjson.Get(rec.Body.String(), "error.details.0.reason").String())
					} else {
						require.Equal(t, nonStreamingUnsupportedCode, gjson.Get(rec.Body.String(), "error.code").String())
					}
				})
			}
		})
	}
}

func TestGenericNonStreamingResponsesCompactionKeepsExistingRoute(t *testing.T) {
	group := &service.Group{ID: 1, Hydrated: true, Platform: service.PlatformAnthropic, Status: service.StatusActive, DisableNonStreaming: true}
	account := service.Account{ID: 2, Platform: group.Platform, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true, Priority: 1, Concurrency: 1, GroupIDs: []int64{group.ID},
		Credentials: map[string]any{"api_key": "synthetic", "base_url": "https://example.invalid"},
		Extra:       map[string]any{service.SupportsNonStreamingExtraKey: false}}
	for _, tc := range []struct{ name, path, body string }{
		{"streaming", "/v1/responses", `{"model":"claude-test","input":"test","stream":true}`},
		{"legacy", "/v1/responses/compact", `{"model":"claude-test","input":"test"}`},
		{"native v2", "/v1/responses", `{"model":"claude-test","stream":true,"input":[{"type":"message","role":"user","content":"test"},{"type":"compaction_trigger"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &compositePoolFakeUpstream{}
			h := newGenericNonStreamingHandler(t, group, &genericNonStreamingRepo{accounts: []service.Account{account}}, []*service.Account{&account}, upstream, &fakeConcurrencyCache{})
			c, rec := newGenericNonStreamingContext(group, tc.path, tc.body)
			h.Responses(c)
			calls := upstream.snapshot()
			require.Len(t, calls, 1, rec.Body.String())
			require.Equal(t, account.ID, calls[0].AccountID)
			require.NotContains(t, rec.Body.String(), nonStreamingUnsupportedCode)
		})
	}
}

func TestGenericNonStreamingQueueRecheckReselectsBeforeSending(t *testing.T) {
	group := &service.Group{ID: 1, Hydrated: true, Platform: service.PlatformTypeSafe, Status: service.StatusActive}
	first := service.Account{ID: 2, Platform: service.PlatformTypeSafe, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, Priority: 1, Concurrency: 1, GroupIDs: []int64{group.ID}, Credentials: map[string]any{"api_key": "synthetic", "base_url": "https://example.invalid"}}
	second := first
	second.ID++
	second.Priority++
	repo := &genericNonStreamingRepo{accounts: []service.Account{first, second}}
	cache := &genericNonStreamingWaitCache{onAcquire: func() {
		// Flip only the authoritative row after the first account's wait plan.
		repo.accounts[0].Extra = map[string]any{service.SupportsNonStreamingExtraKey: false}
	}}
	upstream := &compositePoolFakeUpstream{}
	h := newGenericNonStreamingHandler(t, group, repo, []*service.Account{&first, &second}, upstream, cache)
	c, _ := newGenericNonStreamingContext(group, "/v1/systemone", validSystemOneHandlerBody)
	h.SystemOne(c)
	calls := upstream.snapshot()
	require.Len(t, calls, 1, "a rejected account must never receive an upstream call")
	require.Equal(t, second.ID, calls[0].AccountID)
	require.Equal(t, []int64{first.ID, second.ID}, cache.released)
}

type genericNonStreamingWaitCache struct {
	fakeConcurrencyCache
	firstAttemptBlocked bool
	onAcquire           func()
	attempted           []int64
	released            []int64
}

func (c *genericNonStreamingWaitCache) AcquireAccountSlot(_ context.Context, id int64, _ int, _ string) (bool, error) {
	c.attempted = append(c.attempted, id)
	if id == 2 {
		if !c.firstAttemptBlocked {
			c.firstAttemptBlocked = true
			return false, nil
		}
		c.onAcquire()
	}
	return true, nil
}

func (c *genericNonStreamingWaitCache) ReleaseAccountSlot(_ context.Context, id int64, _ string) error {
	c.released = append(c.released, id)
	return nil
}

func newGenericNonStreamingHandler(t *testing.T, group *service.Group, repo service.AccountRepository, accounts []*service.Account, upstream service.HTTPUpstream, cache service.ConcurrencyCache) *GatewayHandler {
	t.Helper()
	return newGenericNonStreamingHandlerWithGroupRepo(t, &fakeGroupRepo{group: group}, repo, accounts, upstream, cache)
}

func newGenericNonStreamingHandlerWithGroupRepo(t *testing.T, groups service.GroupRepository, repo service.AccountRepository, accounts []*service.Account, upstream service.HTTPUpstream, cache service.ConcurrencyCache) *GatewayHandler {
	t.Helper()
	cfg := &config.Config{RunMode: config.RunModeSimple, SimpleMode: config.SimpleModeConfig{GroupIsolation: true}}
	cfg.Gateway.Scheduling.FallbackWaitTimeout = time.Second
	cfg.Gateway.Scheduling.FallbackMaxWaiting = 2
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	slots := service.NewConcurrencyService(cache)
	snapshot := service.NewSchedulerSnapshotService(&fakeSchedulerCache{accounts: accounts}, nil, repo, nil, cfg)
	gw := service.NewGatewayService(repo, groups, nil, nil, nil, nil, nil, nil, cfg,
		snapshot, slots, nil, nil, nil, nil, upstream, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	return &GatewayHandler{gatewayService: gw, billingCacheService: billing, cfg: cfg,
		concurrencyHelper: NewConcurrencyHelper(slots, SSEPingFormatNone, 0)}
}

func newGenericNonStreamingContext(group *service.Group, path, body string) (*gin.Context, *httptest.ResponseRecorder) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	ctx := context.WithValue(context.Background(), ctxkey.Group, group)
	c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)).WithContext(ctx)
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 4, UserID: 5, Group: group, GroupID: &group.ID, User: &service.User{ID: 5, Balance: 100}})
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 5, Concurrency: 10})
	return c, rec
}
