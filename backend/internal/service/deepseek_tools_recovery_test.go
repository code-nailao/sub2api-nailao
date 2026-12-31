//go:build unit

package service

import (
	"context"
	"errors"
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
	record func(context.Context, DeepSeekUsageCursor, error) (DeepSeekUsageDeferral, error)
}

func (s *deepSeekRecoveryStub) ListDeepSeekUsageRecoveryPage(ctx context.Context, q DeepSeekUsageRecoveryQuery) ([]DeepSeekUsageCursor, error) {
	return s.list(ctx, q)
}

func (s *deepSeekRecoveryStub) SettleDeepSeekUsage(ctx context.Context, id string, key int64) (*DeepSeekUsageSettlement, error) {
	return s.settle(ctx, id, key)
}

func (s *deepSeekRecoveryStub) RecordDeepSeekUsageFailure(ctx context.Context, item DeepSeekUsageCursor, cause error) (DeepSeekUsageDeferral, error) {
	if s.record == nil {
		return "", nil
	}
	return s.record(ctx, item, cause)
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
		record: func(context.Context, DeepSeekUsageCursor, error) (DeepSeekUsageDeferral, error) {
			// Even if deferral storage is down, advance past this page and
			// retry its unrecorded failures after the cursor wraps.
			return "", errors.New("tracking unavailable")
		},
	}}
	for tick = 0; tick < 4; tick++ {
		w.runOnce(t.Context())
		require.Equal(t, (tick+1)*deepSeekPlaceholderPageSize, placeholders)
	}
	require.Equal(t, 2*len(broken), attempts, "unrecorded failures must be revisited on wrap")
	require.Equal(t, []int64{int64(len(broken) + 1), int64(len(broken) + 2)}, checkpoints)
}

func TestDeepSeekUsageRecoveryTracksFailuresWithinPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var progress deepSeekRecoveryProgress
		var recorded []int64
		w := &DeepSeekUsageRecovery{repo: &deepSeekRecoveryStub{
			settle: func(ctx context.Context, _ string, key int64) (*DeepSeekUsageSettlement, error) {
				switch key {
				case 1:
					return nil, ErrUsageBillingRequestConflict
				case 2:
					<-ctx.Done()
					return nil, ctx.Err()
				case 3:
					return nil, errors.New("storage unavailable")
				case 4:
					return nil, context.Canceled
				default:
					return &DeepSeekUsageSettlement{}, nil
				}
			},
			record: func(ctx context.Context, item DeepSeekUsageCursor, cause error) (DeepSeekUsageDeferral, error) {
				require.NoError(t, ctx.Err())
				deadline, ok := ctx.Deadline()
				require.True(t, ok)
				require.LessOrEqual(t, time.Until(deadline), 250*time.Millisecond)
				require.Equal(t, 7, item.Revision)
				recorded = append(recorded, item.APIKeyID)
				switch item.APIKeyID {
				case 1:
					require.ErrorIs(t, cause, ErrUsageBillingRequestConflict)
					return DeepSeekUsageReview, nil
				case 2:
					require.ErrorIs(t, cause, context.DeadlineExceeded)
					return DeepSeekUsageRetry, nil
				default:
					<-ctx.Done()
					return "", ctx.Err()
				}
			},
		}}
		for _, item := range deepSeekRecoveryRows("checkpoint", 0, 5) {
			item.Revision = 7
			w.recoverOne(t.Context(), t.Context(), item, &progress)
		}
		require.Equal(t, []int64{1, 2, 3}, recorded)
		require.Equal(t, deepSeekRecoveryProgress{attempted: 5, settled: 1, review: 1, retry: 1, trackingFailed: 1}, progress)
	})
}

func TestDeepSeekUsageRecoveryHandoffDuringTracking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		started := make(chan struct{})
		finished := make(chan struct{})
		var progress deepSeekRecoveryProgress
		w := &DeepSeekUsageRecovery{repo: &deepSeekRecoveryStub{
			settle: func(context.Context, string, int64) (*DeepSeekUsageSettlement, error) {
				return nil, ErrUsageBillingRequestConflict
			},
			record: func(writeCtx context.Context, _ DeepSeekUsageCursor, _ error) (DeepSeekUsageDeferral, error) {
				close(started)
				<-writeCtx.Done()
				return "", writeCtx.Err()
			},
		}}
		go func() {
			defer close(finished)
			w.recoverOne(ctx, ctx, deepSeekRecoveryRows("pending", 0, 1)[0], &progress)
		}()
		<-started
		before := time.Now()
		stop()
		<-finished
		require.Equal(t, before, time.Now(), "handoff must cancel the write without waiting for its timer")
		require.Equal(t, deepSeekRecoveryProgress{attempted: 1}, progress)
	})
}

type deepSeekPostCommitCache struct {
	BillingCache
	*authCacheStub
	observe func(context.Context, string)
}

func (c *deepSeekPostCommitCache) DeleteAuthCache(ctx context.Context, _ string) error {
	c.observe(ctx, "auth")
	return nil
}

func (c *deepSeekPostCommitCache) InvalidateUserBalance(ctx context.Context, _ int64) error {
	c.observe(ctx, "balance")
	return nil
}

func (c *deepSeekPostCommitCache) InvalidateAPIKeyRateLimit(ctx context.Context, _ int64) error {
	c.observe(ctx, "key")
	return nil
}

func TestDeepSeekUsageRecoveryPostCommitBudget(t *testing.T) {
	for _, mode := range []string{"committed", "already_settled", "stop"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				owner, stop := context.WithCancel(t.Context())
				defer stop()
				applied := mode != "already_settled"
				var invalidations []string
				var settlements int
				cache := &deepSeekPostCommitCache{authCacheStub: &authCacheStub{}}
				cache.observe = func(ctx context.Context, kind string) {
					require.NoError(t, ctx.Err(), kind)
					deadline, ok := ctx.Deadline()
					require.True(t, ok)
					require.Equal(t, deepSeekPostCommitTimeout, time.Until(deadline))
					invalidations = append(invalidations, kind)
					if kind == "key" {
						switch mode {
						case "stop":
							stop()
							require.ErrorIs(t, ctx.Err(), context.Canceled)
						case "already_settled":
							<-ctx.Done()
							require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
						}
					}
				}
				billing := &BillingCacheService{cache: cache, cacheWriteChan: make(chan cacheWriteTask, 2)}
				w := &DeepSeekUsageRecovery{
					gateway: &OpenAIGatewayService{billingCacheService: billing, deferredService: &DeferredService{}},
					updater: &APIKeyService{cache: cache, apiKeyRepo: &authRepoStub{
						listKeysByUserID: func(ctx context.Context, _ int64) ([]string, error) {
							require.NoError(t, ctx.Err())
							return []string{"fixture"}, nil
						},
					}},
					repo: &deepSeekRecoveryStub{
						list: func(context.Context, DeepSeekUsageRecoveryQuery) ([]DeepSeekUsageCursor, error) {
							return deepSeekRecoveryRows("confirmed", 0, 2), nil
						},
						settle: func(ctx context.Context, id string, key int64) (*DeepSeekUsageSettlement, error) {
							settlements++
							// A committed result arrives as both settlement and page expire.
							<-ctx.Done()
							require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
							return &DeepSeekUsageSettlement{
								Command: &UsageBillingCommand{RequestID: id, APIKeyID: key, UserID: 1, AccountID: 2},
								Usage:   &UsageLog{ActualCost: 1},
								Result:  &UsageBillingApplyResult{Applied: applied, APIKeyQuotaExhausted: true},
							}, nil
						},
						record: func(context.Context, DeepSeekUsageCursor, error) (DeepSeekUsageDeferral, error) {
							t.Fatal("post-commit cache work cannot defer or repeat a bill")
							return "", nil
						},
					},
				}
				after := w.recoverPage(owner, DeepSeekUsageRecoveryQuery{Limit: 2}, deepSeekRecoveryItemTimeout)
				require.EqualValues(t, 1, after.APIKeyID)
				require.Equal(t, 1, settlements)
				require.Equal(t, []string{"auth", "balance", "key"}, invalidations)
				if applied {
					require.Len(t, billing.cacheWriteChan, 1)
					require.Equal(t, cacheWriteDeductBalance, (<-billing.cacheWriteChan).kind)
				} else {
					require.Empty(t, billing.cacheWriteChan)
				}
			})
		})
	}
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

func TestDeepSeekUsageRecoveryProductionHandoff(t *testing.T) {
	sourcesServiceProcessRoles(t, func(t *testing.T, role processrole.Role) {
		synctest.Test(t, func(t *testing.T) {
			var failed, settled, tracked atomic.Int32
			repo := &deepSeekRecoveryStub{
				list: func(_ context.Context, q DeepSeekUsageRecoveryQuery) ([]DeepSeekUsageCursor, error) {
					if q.Placeholders {
						return deepSeekRecoveryRows("empty", 2, 1), nil
					}
					return deepSeekRecoveryRows("fixture", 0, 2), nil
				},
				settle: func(_ context.Context, _ string, key int64) (*DeepSeekUsageSettlement, error) {
					if key == 1 {
						failed.Add(1)
						return nil, ErrUsageBillingRequestConflict
					}
					settled.Add(1)
					return &DeepSeekUsageSettlement{}, nil
				},
				record: func(context.Context, DeepSeekUsageCursor, error) (DeepSeekUsageDeferral, error) {
					tracked.Add(1)
					return DeepSeekUsageReview, nil
				},
			}
			worker := ProvideDeepSeekUsageRecovery(&OpenAIGatewayService{}, repo, nil)
			worker.Start()
			synctest.Wait()
			worker.Stop()
			if role == processrole.Serving {
				require.Zero(t, failed.Load())
				require.Zero(t, settled.Load())
				require.Zero(t, tracked.Load())
				return
			}
			require.EqualValues(t, 1, failed.Load())
			require.EqualValues(t, 2, settled.Load(), "healthy and empty queues both advance")
			require.EqualValues(t, 1, tracked.Load(), "only the failed item should request a recovery decision")
		})
	})
}

func TestDeepSeekUsageRecoverySingleOwnerAndStop(t *testing.T) {
	sourcesServiceProcessRoles(t, func(t *testing.T, role processrole.Role) {
		synctest.Test(t, func(t *testing.T) {
			var reads, attempts, records atomic.Int32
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
				record: func(context.Context, DeepSeekUsageCursor, error) (DeepSeekUsageDeferral, error) {
					records.Add(1)
					return "", nil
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
			require.Zero(t, records.Load(), "handoff must not defer a cancelled row")
		})
	})
}
