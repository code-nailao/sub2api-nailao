//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type keyRoutePool struct {
	AccountRepository
	accounts map[int64][]Account
	failure  map[int64]error
}

func (r *keyRoutePool) ListSchedulableByGroupIDAndPlatform(ctx context.Context, groupID int64, platform string) ([]Account, error) {
	return r.ListSchedulableByGroupIDAndPlatforms(ctx, groupID, []string{platform})
}
func (r *keyRoutePool) ListSchedulableByGroupIDAndPlatforms(_ context.Context, groupID int64, platforms []string) ([]Account, error) {
	if err := r.failure[groupID]; err != nil {
		return nil, err
	}
	var out []Account
	for _, a := range r.accounts[groupID] {
		if slices.Contains(platforms, a.Platform) {
			out = append(out, a)
		}
	}
	return out, nil
}

type keyRouteCache struct {
	GatewayCache
	mu     sync.Mutex
	values map[string]int64
}

func (c *keyRouteCache) GetSessionAccountID(_ context.Context, id int64, hash string) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	value := c.values[fmt.Sprint(id, ":", hash)]
	if value == 0 {
		return 0, ErrStickySessionNotFound
	}
	return value, nil
}
func (c *keyRouteCache) SetSessionAccountID(_ context.Context, id int64, hash string, value int64, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.values[fmt.Sprint(id, ":", hash)] = value
	return nil
}

type keyRouteRates struct {
	UserGroupRateRepository
	overrides map[int64]float64
}

func (r keyRouteRates) GetByUserAndGroup(_ context.Context, _, id int64) (*float64, error) {
	if v, ok := r.overrides[id]; ok {
		return &v, nil
	}
	return nil, nil
}
func (r keyRouteRates) GetByUserID(context.Context, int64) (map[int64]float64, error) {
	return r.overrides, nil
}

func keyRouteFixture() (*SmartKeyRouter, *APIKey, []*Group, *keyRoutePool) {
	groups := []*Group{
		{ID: 11, Platform: PlatformOpenAI, Hydrated: true, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard, RateMultiplier: 1},
		{ID: 22, Platform: PlatformOpenAI, Hydrated: true, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard, RateMultiplier: 2},
	}
	primary := groups[0].ID
	rpm := 7
	key := &APIKey{ID: 100, UserID: 10, User: &User{ID: 10, Status: StatusActive, UserGroupRPMOverrideGroupID: primary, UserGroupRPMOverride: &rpm}, GroupID: &primary, Group: groups[0], RouteGroupIDs: []int64{11, 22}, Status: StatusAPIKeyActive, Quota: 5, QuotaUsed: 1}
	pool := &keyRoutePool{accounts: map[int64][]Account{}, failure: map[int64]error{}}
	for _, g := range groups {
		pool.accounts[g.ID] = []Account{{ID: g.ID + 100, Status: StatusActive, Schedulable: true, GroupIDs: []int64{g.ID}, Platform: g.Platform, Type: AccountTypeAPIKey, Credentials: map[string]any{"model_mapping": map[string]any{"gpt-5.4": "gpt-5.4"}}}}
	}
	cache := &keyRouteCache{values: map[string]int64{}}
	cfg := &config.Config{}
	gateway := &GatewayService{cfg: cfg, cache: cache, accountRepo: pool}
	oa := &OpenAIGatewayService{cfg: cfg, cache: cache, accountRepo: pool}
	return NewSmartKeyRouter(gateway, oa, NewCompositeRouteResolver(nil), nil), key, groups, pool
}

func routeQuestion() SmartRouteRequest {
	return SmartRouteRequest{Model: "gpt-5.4", Endpoint: CompositeRouteEndpointResponses, Session: "example-conversation", Text: true, Stream: true}
}

func TestSmartKeySelectAndObserve(t *testing.T) {
	r, key, groups, pool := keyRouteFixture()
	req := routeQuestion()
	choose := func(want int64) *APIKey {
		t.Helper()
		got, err := r.Select(t.Context(), key, groups, req)
		require.NoError(t, err)
		require.Equal(t, want, *got.GroupID)
		require.Equal(t, want, got.Group.ID)
		require.Equal(t, key.ID, got.ID)
		require.Equal(t, key.QuotaUsed, got.QuotaUsed)
		require.NotSame(t, key.User, got.User)
		require.Nil(t, got.RouteGroupIDs)
		return got
	}
	first := choose(11)
	require.NotNil(t, first.User.UserGroupRPMOverride)
	pool.accounts[11][0].Schedulable = false
	backup := choose(22)
	require.Nil(t, backup.User.UserGroupRPMOverride)
	require.Zero(t, backup.User.UserGroupRPMOverrideGroupID)
	require.Zero(t, r.binding(t.Context(), key.ID, req))
	r.Observe(t.Context(), backup, req, true)
	pool.accounts[11][0].Schedulable = true
	choose(22)
	other := req
	other.Model = "another"
	require.Zero(t, r.binding(t.Context(), key.ID, other))
	require.Zero(t, r.binding(t.Context(), key.ID+1, req))
	other = req
	other.Session += "2"
	require.Zero(t, r.binding(t.Context(), key.ID, other))
	for range 3 {
		r.Observe(t.Context(), backup, req, false)
	}
	choose(11)
	r.Observe(t.Context(), first, req, true)
	require.Equal(t, int64(11), r.binding(t.Context(), key.ID, req))
	require.Equal(t, int64(11), *key.GroupID)
	require.Equal(t, []int64{11, 22}, key.RouteGroupIDs)
	require.Equal(t, 7, *key.User.UserGroupRPMOverride)
	for k := range r.cache.(*keyRouteCache).values {
		require.NotContains(t, k, req.Session)
	}
}

func TestSmartKeyFilterBeforeDispatch(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*SmartKeyRouter, *APIKey, []*Group, *keyRoutePool, *SmartRouteRequest)
		want   int64
		err    error
	}{
		{"explicit mapping", func(_ *SmartKeyRouter, _ *APIKey, _ []*Group, p *keyRoutePool, _ *SmartRouteRequest) {
			p.accounts[11][0].Credentials = map[string]any{"model_mapping": map[string]any{"unrelated": "other"}}
		}, 22, nil},
		{"unknown catalogue yields to explicit", func(_ *SmartKeyRouter, _ *APIKey, _ []*Group, p *keyRoutePool, q *SmartRouteRequest) {
			q.Model = "custom-alias"
			p.accounts[11][0].Credentials = nil
			p.accounts[22][0].Credentials = map[string]any{"model_mapping": map[string]any{"custom-alias": "gpt-5.4"}}
		}, 22, nil},
		{"different family", func(_ *SmartKeyRouter, _ *APIKey, g []*Group, p *keyRoutePool, _ *SmartRouteRequest) {
			g[0].Platform = PlatformAnthropic
			p.accounts[11][0].Platform = PlatformAnthropic
			p.accounts[11][0].Credentials = nil
		}, 22, nil},
		{"explicit cross-platform model", func(_ *SmartKeyRouter, _ *APIKey, g []*Group, p *keyRoutePool, q *SmartRouteRequest) {
			q.Model = "claude-sonnet-4-5"
			g[1].Platform = PlatformAnthropic
			p.accounts[22][0].Platform = PlatformAnthropic
			p.accounts[22][0].Credentials = nil
		}, 22, nil},
		{"declared model only", func(_ *SmartKeyRouter, _ *APIKey, g []*Group, _ *keyRoutePool, _ *SmartRouteRequest) {
			g[0].ModelAllowlist = GroupModelAllowlist{Enabled: true, Models: []string{"other"}}
		}, 22, nil},
		{"empty pool", func(_ *SmartKeyRouter, _ *APIKey, _ []*Group, p *keyRoutePool, _ *SmartRouteRequest) {
			delete(p.accounts, 11)
		}, 22, nil},
		{"not in group", func(_ *SmartKeyRouter, _ *APIKey, _ []*Group, p *keyRoutePool, _ *SmartRouteRequest) {
			p.accounts[11][0].GroupIDs = []int64{33}
		}, 22, nil},
		{"rate limited", func(_ *SmartKeyRouter, _ *APIKey, _ []*Group, p *keyRoutePool, _ *SmartRouteRequest) {
			later := time.Now().Add(time.Hour)
			p.accounts[11][0].RateLimitResetAt = &later
		}, 22, nil},
		{"group disabled", func(_ *SmartKeyRouter, _ *APIKey, g []*Group, _ *keyRoutePool, _ *SmartRouteRequest) {
			g[0].Status = StatusDisabled
		}, 22, nil},
		{"permission revoked", func(_ *SmartKeyRouter, _ *APIKey, g []*Group, _ *keyRoutePool, _ *SmartRouteRequest) {
			g[0].IsExclusive = true
		}, 22, nil},
		{"unlisted candidate", func(_ *SmartKeyRouter, _ *APIKey, g []*Group, _ *keyRoutePool, _ *SmartRouteRequest) {
			x := *g[0]
			x.ID = 55
			g[0] = &x
		}, 22, nil},
		{"subscription", func(_ *SmartKeyRouter, _ *APIKey, g []*Group, _ *keyRoutePool, _ *SmartRouteRequest) {
			g[0].SubscriptionType = SubscriptionTypeSubscription
		}, 22, nil},
		{"nonstream", func(_ *SmartKeyRouter, _ *APIKey, g []*Group, _ *keyRoutePool, q *SmartRouteRequest) {
			g[0].DisableNonStreaming = true
			q.Stream = false
		}, 22, nil},
		{"client-only", func(_ *SmartKeyRouter, _ *APIKey, g []*Group, _ *keyRoutePool, _ *SmartRouteRequest) {
			g[0].ClaudeCodeOnly = true
		}, 22, nil},
		{"messages opt in", func(_ *SmartKeyRouter, _ *APIKey, g []*Group, _ *keyRoutePool, q *SmartRouteRequest) {
			q.Endpoint = CompositeRouteEndpointMessages
			g[1].AllowMessagesDispatch = true
		}, 22, nil},
		{"unsupported ws group", func(_ *SmartKeyRouter, _ *APIKey, g []*Group, _ *keyRoutePool, q *SmartRouteRequest) {
			q.WebSocket = true
			g[0].UpstreamRejectionBillingEnabled = true
			g[1].UpstreamRejectionBillingEnabled = true
		}, 0, ErrSmartRouteModel},
		{"user overrides", func(r *SmartKeyRouter, _ *APIKey, _ []*Group, _ *keyRoutePool, _ *SmartRouteRequest) {
			r.gateway.userGroupRateRepo = keyRouteRates{overrides: map[int64]float64{22: 0.25}}
		}, 22, nil},
		{"rate order", func(_ *SmartKeyRouter, _ *APIKey, g []*Group, _ *keyRoutePool, _ *SmartRouteRequest) {
			g[0].RateMultiplier = 5
		}, 22, nil},
		{"unknown state", func(_ *SmartKeyRouter, _ *APIKey, _ []*Group, _ *keyRoutePool, q *SmartRouteRequest) {
			q.PreviousResponseID = "missing"
		}, 0, ErrSmartRouteState},
		{"stored handle", func(_ *SmartKeyRouter, _ *APIKey, _ []*Group, p *keyRoutePool, q *SmartRouteRequest) {
			q.Pinned = true
			delete(p.accounts, 11)
		}, 0, ErrSmartRouteState},
		{"both empty", func(_ *SmartKeyRouter, _ *APIKey, _ []*Group, p *keyRoutePool, _ *SmartRouteRequest) {
			p.accounts = nil
		}, 0, ErrNoAvailableAccounts},
		{"invalid model", func(_ *SmartKeyRouter, _ *APIKey, _ []*Group, _ *keyRoutePool, q *SmartRouteRequest) {
			q.Model = "other-model"
		}, 0, ErrSmartRouteModel},
		{"snapshot not ready", func(_ *SmartKeyRouter, _ *APIKey, _ []*Group, p *keyRoutePool, _ *SmartRouteRequest) {
			p.failure[11] = ErrSchedulerCacheNotReady
		}, 22, nil},
		{"infrastructure error stops selection", func(_ *SmartKeyRouter, _ *APIKey, _ []*Group, p *keyRoutePool, _ *SmartRouteRequest) {
			p.failure[11] = context.DeadlineExceeded
		}, 0, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, k, g, p := keyRouteFixture()
			q := routeQuestion()
			tc.change(r, k, g, p, &q)
			got, err := r.Select(t.Context(), k, g, q)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
				require.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, *got.GroupID)
		})
	}
}

func TestSmartKeyPreviousOwnerAndCancellation(t *testing.T) {
	r, k, gs, p := keyRouteFixture()
	ctx := t.Context()
	state := r.openai.getOpenAIWSStateStore()
	q := routeQuestion()
	q.PreviousResponseID = "resp_owned"
	require.NoError(t, state.BindResponseAccount(ctx, 22, q.PreviousResponseID, 122, time.Hour))
	require.NoError(t, state.BindHTTPResponseOwner(ctx, 22, q.PreviousResponseID, k.UserID, k.ID, time.Hour))
	got, err := r.Select(ctx, k, gs, q)
	require.NoError(t, err)
	require.Equal(t, int64(22), *got.GroupID)
	k.ID++
	_, err = r.Select(ctx, k, gs, q)
	require.ErrorIs(t, err, ErrSmartRouteState)
	k.ID--
	delete(p.accounts, 22)
	_, err = r.Select(ctx, k, gs, q)
	require.ErrorIs(t, err, ErrSmartRouteState)
	child, cancel := context.WithCancel(ctx)
	cancel()
	_, err = r.Select(child, k, gs, q)
	require.ErrorIs(t, err, context.Canceled)
}

func TestSmartKeySharedSnapshotRace(t *testing.T) {
	r, k, gs, _ := keyRouteFixture()
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q := routeQuestion()
			q.Session = fmt.Sprint(i % 2)
			got, err := r.Select(t.Context(), k, gs, q)
			if err != nil || got == nil || got.GroupID == nil {
				t.Error(errors.New("missing candidate"))
				return
			}
			r.Observe(t.Context(), got, q, true)
		}()
	}
	wg.Wait()
	require.Equal(t, int64(11), *k.GroupID)
	require.Equal(t, []int64{11, 22}, k.RouteGroupIDs)
}

func TestSmartKeyImagesRespectGroupConsentAndPrices(t *testing.T) {
	r, key, groups, pool := keyRouteFixture()
	req := SmartRouteRequest{Endpoint: CompositeRouteEndpointImages, Model: DefaultOpenAIImagesModel(), Image: true}
	for _, g := range groups {
		pool.accounts[g.ID][0].Credentials = map[string]any{"model_mapping": map[string]any{req.Model: req.Model}}
	}
	ctx := t.Context()
	_, err := r.Select(ctx, key, groups, req)
	require.ErrorIs(t, err, ErrSmartRouteModel)
	groups[1].AllowImageGeneration = true
	chosen, err := r.Select(ctx, key, groups, req)
	require.NoError(t, err)
	require.Equal(t, int64(22), *chosen.GroupID)
	groups[0].AllowImageGeneration = true
	groups[0].ImageRateIndependent = true
	groups[0].ImageRateMultiplier = 4
	chosen, err = r.Select(ctx, key, groups, req)
	require.NoError(t, err)
	require.Equal(t, int64(22), *chosen.GroupID)
	groups[0].ImageRateIndependent = false
	chosen, err = r.Select(ctx, key, groups, req)
	require.NoError(t, err)
	require.Equal(t, int64(11), *chosen.GroupID)
}

func TestSmartKeyStoredHandleCannotFallBackToPrimary(t *testing.T) {
	r, key, groups, _ := keyRouteFixture()
	req := routeQuestion()
	req.Pinned = true
	ctx := t.Context()
	_, err := r.Select(ctx, key, groups, req)
	require.ErrorIs(t, err, ErrSmartRouteState)
	backup, err := key.ForSmartRoute(groups[1])
	require.NoError(t, err)
	require.Equal(t, *key.GroupID, backup.SmartRoutePrimaryID)
	require.Zero(t, key.SmartRoutePrimaryID)
	r.Observe(ctx, backup, req, true)
	chosen, err := r.Select(ctx, key, groups, req)
	require.NoError(t, err)
	require.Equal(t, int64(22), *chosen.GroupID)
	groups[1].IsExclusive = true
	_, err = r.Select(ctx, key, groups, req)
	require.ErrorIs(t, err, ErrSmartRouteState)
}

func TestSmartKeyAvailabilityDoesNotAcquireGroupSlots(t *testing.T) {
	r, key, groups, _ := keyRouteFixture()
	// No concurrency service is installed. The route check must use the
	// scheduling predicates only, including a busy but otherwise eligible pool.
	req := routeQuestion()
	req.Session = ""
	ctx := t.Context()
	got, err := r.Select(ctx, key, groups, req)
	require.NoError(t, err)
	require.Equal(t, int64(11), *got.GroupID)
	r.Observe(ctx, got, req, true)
	require.Empty(t, r.cache.(*keyRouteCache).values)
}

// The existing per-account breaker can trip earlier than group health does.
// A fresh request must be able to find a healthy group in that interval.
func TestSmartKeySkipsModelRuntimeBlock(t *testing.T) {
	r, key, groups, pool := keyRouteFixture()
	ctx := t.Context()
	q := routeQuestion()
	primary := &pool.accounts[11][0]
	for range 2 {
		r.openai.recordOpenAIAccountModelTransientFailure(primary, q.Model, time.Now())
	}
	require.True(t, r.openai.isOpenAIAccountRequestRuntimeBlocked(primary, q.Model))
	selected, err := r.Select(ctx, key, groups, q)
	require.NoError(t, err)
	require.Equal(t, int64(22), *selected.GroupID)
	r.openai.clearOpenAIAccountModelTransientState(primary.ID, q.Model)
	selected, err = r.Select(ctx, key, groups, q)
	require.NoError(t, err)
	require.Equal(t, int64(11), *selected.GroupID)
}

func TestSmartKeyRateBelongsToOneOwnerAndTurn(t *testing.T) {
	r, key, groups, _ := keyRouteFixture()
	ctx := t.Context()
	require.NoError(t, groups[0].FreezeSmartRouteRate(key.UserID, 0.9))
	require.NoError(t, groups[1].FreezeSmartRouteRate(key.UserID, 0.25))
	selected, err := r.Select(ctx, key, groups, routeQuestion())
	require.NoError(t, err)
	require.Equal(t, int64(22), *selected.GroupID)
	// Simulate an old warm cache and a price change before asynchronous usage.
	cached := func(context.Context, int64, int64, float64) float64 { return 0.85 }
	payment := inflightEstimateDeps{userGroupRate: cached}
	text, image := payment.rates(ctx, selected, time.Now())
	require.Equal(t, 0.25, text)
	require.Equal(t, 0.25, image)
	require.Equal(t, 0.85, groupRateForRequest(ctx, key.UserID+1, 22, selected.Group, cached))
	require.Equal(t, 0.85, groupRateForRequest(ctx, key.UserID, 11, selected.Group, cached))
	other := *selected.Group
	require.NoError(t, other.FreezeSmartRouteRate(key.UserID, 0))
	require.Zero(t, groupRateForRequest(ctx, key.UserID, 22, &other, cached))
	text, _, _ = r.gateway.recordUsageMultipliers(ctx, selected, selected.User, time.Now())
	require.Equal(t, 0.25, text)
	require.Equal(t, 2.0, selected.Group.RateMultiplier)
	require.ErrorIs(t, other.FreezeSmartRouteRate(key.UserID, -1), ErrGroupNotAllowed)
}
