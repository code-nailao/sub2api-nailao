package repository

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestAuthCacheRevisionConditionalWrite(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer func() { require.NoError(t, client.Close()) }()
	writer, peer := &apiKeyCache{rdb: client}, &apiKeyCache{rdb: client}
	a, b := "aaaa"+strings.Repeat("1", 60), "aaaa"+strings.Repeat("2", 60)
	require.Equal(t, authRevisionKey(a), authRevisionKey(b))
	_, before, err := writer.ReadAuthCache(ctx, a, true)
	require.NoError(t, err)
	require.Empty(t, server.Keys(), "reading arbitrary credentials must not create Redis state")
	put := func(key, rev string, id int64, want bool) {
		t.Helper()
		v := &service.APIKeyAuthCacheEntry{Snapshot: &service.APIKeyAuthSnapshot{UserID: id, GroupID: &id}}
		ok, err := writer.StoreAuthCacheIfCurrent(ctx, key, rev, v, time.Minute)
		require.NoError(t, err)
		require.Equal(t, want, ok)
	}
	put(b, before, 2, true)
	require.NoError(t, peer.DeleteAuthCache(ctx, a))
	_, after, err := peer.ReadAuthCache(ctx, a, true)
	require.NoError(t, err)
	require.NotEqual(t, before, after)
	put(a, after, 1, true)
	put(a, before, 3, false)
	for key, id := range map[string]int64{a: 1, b: 2} {
		entry, _, err := peer.ReadAuthCache(ctx, key, true)
		require.NoError(t, err)
		require.NotNil(t, entry)
		require.Equal(t, id, entry.Snapshot.UserID)
		require.Equal(t, id, *entry.Snapshot.GroupID)
	}
	require.NoError(t, peer.DeleteAuthCache(ctx, a))
	put(a, after, 1, false)
	_, err = writer.GetAuthCache(ctx, a)
	require.ErrorIs(t, err, redis.Nil, "revoked snapshots must not be re-created")
	server.FastForward(2 * time.Minute)
	require.False(t, server.Exists(apiKeyAuthCacheKey(b)))
}
