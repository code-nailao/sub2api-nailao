//go:build unit

package repository

import (
	"context"
	"fmt"
	"io"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestUserRPMServerWindowAndLegacyKeys(t *testing.T) {
	ctx := context.Background()
	srv := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: srv.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	cache := NewUserRPMCache(client)
	// The Redis clock, including at the minute boundary, is authoritative.
	minute := time.Now().Unix()/60 + 5
	srv.SetTime(time.Unix(minute*60+59, 0))
	userKey := fmt.Sprintf("rpm:u:7:%d", minute)
	groupKey := fmt.Sprintf("rpm:ug:7:3:%d", minute)
	require.NoError(t, client.Set(ctx, userKey, 8, time.Second).Err())
	user, err := cache.IncrementUserRPM(ctx, 7)
	require.NoError(t, err)
	require.Equal(t, 9, user)
	require.Equal(t, 120*time.Second, srv.TTL(userKey))
	group, err := cache.IncrementUserGroupRPM(ctx, 7, 3)
	require.NoError(t, err)
	require.Equal(t, 1, group)
	require.Equal(t, 120*time.Second, srv.TTL(groupKey))
	require.ElementsMatch(t, []string{userKey, groupKey}, srv.Keys(), "no key under the application clock")
	srv.SetTime(time.Unix((minute+1)*60, 0))
	user, err = cache.GetUserRPM(ctx, 7)
	require.NoError(t, err)
	require.Zero(t, user)
	user, err = cache.IncrementUserRPM(ctx, 7)
	require.NoError(t, err)
	require.Equal(t, 1, user)
	require.Equal(t, "9", client.Get(ctx, userKey).Val())
	group, err = cache.GetUserGroupRPM(ctx, 7, 3)
	require.NoError(t, err)
	require.Zero(t, group)
}

func TestUserRPMCurrentWindow(t *testing.T) {
	ctx := context.Background()
	srv := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: srv.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	cache := NewUserRPMCache(client)
	now := time.Now()
	srv.SetTime(now)
	key := fmt.Sprintf("rpm:u:51:%d", now.Unix()/60)
	require.NoError(t, client.Set(ctx, key, "5", time.Second).Err())
	count, err := cache.IncrementUserRPM(ctx, 51)
	require.NoError(t, err)
	require.Equal(t, 6, count)
	require.Equal(t, 120*time.Second, srv.TTL(key))
	require.NoError(t, client.Set(ctx, key, "invalid", time.Second).Err())
	_, err = cache.IncrementUserRPM(ctx, 51)
	require.Error(t, err)
	require.Equal(t, "invalid", client.Get(ctx, key).Val())
	require.Equal(t, 120*time.Second, srv.TTL(key), "legacy INCR error still expires the corrupt counter")
}

func TestUserRPMPreservesInt64Counters(t *testing.T) {
	srv := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: srv.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	cache := NewUserRPMCache(client)
	now := time.Now()
	srv.SetTime(now)
	key := fmt.Sprintf("rpm:u:52:%d", now.Unix()/60)
	for _, seed := range []int64{1<<53 - 1, 1 << 53, 1<<53 + 2, -(1 << 53) - 2, math.MaxInt64 - 1} {
		t.Run(strconv.FormatInt(seed, 10), func(t *testing.T) {
			ctx := t.Context()
			require.NoError(t, client.Set(ctx, key, seed, time.Second).Err())
			count, err := cache.IncrementUserRPM(ctx, 52)
			require.NoError(t, err)
			require.Equal(t, int(seed+1), count)
			require.Equal(t, strconv.FormatInt(seed+1, 10), client.Get(ctx, key).Val())
			require.Equal(t, 120*time.Second, srv.TTL(key))
		})
	}
}

// Simulate the server executing the transaction and the reply getting lost.
// Returning the error is safe, retrying the increment would consume two slots.
type rpmLostReplyHook struct{}

func (rpmLostReplyHook) DialHook(next redis.DialHook) redis.DialHook          { return next }
func (rpmLostReplyHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook { return next }

func (rpmLostReplyHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		if err := next(ctx, cmds); err != nil {
			return err
		}
		return io.ErrUnexpectedEOF
	}
}

func TestUserRPMAmbiguousWriteDoesNotRetry(t *testing.T) {
	srv := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: srv.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, client.Ping(t.Context()).Err())
	client.AddHook(rpmLostReplyHook{})
	_, err := NewUserRPMCache(client).IncrementUserGroupRPM(t.Context(), 17, 8)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	keys := srv.Keys()
	require.Len(t, keys, 1)
	value, err := srv.Get(keys[0])
	require.NoError(t, err)
	require.Equal(t, "1", value)
}

func BenchmarkUserRPMIncrements(b *testing.B) {
	client := newBenchmarkRedisClient(b)
	b.Cleanup(func() { _ = client.Close() })
	cache := NewUserRPMCache(client)
	id := time.Now().UnixNano()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := cache.IncrementUserGroupRPM(b.Context(), id, 3); err != nil {
			b.Fatal(err)
		}
		if _, err := cache.IncrementUserRPM(b.Context(), id); err != nil {
			b.Fatal(err)
		}
	}
}
