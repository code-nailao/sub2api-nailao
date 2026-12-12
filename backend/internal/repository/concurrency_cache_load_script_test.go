package repository

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func newConcurrencyScriptTestCache(t *testing.T) (*concurrencyCache, int64) {
	t.Helper()
	server := miniredis.RunT(t)
	now := time.Now().Unix()
	server.SetTime(time.Unix(now, 0))
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	cache, ok := NewConcurrencyCache(client, 3, 360).(*concurrencyCache)
	require.True(t, ok)
	return cache, now
}

func TestConcurrencyReleaseKeepsOrdinaryAndWaitingTTL(t *testing.T) {
	ctx := context.Background()
	cache, now := newConcurrencyScriptTestCache(t)
	client := cache.rdb
	const id = 121
	member := strconv.Itoa(id)
	key := accountSlotKey(id)
	require.NoError(t, client.ZAdd(ctx, key,
		redis.Z{Score: float64(now - int64(cache.slotTTLSeconds)), Member: "expired"},
		redis.Z{Score: float64(now), Member: "released"},
		redis.Z{Score: float64(now), Member: "other"}).Err())
	require.NoError(t, client.Expire(ctx, key, 90*time.Second).Err())
	require.NoError(t, client.Set(ctx, accountWaitKey(id), "+02", 10*time.Second).Err())
	require.NoError(t, client.ZAdd(ctx, liveAccountSlotKey(id), redis.Z{Score: float64(now), Member: "live"}).Err())

	require.NoError(t, cache.ReleaseAccountSlot(ctx, id, "released"))
	require.Equal(t, []string{"other"}, client.ZRange(ctx, key, 0, -1).Val())
	require.Equal(t, 90*time.Second, client.TTL(ctx, key).Val())
	require.Equal(t, 10*time.Second, client.TTL(ctx, accountWaitKey(id)).Val())
	require.Equal(t, float64(now+int64(cache.waitQueueTTLSeconds)), client.ZScore(ctx, accountActiveIndexKey, member).Val())

	require.NoError(t, cache.ReleaseAccountSlot(ctx, id, "other"))
	require.Equal(t, float64(now+int64(cache.waitQueueTTLSeconds)), client.ZScore(ctx, accountActiveIndexKey, member).Val())
	require.NoError(t, client.Set(ctx, accountWaitKey(id), "9223372036854775808", 10*time.Second).Err())
	require.NoError(t, cache.ReleaseAccountSlot(ctx, id, "other"), "release remains idempotent")
	require.ErrorIs(t, client.ZScore(ctx, accountActiveIndexKey, member).Err(), redis.Nil)
	require.Equal(t, []string{"live"}, client.ZRange(ctx, liveAccountSlotKey(id), 0, -1).Val())
}

func TestConcurrencyReleaseIndexErrorsAreBestEffort(t *testing.T) {
	ctx := context.Background()
	cache, now := newConcurrencyScriptTestCache(t)
	client := cache.rdb
	const id = 130
	key := userSlotKey(id)
	require.NoError(t, client.Set(ctx, userActiveIndexKey, "invalid index type", 0).Err())
	require.NoError(t, client.ZAdd(ctx, key, redis.Z{Score: float64(now), Member: "first"}).Err())
	require.NoError(t, cache.ReleaseUserSlot(ctx, id, "first"))
	require.Zero(t, client.ZCard(ctx, key).Val())

	require.NoError(t, client.ZAdd(ctx, waitQueueKey(id), redis.Z{Score: 1, Member: "invalid wait type"}).Err())
	require.NoError(t, client.ZAdd(ctx, key, redis.Z{Score: float64(now), Member: "second"}).Err())
	require.NoError(t, cache.ReleaseUserSlot(ctx, id, "second"))
	require.Zero(t, client.ZCard(ctx, key).Val())

	require.NoError(t, client.Set(ctx, key, "invalid slot type", 0).Err())
	require.ErrorContains(t, cache.ReleaseUserSlot(ctx, id, "third"), "WRONGTYPE")
}

func TestConcurrencyLoadBatchPreservesCountsWaitAndDuplicateLimit(t *testing.T) {
	ctx := context.Background()
	cache, now := newConcurrencyScriptTestCache(t)
	client := cache.rdb
	const liveID, negativeID, invalidID = 141, 142, 143
	require.NoError(t, client.ZAdd(ctx, accountSlotKey(liveID),
		redis.Z{Score: float64(now - int64(cache.slotTTLSeconds)), Member: "expired"},
		redis.Z{Score: float64(now), Member: "current"}).Err())
	require.NoError(t, client.ZAdd(ctx, liveAccountSlotKey(liveID),
		redis.Z{Score: float64(now - liveLeaseTTLSeconds), Member: "expired"},
		redis.Z{Score: float64(now), Member: "current"}).Err())
	require.NoError(t, client.Set(ctx, accountWaitKey(liveID), "+02", 0).Err())
	require.NoError(t, client.Set(ctx, accountWaitKey(negativeID), "-1", 0).Err())
	require.NoError(t, client.Set(ctx, accountWaitKey(invalidID), "1.5", 0).Err())

	items := []service.AccountWithConcurrency{
		{ID: liveID, MaxConcurrency: 2},
		{ID: negativeID, MaxConcurrency: 2},
		{ID: invalidID, MaxConcurrency: 0},
		{ID: liveID, MaxConcurrency: 5},
	}
	want := map[int64]*service.AccountLoadInfo{
		liveID:     {AccountID: liveID, CurrentConcurrency: 2, WaitingCount: 2, LoadRate: 80},
		negativeID: {AccountID: negativeID, WaitingCount: -1, LoadRate: -50},
		invalidID:  {AccountID: invalidID},
	}
	loads, err := cache.GetAccountsLoadBatch(ctx, items)
	require.NoError(t, err)
	require.Equal(t, want, loads)
	require.Equal(t, []string{"current"}, client.ZRange(ctx, accountSlotKey(liveID), 0, -1).Val())
	require.Equal(t, []string{"current"}, client.ZRange(ctx, liveAccountSlotKey(liveID), 0, -1).Val())

	for len(items) <= concurrencyLoadScriptMaxEntries {
		items = append(items, service.AccountWithConcurrency{ID: liveID, MaxConcurrency: 5})
	}
	loads, err = cache.GetAccountsLoadBatch(ctx, items)
	require.NoError(t, err)
	require.Equal(t, want, loads)

	require.NoError(t, client.ZAdd(ctx, liveUserSlotKey(liveID), redis.Z{Score: float64(now), Member: "live"}).Err())
	require.NoError(t, client.Set(ctx, waitQueueKey(liveID), "1", 0).Err())
	users, err := cache.GetUsersLoadBatch(ctx, []service.UserWithConcurrency{
		{ID: liveID, MaxConcurrency: 8}, {ID: negativeID, MaxConcurrency: 1},
	})
	require.NoError(t, err)
	require.Equal(t, map[int64]*service.UserLoadInfo{
		liveID:     {UserID: liveID, CurrentConcurrency: 1, WaitingCount: 1, LoadRate: 25},
		negativeID: {UserID: negativeID},
	}, users)
}

func TestConcurrencyLoadScriptFallbackPreservesPipelineErrors(t *testing.T) {
	ctx := context.Background()
	cache, _ := newConcurrencyScriptTestCache(t)
	const emptyID, invalidID = 151, 152
	require.NoError(t, cache.rdb.Set(ctx, accountSlotKey(invalidID), "invalid slot type", 0).Err())
	loads, err := cache.GetAccountsLoadBatch(ctx, []service.AccountWithConcurrency{{ID: invalidID}})
	require.ErrorContains(t, err, "pipeline exec")
	require.ErrorContains(t, err, "WRONGTYPE")
	require.Nil(t, loads)

	loads, err = cache.GetAccountsLoadBatch(ctx, []service.AccountWithConcurrency{{ID: emptyID}, {ID: invalidID}})
	require.NoError(t, err, "the existing pipeline tolerates a missing wait counter as its first error")
	require.Equal(t, map[int64]*service.AccountLoadInfo{
		emptyID:   {AccountID: emptyID},
		invalidID: {AccountID: invalidID},
	}, loads)
}
