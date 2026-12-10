//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2RecentRecoveryPostgres(t *testing.T) {
	ctx := t.Context()
	db := channelMonitorV2RecoveryDB(t)
	repo := NewChannelMonitorV2Repository(db)
	day := time.Now().UTC().Truncate(24 * time.Hour).Add(-24 * time.Hour)
	from := day.Add(time.Hour)
	middle, end := from.Add(5*time.Minute), from.Add(10*time.Minute)
	seed := from.Add(-time.Minute)

	_, err := db.ExecContext(ctx, `INSERT INTO groups (id, name, platform) VALUES (1, 'fixture-group', 'fixture-platform')`)
	require.NoError(t, err)
	for i, at := range []time.Time{seed, from.Add(time.Minute), middle.Add(time.Minute)} {
		_, err := db.ExecContext(ctx, `
			INSERT INTO usage_logs (id, user_id, api_key_id, account_id, group_id, request_id, model, input_tokens,
			                        output_tokens, first_token_ms, duration_ms, actual_cost, created_at)
			VALUES ($1, 1, 1, 1, 1, $2, 'fixture-model', 10, 2, 100, 300, 1, $3)`, i+1, fmt.Sprintf("fixture-usage-%d", i), at)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `
			INSERT INTO ops_error_logs (id, user_id, group_id, request_id, platform, model, error_phase, error_type, status_code, created_at)
			VALUES ($1, 1, 1, $2, 'fixture-platform', 'fixture-model', 'upstream', 'rate_limit', 429, $3)`, i+1, fmt.Sprintf("fixture-error-%d", i), at)
		require.NoError(t, err)
	}

	// One request logged on both sides of the split must count only at its
	// final occurrence, as it would in a single uninterrupted recompute.
	_, err = db.ExecContext(ctx, `
		INSERT INTO ops_error_logs (id, user_id, group_id, request_id, platform, model, error_phase, error_type, status_code, created_at)
		VALUES (10, 1, 1, 'fixture-across-segments', 'fixture-platform', 'fixture-model', 'upstream', 'rate_limit', 429, $1),
		       (11, 1, 1, 'fixture-across-segments', 'fixture-platform', 'fixture-model', 'upstream', 'internal', 500, $2)`, from.Add(2*time.Minute), middle.Add(2*time.Minute))
	require.NoError(t, err)

	seedWindow := service.ChannelMonitorV2RecentWindow{From: seed, Until: from, RebuildCoarse: true, NativeSourceSince: seed}
	require.NoError(t, repo.StageRecentWindow(ctx, seedWindow))
	require.NoError(t, repo.RecomputeRecentSegment(ctx, seedWindow, from))
	assertChannelMonitorV2Tiers(t, db, 1, 1)
	initial, err := repo.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, from, initial.DataThrough)

	window := service.ChannelMonitorV2RecentWindow{From: from, Until: end, NativeSourceSince: seed}
	require.NoError(t, repo.StageRecentWindow(ctx, window))
	_, err = db.ExecContext(ctx, `
		CREATE FUNCTION fail_recent_checkpoint() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			RAISE EXCEPTION 'synthetic checkpoint failure';
		END $$;
		CREATE TRIGGER fail_recent_checkpoint BEFORE UPDATE OF recent_recompute_from
		ON channel_monitor_v2_watermarks FOR EACH ROW EXECUTE FUNCTION fail_recent_checkpoint();`)
	require.NoError(t, err)
	// Fail after preparing facts and rollups, just before committing progress.
	err = repo.RecomputeRecentSegment(ctx, window, middle)
	require.ErrorContains(t, err, "synthetic checkpoint failure")
	unchanged, err := repo.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, initial, unchanged)
	assertChannelMonitorV2Tiers(t, db, 1, 1)
	_, err = db.ExecContext(ctx, `DROP TRIGGER fail_recent_checkpoint ON channel_monitor_v2_watermarks`)
	require.NoError(t, err)
	require.NoError(t, repo.DeferRecentWindow(ctx, window, time.Now().UTC().Truncate(time.Second).Add(time.Minute), false))

	// Simulate a new worker: only PostgreSQL retains the failed range and backoff.
	repo = NewChannelMonitorV2Repository(db)
	pending, err := repo.GetRecentWindow(ctx)
	require.NoError(t, err)
	require.Equal(t, from, pending.From)
	require.Equal(t, end, pending.Until)
	require.Equal(t, 1, pending.Attempts)
	require.True(t, pending.RebuildCoarse)
	require.True(t, pending.RetryAfter.After(time.Now()))
	require.ErrorIs(t, repo.DeferRecentWindow(ctx, window, time.Now(), false), errChannelMonitorV2CheckpointChanged)
	pending.NativeSourceSince = seed
	require.NoError(t, repo.RecomputeRecentSegment(ctx, pending, middle))
	assertChannelMonitorV2Tiers(t, db, 2, 2)
	checkpoint, err := repo.GetRecentWindow(ctx)
	require.NoError(t, err)
	require.Equal(t, middle, checkpoint.From)
	require.Equal(t, end, checkpoint.Until)
	require.Zero(t, checkpoint.Attempts)
	require.True(t, checkpoint.RebuildCoarse)
	wm, err := repo.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, middle, wm.DataThrough, "completed segments may not mark the pending tail as covered")
	require.Equal(t, initial.BackfillCursor, wm.BackfillCursor)
	require.ErrorIs(t, repo.RecomputeRecentSegment(ctx, pending, middle), errChannelMonitorV2CheckpointChanged)
	checkpoint.NativeSourceSince = seed
	require.NoError(t, repo.RecomputeRecentSegment(ctx, checkpoint, end))
	assertChannelMonitorV2Tiers(t, db, 3, 4)
	checkpoint, err = repo.GetRecentWindow(ctx)
	require.NoError(t, err)
	require.Equal(t, service.ChannelMonitorV2RecentWindow{}, checkpoint)
	wm, err = repo.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, end, wm.DataThrough)
	require.Equal(t, initial.BackfillCursor, wm.BackfillCursor)

	// Repair the same explicit range twice. All tiers retain the sibling minute
	// before the window and the scheduled freshness/backfill cursors stay put.
	for i := 0; i < 2; i++ {
		require.NoError(t, service.RepairChannelMonitorV2(ctx, db, repo, from, end, false))
		require.NoError(t, repo.RunManualSegment(ctx, seed))
		assertChannelMonitorV2Tiers(t, db, 3, 4)
		still, err := repo.GetAggregationWatermark(ctx)
		require.NoError(t, err)
		require.Equal(t, wm, still)
	}
	require.NoError(t, repo.QueueManualRange(ctx, day.Add(-7*24*time.Hour), day.Add(-7*24*time.Hour+time.Minute)))
	require.ErrorContains(t, repo.RunManualSegment(ctx, day.Add(-8*24*time.Hour)), "entire first UTC day")

	// Resume only clears policy state; no claims of restored data are made.
	window = service.ChannelMonitorV2RecentWindow{From: end, Until: end.Add(time.Minute)}
	require.NoError(t, repo.StageRecentWindow(ctx, window))
	require.NoError(t, repo.DeferRecentWindow(ctx, window, time.Now().Add(time.Hour), false))
	require.NoError(t, service.RepairChannelMonitorV2(ctx, db, repo, time.Time{}, time.Time{}, true))
	resumed, err := repo.GetRecentWindow(ctx)
	require.NoError(t, err)
	require.Equal(t, window.From, resumed.From)
	require.Equal(t, window.Until, resumed.Until)
	require.Zero(t, resumed.Attempts)
	require.True(t, resumed.RetryAfter.IsZero())
	still, err := repo.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, wm, still)
}

func assertChannelMonitorV2Tiers(t *testing.T, db *sql.DB, requests, errors int64) {
	t.Helper()
	for _, stats := range []struct {
		table, field string
		want         int64
	}{
		{"metrics", "success_requests", requests},
		{"metrics", "error_requests", errors},
		{"metrics", "input_tokens", requests * 10},
		{"user_metrics", "success_requests", requests},
		{"user_metrics", "error_requests", errors},
		{"error_metrics", "error_requests", errors},
		{"latency_histograms", "sample_count", requests * 4}, // two metrics × two audiences
	} {
		var minute, rollup int64
		require.NoError(t, db.QueryRowContext(t.Context(), fmt.Sprintf("SELECT COALESCE(SUM(%s), 0) FROM channel_monitor_v2_%s_1m", stats.field, stats.table)).Scan(&minute))
		require.Equal(t, stats.want, minute, "%s/%s minute facts", stats.table, stats.field)
		for _, tier := range channelMonitorV2FixedRollupSeconds {
			require.NoError(t, db.QueryRowContext(t.Context(), fmt.Sprintf("SELECT COALESCE(SUM(%s), 0) FROM channel_monitor_v2_%s_rollup WHERE bucket_seconds = $1", stats.field, stats.table), tier).Scan(&rollup))
			require.Equal(t, minute, rollup, "%s/%s %ds tier", stats.table, stats.field, tier)
		}
	}
}

func channelMonitorV2RecoveryDB(t *testing.T) *sql.DB {
	t.Helper()
	const schema = "monitor_v2_recovery"
	_, err := integrationDB.ExecContext(t.Context(), "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		require.NoError(t, err)
	})
	dsn, err := url.Parse(integrationDSN)
	require.NoError(t, err)
	query := dsn.Query()
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()
	db, err := sql.Open("postgres", dsn.String())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	for _, table := range []string{
		"accounts", "groups", "usage_logs", "ops_error_logs", "settings", "usage_group_rollup_state", "channel_monitor_v2_watermarks",
		"channel_monitor_v2_metrics_1m", "channel_monitor_v2_user_metrics_1m", "channel_monitor_v2_error_metrics_1m", "channel_monitor_v2_latency_histograms_1m",
		"channel_monitor_v2_metrics_rollup", "channel_monitor_v2_user_metrics_rollup", "channel_monitor_v2_error_metrics_rollup", "channel_monitor_v2_latency_histograms_rollup",
	} {
		_, err := db.ExecContext(t.Context(), "CREATE TABLE "+table+" (LIKE public."+table+" INCLUDING ALL)")
		require.NoError(t, err)
	}
	_, err = db.ExecContext(t.Context(), `
		INSERT INTO channel_monitor_v2_watermarks (id) VALUES (1);
		INSERT INTO usage_group_rollup_state (id) VALUES (1);`)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `INSERT INTO settings (key, value, updated_at)
		VALUES ($1, 'false', NOW() - INTERVAL '10 days')`, service.SettingKeyExternalLogCleanupEnabled)
	require.NoError(t, err)
	return db
}

func TestChannelMonitorV2UnprovenRecentRecoveryAfterRollbackPostgres(t *testing.T) {
	ctx := t.Context()
	db := channelMonitorV2RecoveryDB(t)
	repo := NewChannelMonitorV2Repository(db)
	now := time.Now().UTC().Truncate(time.Minute)
	continuous := now.Add(-100 * time.Minute)
	failedEnd := continuous.Add(10 * time.Minute)
	lostMinute := continuous.Add(35 * time.Minute)
	legacyEnd := now.Add(-time.Minute)
	legacyStart := legacyEnd.Add(-10 * time.Minute)
	seed := continuous.Add(-10 * time.Minute)

	seedRecoveryUsage(t, db, seed, lostMinute, legacyStart)
	require.NoError(t, legacyChannelMonitorV2RecomputeRange(ctx, db, seed, continuous))
	before, err := repo.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, continuous, before.DataThrough)
	pending := service.ChannelMonitorV2RecentWindow{From: continuous.Add(-10 * time.Minute), Until: failedEnd}
	require.NoError(t, repo.StageRecentWindow(ctx, pending))
	require.NoError(t, repo.DeferRecentWindow(ctx, pending, time.Now().Add(-time.Minute), false))

	// Execute the legacy trailing window against the actual database. It uses
	// the same GREATEST watermark write and never reads the new checkpoint.
	require.NoError(t, legacyChannelMonitorV2RecomputeRange(ctx, db, legacyStart, legacyEnd))
	var shared time.Time
	require.NoError(t, db.QueryRowContext(ctx, `SELECT data_through FROM channel_monitor_v2_watermarks WHERE id = 1`).Scan(&shared))
	require.Equal(t, legacyEnd, shared.UTC())
	wm, err := repo.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, continuous, wm.DataThrough)
	require.Equal(t, before.LastSuccessfulAt, wm.LastSuccessfulAt)
	require.True(t, wm.LegacyAhead)
	coverage, err := (&channelMonitorV2Repository{db: db}).loadCoverage(ctx, service.ChannelMonitorV2Filter{
		Start: seed, End: legacyEnd, Bucket: 5 * time.Minute,
	})
	require.NoError(t, err)
	require.False(t, coverage.CoverageComplete)
	require.Equal(t, continuous, coverage.DataThrough)
	var lostFacts int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM channel_monitor_v2_metrics_1m WHERE bucket_start = $1`, lostMinute).Scan(&lostFacts))
	require.Zero(t, lostFacts)

	// A new worker knows the shared watermark is ahead, but cannot certify
	// older raw logs. Keep the known position and do not manufacture coverage.
	startRecoveryTestWorker(t, db, repo)
	require.Eventually(t, func() bool {
		window, err := repo.GetRecentWindow(ctx)
		return err == nil && window.RetentionBlocked
	}, 10*time.Second, 100*time.Millisecond)
	wm, err = repo.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, continuous, wm.DataThrough)
	require.Equal(t, pending.From, wm.UnresolvedRecentFrom)
	require.True(t, wm.LegacyAhead)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM channel_monitor_v2_metrics_1m WHERE bucket_start = $1`, lostMinute).Scan(&lostFacts))
	require.Zero(t, lostFacts)
}

func TestChannelMonitorV2RollbackRetainedRollupsNotRewrittenPostgres(t *testing.T) {
	ctx := t.Context()
	db := channelMonitorV2RecoveryDB(t)
	repo := NewChannelMonitorV2Repository(db)
	now := time.Now().UTC().Truncate(time.Minute)
	day := now.Truncate(24 * time.Hour).Add(-5 * 24 * time.Hour)
	covered := day.Add(2 * time.Hour)
	late := covered.Add(time.Minute)
	seedRecoveryUsage(t, db, day.Add(time.Hour), late)

	// The legacy rerun covers the old day boundary, materializes aggregates,
	// and prunes expired short-lived minute data. The daily totals outlive it.
	require.NoError(t, legacyChannelMonitorV2RecomputeRange(ctx, db, day.Add(-time.Minute), covered))
	pending := service.ChannelMonitorV2RecentWindow{From: covered, Until: covered.Add(10 * time.Minute), RebuildCoarse: true}
	require.NoError(t, repo.StageRecentWindow(ctx, pending))
	legacyEnd := now.Add(-time.Minute)
	require.NoError(t, legacyChannelMonitorV2RecomputeRange(ctx, db, legacyEnd.Add(-10*time.Minute), legacyEnd))
	var oldDaily, oldMinute int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COALESCE(SUM(success_requests), 0) FROM channel_monitor_v2_user_metrics_rollup WHERE bucket_seconds = 86400 AND bucket_start = $1`, day).Scan(&oldDaily))
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM channel_monitor_v2_user_metrics_1m WHERE bucket_start >= $1 AND bucket_start < $2`, day, day.Add(24*time.Hour)).Scan(&oldMinute))
	require.Equal(t, int64(1), oldDaily)
	require.Zero(t, oldMinute, "the old writer pruned the daily rollup's inputs")
	before, err := repo.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.True(t, before.LegacyAhead)
	require.Equal(t, covered, before.DataThrough)

	startRecoveryTestWorker(t, db, repo)
	require.Eventually(t, func() bool {
		window, err := repo.GetRecentWindow(ctx)
		return err == nil && window.RetentionBlocked
	}, 10*time.Second, 100*time.Millisecond)
	var dailyAfter, minutesAfter int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COALESCE(SUM(success_requests), 0) FROM channel_monitor_v2_user_metrics_rollup WHERE bucket_seconds = 86400 AND bucket_start = $1`, day).Scan(&dailyAfter))
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM channel_monitor_v2_user_metrics_1m WHERE bucket_start >= $1 AND bucket_start < $2`, day, day.Add(24*time.Hour)).Scan(&minutesAfter))
	require.Equal(t, oldDaily, dailyAfter)
	require.Equal(t, oldMinute, minutesAfter)
	wm, err := repo.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, covered, wm.UnresolvedRecentFrom)
	require.Equal(t, covered, wm.DataThrough, "retention block cannot publish the legacy watermark")
	require.Equal(t, before.LastSuccessfulAt, wm.LastSuccessfulAt)
	coverage, err := (&channelMonitorV2Repository{db: db}).loadCoverage(ctx, service.ChannelMonitorV2Filter{
		Start: day.Add(time.Minute), End: legacyEnd, Bucket: 24 * time.Hour,
	})
	require.NoError(t, err)
	require.False(t, coverage.CoverageComplete)
	require.Equal(t, covered, coverage.DataThrough)
	window, err := repo.GetRecentWindow(ctx)
	require.NoError(t, err)
	require.Equal(t, pending.From, window.From)
	require.Equal(t, pending.Until, window.Until)
	require.Equal(t, 1, window.Attempts, "retention failure pauses immediately")
	require.True(t, window.RetryAfter.IsZero())
	// A manual retry cannot clear uncertainty while inputs are still unusable.
	require.ErrorIs(t, repo.ResumeRecentWindow(ctx), service.ErrChannelMonitorV2RecoveryRetention)
	still, err := repo.GetRecentWindow(ctx)
	require.NoError(t, err)
	require.Equal(t, window, still)
}

func seedRecoveryUsage(t *testing.T, db *sql.DB, at ...time.Time) {
	t.Helper()
	ctx := t.Context()
	_, err := db.ExecContext(ctx, `INSERT INTO groups (id, name, platform) VALUES (1, 'fixture-group', 'fixture-platform')`)
	require.NoError(t, err)
	for i, minute := range at {
		_, err := db.ExecContext(ctx, `
			INSERT INTO usage_logs (id, user_id, api_key_id, account_id, group_id, request_id, model, input_tokens,
			                        output_tokens, first_token_ms, duration_ms, actual_cost, created_at)
			VALUES ($1, 1, 1, 1, 1, $2, 'fixture-model', 10, 2, 100, 300, 1, $3)`, i+1, fmt.Sprintf("fixture-usage-%d", i), minute)
		require.NoError(t, err)
	}
}

func startRecoveryTestWorker(t *testing.T, db *sql.DB, repo service.ChannelMonitorV2Repository) {
	t.Helper()
	worker := service.NewChannelMonitorV2Aggregator(recoveryTestWorkerRepository{repo}, db, recoveryTestWorkerRuntime{})
	t.Cleanup(worker.Stop)
	worker.Start()
}

type recoveryTestWorkerRepository struct {
	service.ChannelMonitorV2Repository
}

func (r recoveryTestWorkerRepository) GetConfig(context.Context) (*service.ChannelMonitorV2Config, error) {
	return &service.ChannelMonitorV2Config{Enabled: true, RefreshIntervalSeconds: 1}, nil
}

type recoveryTestWorkerRuntime struct{}

func (recoveryTestWorkerRuntime) GetChannelMonitorRuntime(context.Context) service.ChannelMonitorRuntime {
	return service.ChannelMonitorRuntime{Enabled: true, Mode: service.ChannelMonitorModeV2}
}

func TestChannelMonitorV2PreservesFactsAfterRawCleanupPostgres(t *testing.T) {
	for _, name := range []string{"error-delete", "error-truncate", "usage-expiry", "legacy-or-external-unproven"} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			db := channelMonitorV2RecoveryDB(t)
			repo := NewChannelMonitorV2Repository(db)
			now := time.Now().UTC().Truncate(time.Minute)
			minute := now.Add(-30 * time.Hour)
			before, covered := minute.Add(-time.Minute), minute.Add(time.Minute)
			seedRecoveryUsage(t, db, minute)
			_, err := db.ExecContext(ctx, `
				INSERT INTO ops_error_logs (id, user_id, group_id, request_id, platform, model, error_phase, error_type, status_code, created_at)
				VALUES (1, 1, 1, 'fixture-expired-error', 'fixture-platform', 'fixture-model', 'upstream', 'rate_limit', 429, $1)`, minute)
			require.NoError(t, err)
			seed := service.ChannelMonitorV2RecentWindow{From: before, Until: covered, RebuildCoarse: true, NativeSourceSince: before}
			require.NoError(t, repo.StageRecentWindow(ctx, seed))
			require.NoError(t, repo.RecomputeRecentSegment(ctx, seed, covered))
			assertChannelMonitorV2Tiers(t, db, 1, 1)
			wm, err := repo.GetAggregationWatermark(ctx)
			require.NoError(t, err)

			cut := now.Add(-24 * time.Hour)
			switch name {
			case "error-delete":
				_, err = service.ApplyNativeOpsErrorRetention(ctx, db, false, cut, 1)
				require.NoError(t, err)
				// Later relaxation cannot move an already recorded boundary backward.
				_, err = service.ApplyNativeOpsErrorRetention(ctx, db, false, now.Add(-48*time.Hour), 1)
				require.NoError(t, err)
			case "error-truncate":
				// A failed truncate must not commit its new boundary on its own.
				_, err = db.ExecContext(ctx, `
					CREATE FUNCTION fail_error_truncate() RETURNS trigger LANGUAGE plpgsql AS $$
					BEGIN RAISE EXCEPTION 'synthetic truncate failure'; END $$;
					CREATE TRIGGER fail_error_truncate BEFORE TRUNCATE ON ops_error_logs
					FOR EACH STATEMENT EXECUTE FUNCTION fail_error_truncate();`)
				require.NoError(t, err)
				_, err = service.ApplyNativeOpsErrorRetention(ctx, db, true, time.Time{}, 1)
				require.ErrorContains(t, err, "synthetic truncate failure")
				var marker sql.NullTime
				require.NoError(t, db.QueryRowContext(ctx, `SELECT ops_error_source_expired_before FROM channel_monitor_v2_watermarks WHERE id = 1`).Scan(&marker))
				require.False(t, marker.Valid)
				_, err = db.ExecContext(ctx, `DROP TRIGGER fail_error_truncate ON ops_error_logs`)
				require.NoError(t, err)
				_, err = service.ApplyNativeOpsErrorRetention(ctx, db, true, time.Time{}, 1)
				require.NoError(t, err)
				cut = covered
			case "usage-expiry":
				require.NoError(t, expireGroupUsageRollupsBefore(ctx, db, cut))
				_, err = db.ExecContext(ctx, `DELETE FROM usage_logs WHERE created_at < $1`, cut)
				require.NoError(t, err)
			case "legacy-or-external-unproven":
				// Legacy TRUNCATE has no checkpoint hook. After ownership or
				// effective policy changes, a now-longer window isn't evidence.
				_, err = db.ExecContext(ctx, `TRUNCATE ops_error_logs`)
				require.NoError(t, err)
				_, err = db.ExecContext(ctx, `UPDATE settings SET updated_at = $1 WHERE key IN ($2, $3)`,
					now.Add(-time.Minute), service.SettingKeyExternalLogCleanupEnabled, service.SettingKeyOpsAdvancedSettings)
				require.NoError(t, err)

			}
			var rawRows int64
			rawCountSQL := `SELECT COUNT(*) FROM ops_error_logs`
			if name == "usage-expiry" {
				rawCountSQL = `SELECT COUNT(*) FROM usage_logs`
			}
			require.NoError(t, db.QueryRowContext(ctx, rawCountSQL).Scan(&rawRows))
			require.Zero(t, rawRows)
			if name == "error-delete" || name == "error-truncate" {
				var marker time.Time
				require.NoError(t, db.QueryRowContext(ctx, `SELECT ops_error_source_expired_before FROM channel_monitor_v2_watermarks WHERE id = 1`).Scan(&marker))
				require.Equal(t, cut, marker.UTC())
			}

			pending := service.ChannelMonitorV2RecentWindow{From: before, Until: covered.Add(2 * time.Minute), RebuildCoarse: true, NativeSourceSince: before}
			require.NoError(t, repo.StageRecentWindow(ctx, pending))
			// Check the bound even when current process observation itself would
			// allow this range. A recorded source deletion still rules it out.
			require.ErrorIs(t, repo.RecomputeRecentSegment(ctx, pending, pending.Until), service.ErrChannelMonitorV2RecoveryRetention)
			startRecoveryTestWorker(t, db, repo)
			require.Eventually(t, func() bool {
				window, err := repo.GetRecentWindow(ctx)
				return err == nil && window.RetentionBlocked
			}, 10*time.Second, 100*time.Millisecond)
			assertChannelMonitorV2Tiers(t, db, 1, 1)
			after, err := repo.GetAggregationWatermark(ctx)
			require.NoError(t, err)
			require.Equal(t, wm.DataThrough, after.DataThrough)
			require.Equal(t, wm.LastSuccessfulAt, after.LastSuccessfulAt)
			require.Equal(t, pending.From, after.UnresolvedRecentFrom)
			require.NoError(t, repo.QueueManualRange(ctx, before, covered))
			require.ErrorIs(t, repo.RunManualSegment(ctx, before), service.ErrChannelMonitorV2RecoveryRetention)
			require.ErrorIs(t, repo.RecomputeBackfillRange(ctx, before, covered, before), service.ErrChannelMonitorV2RecoveryRetention)
		})
	}
}

func TestChannelMonitorV2InitialSourceObservationDoesNotClaimOldGapPostgres(t *testing.T) {
	ctx := t.Context()
	db := channelMonitorV2RecoveryDB(t)
	repo := NewChannelMonitorV2Repository(db)
	now := time.Now().UTC().Truncate(time.Minute)
	prior := now.Add(-20 * time.Minute)
	observed := now.Add(-15 * time.Minute)
	seedRecoveryUsage(t, db, prior.Add(-time.Minute), observed.Add(time.Minute))
	require.NoError(t, legacyChannelMonitorV2RecomputeRange(ctx, db, prior.Add(-time.Minute), prior))
	first := service.ChannelMonitorV2RecentWindow{From: observed, Until: now, ObservationGap: true, NativeSourceSince: observed}
	require.NoError(t, repo.StageRecentWindow(ctx, first))
	require.NoError(t, repo.RecomputeRecentSegment(ctx, first, now))
	wm, err := repo.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, prior, wm.UnobservedGapStart)
	require.Equal(t, observed, wm.UnobservedGapEnd)
	coverage, err := (&channelMonitorV2Repository{db: db}).loadCoverage(ctx, service.ChannelMonitorV2Filter{
		Start: prior.Add(-time.Minute), End: now, Bucket: 5 * time.Minute,
	})
	require.NoError(t, err)
	require.False(t, coverage.CoverageComplete)
	coverage, err = (&channelMonitorV2Repository{db: db}).loadCoverage(ctx, service.ChannelMonitorV2Filter{
		Start: observed, End: now, Bucket: 5 * time.Minute,
	})
	require.NoError(t, err)
	require.True(t, coverage.CoverageComplete)
}

func TestChannelMonitorV2InitialRecoveryWithMissingSourcesKeepsWatermarkPostgres(t *testing.T) {
	ctx := t.Context()
	db := channelMonitorV2RecoveryDB(t)
	repo := NewChannelMonitorV2Repository(db)
	now := time.Now().UTC().Truncate(time.Minute)
	prior := now.Add(-20 * time.Minute)
	observed := now.Add(-15 * time.Minute)
	seedRecoveryUsage(t, db, prior.Add(-time.Minute), observed.Add(time.Minute))
	require.NoError(t, legacyChannelMonitorV2RecomputeRange(ctx, db, prior.Add(-time.Minute), prior))
	// Stage the first verified starting point, then lose source custody
	// before that segment can commit. Staging is not successful coverage.
	pending := service.ChannelMonitorV2RecentWindow{From: observed, Until: now, ObservationGap: true}
	require.NoError(t, repo.StageRecentWindow(ctx, pending))
	_, err := db.ExecContext(ctx, `UPDATE settings SET value = 'true', updated_at = $1 WHERE key = $2`, now, service.SettingKeyExternalLogCleanupEnabled)
	require.NoError(t, err)

	startRecoveryTestWorker(t, db, repo)
	require.Eventually(t, func() bool {
		window, err := repo.GetRecentWindow(ctx)
		return err == nil && window.RetentionBlocked
	}, 10*time.Second, 100*time.Millisecond)
	wm, err := repo.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, prior, wm.DataThrough, "staging the initial observed epoch is not successful aggregation")
	require.Equal(t, prior, wm.UnobservedGapStart)
	require.Equal(t, observed, wm.UnobservedGapEnd)
	require.Equal(t, observed, wm.UnresolvedRecentFrom)
}

// Legacy compatibility fixture: the previous writer runs the same storage SQL
// without recording or checking the newly introduced source evidence.
func legacyChannelMonitorV2RecomputeRange(ctx context.Context, db *sql.DB, start, end time.Time) error {
	return (&channelMonitorV2Repository{db: db}).recomputeRange(ctx, start, end, nil, time.Time{}, nil)
}
