package repository

import (
	"context"
	"io"
	"testing"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type acquireSlotTestHook struct {
	commands          []string
	combinedRejection error
	loseReply         bool
}

func (*acquireSlotTestHook) DialHook(next redis.DialHook) redis.DialHook { return next }

func (*acquireSlotTestHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}

func (h *acquireSlotTestHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		name := cmd.Name()
		h.commands = append(h.commands, name)
		combined := (name == "eval" || name == "evalsha") && cmd.Args()[2] == 3
		if combined && h.combinedRejection != nil {
			return h.combinedRejection
		}
		err := next(ctx, cmd)
		if err == nil && combined && h.loseReply {
			h.loseReply = false
			return io.ErrUnexpectedEOF
		}
		return err
	}
}

func TestConcurrencyAcquireReusesOriginalPathOnExplicitRejection(t *testing.T) {
	ctx := t.Context()
	cache, now := newConcurrencyScriptTestCache(t)
	client := cache.rdb
	const id = 41
	require.NoError(t, acquireScript.Load(ctx, client).Err())
	hook := &acquireSlotTestHook{combinedRejection: redis.ErrCrossSlot}
	client.AddHook(hook)

	acquired, err := cache.AcquireUserSlot(ctx, id, 1, "req")
	require.NoError(t, err)
	require.True(t, acquired)
	require.Equal(t, []string{"evalsha", "evalsha", "zadd"}, hook.commands)
	require.Equal(t, float64(now+int64(cache.slotTTLSeconds)), client.ZScore(ctx, userActiveIndexKey, "41").Val())
}

func TestConcurrencyAcquireDoesNotFallbackAfterLostReply(t *testing.T) {
	ctx := t.Context()
	cache, _ := newConcurrencyScriptTestCache(t)
	client := cache.rdb
	require.NoError(t, acquireSlotWithIndex.Load(ctx, client).Err())
	// Simulate an ambiguous result after the script committed its writes.
	hook := &acquireSlotTestHook{loseReply: true}
	client.AddHook(hook)

	acquired, err := cache.AcquireAccountSlot(ctx, 43, 1, "lost-reply")
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.False(t, acquired)
	require.Equal(t, []string{"evalsha"}, hook.commands)
	require.Equal(t, []string{"lost-reply"}, client.ZRange(ctx, accountSlotKey(43), 0, -1).Val())
}
