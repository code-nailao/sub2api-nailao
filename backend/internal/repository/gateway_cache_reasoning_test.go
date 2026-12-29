package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestGatewayCacheReasoningContent(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	cache := NewGatewayCache(client)
	ctx := context.Background()

	// 未命中返回哨兵错误，区别于真实读取失败。
	_, err := cache.GetReasoningContent(ctx, "item_missing")
	require.ErrorIs(t, err, service.ErrReasoningContentNotFound)

	// 写入后可读回。
	require.NoError(t, cache.SetReasoningContent(ctx, "item_abc", "think hard", time.Minute))
	got, err := cache.GetReasoningContent(ctx, "item_abc")
	require.NoError(t, err)
	require.Equal(t, "think hard", got)

	// Default writes and history refreshes use a rolling twelve-hour expiry.
	const window = 12 * time.Hour
	key := reasoningContentPrefix + "item_ttl"
	require.NoError(t, cache.SetReasoningContent(ctx, "item_ttl", "first", 0))
	require.Equal(t, window, mr.TTL(key))
	require.Equal(t, time.Minute, mr.TTL(reasoningContentPrefix+"item_abc"))
	mr.FastForward(11 * time.Hour)
	require.NoError(t, cache.SetReasoningContent(ctx, "item_ttl", "new", -1))
	require.Equal(t, window, mr.TTL(key))
	mr.FastForward(window - time.Second)
	got, err = cache.GetReasoningContent(ctx, "item_ttl")
	require.NoError(t, err)
	require.Equal(t, "new", got)
	mr.FastForward(time.Second)
	_, err = cache.GetReasoningContent(ctx, "item_ttl")
	require.ErrorIs(t, err, service.ErrReasoningContentNotFound)

	// 空 itemID / 空 content 是 no-op（无可缓存内容不算错误）。
	require.NoError(t, cache.SetReasoningContent(ctx, "", "x", time.Minute))
	require.NoError(t, cache.SetReasoningContent(ctx, "item_empty", "", time.Minute))
	_, err = cache.GetReasoningContent(ctx, "item_empty")
	require.ErrorIs(t, err, service.ErrReasoningContentNotFound)
}
