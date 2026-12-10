package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

const (
	channelMonitorV2RecentChunk          = 10 * time.Minute
	channelMonitorV2RecentMaxChunks      = 3
	channelMonitorV2RecentChunkTimeout   = 30 * time.Second
	channelMonitorV2RecoveryMaxAttempts  = 5
	channelMonitorV2MaxManualRepairRange = 24 * time.Hour
)

// ErrChannelMonitorV2RecoveryRetention means a bucket cannot be safely
// rewritten because the required full-resolution inputs may have expired.
var ErrChannelMonitorV2RecoveryRetention = errors.New("channel monitor recent recovery cannot verify inputs; coverage is not restored")

// ChannelMonitorV2RecentWindow is the durable remainder of a scheduled recent
// refresh. From is inclusive and Until exclusive; both are minute boundaries.
// Attempts is reset after each successful segment, not by restarting the worker.
type ChannelMonitorV2RecentWindow struct {
	From, Until      time.Time
	Attempts         int
	RetryAfter       time.Time
	RebuildCoarse    bool
	RetentionBlocked bool
	// NativeSourceSince and InitialSourceGap are ephemeral worker evidence,
	// not properties restored from a prior process's checkpoint.
	NativeSourceSince time.Time
	InitialSourceGap  bool
}

// ChannelMonitorV2RecoveryRepository keeps scheduling state separate from
// aggregate queries. A successful segment and its cursor advance are atomic.
type ChannelMonitorV2RecoveryRepository interface {
	GetRecentSourceFloor(ctx context.Context, nativeSourceSince time.Time) (time.Time, error)
	GetRecentWindow(ctx context.Context) (ChannelMonitorV2RecentWindow, error)
	StageRecentWindow(ctx context.Context, window ChannelMonitorV2RecentWindow) error
	RecomputeRecentSegment(ctx context.Context, window ChannelMonitorV2RecentWindow, end time.Time) error
	DeferRecentWindow(ctx context.Context, window ChannelMonitorV2RecentWindow, nextAttempt time.Time, retentionBlocked bool) error
	ResumeRecentWindow(ctx context.Context) error
	RepairRecentRange(ctx context.Context, start, end, repairUntil time.Time) error
}

func planChannelMonitorV2RecentWindow(now, through time.Time) ChannelMonitorV2RecentWindow {
	if through.IsZero() {
		return ChannelMonitorV2RecentWindow{From: now.Add(-channelMonitorV2BootstrapFirst), Until: now}
	}
	// Start behind the last committed watermark even if the database was gone
	// before a pending window could be staged. This also picks up the usual
	// late source writes when there was no outage.
	start := through.UTC().Truncate(time.Minute).Add(-channelMonitorV2RecentOverlap)
	latestStart := now.Add(-channelMonitorV2RecentOverlap)
	if start.After(latestStart) {
		start = latestStart
	}
	// Do not clamp an old gap forward: time elapsed or a newer legacy cursor
	// cannot certify it. The repository will refuse an unsafe rewrite.
	end := now
	// Bound the error dedup lookahead as well as the write chunks when a long
	// outage must be recovered over several ticks.
	if limit := start.Add(channelMonitorV2BootstrapFirst); limit.Before(end) {
		end = limit
	}
	return ChannelMonitorV2RecentWindow{From: start, Until: end, RebuildCoarse: now.Sub(start) > 2*channelMonitorV2RecentOverlap}
}

func (s *ChannelMonitorV2Aggregator) aggregateRecent(ctx, parent context.Context, now time.Time, wm *ChannelMonitorV2AggregationWatermark) bool {
	window, err := s.repo.GetRecentWindow(ctx)
	if err != nil {
		logger.LegacyPrintf("service.channel_monitor_v2", "[ChannelMonitorV2] load recent checkpoint failed: %v", err)
		return false
	}
	nativeSourceSince := s.nativeSourceSince
	if wm.LegacyAhead {
		nativeSourceSince = time.Time{} // Unknown legacy writes need independent policy evidence.
	}
	if window.From.IsZero() {
		window = planChannelMonitorV2RecentWindow(now, wm.DataThrough)
		floor, floorErr := s.repo.GetRecentSourceFloor(ctx, nativeSourceSince)
		if floorErr != nil && !errors.Is(floorErr, ErrChannelMonitorV2RecoveryRetention) {
			logger.LegacyPrintf("service.channel_monitor_v2", "[ChannelMonitorV2] load source evidence failed: %v", floorErr)
			return false
		}
		if floorErr == nil && window.From.Before(floor) && (!wm.RecentInitialized || !wm.DataThrough.Before(floor)) {
			// First adoption preserves unproven history as a separate gap. For
			// an existing cursor only shorten an already-covered overlap.
			if !now.After(floor) {
				return false
			}
			window.InitialSourceGap = !wm.RecentInitialized && !wm.DataThrough.IsZero() && wm.DataThrough.Before(floor)
			window.From, window.Until = floor, now
			if limit := floor.Add(channelMonitorV2BootstrapFirst); limit.Before(now) {
				window.Until = limit
			}
			window.RebuildCoarse = now.Sub(floor) > 2*channelMonitorV2RecentOverlap
		}
		window.RebuildCoarse = window.RebuildCoarse || wm.LegacyAhead
		if err := s.repo.StageRecentWindow(ctx, window); err != nil {
			logger.LegacyPrintf("service.channel_monitor_v2", "[ChannelMonitorV2] stage recent checkpoint failed: %v", err)
			return false
		}
	}
	if window.RetentionBlocked || window.Attempts >= channelMonitorV2RecoveryMaxAttempts || time.Now().Before(window.RetryAfter) {
		return false
	}

	// An older staged interval can also survive a rollback. Rebuild all its
	// affected tiers before the newer checkpoint can reach the legacy tail.
	window.RebuildCoarse = window.RebuildCoarse || wm.LegacyAhead
	window.NativeSourceSince = nativeSourceSince
	for i := 0; i < channelMonitorV2RecentMaxChunks && ctx.Err() == nil; i++ {
		if deadline, ok := ctx.Deadline(); i > 0 && ok && time.Until(deadline) < channelMonitorV2RecentChunkTimeout/2 {
			return false // Do not spend an attempt on an almost-expired tick.
		}
		end := window.Until
		if window.RebuildCoarse || window.Attempts > 0 {
			// A failing segment shrinks down to one minute. Once successful,
			// keep recovering in bounded chunks, never jumping over the gap.
			chunk := ((channelMonitorV2RecentChunk / time.Minute) >> uint(window.Attempts)) * time.Minute
			if chunk < time.Minute {
				chunk = time.Minute
			}
			if candidate := window.From.Add(chunk); candidate.Before(end) {
				end = candidate
			}
		}
		chunkCtx, cancel := context.WithTimeout(ctx, channelMonitorV2RecentChunkTimeout)
		err := s.repo.RecomputeRecentSegment(chunkCtx, window, end)
		cancel()
		if err != nil {
			if parent.Err() != nil {
				return false // Planned shutdown: keep the checkpoint, spend no retry.
			}
			// The failed transaction may have consumed the whole tick budget.
			// Persist backoff independently without detaching from shutdown.
			retryCtx, cancel := context.WithTimeout(parent, 3*time.Second)
			blocked := errors.Is(err, ErrChannelMonitorV2RecoveryRetention)
			backoff := min(channelMonitorV2MaxBackoff, time.Minute<<uint(window.Attempts))
			deferErr := s.repo.DeferRecentWindow(retryCtx, window, time.Now().Add(backoff), blocked)
			cancel()
			if deferErr != nil {
				logger.LegacyPrintf("service.channel_monitor_v2", "[ChannelMonitorV2] save recent retry state failed: %v", deferErr)
			}
			logger.LegacyPrintf("service.channel_monitor_v2", "[ChannelMonitorV2] recent aggregation failed for %s..%s (paused=%t): %v", window.From, end, deferErr == nil && (blocked || window.Attempts+1 >= channelMonitorV2RecoveryMaxAttempts), err)
			return false
		}
		if end.Equal(window.Until) {
			// Only start the backward walk when recent coverage is caught up.
			return !end.Before(now.Add(-channelMonitorV2RecentOverlap))
		}
		window.From = end
		window.Attempts = 0
		window.RetryAfter = time.Time{}
	}
	return false
}

// RepairChannelMonitorV2 serializes an explicit range rewrite or retry resume
// with the periodic worker. It never launches another worker or changes source
// logs. Each segment commits independently and is safe to run again.
func RepairChannelMonitorV2(ctx context.Context, db *sql.DB, repo ChannelMonitorV2RecoveryRepository, start, end time.Time, resume bool) error {
	if !resume && (start.IsZero() || end.IsZero() || !start.Equal(start.Truncate(time.Minute)) || !end.Equal(end.Truncate(time.Minute)) || !end.After(start) || end.After(time.Now().Truncate(time.Minute)) || end.Sub(start) > channelMonitorV2MaxManualRepairRange) {
		return errors.New("repair requires a past, minute-aligned start and end at most 24 hours apart")
	}
	release, acquired, err := tryAcquireDBAdvisoryLockWithError(ctx, db, hashAdvisoryLockID(channelMonitorV2AggregatorLockKey))
	if err != nil {
		return err
	}
	if !acquired {
		return errors.New("channel monitor aggregation is busy; retry when the current run finishes")
	}
	defer release()
	if resume {
		return repo.ResumeRecentWindow(ctx)
	}
	for from := start; from.Before(end); {
		to := from.Add(channelMonitorV2RecentChunk)
		if to.After(end) {
			to = end
		}
		chunkCtx, cancel := context.WithTimeout(ctx, channelMonitorV2RecentChunkTimeout)
		err := repo.RepairRecentRange(chunkCtx, from, to, end)
		cancel()
		if err != nil {
			return fmt.Errorf("repair channel monitor range %s..%s: %w", from, to, err)
		}
		from = to
	}
	return nil
}
