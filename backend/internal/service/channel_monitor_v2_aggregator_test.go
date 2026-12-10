//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2MaxChunkForDepth(t *testing.T) {
	now := time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC)

	// Within last day → tightest ceiling (2h).
	require.Equal(t, channelMonitorV2MaxChunkNear1d, channelMonitorV2MaxChunkForDepth(now, now.Add(-2*time.Hour)))
	// Between 1d and 7d → 4h.
	require.Equal(t, channelMonitorV2MaxChunkNear7d, channelMonitorV2MaxChunkForDepth(now, now.Add(-2*24*time.Hour)))
	// Older than 7d → 6h (never 24h default).
	require.Equal(t, channelMonitorV2MaxChunkFar, channelMonitorV2MaxChunkForDepth(now, now.Add(-10*24*time.Hour)))
	require.Less(t, channelMonitorV2MaxChunkFar, 24*time.Hour)
	require.Equal(t, time.Hour, channelMonitorV2BackfillChunkInit)
	require.Equal(t, 15*time.Minute, channelMonitorV2MinBackfillChunk)
}

func TestChannelMonitorV2AggregatorAdaptiveChunk(t *testing.T) {
	s := NewChannelMonitorV2Aggregator(nil, nil, nil)
	now := time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC)
	cursor := now.Add(-3 * time.Hour)

	// Failure shrinks chunk and sets backoff floor.
	s.backfillChunk = 2 * time.Hour
	s.recordBackfillFailure(now, cursor)
	require.Equal(t, time.Hour, s.backfillChunk)
	require.Equal(t, time.Minute, s.nextWaitFloor)
	require.Equal(t, 1, s.backfillFailures)

	// Repeated failure halves again and raises floor.
	s.recordBackfillFailure(now, cursor)
	require.Equal(t, 30*time.Minute, s.backfillChunk)
	require.Equal(t, 2*time.Minute, s.nextWaitFloor)

	// Fast success grows within depth ceiling and clears backoff.
	s.recordBackfillSuccess(cursor.Add(-30*time.Minute), 5*time.Second, now)
	require.Equal(t, 0, s.backfillFailures)
	require.Equal(t, time.Duration(0), s.nextWaitFloor)
	require.Greater(t, s.backfillChunk, 30*time.Minute)
	require.LessOrEqual(t, s.backfillChunk, channelMonitorV2MaxChunkForDepth(now, cursor.Add(-30*time.Minute)))
}

func TestChannelMonitorV2RecentRecoveryResumesBeforeSchedulingNewerWindow(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	repo := &recentRecoveryRepoStub{
		watermark: ChannelMonitorV2AggregationWatermark{HasData: true, DataThrough: now.Add(-5 * time.Minute)},
		failNext:  true,
	}
	worker := NewChannelMonitorV2Aggregator(repo, nil, nil)
	ctx := t.Context()
	worker.aggregate(ctx, ctx, now)
	failed := repo.segments[0]
	require.Equal(t, now.Add(-15*time.Minute), failed[0])
	require.Equal(t, now, failed[1])
	require.Equal(t, failed[0], repo.window.From)
	require.Equal(t, now.Add(-5*time.Minute), repo.watermark.DataThrough)
	require.Equal(t, 1, repo.stages)
	require.Equal(t, 1, repo.window.Attempts)
	require.True(t, repo.window.RebuildCoarse)
	require.Greater(t, time.Until(repo.window.RetryAfter), 30*time.Second)

	worker = NewChannelMonitorV2Aggregator(repo, nil, nil)
	worker.aggregate(ctx, ctx, now.Add(20*time.Minute))
	require.Len(t, repo.segments, 1, "restart does not bypass durable backoff")
	repo.window.RetryAfter = time.Now().Add(-time.Second)
	worker.aggregate(ctx, ctx, now.Add(20*time.Minute))
	require.Len(t, repo.segments, 3)
	require.Equal(t, failed[0], repo.segments[1][0])
	require.Equal(t, 5*time.Minute, repo.segments[1][1].Sub(repo.segments[1][0]))
	require.Equal(t, repo.segments[1][1], repo.segments[2][0])
	require.Equal(t, now, repo.segments[2][1])
	require.Equal(t, now, repo.watermark.DataThrough)
	require.Equal(t, 1, repo.stages, "finishes the original range before staging a newer one")
	require.Zero(t, repo.historicalCalls, "catch-up takes precedence over historical backfill")

	worker.aggregate(ctx, ctx, now.Add(25*time.Minute))
	require.Equal(t, 2, repo.stages)
	require.LessOrEqual(t, len(repo.segments), 3+channelMonitorV2RecentMaxChunks)
	require.Equal(t, now.Add(-10*time.Minute), repo.segments[3][0], "cannot skip a gap after the prior staged window")
}

func TestChannelMonitorV2RecentRecoveryPausesAfterBoundedAttempts(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	repo := &recentRecoveryRepoStub{
		watermark: ChannelMonitorV2AggregationWatermark{HasData: true, DataThrough: now.Add(-time.Minute)},
		window: ChannelMonitorV2RecentWindow{
			From: now.Add(-5 * time.Minute), Until: now, RebuildCoarse: true,
			Attempts: channelMonitorV2RecoveryMaxAttempts - 1,
		},
		failNext: true,
	}
	ctx := t.Context()
	worker := NewChannelMonitorV2Aggregator(repo, nil, nil)
	worker.aggregate(ctx, ctx, now)
	require.Equal(t, time.Minute, repo.segments[0][1].Sub(repo.segments[0][0]))
	require.Equal(t, channelMonitorV2RecoveryMaxAttempts, repo.window.Attempts)

	repo.window.RetryAfter = time.Now().Add(-time.Hour)
	worker.aggregate(ctx, ctx, now.Add(time.Hour))
	require.Len(t, repo.segments, 1)
	require.Equal(t, now.Add(-time.Minute), repo.watermark.DataThrough)
	require.Zero(t, repo.stages)
}

type recentRecoveryRepoStub struct {
	ChannelMonitorV2Repository
	watermark       ChannelMonitorV2AggregationWatermark
	window          ChannelMonitorV2RecentWindow
	segments        [][2]time.Time
	failNext        bool
	stages          int
	historicalCalls int
}

func (r *recentRecoveryRepoStub) GetAggregationWatermark(context.Context) (*ChannelMonitorV2AggregationWatermark, error) {
	wm := r.watermark
	return &wm, nil
}

func (r *recentRecoveryRepoStub) RunManualSegment(context.Context, time.Time) error { return nil }

func (r *recentRecoveryRepoStub) GetRecentSourceFloor(context.Context, time.Time) (time.Time, error) {
	return time.Time{}, nil
}

func (r *recentRecoveryRepoStub) GetRecentWindow(context.Context) (ChannelMonitorV2RecentWindow, error) {
	return r.window, nil
}

func (r *recentRecoveryRepoStub) StageRecentWindow(_ context.Context, window ChannelMonitorV2RecentWindow) error {
	r.stages++
	r.window = window
	return nil
}

func (r *recentRecoveryRepoStub) RecomputeRecentSegment(_ context.Context, window ChannelMonitorV2RecentWindow, end time.Time) error {
	r.segments = append(r.segments, [2]time.Time{window.From, end})
	if r.failNext {
		r.failNext = false
		return errors.New("test transaction failed")
	}
	if end.After(r.watermark.DataThrough) {
		r.watermark.DataThrough = end
	}
	if end.Equal(window.Until) {
		r.window = ChannelMonitorV2RecentWindow{}
	} else {
		r.window.From, r.window.Attempts, r.window.RetryAfter = end, 0, time.Time{}
	}
	return nil
}

func (r *recentRecoveryRepoStub) DeferRecentWindow(_ context.Context, _ ChannelMonitorV2RecentWindow, retryAfter time.Time, retentionBlocked bool) error {
	r.window.Attempts++
	r.window.RebuildCoarse = true
	r.window.RetentionBlocked = retentionBlocked
	r.window.RetryAfter = retryAfter
	return nil
}

func (r *recentRecoveryRepoStub) RecomputeBackfillRange(context.Context, time.Time, time.Time, time.Time) error {
	r.historicalCalls++
	return nil
}

func TestChannelMonitorV2RecentCatchupBoundsPlannedWindow(t *testing.T) {
	now := time.Date(2026, 12, 1, 5, 30, 0, 0, time.UTC)
	through := now.Add(-24 * time.Hour)
	window := planChannelMonitorV2RecentWindow(now, through)
	require.Equal(t, through.Add(-channelMonitorV2RecentOverlap), window.From)
	require.Equal(t, channelMonitorV2BootstrapFirst, window.Until.Sub(window.From))
	require.True(t, window.RebuildCoarse)

	window = planChannelMonitorV2RecentWindow(now, now.Add(-5*time.Minute))
	require.Equal(t, 15*time.Minute, window.Until.Sub(window.From))
	require.False(t, window.RebuildCoarse)
}
