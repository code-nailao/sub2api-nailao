//go:build unit

package handler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const (
	smartKeyE2EModel        = "gpt-5.6-sol"
	smartKeyE2EUserID int64 = 10
)

type smartKeyE2EKeys struct {
	service.APIKeyRepository
	key service.APIKey
}

func (r *smartKeyE2EKeys) GetByKeyForAuth(_ context.Context, value string) (*service.APIKey, error) {
	if value != r.key.Key {
		return nil, service.ErrAPIKeyNotFound
	}
	key := r.key
	return &key, nil
}

func (*smartKeyE2EKeys) UpdateLastUsed(context.Context, int64, time.Time) error { return nil }

type smartKeyE2EGroups struct {
	service.GroupRepository
	groups []service.Group
	reads  int
}

func (r *smartKeyE2EGroups) GetByIDsLite(_ context.Context, ids []int64) ([]service.Group, error) {
	r.reads++
	var groups []service.Group
	for _, g := range r.groups {
		if slices.Contains(ids, g.ID) {
			groups = append(groups, g)
		}
	}
	return groups, nil
}

// Serve disjoint pools to both the preflight lookup and the real scheduler.
type smartKeyE2EAccounts struct {
	genericNonStreamingRepo
	lookups []int64
}

func (r *smartKeyE2EAccounts) ListSchedulableByGroupIDAndPlatform(ctx context.Context, id int64, platform string) ([]service.Account, error) {
	return r.ListSchedulableByGroupIDAndPlatforms(ctx, id, []string{platform})
}

func (r *smartKeyE2EAccounts) ListSchedulableByGroupIDAndPlatforms(ctx context.Context, id int64, platforms []string) ([]service.Account, error) {
	r.lookups = append(r.lookups, id)
	return r.ListModelAvailabilityCandidates(ctx, &id, platforms, false)
}

type smartKeyE2EPolicy struct {
	service.UserGroupRateRepository
	service.UserRPMCache
	rates     map[int64]float64
	rpmGroups []int64
}

func (p *smartKeyE2EPolicy) GetByUserAndGroup(_ context.Context, userID, groupID int64) (*float64, error) {
	if rate, ok := p.rates[groupID]; ok && userID == smartKeyE2EUserID {
		return &rate, nil
	}
	return nil, nil
}

func (p *smartKeyE2EPolicy) IncrementUserGroupRPM(_ context.Context, _, groupID int64) (int, error) {
	p.rpmGroups = append(p.rpmGroups, groupID)
	return 2, nil
}

type smartKeyE2EUpstream struct {
	service.HTTPUpstream
	accountIDs     []int64
	invalidRequest error
	sendErr        error
	status         int
}

func (u *smartKeyE2EUpstream) Do(req *http.Request, _ string, accountID int64, _ int) (*http.Response, error) {
	u.accountIDs = append(u.accountIDs, accountID)
	defer func() { _ = req.Body.Close() }()
	body, err := io.ReadAll(req.Body)
	if err != nil {
		u.invalidRequest = err
		return nil, err
	}
	group, _ := req.Context().Value(ctxkey.Group).(*service.Group)
	if group == nil || group.ID+100 != accountID || req.Method != http.MethodPost || req.URL.Path != "/v1/responses" ||
		req.Header.Get("Authorization") != fmt.Sprintf("Bearer synthetic-%d", accountID) ||
		gjson.GetBytes(body, "model").String() != smartKeyE2EModel || gjson.GetBytes(body, "input").String() != "fixture" {
		u.invalidRequest = fmt.Errorf("unexpected smart key upstream request for account %d", accountID)
		return nil, u.invalidRequest
	}
	// Consume the entire request before losing the response. The provider
	// may already have executed the operation when this error is observed.
	if trace := httptrace.ContextClientTrace(req.Context()); trace != nil && trace.WroteRequest != nil {
		trace.WroteRequest(httptrace.WroteRequestInfo{})
	}
	if u.sendErr != nil {
		return nil, u.sendErr
	}
	result := `{"id":"resp_fixture","object":"response","status":"completed","model":"gpt-5.6-sol","output":[],"usage":{"input_tokens":120,"output_tokens":20,"total_tokens":140}}`
	if u.status != http.StatusOK {
		result = `{"error":{"type":"server_error","message":"fixture upstream failure"}}`
	}
	return &http.Response{
		StatusCode: u.status,
		Header:     http.Header{"Content-Type": {"application/json"}, "X-Request-Id": {"smart-key-fixture"}},
		Body:       io.NopCloser(strings.NewReader(result)),
	}, nil
}

type smartKeyE2E struct {
	body        string
	keys        smartKeyE2EKeys
	groupRepo   smartKeyE2EGroups
	accountRepo smartKeyE2EAccounts
	policy      smartKeyE2EPolicy
	upstream    smartKeyE2EUpstream
	cache       *imageResultBillingCache
	usage       *openAIWSUsageHandlerUsageLogRepoStub
	ledger      compatStreamUsageBillingRepo
}

func newSmartKeyE2E() *smartKeyE2E {
	f := &smartKeyE2E{
		body:     `{"model":"gpt-5.6-sol","input":"fixture","stream":false}`,
		cache:    &imageResultBillingCache{handlerInflightCache: newHandlerInflightCache(100)},
		usage:    &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 8)},
		upstream: smartKeyE2EUpstream{status: http.StatusOK},
	}
	// The primary is cheaper. Selecting the second group must be explained
	// by eligibility, and using the primary's rate would change the bill.
	for i, rate := range []float64{1.25, 2.5, 4} {
		id := int64(i + 1)
		f.groupRepo.groups = append(f.groupRepo.groups, service.Group{
			ID: id, Hydrated: true, Status: service.StatusActive, Platform: service.PlatformOpenAI,
			SubscriptionType: service.SubscriptionTypeStandard, RateMultiplier: rate,
			ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: []string{smartKeyE2EModel}},
		})
		accountID := 100 + id
		f.accountRepo.accounts = append(f.accountRepo.accounts, service.Account{
			ID: accountID, GroupIDs: []int64{id}, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
			Status: service.StatusActive, Schedulable: true, Concurrency: 1,
			Credentials: map[string]any{"api_key": fmt.Sprintf("synthetic-%d", accountID), "base_url": "https://example.invalid"},
			Extra:       map[string]any{openai_compat.ExtraKeyResponsesSupported: true},
		})
	}
	primary := &f.groupRepo.groups[0]
	user := &service.User{ID: smartKeyE2EUserID, Status: service.StatusActive, Balance: 100, Concurrency: 1}
	f.keys.key = service.APIKey{
		ID: 20, Key: "synthetic-client", User: user, UserID: user.ID, Status: service.StatusAPIKeyActive,
		Group: primary, GroupID: &primary.ID, RouteGroupIDs: []int64{1, 2, 3},
		Quota: 100, RateLimit1d: 100,
	}
	return f
}

func newSmartKeyE2EEmptyPrimary() *smartKeyE2E {
	f := newSmartKeyE2E()
	f.accountRepo.accounts = f.accountRepo.accounts[1:]
	return f
}

func (f *smartKeyE2E) serve(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	cfg := &config.Config{RunMode: config.RunModeStandard}
	cfg.Default.RateMultiplier = 1
	cfg.Gateway.MaxAccountSwitches = 2
	keys := service.NewAPIKeyService(&f.keys, nil, &f.groupRepo, nil, nil, nil, cfg)
	cache := service.NewBillingCacheService(f.cache, nil, nil, nil, &f.policy, nil, cfg, nil)
	t.Cleanup(cache.Stop)
	pool := newUsageRecordTestPool(t)
	slots := service.NewConcurrencyService(&fakeConcurrencyCache{})
	billing := service.NewBillingService(cfg, nil)
	gateway := service.NewGatewayService(
		&f.accountRepo, &f.groupRepo, f.usage, &f.ledger, nil, nil, &f.policy, nil, cfg, nil, slots, billing, nil, cache,
		nil, &f.upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
	)
	oa := service.NewOpenAIGatewayService(
		&f.accountRepo, f.usage, &f.ledger, nil, nil, &f.policy, nil, cfg, nil, slots, billing, nil, cache,
		&f.upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil,
	)
	h := &Handlers{
		Gateway:       NewGatewayHandler(gateway, oa, nil, nil, nil, slots, cache, nil, keys, pool, nil, nil, nil, cfg, nil),
		OpenAIGateway: NewOpenAIGatewayHandler(oa, slots, cache, keys, pool, nil, nil, nil, cfg),
	}
	auth := middleware.NewAPIKeyAuthMiddleware(keys, nil, cfg)
	router := gin.New()
	// Mirror the non-composite /v1/responses chain without importing routes
	// (which imports handler). Only the auth middleware supplies the key.
	router.POST("/v1/responses",
		middleware.RequestBodyLimit(1<<20), middleware.ClientRequestID(), OpsErrorLoggerMiddleware(nil), InboundEndpointMiddleware(),
		middleware.WithSmartKeyRouting(gin.HandlerFunc(auth), NewSmartKeyPicker(h, keys, nil)),
		h.OpenAIGateway.AdmitDeepSeekToolBody, middleware.GroupModelAllowlist(), middleware.RejectConflictingRequestFields(),
		middleware.RequireGroupAssignment(nil, middleware.AnthropicErrorWriter),
		func(c *gin.Context) {
			key, ok := middleware.GetAPIKeyFromContext(c)
			require.True(t, ok)
			require.NotNil(t, key.Group)
			require.Equal(t, &key.Group.ID, key.GroupID)
			require.Equal(t, key.Group, c.Request.Context().Value(ctxkey.Group))
			if domain.UsesOpenAIGateway(key.Group.Platform) {
				h.OpenAIGateway.Responses(c)
				return
			}
			h.Gateway.Responses(c)
		})
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(f.body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.keys.key.Key)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	// Drain in submission order before checking for duplicate writes.
	pool.Stop()
	cache.Stop()
	require.NoError(t, f.upstream.invalidRequest)
	return rec
}

func (f *smartKeyE2E) requireNoCharge(t *testing.T) {
	t.Helper()
	require.Empty(t, f.ledger.commands)
	require.Empty(t, f.usage.created)
	require.Zero(t, f.cache.charged)
	require.Zero(t, f.cache.quotaCharge)
}

func (f *smartKeyE2E) requireCharge(t *testing.T, groupID, accountID int64, rate float64) {
	t.Helper()
	require.Equal(t, []int64{accountID}, f.upstream.accountIDs)
	require.Len(t, f.ledger.commands, 1)
	require.Len(t, f.usage.created, 1)
	log, cmd := <-f.usage.created, f.ledger.commands[0]
	require.Equal(t, &groupID, log.GroupID)
	require.Equal(t, rate, log.RateMultiplier)
	require.Equal(t, f.keys.key.ID, log.APIKeyID)
	require.Equal(t, f.keys.key.UserID, log.UserID)
	require.Equal(t, accountID, log.AccountID)
	require.Equal(t, smartKeyE2EModel, log.RequestedModel)
	require.Equal(t, 120, log.InputTokens)
	require.Equal(t, 20, log.OutputTokens)
	// Price the reported tokens directly, independently of the routed key.
	pricing, err := service.NewBillingService(&config.Config{}, nil).GetModelPricing(smartKeyE2EModel)
	require.NoError(t, err)
	base := 120*pricing.InputPricePerToken + 20*pricing.OutputPricePerToken
	require.Positive(t, base)
	require.InDelta(t, base, log.TotalCost, 1e-12)
	want := base * rate
	require.InDelta(t, want, log.ActualCost, 1e-12)
	require.NotEmpty(t, log.RequestID)
	require.Equal(t, log.RequestID, cmd.RequestID)
	require.Equal(t, log.AccountID, cmd.AccountID)
	require.Equal(t, log.APIKeyID, cmd.APIKeyID)
	require.Equal(t, log.UserID, cmd.UserID)
	require.Equal(t, log.InputTokens, cmd.InputTokens)
	require.Equal(t, log.OutputTokens, cmd.OutputTokens)
	require.Equal(t, service.BillingTypeBalance, cmd.BillingType)
	require.Nil(t, cmd.SubscriptionID)
	require.Zero(t, cmd.SubscriptionCost)
	require.InDelta(t, want, cmd.BalanceCost, 1e-12)
	require.InDelta(t, want, cmd.APIKeyQuotaCost, 1e-12)
	require.InDelta(t, want, cmd.APIKeyRateLimitCost, 1e-12)
	require.InDelta(t, want, f.cache.charged, 1e-12)
	require.InDelta(t, want, f.cache.quotaCharge, 1e-12)
}

func TestSourcesSmartKeyE2EResponses(t *testing.T) {
	for _, platform := range []string{service.PlatformOpenAI, service.PlatformAnthropic} {
		t.Run("empty primary "+platform, func(t *testing.T) {
			f := newSmartKeyE2EEmptyPrimary()
			f.groupRepo.groups[0].Platform = platform
			rec := f.serve(t)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, "resp_fixture", gjson.GetBytes(rec.Body.Bytes(), "id").String())
			require.GreaterOrEqual(t, len(f.accountRepo.lookups), 2)
			if platform == service.PlatformAnthropic {
				// The GPT request can be resolved without opening a foreign
				// account pool, even if the first group is cheaper.
				require.NotContains(t, f.accountRepo.lookups, int64(1))
				require.Equal(t, []int64{2, 2}, f.accountRepo.lookups[:2])
			} else {
				require.Equal(t, []int64{1, 2}, f.accountRepo.lookups[:2])
			}
			f.requireCharge(t, 2, 102, 2.5)
		})
	}

	t.Run("equal rates follow configured fallback order", func(t *testing.T) {
		f := newSmartKeyE2EEmptyPrimary()
		f.groupRepo.groups[2].RateMultiplier = f.groupRepo.groups[1].RateMultiplier
		f.keys.key.RouteGroupIDs = []int64{1, 3, 2}
		rec := f.serve(t)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		f.requireCharge(t, 3, 103, 2.5)
	})

	t.Run("primary allowlist excludes model", func(t *testing.T) {
		f := newSmartKeyE2E()
		f.groupRepo.groups[0].ModelAllowlist.Models = []string{"another-model"}
		rec := f.serve(t)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		f.requireCharge(t, 2, 102, 2.5)
	})

	t.Run("backup user rate overrides group default", func(t *testing.T) {
		f := newSmartKeyE2EEmptyPrimary()
		f.policy.rates = map[int64]float64{1: 1, 2: 1.75}
		rec := f.serve(t)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		f.requireCharge(t, 2, 102, 1.75)
	})

	t.Run("single group", func(t *testing.T) {
		f := newSmartKeyE2E()
		f.keys.key.RouteGroupIDs = nil
		rec := f.serve(t)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Zero(t, f.groupRepo.reads)
		f.requireCharge(t, 1, 101, 1.25)
	})
}

func TestSourcesSmartKeyE2ENoCrossGroupReplay(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{
		{"timeout after send", context.DeadlineExceeded, 0},
		{"lost response", io.ErrUnexpectedEOF, 0},
		{"upstream unavailable", nil, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSmartKeyE2E()
			f.upstream.sendErr, f.upstream.status = tc.err, tc.status
			rec := f.serve(t)
			require.Equal(t, []int64{101}, f.upstream.accountIDs, rec.Body.String())
			require.Equal(t, 1, f.groupRepo.reads)
			require.NotContains(t, f.accountRepo.lookups, int64(2))
			require.NotContains(t, f.accountRepo.lookups, int64(3))
			if tc.err != nil {
				require.Equal(t, "false", rec.Header().Get("X-Should-Retry"))
			}
			require.Equal(t, http.StatusBadGateway, rec.Code, rec.Body.String())
			f.requireNoCharge(t)
		})
	}

	t.Run("paid tool timeout after fallback", func(t *testing.T) {
		f := newSmartKeyE2EEmptyPrimary()
		f.body = `{"model":"gpt-5.6-sol","input":"fixture","tools":[{"type":"web_search"}]}`
		f.upstream.status = http.StatusRequestTimeout
		rec := f.serve(t)
		require.Equal(t, http.StatusRequestTimeout, rec.Code, rec.Body.String())
		require.Equal(t, "request_timeout", gjson.GetBytes(rec.Body.Bytes(), "error.code").String())
		require.Equal(t, "false", rec.Header().Get("X-Should-Retry"))
		require.Equal(t, []int64{102}, f.upstream.accountIDs)
		f.requireNoCharge(t)
	})

	t.Run("lost response after fallback", func(t *testing.T) {
		f := newSmartKeyE2EEmptyPrimary()
		f.upstream.sendErr = context.DeadlineExceeded
		rec := f.serve(t)
		require.Equal(t, http.StatusBadGateway, rec.Code, rec.Body.String())
		require.Equal(t, "false", rec.Header().Get("X-Should-Retry"))
		require.Equal(t, []int64{102}, f.upstream.accountIDs)
		require.NotContains(t, f.accountRepo.lookups, int64(3))
		f.requireNoCharge(t)
	})
}

func TestSourcesSmartKeyE2EAdmission(t *testing.T) {
	t.Run("single group allowlist still enforced", func(t *testing.T) {
		f := newSmartKeyE2E()
		f.keys.key.RouteGroupIDs = nil
		f.groupRepo.groups[0].ModelAllowlist.Models = []string{"another-model"}
		rec := f.serve(t)
		require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
		require.Empty(t, f.upstream.accountIDs)
		require.Zero(t, f.groupRepo.reads)
		f.requireNoCharge(t)
	})

	t.Run("single group cannot use another pool", func(t *testing.T) {
		f := newSmartKeyE2EEmptyPrimary()
		f.keys.key.RouteGroupIDs = nil
		rec := f.serve(t)
		require.Equal(t, http.StatusServiceUnavailable, rec.Code, rec.Body.String())
		require.Empty(t, f.upstream.accountIDs)
		require.Zero(t, f.groupRepo.reads)
		f.requireNoCharge(t)
	})

	t.Run("only permitted group denies model", func(t *testing.T) {
		f := newSmartKeyE2E()
		f.keys.key.User.RestrictPublicGroups = true
		f.keys.key.User.AllowedGroups = []int64{1}
		f.groupRepo.groups[0].ModelAllowlist.Models = []string{"another-model"}
		rec := f.serve(t)
		require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
		require.Empty(t, f.upstream.accountIDs)
		f.requireNoCharge(t)
	})

	t.Run("backup RPM exhausted with third group available", func(t *testing.T) {
		f := newSmartKeyE2EEmptyPrimary()
		f.groupRepo.groups[1].RPMLimit = 1
		rec := f.serve(t)
		require.Equal(t, http.StatusTooManyRequests, rec.Code, rec.Body.String())
		require.Equal(t, []int64{2}, f.policy.rpmGroups)
		require.Empty(t, f.upstream.accountIDs)
		f.requireNoCharge(t)
	})
}

func TestSourcesSmartKeyE2EProtectsModelDuringAccountSelection(t *testing.T) {
	for _, pattern := range []string{"*", "gpt-*", smartKeyE2EModel} {
		t.Run(pattern, func(t *testing.T) {
			f := newSmartKeyE2E()
			// The high-priority account translates this model. Preflight can
			// see a direct alternative in the same group, and the actual
			// scheduler must not downgrade to a different model.
			first := &f.accountRepo.accounts[0]
			first.Priority = 10
			shadow := *first
			shadow.ID = 299
			shadow.Priority = 1
			shadow.Credentials = map[string]any{"api_key": "synthetic-other", "model_mapping": map[string]any{pattern: "gpt-5.2"}}
			f.accountRepo.accounts = append([]service.Account{shadow}, f.accountRepo.accounts...)
			rec := f.serve(t)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, []int64{101}, f.upstream.accountIDs)
			f.requireCharge(t, 1, 101, 1.25)
		})
	}
}

func TestSourcesSmartKeyMessagesAliasOnly(t *testing.T) {
	g := &service.Group{ID: 1, Platform: service.PlatformOpenAI, AllowMessagesDispatch: true}
	key := &service.APIKey{GroupID: &g.ID, Group: g}
	const name = "claude-opus-4-6"
	require.Equal(t, "gpt-5.4", resolveOpenAIMessagesDispatchMappedModel(nil, key, name))
	key.SmartRoutePrimaryID = g.ID
	require.Empty(t, resolveOpenAIMessagesDispatchMappedModel(nil, key, name))
	g.MessagesDispatchModelConfig.OpusMappedModel = "gpt-5.2"
	require.Empty(t, resolveOpenAIMessagesDispatchMappedModel(nil, key, name))
	g.MessagesDispatchModelConfig.ExactModelMappings = map[string]string{name: "gpt-5.4"}
	require.Equal(t, "gpt-5.4", resolveOpenAIMessagesDispatchMappedModel(nil, key, name))
	require.Empty(t, resolveOpenAIMessagesDispatchMappedModel(nil, key, "claude-opus-4-5"))
}

func TestSmartKeyExactDispatchSurvivesAccountWildcard(t *testing.T) {
	const public, alias = "claude-opus-4-6", "gpt-5.4"
	g := &service.Group{ID: 1, Platform: service.PlatformOpenAI, AllowMessagesDispatch: true}
	g.MessagesDispatchModelConfig.ExactModelMappings = map[string]string{public: alias}
	key := &service.APIKey{Group: g, GroupID: &g.ID, SmartRoutePrimaryID: g.ID}
	original := []byte(`{"model":"claude-opus-4-6","messages":[]}`)
	mapBody := newOpenAIModelMappedBodyCache(original, service.ReplaceModelInBody)
	a := &service.Account{Platform: g.Platform, Type: service.AccountTypeAPIKey, Credentials: map[string]any{
		"model_mapping": map[string]any{"claude-*": "gpt-5.2", alias: alias},
	}}
	channel := service.ChannelMappingResult{MappedModel: public}
	selected := resolveOpenAIMessagesDispatchMappedModel(nil, key, public)
	body := mapBody(messagesForwardMapping(key, channel, selected))
	require.Equal(t, alias, a.GetMappedModel(gjson.GetBytes(body, "model").String()))
	require.Equal(t, public, gjson.GetBytes(original, "model").String())
	key.SmartRoutePrimaryID = 0
	legacy := mapBody(messagesForwardMapping(key, channel, selected))
	require.Equal(t, "gpt-5.2", a.GetMappedModel(gjson.GetBytes(legacy, "model").String()))
}

func TestSmartKeyCompositePoolRejectsLateWildcard(t *testing.T) {
	id := int64(9)
	channel := service.NewChannelService(&poolAttemptFakeChannelRepo{
		channels: []service.Channel{{ID: 1, Status: service.StatusActive, GroupIDs: []int64{id},
			ModelMapping: map[string]map[string]string{service.PlatformOpenAI: {"gpt-*": "gpt-5.2"}},
		}},
		platforms: map[int64]string{id: service.PlatformComposite},
	}, nil, nil, nil, nil)
	gateway := service.NewOpenAIGatewayService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, channel, nil, nil, nil,
	)
	k := &service.APIKey{GroupID: &id, Group: &service.Group{ID: id, Platform: service.PlatformComposite}, SmartRoutePrimaryID: id}
	a := &service.Account{ID: 7, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey}
	base := service.WithCompositeCandidatePlatforms(t.Context(), []string{service.PlatformOpenAI, service.PlatformDeepseek})
	legacy := evaluateCompositePoolAttemptPolicy(base, nil, gateway, k, nil, a, "gpt-5.4", false)
	require.False(t, legacy.Failure.denied())
	require.Equal(t, "gpt-5.2", legacy.Mapping.MappedModel)
	guarded := evaluateCompositePoolAttemptPolicy(service.WithSmartModelSelection(base, k), nil, gateway, k, nil, a, "gpt-5.4", false)
	require.True(t, guarded.Failure.denied())
	require.True(t, guarded.Failure.AccountChannelRestricted)
}
