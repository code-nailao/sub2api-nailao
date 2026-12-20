package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// The reader can recompute this signature from the existing user/time index.
// Keep the hash before SUM so that exchanging timestamps with the same sum is detected.
const sourcesUserDashboardSignatureSQL = "SUM(timestamp_hash_extended(created_at AT TIME ZONE 'UTC', 0))"

const sourcesUserDashboardColumns = `(zone,bucket_start,user_id,group_id,account_id,
 requests,input_tokens,output_tokens,cache_creation_tokens,cache_read_tokens,
 total_cost,actual_cost,duration_sum,duration_count,paid_requests,paid_tokens,paid_cost,source_signature)`

const sourcesUserDashboardHourSQL = `
 INSERT INTO sources_user_usage_hourly ` + sourcesUserDashboardColumns + `
 SELECT $1,$2,user_id,COALESCE(group_id,0),COALESCE(account_id,0),
        COUNT(*),SUM(input_tokens),SUM(output_tokens),SUM(cache_creation_tokens),SUM(cache_read_tokens),
        SUM(total_cost),SUM(actual_cost),COALESCE(SUM(duration_ms),0),COUNT(duration_ms),
        COUNT(*) FILTER (WHERE ` + usageLogSuccessFilterUL + `),
        COALESCE(SUM(input_tokens::bigint+output_tokens+cache_creation_tokens+cache_read_tokens)
          FILTER (WHERE ` + usageLogSuccessFilterUL + `),0),
        COALESCE(SUM(actual_cost) FILTER (WHERE ` + usageLogSuccessFilterUL + `),0),
        ` + sourcesUserDashboardSignatureSQL + `
 FROM usage_logs ul WHERE created_at >= $2 AND created_at < $3
 GROUP BY 3,4,5`

const sourcesUserDashboardDaySQL = `
 INSERT INTO sources_user_usage_daily ` + sourcesUserDashboardColumns + `
 SELECT $1,$2,user_id,group_id,account_id,
        SUM(requests),SUM(input_tokens),SUM(output_tokens),SUM(cache_creation_tokens),SUM(cache_read_tokens),
        SUM(total_cost),SUM(actual_cost),SUM(duration_sum),SUM(duration_count),
        SUM(paid_requests),SUM(paid_tokens),SUM(paid_cost),SUM(source_signature)
 FROM sources_user_usage_hourly
 WHERE zone=$1 AND bucket_start >= $2 AND bucket_start < $3
 GROUP BY 3,4,5`

const sourcesUserDashboardCoveredSQL = `
 INSERT INTO sources_user_usage_coverage (zone,grain,bucket_start,bucket_end)
 VALUES ($1,$2,$3,$4)
 ON CONFLICT (zone,grain,bucket_start) DO UPDATE
 SET bucket_end=EXCLUDED.bucket_end, refreshed_at=clock_timestamp()`

type sourcesDashboardHour struct {
	start, end, day, tomorrow time.Time
}

// Step in elapsed hours from the actual start of the local day. A repeated
// hour gets distinct instants, and the final bucket can be shorter than an hour.
func sourcesDashboardHourAt(at time.Time) sourcesDashboardHour {
	day := service.GroupUsageTodayStart(at)
	tomorrow := service.GroupUsageTodayStart(day.Add(36 * time.Hour))
	start := day.Add(at.Sub(day).Truncate(time.Hour))
	return sourcesDashboardHour{start, minTime(start.Add(time.Hour), tomorrow), day, tomorrow}
}

// Identify the newest missing hour in at most one local day. A marker must
// match both endpoints, including the shorter final bucket in half-hour DST.
func sourcesDashboardMissingHour(ctx context.Context, tx *sql.Tx, zone string, day, end time.Time, skipDeferred bool) (time.Time, error) {
	var start time.Time
	err := tx.QueryRowContext(ctx, `
 SELECT h FROM generate_series($2::timestamptz,$3::timestamptz-interval '1 microsecond',interval '1 hour') AS h
 WHERE NOT EXISTS (
   SELECT 1 FROM sources_user_usage_coverage
   WHERE zone=$1 AND grain='hour' AND bucket_start=h AND bucket_end=LEAST(h+interval '1 hour',$3))
 AND (NOT $4::bool OR NOT EXISTS (
   SELECT 1 FROM sources_user_usage_deferred WHERE zone=$1 AND bucket_start=h))
 ORDER BY h DESC LIMIT 1`, zone, day, end, skipDeferred).Scan(&start)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return start, err
}

// Replacement and coverage share a transaction. A retry also removes groups
// that disappeared in a cleanup. Empty buckets publish only a marker.
func sourcesDashboardPublishHour(ctx context.Context, tx *sql.Tx, zone string, b sourcesDashboardHour, now time.Time) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM sources_user_usage_hourly WHERE zone=$1 AND bucket_start=$2", zone, b.start); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, sourcesUserDashboardHourSQL, zone, b.start, b.end); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, sourcesUserDashboardCoveredSQL, zone, "hour", b.start, b.end); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sources_user_usage_deferred WHERE zone=$1 AND bucket_start=$2", zone, b.start); err != nil {
		return err
	}
	if b.tomorrow.After(now) {
		return nil
	}
	missing, err := sourcesDashboardMissingHour(ctx, tx, zone, b.day, b.tomorrow, false)
	if err != nil || !missing.IsZero() {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sources_user_usage_daily WHERE zone=$1 AND bucket_start=$2", zone, b.day); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, sourcesUserDashboardDaySQL, zone, b.day, b.tomorrow); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, sourcesUserDashboardCoveredSQL, zone, "day", b.day, b.tomorrow)
	return err
}

const sourcesDashboardLockSQL = "SELECT pg_try_advisory_xact_lock(hashtextextended('sources_user_dashboard', 0))"

// Select the work only after taking the transaction lock. Read committed
// gives this selection a fresh snapshot even if another writer just committed.
func (r *dashboardAggregationRepository) sourcesDashboardUnit(ctx context.Context, work func(context.Context, *sql.Tx) error) error {
	db, ok := r.sql.(*sql.DB)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var locked bool
	if err = tx.QueryRowContext(ctx, sourcesDashboardLockSQL).Scan(&locked); err != nil || !locked {
		return err
	}
	if _, err = tx.ExecContext(ctx, `SET LOCAL lock_timeout='250ms'; SET LOCAL statement_timeout='5s'; SET LOCAL max_parallel_workers_per_gather=0`); err != nil {
		return err
	}
	if err = work(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func sourcesDashboardZone() string {
	zone := timezone.Name()
	if zone == "Local" {
		return "UTC"
	}
	return zone
}

// Source timestamps alone cannot detect corrections to a previously published
// record. A manual recompute therefore withdraws every affected local day,
// even for a partial-hour correction. Serialize the change with the publisher
// and bump the cache generation in the same transaction as the recompute.
func invalidateSourcesDashboardRange(ctx context.Context, tx *sql.Tx, start, end, now time.Time) error {
	var ready bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM pg_attribute WHERE attrelid=to_regclass('sources_user_usage_backfill')
		 AND attname='revision' AND NOT attisdropped)`).Scan(&ready); err != nil || !ready {
		return err
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('sources_user_dashboard', 0))`); err != nil {
		return err
	}
	zone := sourcesDashboardZone()
	from := service.GroupUsageTodayStart(start)
	until := service.GroupUsageTodayStart(end)
	if end.After(until) {
		until = sourcesDashboardHourAt(end).tomorrow
	}
	if _, err := tx.ExecContext(ctx, `
		WITH removed AS (
			DELETE FROM sources_user_usage_coverage
			WHERE zone=$1 AND bucket_start >= $2 AND bucket_start < $3
			RETURNING grain,bucket_start
		), repair AS (
			SELECT bucket_start FROM removed WHERE grain='day'
			UNION
			SELECT bucket_start FROM sources_user_usage_dirty
			WHERE zone=$1 AND bucket_start >= $2 AND bucket_start < $3
		)
		INSERT INTO sources_user_usage_dirty(zone,bucket_start)
		SELECT $1, bucket_start FROM repair
		ON CONFLICT (zone,bucket_start) DO UPDATE SET next_hour=NULL,dirty_at=clock_timestamp()`,
		zone, from, until); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO sources_user_usage_backfill(zone,search_before,revision)
		VALUES($1,$2,1)
		ON CONFLICT(zone) DO UPDATE SET revision=sources_user_usage_backfill.revision+1`,
		zone, service.GroupUsageYesterdayStart(now))
	return err
}

// Only look at a bounded number of recent hours. Recheck an already closed
// hour periodically for slow completions that arrived after the initial scan.
func sourcesDashboardRecent(ctx context.Context, tx *sql.Tx, zone string, now time.Time) (time.Time, error) {
	cutoff := sourcesDashboardHourAt(now).start
	var oldest, refresh time.Time
	for range 3 {
		b := sourcesDashboardHourAt(cutoff.Add(-time.Microsecond))
		var refreshed sql.NullTime
		var deferred bool
		err := tx.QueryRowContext(ctx, `SELECT
  (SELECT refreshed_at FROM sources_user_usage_coverage
   WHERE zone=$1 AND grain='hour' AND bucket_start=$2 AND bucket_end=$3),
  EXISTS(SELECT 1 FROM sources_user_usage_deferred WHERE zone=$1 AND bucket_start=$2)`, zone, b.start, b.end).Scan(&refreshed, &deferred)
		if err != nil {
			return time.Time{}, err
		}
		if !deferred {
			if !refreshed.Valid {
				return b.start, nil
			}
			if refreshed.Time.Before(now.Add(-15*time.Minute)) && (oldest.IsZero() || refreshed.Time.Before(oldest)) {
				oldest, refresh = refreshed.Time, b.start
			}
		}
		cutoff = b.start
	}
	return refresh, nil
}

// The cursor progresses by calendar day. Seek the newest earlier row using
// the created_at index instead of enumerating every intervening empty hour.
func sourcesDashboardBackfill(ctx context.Context, tx *sql.Tx, zone string, historyBefore time.Time) (time.Time, error) {
	var before time.Time
	var ready bool
	err := tx.QueryRowContext(ctx, `SELECT search_before,resume_at<=clock_timestamp()
  FROM sources_user_usage_backfill WHERE zone=$1`, zone).Scan(&before, &ready)
	if errors.Is(err, sql.ErrNoRows) {
		before = historyBefore
	} else if err != nil || !ready {
		return time.Time{}, err
	}
	var ts time.Time
	err = tx.QueryRowContext(ctx, `SELECT created_at FROM usage_logs
 WHERE created_at < $1 ORDER BY created_at DESC LIMIT 1`, minTime(historyBefore, before)).Scan(&ts)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(ctx, `INSERT INTO sources_user_usage_backfill(zone,search_before,resume_at)
    VALUES($1,$2,clock_timestamp()+interval '6 hours')
    ON CONFLICT(zone) DO UPDATE SET search_before=EXCLUDED.search_before,resume_at=EXCLUDED.resume_at`, zone, historyBefore)
		return time.Time{}, err
	}
	if err != nil {
		return time.Time{}, err
	}
	b := sourcesDashboardHourAt(ts)
	var covered bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sources_user_usage_coverage
 WHERE zone=$1 AND grain='day' AND bucket_start=$2 AND bucket_end=$3)`, zone, b.day, b.tomorrow).Scan(&covered)
	if err != nil {
		return time.Time{}, err
	}
	var missing time.Time
	if !covered {
		missing, err = sourcesDashboardMissingHour(ctx, tx, zone, b.day, b.tomorrow, true)
		if err != nil {
			return time.Time{}, err
		}
	}
	// Keeping this date until it is fully published allows a restart between
	// any two hours. Completed days cost one indexed probe on a later pass.
	cursor := b.tomorrow
	if missing.IsZero() || missing.Equal(b.day) {
		cursor = b.day
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO sources_user_usage_backfill(zone,search_before)
 VALUES($1,$2) ON CONFLICT(zone) DO UPDATE SET search_before=EXCLUDED.search_before`, zone, cursor)
	if err != nil {
		return time.Time{}, err
	}
	return missing, nil
}

// A dirty day can have lost every source row. It must be repaired by date,
// even if it now precedes the oldest remaining usage log.
func sourcesDashboardRepair(ctx context.Context, tx *sql.Tx, zone string, today time.Time) (time.Time, error) {
	var ts time.Time
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(next_hour,bucket_start)
  FROM sources_user_usage_dirty d WHERE zone=$1 AND bucket_start<$2
    AND NOT EXISTS (SELECT 1 FROM sources_user_usage_deferred f WHERE f.zone=d.zone AND f.bucket_start=COALESCE(d.next_hour,d.bucket_start))
    AND dirty_at<=clock_timestamp() ORDER BY dirty_at LIMIT 1 FOR UPDATE SKIP LOCKED`, zone, today).Scan(&ts)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	b := sourcesDashboardHourAt(ts)
	if b.end.Equal(b.tomorrow) {
		_, err = tx.ExecContext(ctx, "DELETE FROM sources_user_usage_dirty WHERE zone=$1 AND bucket_start=$2", zone, b.day)
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE sources_user_usage_dirty SET next_hour=$3 WHERE zone=$1 AND bucket_start=$2", zone, b.day, b.end)
	}
	return b.start, err
}

// A slow hour must not block the whole history cursor. Keep its work visible
// independently, without ever treating a deferred hour as published.
func (r *dashboardAggregationRepository) deferSourcesDashboardHour(ctx context.Context, zone string, start time.Time, cause error) error {
	var pg *pq.Error
	busy := errors.Is(cause, context.DeadlineExceeded) || (errors.As(cause, &pg) && (pg.Code == "57014" || pg.Code == "55P03"))
	if ctx.Err() != nil || start.IsZero() || !busy {
		return cause
	}
	err := r.sourcesDashboardUnit(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO sources_user_usage_deferred(zone,bucket_start,retry_at)
 VALUES($1,$2,clock_timestamp()+interval '15 minutes')
 ON CONFLICT(zone,bucket_start) DO UPDATE SET retry_at=EXCLUDED.retry_at`, zone, start)
		return err
	})
	return errors.Join(cause, err)
}

// The reader only uses hours for today. Keep yesterday for late writes and
// reclaim at most one older day's redundant hours per tick. Repairs rebuild
// a whole day from source and may span several ticks, so leave them intact.
func sourcesDashboardCompact(ctx context.Context, tx *sql.Tx, zone string, before time.Time) error {
	_, err := tx.ExecContext(ctx, `
 WITH target AS (
    SELECT d.bucket_start, d.bucket_end
    FROM sources_user_usage_coverage d
    WHERE d.zone=$1 AND d.grain='day' AND d.bucket_end <= $2
      AND EXISTS (SELECT 1 FROM sources_user_usage_coverage h
          WHERE h.zone=$1 AND h.grain='hour' AND h.bucket_start=d.bucket_start)
      AND NOT EXISTS (SELECT 1 FROM sources_user_usage_dirty x
          WHERE x.zone=$1 AND x.bucket_start=d.bucket_start)
      AND NOT EXISTS (SELECT 1 FROM sources_user_usage_deferred f
          WHERE f.zone=$1 AND f.bucket_start>=d.bucket_start AND f.bucket_start<d.bucket_end)
    ORDER BY d.bucket_start DESC LIMIT 1
 ), cleared AS (
    DELETE FROM sources_user_usage_hourly h USING target d
    WHERE h.zone=$1 AND h.bucket_start>=d.bucket_start AND h.bucket_start<d.bucket_end
 )
 DELETE FROM sources_user_usage_coverage h USING target d
 WHERE h.zone=$1 AND h.grain='hour' AND h.bucket_start>=d.bucket_start AND h.bucket_start<d.bucket_end`, zone, before)
	return err
}

// Remove at most one fully expired, published day per tick. Use the oldest
// surviving raw event instead of a nominal retention duration: cleanup may
// be externally managed. Unpublished backfill and partially retained days
// stay intact. A later insert into the removed range reads from raw again.
func sourcesDashboardPrune(ctx context.Context, tx *sql.Tx, zone string, before time.Time) error {
	_, err := tx.ExecContext(ctx, `
	WITH target AS MATERIALIZED (
		SELECT bucket_start,bucket_end FROM sources_user_usage_coverage
		WHERE zone=$1 AND grain='day' AND bucket_end <= $2
		  AND bucket_end <= COALESCE((SELECT MIN(created_at) FROM usage_logs), 'infinity')
		ORDER BY bucket_start LIMIT 1
	), hours AS (
		DELETE FROM sources_user_usage_hourly h USING target d
		WHERE h.zone=$1 AND h.bucket_start >= d.bucket_start AND h.bucket_start < d.bucket_end
	), days AS (
		DELETE FROM sources_user_usage_daily u USING target d
		WHERE u.zone=$1 AND u.bucket_start=d.bucket_start
	), spend AS (
		DELETE FROM sources_user_spend_days s USING target d
		WHERE s.zone=$1 AND s.bucket_start=d.bucket_start
	), repairs AS (
		DELETE FROM sources_user_usage_dirty x USING target d
		WHERE x.zone=$1 AND x.bucket_start=d.bucket_start
	), retries AS (
		DELETE FROM sources_user_usage_deferred f USING target d
		WHERE f.zone=$1 AND f.bucket_start >= d.bucket_start AND f.bucket_start < d.bucket_end
	)
	DELETE FROM sources_user_usage_coverage c USING target d
	WHERE c.zone=$1 AND c.bucket_start >= d.bucket_start AND c.bucket_start < d.bucket_end`, zone, before)
	return err
}

// RefreshSourcesUserDashboard runs on the existing aggregation scheduler.
// A slot processes at most one hour and any day it completes. Never give
// repairs, old gaps or a busy writer the whole background runtime budget.
func (r *dashboardAggregationRepository) RefreshSourcesUserDashboard(ctx context.Context, now time.Time) error {
	if r == nil || r.sql == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	zone := sourcesDashboardZone()
	current := sourcesDashboardHourAt(now)
	yesterday := service.GroupUsageYesterdayStart(now)
	for i := range 8 {
		var start time.Time
		err := r.sourcesDashboardUnit(ctx, func(ctx context.Context, tx *sql.Tx) error {
			var err error
			if i == 0 {
				start, err = sourcesDashboardRecent(ctx, tx, zone, now)
			}
			if err == nil && start.IsZero() && i == 1 {
				err = tx.QueryRowContext(ctx, `SELECT bucket_start FROM sources_user_usage_deferred
 WHERE zone=$1 AND retry_at<=clock_timestamp() AND bucket_start<$2
 ORDER BY retry_at LIMIT 1`, zone, current.start).Scan(&start)
				if errors.Is(err, sql.ErrNoRows) {
					err = nil
				}
			}
			if err == nil && start.IsZero() && i%2 == 1 {
				start, err = sourcesDashboardRepair(ctx, tx, zone, current.day)
			}
			if err == nil && start.IsZero() {
				start, err = sourcesDashboardMissingHour(ctx, tx, zone, current.day, current.start, true)
			}
			if err == nil && start.IsZero() {
				start, err = sourcesDashboardMissingHour(ctx, tx, zone, yesterday, current.day, true)
			}
			if err == nil && start.IsZero() {
				start, err = sourcesDashboardBackfill(ctx, tx, zone, yesterday)
			}
			if err == nil && start.IsZero() && i%2 == 0 {
				start, err = sourcesDashboardRepair(ctx, tx, zone, current.day)
			}
			if err != nil || start.IsZero() {
				return err
			}
			b := sourcesDashboardHourAt(start)
			if b.end.After(now) {
				return nil
			}
			return sourcesDashboardPublishHour(ctx, tx, zone, b, now)
		})
		if err != nil {
			return r.deferSourcesDashboardHour(ctx, zone, start, err)
		}
		if start.IsZero() && i > 0 {
			break
		}
	}
	if err := r.sourcesDashboardUnit(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := sourcesDashboardPrune(ctx, tx, zone, yesterday); err != nil {
			return err
		}
		return sourcesDashboardCompact(ctx, tx, zone, yesterday)
	}); err != nil {
		return err
	}
	// Spend is optional. Commit all normal work first and use only the remaining
	// tick budget for one day. A timeout rolls back just this fill and the
	// scheduler reports it through its existing deferred-work warning.
	return r.sourcesDashboardUnit(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, sourcesUserSpendFillDaySQL, zone, current.day)
		return err
	})
}
