//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"sources.local/mediaengine"
)

func TestSourcesMediaEngineUsesNativePricingPriority(t *testing.T) {
	for _, model := range []string{"gpt-image-2", "gemini-3-pro-image"} {
		for _, which := range []string{"channel", "group-image", "group-model"} {
			t.Run(model+"/"+which, func(t *testing.T) {
				gid := int64(74)
				price := .2
				groupPrice := .1
				modelPrice := .4
				g := newOpenAIRecordUsageServiceForTest(&openAIRecordUsageLogRepoStub{inserted: true}, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
				g.resolver = newOpenAIImageChannelPricingResolverForTest(t, gid, model, price)
				group := &Group{ID: gid, Platform: PlatformOpenAI, Hydrated: true, RateMultiplier: 2}
				want := price
				if which != "channel" {
					group.ImagePrice2K = &groupPrice
					want = groupPrice
				}
				if which == "group-model" {
					group.ModelPricing = []ChannelModelPricing{{Models: []string{model}, BillingMode: BillingModeImage, PerRequestPrice: &modelPrice}}
					want = modelPrice
				}
				key := &APIKey{ID: 2, UserID: 1, User: &User{ID: 1}, GroupID: &gid, Group: group}
				svc := &SourcesMediaEngine{gateway: g}
				ticket, err := svc.quote(context.Background(), key, &Account{ID: 713, Type: AccountTypeAPIKey, Platform: PlatformOpenAI}, &sourcesMediaEngineRequest{Model: model, Size: "2K", Quality: "high"}, "/v1/images/generations/async", "", "")
				require.NoError(t, err)
				require.InDelta(t, want*2, ticket.Amount, 1e-9)
				require.Equal(t, PlatformOpenAI, ticket.Platform)
				require.Zero(t, ticket.Billing.BalanceCost)
			})
		}
	}
}

func TestSourcesMediaEngineFreezesImageConditionPrice(t *testing.T) {
	const generate = "/v1/images/generations/async"
	const edit = "/v1/images/edits/async"
	base, high, large := 1.0, 2.0, 3.0
	for _, tc := range []struct {
		name, platform, endpoint, payload string
		want                              float64
	}{
		{"default", PlatformOpenAI, generate, `{"prompt":"test"}`, base},
		{"quality", PlatformOpenAI, edit, `{"prompt":"test","image":"ref","quality":"high","size":"2560x1440"}`, high},
		{"wide legacy tier", PlatformOpenAI, generate, `{"prompt":"test","quality":"high","size":"2752x1536"}`, large},
		{"resolution", PlatformOpenAI, generate, `{"prompt":"test","output_resolution":"4K"}`, large},
		{"other platform", PlatformGemini, generate, `{"model":"gemini-3-pro-image","prompt":"test","quality":"high"}`, base},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := parseSourcesMediaEngineRequest(tc.endpoint, "application/json", []byte(tc.payload))
			require.NoError(t, err)
			group := &Group{ID: 10, Platform: tc.platform, Hydrated: true, RateMultiplier: 1, ImageRateIndependent: true, ImageRateMultiplier: .5}
			key := &APIKey{ID: 2, UserID: 1, User: &User{ID: 1}, GroupID: &group.ID, Group: group}
			account := &Account{ID: 3, Type: AccountTypeAPIKey, Platform: tc.platform}
			resolver := newOpenAIImageChannelPricingResolverForTest(t, group.ID, r.Model, base)
			card := resolver.channelService.cache.Load().(*channelCache).pricingByGroupModel[channelModelKey{groupID: group.ID, model: r.Model}]
			card.Platform = tc.platform
			card.Intervals = []PricingInterval{
				{TierLabel: "quality=high", PerRequestPrice: &high},
				{TierLabel: "size>2560", PerRequestPrice: &large},
			}
			svc := &SourcesMediaEngine{gateway: &OpenAIGatewayService{resolver: resolver, billingService: resolver.billingService}}
			ticket, err := svc.quote(context.Background(), key, account, r, tc.endpoint, "", "")
			require.NoError(t, err)
			require.Equal(t, tc.want, ticket.Log.TotalCost)
			require.Nil(t, ticket.Log.ReasoningEffort)
			raw, err := json.Marshal(ticket)
			require.NoError(t, err)
			task := &mediaengine.Task{Ticket: raw, Owner: ticket.Owner, AccountID: account.ID, PayloadHash: r.Hash}
			card.Intervals = nil
			frozen, err := sourcesImageTicket(task)
			require.NoError(t, err)
			want := tc.want * group.ImageRateMultiplier
			require.Equal(t, want, sourcesImageHold(task, frozen, "hold").HoldAmount)
			require.Equal(t, want, sourcesImageHold(task, frozen, "capture").ActualAmount)
		})
	}
}

type sourcesQuotaCache struct{ fakeIncrCache }

func (c *sourcesQuotaCache) GetUserPlatformQuotaCache(context.Context, int64, string) (*UserPlatformQuotaCacheEntry, bool, error) {
	limit := 100.0
	return &UserPlatformQuotaCacheEntry{DailyLimitUSD: &limit}, true, nil
}
func TestSourcesHeldBalancePostEffectsUseNativeQuotaWithoutSecondDeduction(t *testing.T) {
	cache := &sourcesQuotaCache{}
	writes := make(chan cacheWriteTask, 4)
	cfg := &config.Config{RunMode: config.RunModeStandard}
	cfg.Billing.UserPlatformQuotaCacheTTLSeconds = 60
	cfg.Database.UserPlatformQuotaFlusherEnabled = true
	b := &BillingCacheService{cache: cache, cfg: cfg, cacheWriteChan: writes}
	p := &postUsageBillingParams{BalanceAlreadyReserved: true, Platform: PlatformOpenAI, User: &User{ID: 1}, Account: &Account{ID: 713}, Cost: &CostBreakdown{ActualCost: .3}}
	finalizePostUsageBilling(context.Background(), p, &billingDeps{billingCacheService: b, deferredService: &DeferredService{}, userPlatformQuotaRepo: &fakeQuotaRepo{}, cfg: cfg}, &UsageBillingApplyResult{Applied: true})
	require.Empty(t, writes, "durable hold already deducted spendable balance")
	require.Equal(t, []incrCall{{userID: 1, platform: PlatformOpenAI, cost: .3, ttl: time.Minute, markDirty: true}}, cache.calls)
}

func TestSourcesMediaEngineUsesAccountPoolSettings(t *testing.T) {
	gid := int64(70)
	key := &APIKey{ID: 2, UserID: 1, User: &User{ID: 1}, GroupID: &gid, Group: &Group{ID: gid, Platform: PlatformOpenAI, Hydrated: true, RateMultiplier: 1}}
	g := newOpenAIRecordUsageServiceForTest(&openAIRecordUsageLogRepoStub{inserted: true}, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	g.resolver = newOpenAIImageChannelPricingResolverForTest(t, gid, "gpt-image-2", 1)
	s := &SourcesMediaEngine{gateway: g}
	for _, tc := range []struct {
		enabled  bool
		limit    any
		codes    any
		want     int
		statuses []int
	}{
		{true, nil, nil, 3, []int{401, 403, 429}},
		{true, 15, []any{503, 429, 503}, 10, []int{429, 503}},
		{true, 0, []any{429}, 0, []int{429}},
		{false, 10, []any{503}, 0, nil},
	} {
		a := &Account{ID: 3, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Credentials: map[string]any{"pool_mode": tc.enabled, "pool_mode_retry_count": tc.limit, "pool_mode_retry_status_codes": tc.codes}}
		got, err := s.quote(t.Context(), key, a, &sourcesMediaEngineRequest{Model: "gpt-image-2", Size: "2K"}, "/v1/images/generations/async", "", "")
		require.NoError(t, err)
		require.Equal(t, tc.want, got.PoolRetryLimit)
		require.Equal(t, tc.statuses, got.PoolRetryStatuses)
	}
}
