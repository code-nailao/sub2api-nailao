package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
)

type walletChannelAccountRepo struct {
	AccountRepository
	rows []*Account
	ids  []int64
	err  error
}

func (r *walletChannelAccountRepo) GetByIDs(_ context.Context, ids []int64) ([]*Account, error) {
	r.ids = append([]int64(nil), ids...)
	return r.rows, r.err
}

type walletChannelUsageRepo struct {
	UsageLogRepository
	stats       map[int64]*usagestats.AccountStats
	ids         []int64
	windowStart time.Time
	err         error
}

func (r *walletChannelUsageRepo) GetAccountWindowStatsBatch(ctx context.Context, ids []int64, start time.Time) (map[int64]*usagestats.AccountStats, error) {
	r.ids = append([]int64(nil), ids...)
	r.windowStart = start
	if _, bounded := ctx.Deadline(); !bounded {
		return nil, errors.New("expected bounded usage query")
	}
	return r.stats, r.err
}

type walletChannelConcurrencyCache struct {
	ConcurrencyCache
	counts map[int64]int
	ids    []int64
	err    error
}

func (r *walletChannelConcurrencyCache) GetAccountConcurrencyBatch(ctx context.Context, ids []int64) (map[int64]int, error) {
	r.ids = append([]int64(nil), ids...)
	if _, bounded := ctx.Deadline(); !bounded {
		return nil, errors.New("expected bounded concurrency query")
	}
	return r.counts, r.err
}

func walletChannelAccount(id int64, concurrency int) *Account {
	return &Account{ID: id, Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Concurrency: concurrency,
		Credentials: map[string]any{"api_key": "fixture-key"}}
}

func TestWalletOverviewChannelMetricsOnlyQueryRequestedSupportedAccounts(t *testing.T) {
	previous := timezone.Name()
	require.NoError(t, timezone.Init("Asia/Shanghai"))
	t.Cleanup(func() { require.NoError(t, timezone.Init(previous)) })
	// UTC still shows the preceding day when the server's new day has started.
	now := time.Date(2030, 6, 1, 17, 10, 0, 0, time.UTC)
	accounts := &walletChannelAccountRepo{rows: []*Account{
		walletChannelAccount(2, 12), walletChannelAccount(9, 8), nil,
		{ID: 3, Type: AccountTypeOAuth}, walletChannelAccount(7, 25),
	}}
	stats := &walletChannelUsageRepo{stats: map[int64]*usagestats.AccountStats{
		7: {}, 2: {Requests: 4, Tokens: 50, Cost: 2, StandardCost: 3, UserCost: 1},
	}}
	cache := &walletChannelConcurrencyCache{counts: map[int64]int{2: 5, 7: 0}}
	svc := NewWalletOverviewService(accounts, nil, nil, stats, nil)
	data, err := svc.GetChannels(context.Background(), now, []int64{7, 3, 7, 2, 4}, true, NewConcurrencyService(cache))
	require.NoError(t, err)
	require.Equal(t, []int64{7, 3, 2, 4}, accounts.ids)
	require.Equal(t, []int64{7, 2}, cache.ids)
	require.Equal(t, cache.ids, stats.ids)
	midnight := time.Date(2030, 6, 1, 16, 0, 0, 0, time.UTC)
	require.True(t, midnight.Equal(stats.windowStart))
	require.True(t, midnight.Equal(data.WindowStart))
	require.Equal(t, now, data.WindowEnd)
	require.Equal(t, now, data.GeneratedAt)
	require.Equal(t, "Asia/Shanghai", data.Timezone)
	require.Equal(t, []WalletOverviewChannel{
		{AccountID: 7, Concurrency: 25, CurrentConcurrency: new(int(0)), Usage: &usagestats.AccountStats{}},
		{AccountID: 2, Concurrency: 12, CurrentConcurrency: new(int(5)), Usage: stats.stats[2]},
	}, data.Channels)
	require.False(t, data.ConcurrencyError)
}

func TestWalletOverviewChannelMetricsDistinguishUnavailableFromZero(t *testing.T) {
	accounts := &walletChannelAccountRepo{rows: []*Account{walletChannelAccount(1, 8), walletChannelAccount(2, 12)}}
	t.Run("partial usage and concurrency results", func(t *testing.T) {
		stats := &walletChannelUsageRepo{stats: map[int64]*usagestats.AccountStats{2: {}}}
		cache := &walletChannelConcurrencyCache{counts: map[int64]int{1: 0}}
		svc := NewWalletOverviewService(accounts, nil, nil, stats, nil)
		data, err := svc.GetChannels(context.Background(), time.Now(), []int64{1, 2}, true, NewConcurrencyService(cache))
		require.NoError(t, err)
		require.False(t, data.ConcurrencyError)
		require.Equal(t, []WalletOverviewChannel{
			{AccountID: 1, Concurrency: 8, CurrentConcurrency: new(int(0)), UsageError: true},
			{AccountID: 2, Concurrency: 12, Usage: &usagestats.AccountStats{}},
		}, data.Channels)
	})
	t.Run("failed concurrency preserves valid usage", func(t *testing.T) {
		stats := &walletChannelUsageRepo{stats: map[int64]*usagestats.AccountStats{1: {Requests: 2}}}
		cache := &walletChannelConcurrencyCache{err: errors.New("fixture cache failure"), counts: map[int64]int{1: 0}}
		svc := NewWalletOverviewService(accounts, nil, nil, stats, nil)
		data, err := svc.GetChannels(context.Background(), time.Now(), []int64{1}, true, NewConcurrencyService(cache))
		require.NoError(t, err)
		require.True(t, data.ConcurrencyError)
		require.Equal(t, []WalletOverviewChannel{{AccountID: 1, Concurrency: 8, Usage: &usagestats.AccountStats{Requests: 2}}}, data.Channels)
	})
	t.Run("failed usage preserves valid concurrency", func(t *testing.T) {
		stats := &walletChannelUsageRepo{err: errors.New("fixture query failure"), stats: map[int64]*usagestats.AccountStats{1: {}}}
		cache := &walletChannelConcurrencyCache{counts: map[int64]int{1: 5}}
		svc := NewWalletOverviewService(accounts, nil, nil, stats, nil)
		data, err := svc.GetChannels(context.Background(), time.Now(), []int64{1}, true, NewConcurrencyService(cache))
		require.NoError(t, err)
		require.False(t, data.ConcurrencyError)
		require.Equal(t, []WalletOverviewChannel{{AccountID: 1, Concurrency: 8, CurrentConcurrency: new(int(5)), UsageError: true}}, data.Channels)
	})
	t.Run("concurrency only skips usage and unavailable cache is not zero", func(t *testing.T) {
		stats := &walletChannelUsageRepo{stats: map[int64]*usagestats.AccountStats{1: {Requests: 2}}}
		svc := NewWalletOverviewService(accounts, nil, nil, stats, nil)
		data, err := svc.GetChannels(context.Background(), time.Now(), []int64{1}, false, NewConcurrencyService(nil))
		require.NoError(t, err)
		require.True(t, data.ConcurrencyError)
		require.Equal(t, []WalletOverviewChannel{{AccountID: 1, Concurrency: 8}}, data.Channels)
		require.Nil(t, stats.ids)
	})
}

func TestWalletOverviewChannelMetricsRejectInvalidAndRestrictedRequests(t *testing.T) {
	accounts := &walletChannelAccountRepo{}
	svc := NewWalletOverviewService(accounts, nil, nil, nil, nil)
	oversized := make([]int64, 101)
	for i := range oversized {
		oversized[i] = 1
	}
	for _, ids := range [][]int64{nil, {0}, {1, -1}, oversized} {
		_, err := svc.GetChannels(context.Background(), time.Now(), ids, true, nil)
		require.True(t, infraerrors.IsBadRequest(err))
	}
	ctx := adminaccess.WithPrincipal(context.Background(), &adminaccess.Principal{})
	_, err := svc.GetChannels(ctx, time.Now(), []int64{1}, true, nil)
	require.True(t, infraerrors.IsForbidden(err))
	require.Nil(t, accounts.ids)
}
