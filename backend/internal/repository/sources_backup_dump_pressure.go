package repository

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"
)

type backupDumpPressurePolicy struct {
	interval        time.Duration
	longSnapshotAge time.Duration
	waitingQueryAge time.Duration
}

// Only consider visible client sessions on the current database and role. A
// unique application name identifies this dump. The snapshot age is estimated
// from the transaction start only while that transaction holds a snapshot.
const backupDumpPressureSQL = `
SELECT CASE WHEN count(*) FILTER (WHERE application_name = $1) = 1
            THEN max((EXTRACT(EPOCH FROM pg_catalog.statement_timestamp() - xact_start) * 1000)::bigint)
                     FILTER (WHERE application_name = $1 AND backend_xmin IS NOT NULL)
       END,
       COALESCE(bool_or(application_name IS DISTINCT FROM $1
                        AND state = 'active' AND wait_event_type = 'Lock'
                        AND pg_catalog.statement_timestamp() - query_start >= $2::bigint * interval '1 millisecond'), FALSE)
FROM pg_catalog.pg_stat_activity
WHERE datname = pg_catalog.current_database()
  AND usename = current_user
  AND backend_type = 'client backend'
  AND pid <> pg_catalog.pg_backend_pid()
`

type backupDumpPressureSample struct {
	snapshotAgeMS sql.NullInt64
	lockWaiting   bool
}

// Keep monitoring off the session that owns the migration lock. A timeout or
// disconnect in the probe must not drop the lock.
func (p backupDumpPressurePolicy) sample(ctx context.Context, db *sql.DB, applicationName string) (backupDumpPressureSample, error) {
	var sample backupDumpPressureSample
	stats := db.Stats()
	if stats.MaxOpenConnections > 0 && stats.InUse >= stats.MaxOpenConnections {
		return sample, errors.New("no connection available for backup pressure sample")
	}
	queryCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	err := db.QueryRowContext(queryCtx, backupDumpPressureSQL, applicationName, p.waitingQueryAge.Milliseconds()).
		Scan(&sample.snapshotAgeMS, &sample.lockWaiting)
	return sample, err
}

func (p backupDumpPressurePolicy) watch(ctx context.Context, db *sql.DB, applicationName string) {
	started := time.Now()
	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()
	var warnedAge, warnedWait, warnedUnavailable bool
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		sample, err := p.sample(ctx, db, applicationName)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if !warnedUnavailable {
				slog.Warn("backup_export_pressure_sample_unavailable")
				warnedUnavailable = true
			}
			continue
		}
		if !sample.snapshotAgeMS.Valid {
			continue
		}

		snapshotAgeMS := sample.snapshotAgeMS.Int64
		elapsedMS := time.Since(started).Milliseconds()
		if snapshotAgeMS >= p.longSnapshotAge.Milliseconds() && !warnedAge {
			slog.Warn("backup_export_long_snapshot", "export_elapsed_ms", elapsedMS, "snapshot_age_ms", snapshotAgeMS)
			warnedAge = true
		}
		if sample.lockWaiting && !warnedWait {
			slog.Warn("backup_export_database_lock_wait", "export_elapsed_ms", elapsedMS, "snapshot_age_ms", snapshotAgeMS)
			warnedWait = true
		}
	}
}
