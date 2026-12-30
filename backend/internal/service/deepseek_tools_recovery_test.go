//go:build unit

package service

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/processrole"
	"github.com/stretchr/testify/require"
)

type deepSeekRecoveryStub struct {
	UsageBillingRepository
	list   func(context.Context, DeepSeekUsageRecoveryQuery) ([]DeepSeekUsageCursor, error)
	settle func(context.Context, string, int64) (*DeepSeekUsageSettlement, error)
}

func (s *deepSeekRecoveryStub) ListDeepSeekUsageRecoveryPage(ctx context.Context, q DeepSeekUsageRecoveryQuery) ([]DeepSeekUsageCursor, error) {
	return s.list(ctx, q)
}

func (s *deepSeekRecoveryStub) SettleDeepSeekUsage(ctx context.Context, id string, key int64) (*DeepSeekUsageSettlement, error) {
	return s.settle(ctx, id, key)
}

func deepSeekRecoveryRows(id string, offset, count int) []DeepSeekUsageCursor {
	rows := make([]DeepSeekUsageCursor, count)
	for i := range rows {
		rows[i] = DeepSeekUsageCursor{
			DeepSeekUsageIdentity: DeepSeekUsageIdentity{RequestID: id, APIKeyID: int64(offset + i + 1)},
			DueAt:                 time.Unix(1, 0), Through: time.Unix(2, 0),
		}
	}
	return rows
}

func TestDeepSeekUsageRecoveryIndependentPages(t *testing.T) {
	// Every tick brings in a full page of placeholders. A full page of
	// broken bills and a failed read must not hide the healthy suffix.
	tick, placeholders, attempts := 0, 0, 0
	var checkpoints []int64
	broken := deepSeekRecoveryRows("broken", 0, deepSeekCheckpointPageSize)
	w := &DeepSeekUsageRecovery{repo: &deepSeekRecoveryStub{
		list: func(_ context.Context, q DeepSeekUsageRecoveryQuery) ([]DeepSeekUsageCursor, error) {
			if q.Placeholders {
				require.Equal(t, deepSeekPlaceholderPageSize, q.Limit)
				if tick == 0 {
					require.Nil(t, q.After)
				} else {
					require.Equal(t, "empty", q.After.RequestID)
					require.EqualValues(t, placeholders, q.After.APIKeyID)
				}
				return deepSeekRecoveryRows("empty", placeholders, q.Limit), nil
			}
			require.Equal(t, deepSeekCheckpointPageSize, q.Limit)
			switch tick {
			case 0, 3:
				require.Nil(t, q.After)
				return broken, nil
			case 1:
				require.Equal(t, &broken[len(broken)-1], q.After)
				return nil, context.DeadlineExceeded
			default:
				require.Equal(t, &broken[len(broken)-1], q.After)
				return deepSeekRecoveryRows("confirmed", len(broken), 2), nil
			}
		},
		settle: func(_ context.Context, id string, key int64) (*DeepSeekUsageSettlement, error) {
			switch id {
			case "broken":
				attempts++
				return nil, ErrUsageBillingRequestConflict
			case "empty":
				placeholders++
			default:
				checkpoints = append(checkpoints, key)
			}
			return nil, nil
		},
	}}
	for tick = 0; tick < 4; tick++ {
		w.runOnce(t.Context())
		require.Equal(t, (tick+1)*deepSeekPlaceholderPageSize, placeholders)
	}
	require.Equal(t, 2*len(broken), attempts, "failed rows must be revisited on wrap")
	require.Equal(t, []int64{int64(len(broken) + 1), int64(len(broken) + 2)}, checkpoints)
}

func TestDeepSeekUsageRecoveryTimeoutResumesAtFirstUnattemptedRow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rows := deepSeekRecoveryRows("checkpoint", 0, 7)
		var tried []int64
		var empty int
		w := &DeepSeekUsageRecovery{repo: &deepSeekRecoveryStub{
			list: func(ctx context.Context, q DeepSeekUsageRecoveryQuery) ([]DeepSeekUsageCursor, error) {
				require.NoError(t, ctx.Err())
				if q.Placeholders {
					return deepSeekRecoveryRows("empty", 0, 1), nil
				}
				if q.After == nil {
					return rows, nil
				}
				require.Equal(t, &rows[4], q.After)
				return rows[5:], nil
			},
			settle: func(ctx context.Context, id string, key int64) (*DeepSeekUsageSettlement, error) {
				require.NoError(t, ctx.Err())
				if id == "empty" {
					empty++
					return nil, nil
				}
				tried = append(tried, key)
				if key <= 5 {
					start := time.Now()
					<-ctx.Done()
					require.Equal(t, deepSeekRecoveryItemTimeout, time.Since(start))
					return nil, ctx.Err()
				}
				return nil, nil
			},
		}}
		w.runOnce(t.Context())
		require.Equal(t, []int64{1, 2, 3, 4, 5}, tried)
		require.Equal(t, 1, empty)
		w.runOnce(t.Context())
		require.Equal(t, []int64{1, 2, 3, 4, 5, 6, 7}, tried)
		require.Nil(t, w.checkpoints)
		require.Equal(t, 2, empty)
	})
}

func TestDeepSeekUsageRecoveryEmptyTailWrapsOnce(t *testing.T) {
	var reads, attempts int
	last := deepSeekRecoveryRows("old", 0, 1)[0]
	w := &DeepSeekUsageRecovery{placeholders: &last, repo: &deepSeekRecoveryStub{
		list: func(_ context.Context, q DeepSeekUsageRecoveryQuery) ([]DeepSeekUsageCursor, error) {
			if !q.Placeholders {
				return nil, nil
			}
			reads++
			if reads == 1 {
				require.Equal(t, &last, q.After)
				return nil, nil
			}
			require.Nil(t, q.After)
			return deepSeekRecoveryRows("new", 0, 1), nil
		},
		settle: func(_ context.Context, id string, _ int64) (*DeepSeekUsageSettlement, error) {
			require.Equal(t, "new", id)
			attempts++
			return nil, nil
		},
	}}
	w.runOnce(t.Context())
	require.Equal(t, 2, reads)
	require.Equal(t, 1, attempts)
	require.Nil(t, w.placeholders)
}

func TestDeepSeekUsageRecoverySingleOwnerAndStop(t *testing.T) {
	sourcesServiceProcessRoles(t, func(t *testing.T, role processrole.Role) {
		synctest.Test(t, func(t *testing.T) {
			var reads, attempts atomic.Int32
			release, stopped := make(chan struct{}), make(chan struct{})
			repo := &deepSeekRecoveryStub{
				list: func(context.Context, DeepSeekUsageRecoveryQuery) ([]DeepSeekUsageCursor, error) {
					reads.Add(1)
					return deepSeekRecoveryRows("blocked", 0, 2), nil
				},
				settle: func(ctx context.Context, _ string, _ int64) (*DeepSeekUsageSettlement, error) {
					attempts.Add(1)
					<-ctx.Done()
					<-release
					return nil, ctx.Err()
				},
			}
			w := ProvideDeepSeekUsageRecovery(&OpenAIGatewayService{}, repo, nil)
			w.Start()
			synctest.Wait()
			if role == processrole.Serving {
				w.Stop()
				require.Zero(t, reads.Load())
				return
			}
			go func() { w.Stop(); close(stopped) }()
			synctest.Wait()
			select {
			case <-stopped:
				t.Fatal("Stop returned before the in-flight transaction finished")
			default:
			}
			close(release)
			<-stopped
			w.Start()
			time.Sleep(deepSeekRecoveryInterval)
			require.EqualValues(t, 1, reads.Load())
			require.EqualValues(t, 1, attempts.Load())
		})
	})
}
