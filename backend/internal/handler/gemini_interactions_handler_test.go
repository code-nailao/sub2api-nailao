//go:build unit

package handler

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/testutil"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type interactionsHandlerUpstream struct {
	service.HTTPUpstream
	mu         sync.Mutex
	accountIDs []int64
	respBody   string
	status     int
}

func (u *interactionsHandlerUpstream) Do(req *http.Request, _ string, accountID int64, _ int) (*http.Response, error) {
	if req.Body != nil {
		_, _ = io.ReadAll(req.Body)
	}
	u.mu.Lock()
	u.accountIDs = append(u.accountIDs, accountID)
	body := u.respBody
	u.mu.Unlock()
	status := u.status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func (u *interactionsHandlerUpstream) calledAccounts() []int64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]int64(nil), u.accountIDs...)
}

func TestGeminiV1BetaInteractions_SkipsCodeAssistOAuthAndBills8K(t *testing.T) {
	env := newCachedBillingEnv(t, 500, 901, 902)
	env.group.AllowImageGeneration = true
	// Account 901 has higher priority (smaller Priority value) but is Code Assist OAuth (with project_id).
	env.accounts[901].Type = service.AccountTypeOAuth
	env.accounts[901].Priority = 0
	env.accounts[901].Credentials = map[string]any{"project_id": "code-assist-proj"}

	// Account 902 is a standard Gemini API Key account.
	env.accounts[902].Type = service.AccountTypeAPIKey
	env.accounts[902].Priority = 1
	env.accounts[902].Credentials = map[string]any{
		"api_key":  "gemini-key-902",
		"base_url": "https://generativelanguage.googleapis.com",
	}

	upstream := &interactionsHandlerUpstream{
		respBody: `{
			"id": "v1_int_sticky_902",
			"object": "interaction",
			"model": "gemini-nano-banana-3",
			"status": "completed",
			"outputs": [
				{"type": "image", "mime_type": "image/svg+xml", "data": "PHN2Zz48L3N2Zz4="},
				{"type": "image", "mime_type": "image/png", "data": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="}
			],
			"usage": {"total_input_tokens": 40, "total_output_tokens": 2500}
		}`,
	}
	env.h.geminiCompatService = service.NewGeminiMessagesCompatService(
		&cachedBillingAccountRepo{accounts: env.accounts},
		nil, nil, nil, nil, nil, upstream, nil, &config.Config{},
	)

	rec := env.serve(
		http.MethodPost,
		"/v1beta/interactions",
		`{"model":"models/gemini-nano-banana-3","input":"logo","response_format":{"type":"image","image_size":"8K"}}`,
		nil,
		env.h.GeminiV1BetaInteractions,
	)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, []int64{902}, upstream.calledAccounts(), "Code Assist OAuth account must be skipped without upstream call")

	totals := env.waitForUsage(t, 1)
	require.InDelta(t, 0.3402, totals[0], 1e-6, "SVG+PNG preview at 8K should bill 1 image at Nano Banana 3 8K default rate")
	logEntry := env.usage.first()
	require.Equal(t, 1, logEntry.ImageCount)
	require.NotNil(t, logEntry.ImageSize)
	require.Equal(t, service.ImageBillingSize8K, *logEntry.ImageSize)
	require.NotNil(t, logEntry.UpstreamEndpoint)
	require.Equal(t, "/v1beta/interactions", *logEntry.UpstreamEndpoint)
}

func TestGeminiV1BetaInteractions_OnlyIncompatibleAccountsReturns400(t *testing.T) {
	for _, tc := range []struct {
		name              string
		compatibleCooling bool
		wantStatus        int
	}{
		{name: "only incompatible accounts", wantStatus: http.StatusBadRequest},
		{name: "compatible account is cooling down", compatibleCooling: true, wantStatus: http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group := &service.Group{ID: 1, Hydrated: true, Platform: service.PlatformGemini, Status: service.StatusActive}
			incompatible := service.Account{
				ID: 2, Platform: service.PlatformGemini, Type: service.AccountTypeOAuth,
				Status: service.StatusActive, Schedulable: true, Concurrency: 1, GroupIDs: []int64{group.ID},
				Credentials: map[string]any{"project_id": "example"},
			}
			repo := &genericNonStreamingRepo{accounts: []service.Account{incompatible}}
			if tc.compatibleCooling {
				cooling := incompatible
				cooling.ID++
				cooling.Type = service.AccountTypeAPIKey
				until := time.Now().Add(time.Minute)
				cooling.RateLimitResetAt = &until
				repo.accounts = append(repo.accounts, cooling)
			}
			var snapshots []*service.Account
			for i := range repo.accounts {
				snapshots = append(snapshots, &repo.accounts[i])
			}
			upstream := &interactionsHandlerUpstream{}
			h := newGenericNonStreamingHandler(t, group, repo, snapshots, upstream, &fakeConcurrencyCache{})
			c, rec := newGenericNonStreamingContext(group, "/v1beta/interactions", `{"model":"gemini-2.5-flash","input":"hello"}`)
			h.GeminiV1BetaInteractions(c)
			require.Equal(t, tc.wantStatus, rec.Code, rec.Body.String())
			require.Empty(t, upstream.calledAccounts())
			if !tc.compatibleCooling {
				require.Contains(t, rec.Body.String(), "No compatible Gemini accounts available for Interactions API")
			}
		})
	}
}

func TestGeminiV1BetaInteractions_GroupNonStreamingBlocksBeforeQueue(t *testing.T) {
	for _, body := range []string{
		`{"model":"gemini-2.5-flash","input":"hello"}`,
		`{"model":"gemini-2.5-flash","input":"hello","stream":false}`,
	} {
		group := &service.Group{ID: 1, Hydrated: true, Platform: service.PlatformGemini, Status: service.StatusActive, DisableNonStreaming: true}
		h := newGenericNonStreamingHandler(t, group, &genericNonStreamingRepo{}, nil, nil, noNonStreamingSlots(t))
		c, rec := newGenericNonStreamingContext(group, "/v1beta/interactions", body)
		h.GeminiV1BetaInteractions(c)
		requireGroupNonStreamingResponse(t, rec, true)
	}
}

func TestGeminiV1BetaInteractions_RejectsDetachedJobsBeforeQueue(t *testing.T) {
	group := &service.Group{ID: 1, Hydrated: true, Platform: service.PlatformGemini, Status: service.StatusActive}
	h := newGenericNonStreamingHandler(t, group, &genericNonStreamingRepo{}, nil, nil, noNonStreamingSlots(t))
	c, rec := newGenericNonStreamingContext(group, "/v1beta/interactions",
		`{"model":"gemini-2.5-flash","input":"hello","background":true}`)
	h.GeminiV1BetaInteractions(c)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "background")
}

func TestGeminiV1BetaInteractions_RechecksNonStreamingAfterQueue(t *testing.T) {
	for _, tc := range []struct {
		name         string
		groupBlocked bool
		hasBackup    bool
	}{
		{name: "account becomes incompatible"},
		{name: "group disallows non-streaming", groupBlocked: true},
		{name: "reselects a compatible account", hasBackup: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group := &service.Group{ID: 1, Hydrated: true, Platform: service.PlatformGemini, Status: service.StatusActive, RateMultiplier: 1}
			storedGroup := *group
			groups := &nonStreamingRoutingGroupRepo{groups: map[int64]*service.Group{group.ID: &storedGroup}}
			account := service.Account{
				ID: 2, Platform: service.PlatformGemini, Type: service.AccountTypeAPIKey,
				Status: service.StatusActive, Schedulable: true, Concurrency: 1, GroupIDs: []int64{group.ID},
				Credentials: map[string]any{"api_key": "placeholder", "base_url": "https://example.invalid"},
			}
			backup := account
			backup.ID, backup.Priority = 3, 1
			if !tc.hasBackup {
				backup.Type = service.AccountTypeOAuth
				backup.Credentials = map[string]any{"project_id": "example"}
			}
			repo := &genericNonStreamingRepo{accounts: []service.Account{account, backup}}
			cache := &genericNonStreamingWaitCache{onAcquire: func() {
				if tc.groupBlocked {
					storedGroup.DisableNonStreaming = true
				} else {
					repo.accounts[0].Extra = map[string]any{service.SupportsNonStreamingExtraKey: false}
				}
			}}
			// A terminal validation response lets this test assert which
			// account received the request without entering usage billing.
			upstream := &interactionsHandlerUpstream{status: http.StatusBadRequest, respBody: `{"error":{"code":400,"status":"INVALID_ARGUMENT"}}`}
			h := newGenericNonStreamingHandlerWithGroupRepo(t, groups, repo, []*service.Account{&account, &backup}, upstream, cache)
			h.geminiCompatService = service.NewGeminiMessagesCompatService(repo, groups, nil, nil, nil, nil, upstream, nil, h.cfg)
			c, rec := newGenericNonStreamingContext(group, "/v1beta/interactions", `{"model":"gemini-2.5-flash","input":"hello"}`)
			h.GeminiV1BetaInteractions(c)
			require.Contains(t, cache.released, account.ID)
			if tc.hasBackup {
				require.Equal(t, []int64{backup.ID}, upstream.calledAccounts())
				require.Equal(t, http.StatusBadRequest, rec.Code)
				require.NotContains(t, rec.Body.String(), nonStreamingUnsupportedCode)
				return
			}
			require.Empty(t, upstream.calledAccounts())
			if tc.groupBlocked {
				requireGroupNonStreamingResponse(t, rec, true)
			} else {
				require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
				require.Equal(t, nonStreamingUnsupportedMessage, gjson.Get(rec.Body.String(), "error.message").String())
				require.Equal(t, nonStreamingUnsupportedCode, gjson.Get(rec.Body.String(), "error.details.0.reason").String())
			}
		})
	}
}

type interactionsOwnerCache struct {
	testutil.StubGatewayCache
	key       string
	accountID int64
}

func (c *interactionsOwnerCache) GetSessionAccountID(_ context.Context, _ int64, key string) (int64, error) {
	if key == c.key && c.accountID > 0 {
		return c.accountID, nil
	}
	return 0, service.ErrStickySessionNotFound
}

func TestGeminiV1BetaInteractions_ContinuationNeverChangesAccount(t *testing.T) {
	for _, tc := range []struct {
		name      string
		boundID   int64
		status    int
		wantCalls []int64
		useAlias  bool
	}{
		{name: "unknown owner", status: http.StatusNotFound},
		{name: "unavailable owner", boundID: 3, status: http.StatusServiceUnavailable},
		{name: "owner upstream rejection", boundID: 2, status: http.StatusBadGateway, wantCalls: []int64{2}, useAlias: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group := &service.Group{ID: 1, Hydrated: true, Platform: service.PlatformGemini, Status: service.StatusActive, RateMultiplier: 1}
			backup := service.Account{
				ID: 4, Platform: service.PlatformGemini, Type: service.AccountTypeAPIKey,
				Status: service.StatusActive, Schedulable: true, Concurrency: 1,
				GroupIDs: []int64{group.ID}, AccountGroups: []service.AccountGroup{{AccountID: 4, GroupID: group.ID}},
				Credentials: map[string]any{"api_key": "placeholder", "base_url": "https://example.invalid"},
			}
			owner := backup
			owner.ID = 2
			owner.Priority = 1
			owner.AccountGroups = []service.AccountGroup{{AccountID: owner.ID, GroupID: group.ID}}
			repo := &genericNonStreamingRepo{accounts: []service.Account{owner, backup}}
			cfg := &config.Config{RunMode: config.RunModeSimple, SimpleMode: config.SimpleModeConfig{GroupIsolation: true}}
			cache := &interactionsOwnerCache{key: geminiInteractionStickyKey(4, "interaction-example"), accountID: tc.boundID}
			slots := service.NewConcurrencyService(&fakeConcurrencyCache{})
			snapshot := service.NewSchedulerSnapshotService(&fakeSchedulerCache{accounts: []*service.Account{&backup, &owner}}, nil, repo, nil, cfg)
			upstream := &interactionsHandlerUpstream{status: http.StatusUnauthorized, respBody: `{"error":{"code":401,"status":"UNAUTHENTICATED"}}`}
			billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billing.Stop)
			groups := &fakeGroupRepo{group: group}
			gw := service.NewGatewayService(repo, groups, nil, nil, nil, nil, nil, cache, cfg, snapshot, slots,
				nil, nil, nil, nil, upstream, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
			h := &GatewayHandler{
				gatewayService: gw, billingCacheService: billing, cfg: cfg, maxAccountSwitchesGemini: 2,
				concurrencyHelper:   NewConcurrencyHelper(slots, SSEPingFormatNone, 0),
				geminiCompatService: service.NewGeminiMessagesCompatService(repo, groups, nil, snapshot, nil, nil, upstream, nil, cfg),
			}
			field := "previous_interaction_id"
			if tc.useAlias {
				field = "previousInteractionId"
			}
			c, rec := newGenericNonStreamingContext(group, "/v1beta/interactions",
				`{"model":"gemini-2.5-flash","stream":true,"input":"continue","`+field+`":"interaction-example"}`)
			h.GeminiV1BetaInteractions(c)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			require.Equal(t, tc.wantCalls, upstream.calledAccounts())
			require.Equal(t, tc.boundID, cache.accountID)
		})
	}
}
