//go:build integration

package repository

import (
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2DeltaRecomputePostgres(t *testing.T) {
	ctx := t.Context()
	db := setupChannelMonitorV2CapacityCutoverDB(t)
	monitor := NewChannelMonitorV2Repository(db)
	start := time.Now().UTC().Truncate(24 * time.Hour).Add(-12 * time.Hour)
	end := start.Add(5 * time.Minute)
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO groups (id, name, platform) VALUES (1, 'fixture', 'openai')`)
	exec(`INSERT INTO accounts (id, name, platform, type) VALUES (1, 'fixture', 'openai', 'apikey')`)
	insertUsage := func(id int, model string, at time.Time) {
		t.Helper()
		exec(`INSERT INTO usage_logs
			(id, user_id, api_key_id, account_id, group_id, request_id, model, requested_model, input_tokens, actual_cost, first_token_ms, duration_ms, created_at)
			VALUES ($1::bigint, 1, 1, 1, 1, 'usage-' || ($1::bigint)::text, $2, $2, 20, 1, 50, 100, $3)`, id, model, at)
	}
	insertError := func(id int, model string, at time.Time) {
		t.Helper()
		exec(`INSERT INTO ops_error_logs
			(id, request_id, platform, group_id, user_id, model, requested_model, error_phase, error_type, error_owner, status_code, upstream_status_code, created_at)
			VALUES ($1::bigint, 'error-' || ($1::bigint)::text, 'openai', 1, 1, $2, $2, 'request', 'rate_limit_error', 'provider', 429, 429, $3)`, id, model, at)
	}
	for i, model := range []string{"unchanged", "changed", "removed"} {
		insertUsage(i+1, model, start.Add(time.Minute))
		insertError(i+1, model, start.Add(time.Minute))
	}
	// The minute window starts exactly at the 12-hour boundary. A skipped 12-hour
	// rollup starting there must still be removed, as in a window replacement.
	exec(`INSERT INTO channel_monitor_v2_latency_histograms_rollup
		(bucket_start, bucket_seconds, platform, group_id, model, user_id, metric, upper_bound_ms, sample_count)
		VALUES ($1, 43200, 'openai', 1, 'stale', 0, 'ttft', 50, 1)`, start)
	exec(`INSERT INTO channel_monitor_v2_error_metrics_rollup
		(bucket_start, bucket_seconds, platform, group_id, model, error_category, taxonomy_version, error_requests)
		VALUES ($1, 43200, 'openai', 1, 'stale', 'rate_or_capacity', 1, 1)`, start)

	type countTable struct {
		name, countColumn string
		predicate         string
	}
	tables := []countTable{
		{"channel_monitor_v2_latency_histograms_1m", "sample_count", "user_id = 0 AND metric = 'ttft'"},
		{"channel_monitor_v2_latency_histograms_rollup", "sample_count", "user_id = 0 AND metric = 'ttft' AND bucket_seconds = 300"},
		{"channel_monitor_v2_error_metrics_1m", "error_requests", "error_category = 'rate_or_capacity'"},
		{"channel_monitor_v2_error_metrics_rollup", "error_requests", "error_category = 'rate_or_capacity' AND bucket_seconds = 300"},
	}
	read := func(table countTable, model string) (count int, rowVersion string) {
		t.Helper()
		err := db.QueryRowContext(ctx, "SELECT "+table.countColumn+", xmin::text FROM "+table.name+
			" WHERE model = $1 AND "+table.predicate, model).Scan(&count, &rowVersion)
		require.NoError(t, err)
		return count, rowVersion
	}
	requireCount := func(query string, want int) {
		t.Helper()
		var actual int
		require.NoError(t, db.QueryRowContext(ctx, query).Scan(&actual))
		require.Equal(t, want, actual)
	}

	require.NoError(t, monitor.RecomputeRange(ctx, start, end))
	before, err := monitor.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, end, before.DataThrough)
	beforeVersions := make([]string, len(tables))
	for i, table := range tables {
		count, version := read(table, "unchanged")
		require.Equal(t, 1, count, table.name)
		beforeVersions[i] = version
	}
	requireCount(`SELECT count(*) FROM channel_monitor_v2_latency_histograms_rollup WHERE model = 'stale'`, 0)
	requireCount(`SELECT count(*) FROM channel_monitor_v2_error_metrics_rollup WHERE model = 'stale'`, 0)

	// Reconcile a late sample, a newly observed model and an original sample
	// removed by source maintenance, while leaving the identical keys untouched.
	insertUsage(4, "changed", start.Add(time.Minute))
	insertError(4, "changed", start.Add(time.Minute))
	insertUsage(5, "new", start.Add(time.Minute))
	insertError(5, "new", start.Add(time.Minute))
	exec(`DELETE FROM usage_logs WHERE model = 'removed'`)
	exec(`DELETE FROM ops_error_logs WHERE model = 'removed'`)
	require.NoError(t, monitor.RecomputeRange(ctx, start, end))
	for i, table := range tables {
		count, version := read(table, "unchanged")
		require.Equal(t, 1, count, table.name)
		require.Equal(t, beforeVersions[i], version, "%s rewrote an identical row", table.name)
		count, _ = read(table, "changed")
		require.Equal(t, 2, count, table.name)
		count, _ = read(table, "new")
		require.Equal(t, 1, count, table.name)
		err := db.QueryRowContext(ctx, "SELECT "+table.countColumn+" FROM "+table.name+" WHERE model = 'removed'").Scan(&count)
		require.ErrorIs(t, err, sql.ErrNoRows, table.name)
	}
	after, err := monitor.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, end, after.DataThrough)
	require.True(t, after.LastSuccessfulAt.After(before.LastSuccessfulAt))
	for _, table := range []string{"channel_monitor_v2_metrics_1m", "channel_monitor_v2_user_metrics_1m", "channel_monitor_v2_metrics_rollup", "channel_monitor_v2_user_metrics_rollup"} {
		var computedAt time.Time
		require.NoError(t, db.QueryRowContext(ctx, "SELECT max(computed_at) FROM "+table+" WHERE model = 'unchanged'").Scan(&computedAt))
		require.True(t, computedAt.Equal(after.LastSuccessfulAt), "%s did not refresh computed_at", table)
	}

	exec(`DELETE FROM usage_logs`)
	exec(`DELETE FROM ops_error_logs`)
	require.NoError(t, monitor.RecomputeRange(ctx, start, end.Add(time.Minute)))
	for _, table := range tables {
		requireCount("SELECT count(*) FROM "+table.name, 0)
	}
	final, err := monitor.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, end.Add(time.Minute), final.DataThrough)
	require.True(t, final.LastSuccessfulAt.After(after.LastSuccessfulAt))
}
