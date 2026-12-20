//go:build unit

package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Authentication always sees the primary. Only the uncached read can see
// changes made while a socket is waiting for its next response.create.
type smartWSStore struct {
	service.APIKeyRepository
	mu     sync.Mutex
	key    service.APIKey
	backup service.Group
	err    error
}

func (s *smartWSStore) GetByKeyForAuth(ctx context.Context, credential string) (*service.APIKey, error) {
	if credential != wsGroupPricingKey {
		return nil, service.ErrAPIKeyNotFound
	}
	return s.GetByID(ctx, s.key.ID)
}

func (s *smartWSStore) GetByID(_ context.Context, id int64) (*service.APIKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	if s.key.ID != id {
		return nil, service.ErrAPIKeyNotFound
	}
	k, u, g := s.key, *s.key.User, *s.key.Group
	k.User, k.Group = &u, &g
	k.RouteGroupIDs = slices.Clone(k.RouteGroupIDs)
	return &k, nil
}

func (*smartWSStore) UpdateLastUsed(context.Context, int64, time.Time) error { return nil }

type smartWSGroupRepo struct {
	service.GroupRepository
	store *smartWSStore
}

func (g smartWSGroupRepo) GetByIDsLite(context.Context, []int64) ([]service.Group, error) {
	g.store.mu.Lock()
	defer g.store.mu.Unlock()
	return []service.Group{*g.store.key.Group, g.store.backup}, nil
}

type smartWSPolicy struct {
	service.UserGroupRateRepository
	service.UserRPMCache
	backupID  int64
	override  *float64
	rpmGroups []int64
}

func (p *smartWSPolicy) GetByUserID(context.Context, int64) (map[int64]float64, error) {
	rates := map[int64]float64{1: 8}
	if p.override != nil {
		rates[p.backupID] = *p.override
	}
	return rates, nil
}

func (p *smartWSPolicy) GetByUserAndGroup(_ context.Context, _, groupID int64) (*float64, error) {
	if groupID == p.backupID {
		return p.override, nil
	}
	return nil, nil
}

func (*smartWSPolicy) GetRPMOverrideByUserAndGroup(context.Context, int64, int64) (*int, error) {
	return nil, nil
}

func (p *smartWSPolicy) IncrementUserGroupRPM(_ context.Context, _, id int64) (int, error) {
	p.rpmGroups = append(p.rpmGroups, id)
	return len(p.rpmGroups), nil
}

type smartWSCase struct {
	models      *smartWSModelCase
	cachedRate  bool
	override    bool
	beforeFirst func(*smartWSStore)
	queued      func(*smartWSStore)
	inFlight    func(*smartWSStore)
	wantClose   coderws.StatusCode
	wantReason  string
}

func runSmartWSCase(t *testing.T, mode string, tc smartWSCase) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	primary := service.Group{ID: 1, Hydrated: true, Platform: service.PlatformOpenAI, Status: service.StatusActive,
		SubscriptionType: service.SubscriptionTypeStandard, RateMultiplier: 8}
	backup := primary
	backup.ID, backup.RateMultiplier, backup.IsExclusive = 2, 3, true
	backup.RPMLimit = 2
	user := &service.User{ID: 7, Status: service.StatusActive, Concurrency: 1, Balance: 100, AllowedGroups: []int64{2}}
	store := &smartWSStore{key: service.APIKey{
		ID: 9, UserID: user.ID, User: user, Status: service.StatusActive, Key: wsGroupPricingKey, Group: &primary, GroupID: &primary.ID,
		RouteGroupIDs: []int64{1, 2},
	}, backup: backup}
	var sent atomic.Int32
	wire := make(chan string, 8)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := coderws.Accept(w, r, &coderws.AcceptOptions{CompressionMode: coderws.CompressionContextTakeover})
		if err != nil {
			return
		}
		defer ws.CloseNow()
		for {
			_, payload, err := ws.Read(r.Context())
			if err != nil {
				return
			}
			if gjson.GetBytes(payload, "type").String() == "session.update" {
				if err := ws.Write(r.Context(), coderws.MessageText, []byte(`{"type":"session.updated"}`)); err != nil {
					return
				}
				continue
			}
			wire <- gjson.GetBytes(payload, "model").String()
			n := sent.Add(1)
			if n == 1 && tc.inFlight != nil {
				store.mu.Lock()
				tc.inFlight(store)
				store.mu.Unlock()
			}
			event := fmt.Sprintf(`{"type":"response.completed","response":{"id":"resp_test_%d","model":%q,"output":[],"usage":{"input_tokens":12,"output_tokens":5}}}`, n, gjson.GetBytes(payload, "model").String())
			if err := ws.Write(r.Context(), coderws.MessageText, []byte(event)); err != nil {
				return
			}
		}
	}))
	t.Cleanup(upstream.Close)

	cfg := &config.Config{RunMode: config.RunModeStandard}
	cfg.Default.RateMultiplier = 1
	cfg.Security.URLAllowlist.AllowInsecureHTTP = true
	wsCfg := &cfg.Gateway.OpenAIWS
	wsCfg.Enabled, wsCfg.APIKeyEnabled, wsCfg.ResponsesWebsocketsV2, wsCfg.ModeRouterV2Enabled = true, true, true, true
	wsCfg.DialTimeoutSeconds, wsCfg.ReadTimeoutSeconds, wsCfg.WriteTimeoutSeconds = 3, 3, 3
	policy := &smartWSPolicy{backupID: backup.ID}
	var rates service.UserGroupRateRepository
	if tc.cachedRate || tc.override {
		rates = policy
	}
	if tc.override {
		rate := 1.25
		policy.override = &rate
	}
	keys := service.NewAPIKeyService(store, nil, smartWSGroupRepo{store: store}, nil, rates, nil, cfg)
	accounts := &openAIWSUsageHandlerAccountRepoStub{account: service.Account{
		ID: 23, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive,
		Schedulable: true, Concurrency: 1, GroupIDs: []int64{backup.ID},
		Credentials: map[string]any{"api_key": "fixture", "base_url": upstream.URL},
		Extra:       map[string]any{"openai_apikey_responses_websockets_v2_enabled": true, "openai_apikey_responses_websockets_v2_mode": mode},
	}}
	usage := &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 4)}
	var accountRepo service.AccountRepository = accounts
	var channels *service.ChannelService
	var bridge service.HTTPUpstream
	generic := &GatewayHandler{gatewayService: newKeyBillingGatewayService(rates)}
	if tc.models != nil {
		accountRepo, generic, channels = tc.models.configure(accounts.account, backup.ID)
		bridge = &smartWSModelBridge{sent: &sent, wire: wire, failover: tc.models.retryMapping != nil}
	}
	ledger := &compatStreamUsageBillingRepo{}
	cache := service.NewBillingCacheService(&imageResultBillingCache{handlerInflightCache: newHandlerInflightCache(100)}, nil, nil, nil, policy, rates, cfg, nil)
	t.Cleanup(cache.Stop)
	pool := newUsageRecordTestPool(t)
	oa := service.NewOpenAIGatewayService(accountRepo, usage, ledger, nil, nil, rates, nil, cfg, nil, nil, service.NewBillingService(cfg, nil), nil, cache,
		bridge, &service.DeferredService{}, nil, nil, nil, channels, nil, nil, nil)
	t.Cleanup(oa.CloseOpenAIWSPool)
	var attempts atomic.Int32
	slots := service.NewConcurrencyService(&concurrencyCacheMock{
		acquireUserSlotFn: func(ctx context.Context, _ int64, _ int, _ string) (bool, error) {
			attempt := attempts.Add(1)
			if tc.models != nil && attempt == tc.models.updateOnSlot {
				_, err := channels.Update(ctx, 1, &service.UpdateChannelInput{
					ModelMapping: map[string]map[string]string{service.PlatformOpenAI: tc.models.newRules},
				})
				if err != nil {
					return false, err
				}
			}
			if attempt == 2 && tc.queued != nil {
				store.mu.Lock()
				tc.queued(store)
				store.mu.Unlock()
				return false, nil
			}
			return true, nil
		},
		acquireAccountSlotFn: func(context.Context, int64, int, string) (bool, error) { return true, nil },
	})
	gateway := NewOpenAIGatewayHandler(oa, slots, cache, keys, pool, nil, nil, nil, cfg)
	picker := NewSmartKeyPicker(&Handlers{Gateway: generic, OpenAIGateway: gateway}, keys, nil)
	router := gin.New()
	done := make(chan struct{})
	auth := middleware.WithSmartKeyRouting(gin.HandlerFunc(middleware.NewAPIKeyAuthMiddleware(keys, nil, cfg)), picker)
	router.GET("/v1/responses", func(c *gin.Context) { defer close(done); c.Next() }, auth, gateway.ResponsesWebSocket)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, _, err := coderws.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/v1/responses",
		&coderws.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + wsGroupPricingKey}}})
	require.NoError(t, err)
	defer conn.CloseNow()
	frames := []string{wsGroupPricingFirst, wsGroupPricingSecond}
	if tc.models != nil {
		frames = tc.models.frames
	}
	if tc.beforeFirst != nil {
		store.mu.Lock()
		tc.beforeFirst(store)
		store.mu.Unlock()
		frames = frames[:1]
	}
	for i, frame := range frames {
		if i == 1 && tc.models != nil && tc.models.update != "" {
			require.NoError(t, conn.Write(ctx, coderws.MessageText, []byte(tc.models.update)))
			_, msg, err := conn.Read(ctx)
			require.NoError(t, err)
			require.Equal(t, "session.updated", gjson.GetBytes(msg, "type").String())
		}
		require.NoError(t, conn.Write(ctx, coderws.MessageText, []byte(frame)))
		_, msg, err := conn.Read(ctx)
		if i == len(frames)-1 && tc.wantClose != 0 {
			var closed coderws.CloseError
			require.ErrorAs(t, err, &closed)
			require.Equal(t, tc.wantClose, closed.Code)
			require.Contains(t, closed.Reason, tc.wantReason)
		} else {
			require.NoError(t, err)
			require.Equal(t, "response.completed", gjson.GetBytes(msg, "type").String())
		}
	}
	_ = conn.CloseNow()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("websocket handler did not finish")
	}
	pool.Stop()
	wantTurns := len(frames)
	if tc.wantClose != 0 {
		wantTurns--
	}
	if tc.models != nil {
		require.Len(t, tc.models.wantRequested, wantTurns)
		require.Len(t, wire, len(tc.models.wantWire))
		for _, expected := range tc.models.wantWire {
			require.Equal(t, expected, <-wire)
		}
	}
	require.EqualValues(t, wantTurns, sent.Load())
	require.Len(t, ledger.commands, wantTurns)
	require.Len(t, usage.created, wantTurns)
	if tc.models != nil && tc.models.retryMapping != nil {
		require.Equal(t, []int64{backup.ID, backup.ID}, policy.rpmGroups)
	} else if tc.models != nil && wantTurns == 0 {
		require.Equal(t, []int64{backup.ID}, policy.rpmGroups)
	} else if tc.wantReason == "billing check failed" {
		require.Equal(t, []int64{backup.ID, backup.ID}, policy.rpmGroups)
	} else {
		require.Len(t, policy.rpmGroups, wantTurns)
	}
	for _, groupID := range policy.rpmGroups {
		require.Equal(t, backup.ID, groupID)
	}
	for i := 0; i < wantTurns; i++ {
		log := <-usage.created
		require.Equal(t, &backup.ID, log.GroupID)
		if tc.models != nil {
			require.Equal(t, tc.models.wantRequested[i], log.RequestedModel)
		}
		wantRate := []float64{3, 0.5}[i]
		if tc.override {
			wantRate = *policy.override
		}
		require.Equal(t, wantRate, log.RateMultiplier)
		require.Positive(t, log.ActualCost)
		require.InDelta(t, log.TotalCost*log.RateMultiplier, log.ActualCost, 1e-12)
		require.InDelta(t, log.ActualCost, ledger.commands[i].BalanceCost, 1e-12)
	}
}

func TestSourcesSmartKeyWS(t *testing.T) {
	for _, mode := range []string{service.OpenAIWSIngressModeCtxPool, service.OpenAIWSIngressModePassthrough} {
		t.Run(mode, func(t *testing.T) {
			for name, tc := range map[string]smartWSCase{
				"backup user override":            {override: true, inFlight: func(s *smartWSStore) { s.backup.RateMultiplier = 0.5 }},
				"backup RPM lowered":              {inFlight: func(s *smartWSStore) { s.backup.RPMLimit = 1 }, wantClose: coderws.StatusPolicyViolation, wantReason: "billing check failed"},
				"repriced during wait":            {queued: func(s *smartWSStore) { s.backup.RateMultiplier = 0.5 }},
				"cached old rate":                 {cachedRate: true, inFlight: func(s *smartWSStore) { s.backup.RateMultiplier = 0.5 }},
				"reasoning policy changed":        {inFlight: func(s *smartWSStore) { s.backup.MaxReasoningEffort = "low" }, wantClose: coderws.StatusPolicyViolation, wantReason: "policy changed"},
				"revoked while waiting for slot":  {queued: func(s *smartWSStore) { s.key.User.AllowedGroups = nil }, wantClose: coderws.StatusPolicyViolation, wantReason: "no longer available"},
				"repriced while in flight":        {inFlight: func(s *smartWSStore) { s.backup.RateMultiplier = 0.5 }},
				"removed before first frame":      {beforeFirst: func(s *smartWSStore) { s.key.RouteGroupIDs = nil }, wantClose: coderws.StatusPolicyViolation, wantReason: "No eligible group"},
				"grant revoked during first turn": {inFlight: func(s *smartWSStore) { s.key.User.AllowedGroups = nil }, wantClose: coderws.StatusPolicyViolation, wantReason: "no longer available"},
				"route removed":                   {inFlight: func(s *smartWSStore) { s.key.RouteGroupIDs = nil }, wantClose: coderws.StatusPolicyViolation, wantReason: "no longer available"},
				"allowlist narrowed": {inFlight: func(s *smartWSStore) {
					s.backup.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{"other"}}
				}, wantClose: coderws.StatusPolicyViolation, wantReason: "not available for this group"},
				"profit gate":   {inFlight: func(s *smartWSStore) { s.backup.ProfitControlEnabled = true; s.backup.RateMultiplier = 0.5 }, wantClose: coderws.StatusTryAgainLater, wantReason: "no longer eligible"},
				"lookup failed": {inFlight: func(s *smartWSStore) { s.err = errors.New("lookup unavailable") }, wantClose: coderws.StatusTryAgainLater, wantReason: "unable to refresh"},
			} {
				t.Run(name, func(t *testing.T) { runSmartWSCase(t, mode, tc) })
			}
		})
	}
}
