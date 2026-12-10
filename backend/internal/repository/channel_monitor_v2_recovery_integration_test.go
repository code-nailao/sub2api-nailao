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

	seedWindow := service.ChannelMonitorV2RecentWindow{From: seed, Until: from, RebuildCoarse: true}
	require.NoError(t, repo.StageRecentWindow(ctx, seedWindow))
	require.NoError(t, repo.RecomputeRecentSegment(ctx, seedWindow, from))
	assertChannelMonitorV2Tiers(t, db, 1, 1)
	initial, err := repo.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, from, initial.DataThrough)

	window := service.ChannelMonitorV2RecentWindow{From: from, Until: end}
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
	require.NoError(t, repo.DeferRecentWindow(ctx, window, time.Now().UTC().Truncate(time.Second).Add(time.Minute)))

	// Simulate a new worker: only PostgreSQL retains the failed range and backoff.
	repo = NewChannelMonitorV2Repository(db)
	pending, err := repo.GetRecentWindow(ctx)
	require.NoError(t, err)
	require.Equal(t, from, pending.From)
	require.Equal(t, end, pending.Until)
	require.Equal(t, 1, pending.Attempts)
	require.True(t, pending.RebuildCoarse)
	require.True(t, pending.RetryAfter.After(time.Now()))
	require.ErrorIs(t, repo.DeferRecentWindow(ctx, window, time.Now()), errChannelMonitorV2CheckpointChanged)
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
		assertChannelMonitorV2Tiers(t, db, 3, 4)
		still, err := repo.GetAggregationWatermark(ctx)
		require.NoError(t, err)
		require.Equal(t, wm, still)
	}
	require.ErrorContains(t, repo.RepairRecentRange(ctx, day.Add(-7*24*time.Hour), day.Add(-7*24*time.Hour+time.Minute), day.Add(-7*24*time.Hour+time.Minute)), "entire first UTC day")

	// Resume only clears policy state; no claims of restored data are made.
	window = service.ChannelMonitorV2RecentWindow{From: end, Until: end.Add(time.Minute)}
	require.NoError(t, repo.StageRecentWindow(ctx, window))
	require.NoError(t, repo.DeferRecentWindow(ctx, window, time.Now().Add(time.Hour)))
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
		"accounts", "groups", "usage_logs", "ops_error_logs", "channel_monitor_v2_watermarks",
		"channel_monitor_v2_metrics_1m", "channel_monitor_v2_user_metrics_1m", "channel_monitor_v2_error_metrics_1m", "channel_monitor_v2_latency_histograms_1m",
		"channel_monitor_v2_metrics_rollup", "channel_monitor_v2_user_metrics_rollup", "channel_monitor_v2_error_metrics_rollup", "channel_monitor_v2_latency_histograms_rollup",
	} {
		_, err := db.ExecContext(t.Context(), "CREATE TABLE "+table+" (LIKE public."+table+" INCLUDING ALL)")
		require.NoError(t, err)
	}
	_, err = db.ExecContext(t.Context(), "INSERT INTO channel_monitor_v2_watermarks (id) VALUES (1)")
	require.NoError(t, err)
	return db
}
