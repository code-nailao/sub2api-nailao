package service

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	hub "sources.local/modelhub"
)

type hubBillingRates struct {
	GroupRepository
	UserGroupRateRepository
	group Group
	rate  *float64
	err   error
}

func (r *hubBillingRates) GetByIDLite(_ context.Context, groupID int64) (*Group, error) {
	if groupID != r.group.ID {
		return nil, ErrGroupNotFound
	}
	return &r.group, nil
}

func (r *hubBillingRates) GetByUserAndGroup(_ context.Context, userID, groupID int64) (*float64, error) {
	if userID != 1 || groupID != r.group.ID {
		return nil, ErrHubConflict
	}
	return r.rate, r.err
}

func hubBillingFixture() HubTask {
	return HubTask{
		ID: "hub_fixture", UserID: 1, KeyID: 2, GroupID: 3, AccountID: 4, Fingerprint: HashUsageRequestPayload([]byte("fixture")),
		Model: "sample/model", Path: "/videos", Capability: hub.Video, State: "running", UpstreamID: "item",
		Rate: 1.25, AccountRate: 2, MaxCost: "1", Hold: 1.25, CreatedAt: time.Unix(123, 0).UTC(),
	}
}

func TestModelHubBillingQuote(t *testing.T) {
	x := hubBillingFixture()
	rates := &hubBillingRates{group: Group{
		ID: x.GroupID, Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard,
		RateMultiplier: 3, ImageRateIndependent: true, ImageRateMultiplier: 4, VideoRateIndependent: true, VideoRateMultiplier: 5,
		PeakRateEnabled: true, PeakStart: "00:00", PeakEnd: "23:59", PeakRateMultiplier: 7,
	}}
	k := &APIKey{ID: x.KeyID, UserID: x.UserID, GroupID: &x.GroupID, Group: &Group{RateMultiplier: 9}}
	a := &Account{ID: x.AccountID, Type: AccountTypeAPIKey, Platform: PlatformOpenAI}
	m := &ModelHub{keys: &APIKeyService{groupRepo: rates, userGroupRateRepo: rates}}

	require.NoError(t, m.quoteHub(t.Context(), &x, k, a))
	require.Equal(t, 3.0, x.Hold)
	require.Equal(t, 1.0, x.AccountRate)
	require.True(t, x.AccountDefault)
	personal, account := 1.25, 2.0
	rates.rate, a.RateMultiplier = &personal, &account
	require.NoError(t, m.quoteHub(t.Context(), &x, k, a))
	require.Equal(t, 1.25, x.Hold)
	require.False(t, x.AccountDefault)

	// Changing or disabling the group after submission cannot change a receipt.
	personal, account, rates.group.Status = 0, 0, "disabled"
	cmd, log, err := HubBilling(&x, HubReceipt{ID: "item", Status: "completed", Cost: "1"})
	require.NoError(t, err)
	require.Equal(t, 1.25, log.ActualCost)
	require.Equal(t, 2.0, cmd.AccountQuotaCost)
	require.Error(t, m.quoteHub(t.Context(), &x, k, a))
	rates.group.Status = StatusActive
	require.NoError(t, m.quoteHub(t.Context(), &x, k, a))
	require.Zero(t, x.Hold)
	require.Zero(t, x.AccountRate)

	rates.err = errors.New("rate unavailable")
	require.ErrorIs(t, m.quoteHub(t.Context(), &x, k, a), rates.err)
	rates.err = nil
	rates.group.SubscriptionType = SubscriptionTypeSubscription
	require.Error(t, m.quoteHub(t.Context(), &x, k, a))
}

func TestModelHubBillingOnceForEveryCapability(t *testing.T) {
	for capability, path := range map[string]string{
		hub.Image: "/images/generations", hub.Video: "/videos", hub.Text: "/chat/completions",
		hub.Speech: "/audio/speech", hub.Transcription: "/audio/transcriptions",
		hub.Embeddings: "/embeddings", hub.Rerank: "/rerank", hub.Decisions: "/decisions",
	} {
		t.Run(capability, func(t *testing.T) {
			x := hubBillingFixture()
			x.Capability, x.Path, x.Stream = capability, path, capability == hub.Text
			r := HubReceipt{ID: "item", Status: "completed", Cost: "0.0000625", Model: x.Model, InputTokens: 7, OutputTokens: 2, Outputs: 1}
			cmd, log, err := HubBilling(&x, r)
			require.NoError(t, err)
			require.Equal(t, "running", x.State)
			require.Equal(t, r.Cost, x.Cost)
			require.Equal(t, 0.00007813, x.Actual)
			require.Equal(t, x.Actual, cmd.APIKeyQuotaCost)
			require.Equal(t, x.Actual, cmd.APIKeyRateLimitCost)
			require.Equal(t, 0.000125, cmd.AccountQuotaCost)
			require.Zero(t, cmd.BalanceCost)
			require.Zero(t, cmd.SubscriptionCost)
			require.Nil(t, cmd.SubscriptionID)
			require.Equal(t, log.RequestID, cmd.RequestID)
			require.Equal(t, x.Fingerprint, cmd.RequestPayloadHash)
			require.NotEmpty(t, cmd.RequestFingerprint)
			require.Equal(t, x.Rate, log.RateMultiplier)
			require.Equal(t, 0.0000625, log.TotalCost)
			require.Equal(t, x.Actual, log.ActualCost)
			require.Equal(t, capability == hub.Image, log.ImageCount == 1)
			if capability == hub.Image {
				require.Equal(t, ImageBillingSize2K, *log.ImageSize)
				require.Equal(t, ImageSizeSourceDefault, *log.ImageSizeSource)
				require.Nil(t, log.ImageInputSize)
				require.Nil(t, log.ImageOutputSize)
				require.Equal(t, *log.ImageSize, cmd.Evidence.ImageSize)
			} else {
				require.Nil(t, log.ImageSize)
				require.Nil(t, log.ImageSizeSource)
			}
			require.Equal(t, capability == hub.Video, log.VideoCount == 1)
			require.Equal(t, x.Stream, log.RequestType == RequestTypeStream)
			require.Equal(t, "/v1"+path, *log.InboundEndpoint)
			require.Equal(t, log.InputTokens, cmd.InputTokens)
			require.Equal(t, log.OutputTokens, cmd.OutputTokens)
			require.NotEmpty(t, cmd.Evidence.JSON())
			require.Equal(t, r.ID, cmd.Evidence.UpstreamRequestID)
			require.Equal(t, x.CreatedAt, cmd.Evidence.PricingAt)
			require.Equal(t, log.ActualCost, cmd.Evidence.ActualCost)
			require.Equal(t, log.TotalCost, cmd.Evidence.TotalCost)
			retry, _, err := HubBilling(&x, r)
			require.NoError(t, err)
			require.Equal(t, cmd.RequestFingerprint, retry.RequestFingerprint)
		})
	}
}

func TestModelHubBillingPinnedCost(t *testing.T) {
	require.True(t, HubCostMatches("0.1000000", "0.1"))
	require.True(t, HubCostMatches("0", ""))
	require.True(t, HubCostMatches("", "0.001"))
	require.False(t, HubCostMatches("1", ""))
	require.False(t, HubCostMatches("1e90", "0"))
	require.False(t, HubCostMatches("", "1e90"))
	require.False(t, HubCostMatches("1", "1.00000000000000000000000000000001"))
	x := hubBillingFixture()
	x.Cost = "0.2"
	m := &ModelHub{ledger: &hubBillingLedger{}}
	require.Error(t, m.finish(t.Context(), &x, HubReceipt{}, true))
	require.Error(t, m.finish(t.Context(), &x, HubReceipt{ID: "item", Status: "completed", Cost: "0.1"}, false))
}

func TestModelHubBillingBoundaries(t *testing.T) {
	hold, err := HubHold("0.000000001", 1)
	require.NoError(t, err)
	require.Equal(t, 0.00000001, hold)
	for _, rate := range []float64{-1, math.Inf(1), math.NaN(), 1e9} {
		_, err := HubHold("1", rate)
		require.Error(t, err)
	}
	for _, ceiling := range []string{"", "0", "-1", "1e3", "NaN"} {
		_, err := HubHold(ceiling, 1)
		require.Error(t, err)
	}
	x := hubBillingFixture()
	r := HubReceipt{ID: "item", Status: "completed", Cost: "0"}
	for _, status := range []string{"completed", "failed", "cancelled", "expired"} {
		r.Status = status
		cmd, log, err := HubBilling(&x, r)
		require.NoError(t, err)
		require.Zero(t, log.ActualCost)
		require.Zero(t, cmd.AccountQuotaCost)
		require.Equal(t, status, x.Result)
	}
	x = hubBillingFixture()
	x.Rate, x.Hold = 0, 0
	r.Cost = "1"
	cmd, log, err := HubBilling(&x, r)
	require.NoError(t, err)
	require.Zero(t, log.ActualCost)
	require.Equal(t, 2.0, cmd.AccountQuotaCost)
	x.Cost = ""
	r.Cost = "1.00000000000000000000000000000001"
	_, _, err = HubBilling(&x, r)
	require.Error(t, err)
}

type hubBillingLedger struct {
	HubLedger
	prior string
	saved *HubTask
	err   error
	calls int
	cmd   *UsageBillingCommand
	log   *UsageLog
}

func (l *hubBillingLedger) HubFinish(ctx context.Context, x *HubTask, cmd *UsageBillingCommand, log *UsageLog, release bool) (bool, error) {
	l.calls++
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if l.err != nil || l.saved != nil {
		return false, l.err
	}
	stored := *x
	l.prior, l.cmd, l.log = x.State, cmd, log
	stored.State = "settled"
	if release {
		stored.State = "released"
	}
	l.saved = &stored
	return true, nil
}
func (l *hubBillingLedger) HubGet(context.Context, string) (*HubTask, error) {
	return l.saved, nil
}

func TestModelHubBillingInvalidNeverReachesLedger(t *testing.T) {
	ledger := &hubBillingLedger{}
	m := &ModelHub{ledger: ledger}
	x := hubBillingFixture()
	r := HubReceipt{ID: "item", Status: "completed", Cost: "1"}
	before := x
	for _, cost := range []string{"", "-1", " 0", "+0", "0.", ".1", "1e9", "0/1", "NaN", "Inf", "1.00000000000000000000000000000001", "0." + strings.Repeat("1", 33)} {
		r.Cost = cost
		require.Error(t, m.finish(t.Context(), &x, r, false), cost)
		require.Equal(t, before, x)
	}
	r.Cost = "1"
	for _, edit := range []func(*HubTask, *HubReceipt){
		func(x *HubTask, _ *HubReceipt) { x.AccountRate = math.NaN() },
		func(x *HubTask, _ *HubReceipt) { x.Hold++ },
		func(x *HubTask, _ *HubReceipt) { x.Rate = -1 },
		func(x *HubTask, _ *HubReceipt) { x.MaxCost = "" },
		func(_ *HubTask, r *HubReceipt) { r.ID = "" },
		func(_ *HubTask, r *HubReceipt) { r.ID = "other" },
		func(_ *HubTask, r *HubReceipt) { r.Model = "other" },
		func(_ *HubTask, r *HubReceipt) { r.Status = "running" },
		func(_ *HubTask, r *HubReceipt) { r.OutputTokens = -1 },
	} {
		y, got := x, r
		edit(&y, &got)
		require.Error(t, m.finish(t.Context(), &y, got, false))
	}
	require.Error(t, m.finish(t.Context(), &x, r, true))
	r.Status = "failed"
	require.Error(t, m.finish(t.Context(), &x, r, true))
	require.Zero(t, ledger.calls)
}

type hubBillingCache struct {
	BillingCache
	APIKeyRepository
	users, keys, auth []int64
}

func (c *hubBillingCache) InvalidateUserBalance(ctx context.Context, id int64) error {
	c.users = append(c.users, id)
	return ctx.Err()
}
func (c *hubBillingCache) InvalidateAPIKeyRateLimit(ctx context.Context, id int64) error {
	c.keys = append(c.keys, id)
	return ctx.Err()
}
func (c *hubBillingCache) ListKeysByUserID(ctx context.Context, id int64) ([]string, error) {
	c.auth = append(c.auth, id)
	return nil, ctx.Err()
}

func TestModelHubBillingCommitAndReplay(t *testing.T) {
	for _, release := range []bool{false, true} {
		x := hubBillingFixture()
		first := x
		r := HubReceipt{ID: "item", Status: "failed", Cost: "0.125"}
		if release {
			r.Cost = ""
			x.Reason = "confirmed"
		}
		ledger := &hubBillingLedger{err: ErrHubConflict}
		cache := &hubBillingCache{}
		m := &ModelHub{ledger: ledger, cache: &BillingCacheService{cache: cache}, keys: &APIKeyService{apiKeyRepo: cache},
			gateway: &OpenAIGatewayService{deferredService: &DeferredService{}}}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		m.afterHubReserve(ctx, &x)
		before := x
		require.ErrorIs(t, m.finish(ctx, &x, r, release), ErrHubConflict)
		require.Equal(t, before, x)
		require.Len(t, cache.users, 1)
		ledger.err = nil
		require.NoError(t, m.finish(ctx, &x, r, release))
		require.Equal(t, before.State, ledger.prior)
		_, used := m.gateway.deferredService.lastUsedUpdates.Load(x.AccountID)
		require.Equal(t, !release, used)
		if release {
			require.Nil(t, ledger.cmd)
			require.Nil(t, ledger.log)
			require.Equal(t, "released", x.State)
			require.Equal(t, "confirmed", x.Reason)
		} else {
			require.NotNil(t, ledger.cmd)
			require.NotNil(t, ledger.log)
			require.Equal(t, "settled", x.State)
			require.Equal(t, 0.15625, x.Actual)
		}
		require.NoError(t, m.finish(ctx, &first, r, release))
		require.Equal(t, x, first)
		require.Equal(t, []int64{x.UserID, x.UserID}, cache.users)
		require.Equal(t, cache.users, cache.auth)
		require.Equal(t, []int64{x.KeyID, x.KeyID}, cache.keys)
	}
}
