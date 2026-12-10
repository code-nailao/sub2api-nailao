package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var errChannelMonitorV2CheckpointChanged = errors.New("channel monitor recent checkpoint changed")

func (r *channelMonitorV2Repository) GetRecentWindow(ctx context.Context) (service.ChannelMonitorV2RecentWindow, error) {
	var from, until, retryAfter sql.NullTime
	var window service.ChannelMonitorV2RecentWindow
	err := r.db.QueryRowContext(ctx, `
		SELECT recent_recompute_from, recent_recompute_until,
		       recent_recompute_attempts, recent_recompute_retry_after, recent_recompute_coarse,
		       recent_recompute_retention_blocked
		FROM channel_monitor_v2_watermarks WHERE id = 1`).
		Scan(&from, &until, &window.Attempts, &retryAfter, &window.RebuildCoarse, &window.RetentionBlocked)
	if err != nil {
		return service.ChannelMonitorV2RecentWindow{}, err
	}
	if from.Valid != until.Valid || window.Attempts < 0 || (from.Valid && !validChannelMonitorV2MinuteRange(from.Time, until.Time)) {
		return service.ChannelMonitorV2RecentWindow{}, errors.New("invalid channel monitor recent checkpoint")
	}
	window.From, window.Until, window.RetryAfter = from.Time.UTC(), until.Time.UTC(), retryAfter.Time.UTC()
	return window, nil
}

func (r *channelMonitorV2Repository) StageRecentWindow(ctx context.Context, window service.ChannelMonitorV2RecentWindow) error {
	if !validChannelMonitorV2MinuteRange(window.From, window.Until) {
		return errors.New("invalid channel monitor recent window")
	}
	// A newly observed epoch can record a separate unresolved interval only
	// when no checkpoint is pending. Staging never advances coverage.
	result, err := r.db.ExecContext(ctx, `
		UPDATE channel_monitor_v2_watermarks
		SET recent_recompute_from = $1, recent_recompute_until = $2,
		    recent_recompute_attempts = 0, recent_recompute_retry_after = NULL,
		    recent_recompute_coarse = $3, recent_recompute_retention_blocked = FALSE,
		    recent_unobserved_from = CASE WHEN $4::boolean
		        THEN LEAST(recent_unobserved_from, COALESCE(recent_recompute_covered_through, data_through))
		        ELSE recent_unobserved_from END,
		    recent_unobserved_until = CASE WHEN $4::boolean THEN GREATEST(recent_unobserved_until, $1)
		        ELSE recent_unobserved_until END,
		    recent_recompute_covered_through = COALESCE(recent_recompute_covered_through, data_through, $1),
		    recent_recompute_succeeded_at = CASE WHEN recent_recompute_covered_through IS NULL
		        THEN last_successful_at ELSE recent_recompute_succeeded_at END
		WHERE id = 1 AND recent_recompute_from IS NULL
		  AND ($1 <= COALESCE(recent_recompute_covered_through, data_through, $1)
		       OR $4::boolean)`, window.From, window.Until, window.RebuildCoarse, window.ObservationGap)
	return checkChannelMonitorV2CheckpointUpdate(result, err)
}

func (r *channelMonitorV2Repository) RecomputeRecentSegment(ctx context.Context, window service.ChannelMonitorV2RecentWindow, end time.Time) error {
	if window.RetentionBlocked || end.After(window.Until) || !validChannelMonitorV2MinuteRange(window.From, end) {
		return errors.New("invalid channel monitor recent segment")
	}
	return r.recomputeRange(ctx, window.From, end, &window, time.Time{}, &window.NativeSourceSince)
}

func advanceChannelMonitorV2RecentWindow(ctx context.Context, tx *sql.Tx, window service.ChannelMonitorV2RecentWindow, end time.Time) error {
	result, err := tx.ExecContext(ctx, `
		UPDATE channel_monitor_v2_watermarks
		SET recent_recompute_from = CASE WHEN $4::timestamptz = $2 THEN NULL ELSE $4 END,
		    recent_recompute_until = CASE WHEN $4 = $2 THEN NULL ELSE $2 END,
		    recent_recompute_attempts = 0, recent_recompute_retry_after = NULL,
		    recent_recompute_coarse = CASE WHEN $4 = $2 THEN FALSE ELSE $5 END,
		    recent_recompute_covered_through = GREATEST(recent_recompute_covered_through, $4),
		    recent_recompute_succeeded_at = NOW()
		WHERE id = 1 AND recent_recompute_from = $1 AND recent_recompute_until = $2
		  AND recent_recompute_attempts = $3 AND NOT recent_recompute_retention_blocked
		  AND (recent_recompute_covered_through >= $1 OR
		       (recent_unobserved_from <= recent_recompute_covered_through AND recent_unobserved_until = $1))`,
		window.From, window.Until, window.Attempts, end, window.RebuildCoarse)
	return checkChannelMonitorV2CheckpointUpdate(result, err)
}

func (r *channelMonitorV2Repository) DeferRecentWindow(ctx context.Context, window service.ChannelMonitorV2RecentWindow, nextAttempt time.Time, retentionBlocked bool) error {
	// Compare the observed remainder in case a commit succeeded despite a
	// lost response. An old error cannot overwrite an advanced checkpoint.
	result, err := r.db.ExecContext(ctx, `
		UPDATE channel_monitor_v2_watermarks
		SET recent_recompute_attempts = recent_recompute_attempts + 1,
		    recent_recompute_retry_after = CASE WHEN $5::boolean THEN NULL ELSE $4::timestamptz END,
		    recent_recompute_coarse = TRUE, recent_recompute_retention_blocked = $5
		WHERE id = 1 AND recent_recompute_from = $1 AND recent_recompute_until = $2
		  AND recent_recompute_attempts = $3 AND NOT recent_recompute_retention_blocked`, window.From, window.Until, window.Attempts, nextAttempt, retentionBlocked)
	return checkChannelMonitorV2CheckpointUpdate(result, err)
}

func (r *channelMonitorV2Repository) ResumeRecentWindow(ctx context.Context) error {
	result, err := r.db.ExecContext(ctx, `
		UPDATE channel_monitor_v2_watermarks
		SET recent_recompute_attempts = 0, recent_recompute_retry_after = NULL
		WHERE id = 1 AND recent_recompute_from IS NOT NULL AND NOT recent_recompute_retention_blocked`)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil {
		return err
	} else if count != 1 {
		window, err := r.GetRecentWindow(ctx)
		if err != nil {
			return err
		}
		if window.RetentionBlocked {
			return service.ErrChannelMonitorV2RecoveryRetention
		}
		return errors.New("no channel monitor recent window is pending")
	}
	return nil
}

func checkChannelMonitorV2CheckpointUpdate(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errChannelMonitorV2CheckpointChanged
	}
	return nil
}

func validChannelMonitorV2MinuteRange(start, end time.Time) bool {
	return !start.IsZero() && start.Before(end) && start.Equal(start.Truncate(time.Minute)) && end.Equal(end.Truncate(time.Minute))
}

// QueueManualRange writes a request only. The background worker must independently
// verify retention before it may touch the existing aggregates.
func (r *channelMonitorV2Repository) QueueManualRange(ctx context.Context, start, end time.Time) error {
	if !validChannelMonitorV2MinuteRange(start, end) {
		return errors.New("invalid channel monitor manual repair range")
	}
	result, err := r.db.ExecContext(ctx, `UPDATE channel_monitor_v2_watermarks
		SET manual_recompute_from = $1, manual_recompute_until = $2, manual_recompute_failed = FALSE
		WHERE id = 1 AND (manual_recompute_from IS NULL OR manual_recompute_failed)`, start, end)
	return checkChannelMonitorV2CheckpointUpdate(result, err)
}

func (r *channelMonitorV2Repository) RunManualSegment(ctx context.Context, nativeSourceSince time.Time) error {
	var from, until sql.NullTime
	var failed bool
	if err := r.db.QueryRowContext(ctx, `SELECT manual_recompute_from, manual_recompute_until, manual_recompute_failed
		FROM channel_monitor_v2_watermarks WHERE id = 1`).Scan(&from, &until, &failed); err != nil {
		return err
	}
	if !from.Valid || !until.Valid || failed {
		return nil
	}
	end := from.Time.Add(10 * time.Minute)
	if end.After(until.Time) {
		end = until.Time
	}
	if err := r.recomputeRange(ctx, from.Time, end, nil, until.Time, &nativeSourceSince); err != nil {
		if errors.Is(err, service.ErrChannelMonitorV2RecoveryRetention) {
			_, markErr := r.db.ExecContext(ctx, `UPDATE channel_monitor_v2_watermarks SET manual_recompute_failed = TRUE
				WHERE id = 1 AND manual_recompute_from = $1 AND manual_recompute_until = $2`, from.Time, until.Time)
			return errors.Join(err, markErr)
		}
		return err
	}
	// If this metadata update fails, replaying the same segment is safe.
	result, err := r.db.ExecContext(ctx, `UPDATE channel_monitor_v2_watermarks
		SET manual_recompute_from = CASE WHEN $3::timestamptz = $2 THEN NULL ELSE $3 END,
		    manual_recompute_until = CASE WHEN $3 = $2 THEN NULL ELSE $2 END
		WHERE id = 1 AND manual_recompute_from = $1 AND manual_recompute_until = $2`, from.Time, until.Time, end)
	return checkChannelMonitorV2CheckpointUpdate(result, err)
}
