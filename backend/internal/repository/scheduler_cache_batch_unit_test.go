//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestSchedulerCacheBatchReadPreservesVersionsAndOrder(t *testing.T) {
	ctx := context.Background()
	cache, _, recorder := newSchedulerCacheMemoUnit(t, defaultSchedulerSnapshotWriteChunkSize)
	clock := &memoTestClock{now: time.Now().UTC()}
	cache.now = clock.Now
	first := service.SchedulerBucket{GroupID: 87, Platform: service.PlatformOpenAI, Mode: service.SchedulerModeSingle}
	second := service.SchedulerBucket{GroupID: 87, Platform: service.PlatformAnthropic, Mode: service.SchedulerModeMixed}
	buckets := []service.SchedulerBucket{second, first}
	one := memoTestAccountOn(service.PlatformOpenAI, 1, "one")
	two := memoTestAccountOn(service.PlatformAntigravity, 2, "two")
	memoPublish(t, cache, first, one)
	memoPublish(t, cache, second, two)

	read := func() [][]service.Account {
		t.Helper()
		out, hit, err := cache.GetSnapshotValuesBatch(ctx, buckets)
		require.NoError(t, err)
		require.True(t, hit)
		require.Len(t, out, 2)
		require.Len(t, out[0], 1)
		require.Len(t, out[1], 1)
		require.Equal(t, two.ID, out[0][0].ID)
		require.Equal(t, one.ID, out[1][0].ID)
		return out
	}
	recorder.reset()
	out, hit, err := cache.GetSnapshotValuesBatch(ctx, buckets)
	require.NoError(t, err)
	require.False(t, hit)
	require.Nil(t, out)
	require.Empty(t, recorder.recorded(), "a cold bucket is loaded exactly once by the normal path")
	memoRead(t, cache, second)
	memoRead(t, cache, first)

	firstRead := read()
	firstRead[0][0].Name = "caller-only"
	recorder.reset()
	require.Equal(t, "two", read()[0][0].Name)
	require.Equal(t, []string{"mget " + schedulerBucketKey(schedulerReadyPrefix, second)}, recorder.recorded())

	usedAt := clock.Now().Truncate(time.Millisecond)
	require.NoError(t, cache.UpdateLastUsed(ctx, map[int64]time.Time{two.ID: usedAt}))
	recorder.reset()
	out, hit, err = cache.GetSnapshotValuesBatch(ctx, buckets)
	require.NoError(t, err)
	require.False(t, hit)
	require.Nil(t, out)
	require.Empty(t, recorder.recorded(), "an invalidated last_used cache must use its coalesced loader")
	updated := memoRead(t, cache, second)
	require.NotNil(t, updated[0].LastUsedAt)
	require.True(t, updated[0].LastUsedAt.Equal(usedAt))
	memoRead(t, cache, first)
	require.True(t, read()[0][0].LastUsedAt.Equal(usedAt))

	two.Name = "changed-on-mixed-platform"
	require.NoError(t, cache.SetAccount(ctx, &two))
	out, hit, err = cache.GetSnapshotValuesBatch(ctx, buckets)
	require.NoError(t, err)
	require.False(t, hit, "mixed bucket's Antigravity revision invalidates the batch")
	require.Nil(t, out)
	require.Equal(t, two.Name, memoRead(t, cache, second)[0].Name)
	require.Equal(t, two.Name, read()[0][0].Name)

	require.NoError(t, cache.RetireBucket(ctx, second))
	out, hit, err = cache.GetSnapshotValuesBatch(ctx, buckets)
	require.NoError(t, err)
	require.False(t, hit)
	require.Nil(t, out)
}

// A slow tag read must not make the cached account timestamps live longer
// than the ordinary per-bucket path allows.
func TestSchedulerCacheBatchReadDoesNotExtendFreshness(t *testing.T) {
	ctx := context.Background()
	cache, _, recorder := newSchedulerCacheMemoUnit(t, defaultSchedulerSnapshotWriteChunkSize)
	clock := &memoTestClock{now: time.Now().UTC()}
	cache.now = clock.Now
	first, second := memoTestBucket(88), memoTestBucket(89)
	memoPublish(t, cache, first, memoTestAccount(3, "three"))
	memoPublish(t, cache, second, memoTestAccount(4, "four"))
	memoRead(t, cache, first)
	memoRead(t, cache, second)
	cache.rdb.AddHook(advanceClockOnTagRead{clock: clock})

	recorder.reset()
	out, hit, err := cache.GetSnapshotValuesBatch(ctx, []service.SchedulerBucket{first, second})
	require.NoError(t, err)
	require.False(t, hit)
	require.Nil(t, out)
	require.Len(t, recorder.recorded(), 1)
}

type advanceClockOnTagRead struct{ clock *memoTestClock }

func (h advanceClockOnTagRead) DialHook(next redis.DialHook) redis.DialHook { return next }
func (h advanceClockOnTagRead) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (h advanceClockOnTagRead) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		err := next(ctx, cmd)
		if cmd.Name() == "mget" {
			h.clock.Advance(schedulerLastUsedCacheMaxAge)
		}
		return err
	}
}
