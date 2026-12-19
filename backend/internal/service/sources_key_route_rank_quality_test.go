//go:build unit

package service

import (
	"context"
	"errors"
	"math"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSmartRouteRankSnapshot(t *testing.T) {
	a := smartRankRow(1, " m ", 10, 0.8, 0.2, 1000)
	b := smartRankRow(1, "M", 10, 1, 0.8, 1000)
	a.Platform, b.Platform = "a", "b"
	a.Metrics.CacheRateDenominator = 500
	slow := smartRankRow(1, "slow", 80, 0.4, 0.5, 100)
	tail := int64(60000)
	slow.Metrics.TTFT.P95Ms = &tail
	missing := smartRankRow(2, "m", 20, 1, -1, 100)
	missing.Metrics.TTFT.SampleCount = 19
	r := NewSmartRouteRanker(nil)
	r.quality = smartRouteSnapshot([]ChannelMonitorV2MatrixRow{
		a, b, slow, missing,
		smartRankRow(3, "m", 20, 1, 0, 0),
		smartRankRow(4, "m", 19, 0, 0, 1),
		smartRankRow(5, "m", 20, math.NaN(), 1, 1),
		smartRankRow(0, "m", 20, 0, 1, 1),
		{Metrics: ChannelMonitorV2Metric{RequestCount: 20}},
	})
	now := time.Now()
	r.expiresAt = now.Add(time.Minute)
	q := func(id int64, model string) smartRouteQuality {
		return r.qualityFor(smartRouteKey{groupID: id, model: smartRouteModel(model)}, now)
	}
	// Duplicate model rows use request counts for success and input volume for cache.
	require.InDelta(t, 0.30*0.9+0.12*0.3+0.08*0.8, q(1, "m").signal, 1e-9)
	require.Equal(t, 1.0, q(1, "m").penalty)
	require.InDelta(t, 0.30*0.4+0.12*0.5, q(1, "slow").signal, 1e-9)
	require.InDelta(t, math.Pow(0.4/0.75, 1.5), q(1, "slow").penalty, 1e-9)
	require.True(t, q(1, "slow").failing)
	require.InDelta(t, math.Pow(0.5/0.75, 1.5), q(1, "absent").penalty, 1e-9)
	require.False(t, q(1, "absent").failing)
	require.InDelta(t, 0.4, q(2, "m").signal, 1e-9, "missing cache and sparse latency are neutral")
	require.InDelta(t, 0.34, q(3, "m").signal, 1e-9, "measured zero cache is known")
	for _, id := range []int64{0, 4, 5, 6} {
		require.Equal(t, smartRouteQuality{signal: 0.25, penalty: 1}, q(id, "m"))
	}
}

func TestSmartRouteRankSnapshotBounded(t *testing.T) {
	rows := make([]ChannelMonitorV2MatrixRow, smartRouteQualityLimit+1)
	for i := range rows {
		rows[i] = smartRankRow(int64(i+1), "m", 20, 1, 1, 100)
	}
	require.Len(t, smartRouteSnapshot(rows), smartRouteQualityLimit)
}

// The real service performs its enabled check and redaction decisions. Only
// its repository is synthetic. Test reads follow synctest.Wait barriers.
type smartRankRepo struct {
	ChannelMonitorV2Repository
	enabled          bool
	configs, queries int
	filter           ChannelMonitorV2Filter
	grouping         ChannelMonitorV2GroupBy
	admin            bool
	timeout          time.Duration
	release          <-chan struct{}
	matrix           *ChannelMonitorV2Matrix
	err              error
}

func (r *smartRankRepo) GetConfig(context.Context) (*ChannelMonitorV2Config, error) {
	r.configs++
	return &ChannelMonitorV2Config{Enabled: r.enabled}, nil
}

func (r *smartRankRepo) GetMatrix(ctx context.Context, filter ChannelMonitorV2Filter, _ ChannelMonitorV2Config, grouping ChannelMonitorV2GroupBy, admin bool) (*ChannelMonitorV2Matrix, error) {
	r.queries++
	r.filter, r.grouping, r.admin = filter, grouping, admin
	if deadline, ok := ctx.Deadline(); ok {
		r.timeout = time.Until(deadline)
	}
	if r.release != nil {
		select {
		case <-r.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return r.matrix, r.err
}

func smartRankMonitorFixture() (*SmartRouteRanker, *smartRankRepo, []*Group) {
	repo := &smartRankRepo{enabled: true, matrix: &ChannelMonitorV2Matrix{Items: []ChannelMonitorV2MatrixRow{
		smartRankRow(1, "m", 20, 0, 0, 100),
		smartRankRow(2, "m", 20, 1, 1, 100),
	}}}
	return NewSmartRouteRanker(NewChannelMonitorV2Service(repo)), repo, []*Group{{ID: 1}, {ID: 2}}
}

func TestSmartRouteRankMatrixAsync(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, repo, groups := smartRankMonitorFixture()
		r.Rank(t.Context(), groups[:1], "m", nil, 0)
		synctest.Wait()
		require.Zero(t, repo.configs)
		release := make(chan struct{})
		repo.release = release
		ctx, cancel := context.WithCancel(t.Context())
		start := time.Now()
		require.Same(t, groups[0], r.Rank(ctx, groups, "m", nil, 0)[0])
		cancel()
		var wg sync.WaitGroup
		for range 32 {
			wg.Go(func() { r.Rank(t.Context(), groups, "other", nil, 0) })
		}
		wg.Wait()
		synctest.Wait()
		require.Equal(t, start, time.Now(), "ranking must not wait on the monitor")
		require.Equal(t, 1, repo.configs)
		require.Equal(t, 1, repo.queries)
		require.True(t, r.refreshing)
		require.True(t, repo.admin)
		require.Equal(t, ChannelMonitorV2GroupByPlatformGroupModel, repo.grouping)
		require.Equal(t, 5*time.Second, repo.timeout)
		require.Equal(t, 5*time.Minute, repo.filter.Bucket)
		require.Equal(t, time.Hour, repo.filter.End.Sub(repo.filter.Start))
		require.Equal(t, start.UTC().Truncate(5*time.Minute).Add(5*time.Minute), repo.filter.End)
		close(release)
		synctest.Wait()
		require.False(t, r.refreshing)
		require.Same(t, groups[1], r.Rank(t.Context(), groups, "m", nil, 1)[0])
		time.Sleep(2*time.Minute - time.Nanosecond)
		r.Rank(t.Context(), groups, "m", nil, 0)
		synctest.Wait()
		require.Equal(t, 1, repo.queries)
		time.Sleep(time.Nanosecond)
		repo.matrix = &ChannelMonitorV2Matrix{}
		r.Rank(t.Context(), groups, "m", nil, 0)
		synctest.Wait()
		require.Equal(t, 2, repo.queries)
		require.Same(t, groups[0], r.Rank(t.Context(), groups, "m", nil, 0)[0])
	})
}

func TestSmartRouteRankMatrixTimeoutAndDisabled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, repo, groups := smartRankMonitorFixture()
		rank := func() *Group {
			got := r.Rank(t.Context(), groups, "m", nil, 1)
			synctest.Wait()
			return got[0]
		}
		repo.release = make(chan struct{})
		require.Same(t, groups[0], rank())
		time.Sleep(5 * time.Second)
		synctest.Wait()
		require.False(t, r.refreshing)
		repo.release = nil
		time.Sleep(29 * time.Second)
		require.Same(t, groups[0], rank())
		require.Equal(t, 1, repo.queries)
		time.Sleep(time.Second)
		rank()
		require.Equal(t, 2, repo.queries)
		require.Same(t, groups[1], rank())
		repo.enabled = false
		time.Sleep(2 * time.Minute)
		rank()
		for range 32 {
			require.Same(t, groups[0], rank())
		}
		require.Equal(t, 3, repo.configs)
		require.Equal(t, 2, repo.queries)
		require.Empty(t, r.quality)
	})
}

func TestSmartRouteRankStaleQualityExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, repo, groups := smartRankMonitorFixture()
		rank := func() *Group {
			got := r.Rank(t.Context(), groups, "m", nil, 1)
			synctest.Wait()
			return got[0]
		}
		rank()
		require.Same(t, groups[1], rank())
		repo.err = errors.New("monitor unavailable")
		time.Sleep(2 * time.Minute)
		rank()
		require.Same(t, groups[1], rank())
		time.Sleep(3 * time.Minute)
		require.Same(t, groups[0], rank())
		require.Equal(t, 3, repo.queries)
	})
}

func TestSmartRouteRankInactiveMonitor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, repo, groups := smartRankMonitorFixture()
		refresh := func(enabled bool, mode string) {
			r.monitor.SetRuntimeReader(channelMonitorV2RuntimeStub{rt: ChannelMonitorRuntime{Enabled: enabled, Mode: mode}})
			time.Sleep(smartRouteRefresh)
			r.Rank(t.Context(), groups, "m", nil, 1)
			synctest.Wait()
		}
		refresh(true, ChannelMonitorModeV2)
		require.NotEmpty(t, r.quality)
		refresh(false, ChannelMonitorModeV2)
		require.Empty(t, r.quality)
		refresh(true, ChannelMonitorModeV1)
		require.Equal(t, 1, repo.configs)
		require.Equal(t, 1, repo.queries)
		repo.matrix.Coverage.DataThrough = time.Now().Add(-smartRouteMaxLag)
		refresh(true, ChannelMonitorModeV2)
		require.Equal(t, 2, repo.queries)
		require.Empty(t, r.quality, "a stalled aggregator must not keep old quality alive")
		repo.matrix.Coverage.DataThrough = time.Now()
		refresh(true, ChannelMonitorModeV2)
		require.NotEmpty(t, r.quality)
	})
}
