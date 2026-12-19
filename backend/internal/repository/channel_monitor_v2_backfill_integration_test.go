//go:build integration

package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2BackfillPostgres(t *testing.T) {
	ctx := t.Context()
	db := setupChannelMonitorV2CapacityCutoverDB(t)
	monitor := NewChannelMonitorV2Repository(db)
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO groups (id, name, platform) VALUES (1, 'fixture', 'fixture')`)
	exec(`INSERT INTO accounts (id, name, platform, type) VALUES (1, 'fixture', 'fixture', 'apikey')`)
	exec(`INSERT INTO channel_monitor_v2_watermarks (id) VALUES (1)`)
	add := func(id int, at time.Time) {
		t.Helper()
		exec(`INSERT INTO usage_logs
			(id, user_id, api_key_id, account_id, group_id, request_id, model, input_tokens, actual_cost, first_token_ms, created_at)
			VALUES ($1::bigint, 1, 1, 1, 1, 'sample-' || $1::bigint, 'fixture', 7, 1, 50, $2)`, id, at)
		exec(`INSERT INTO ops_error_logs
			(id, request_id, platform, group_id, user_id, model, error_phase, error_type, error_owner, status_code, created_at)
			VALUES ($1::bigint, 'error-' || $1::bigint, 'fixture', 1, 1, 'fixture', 'request', 'api_error', 'provider', 502, $2)`, id, at)
	}
	check := func(at time.Time, width time.Duration, want int) {
		t.Helper()
		for _, q := range []string{
			"SELECT sum(success_requests) FROM channel_monitor_v2_metrics_rollup WHERE ",
			"SELECT sum(error_requests) FROM channel_monitor_v2_metrics_rollup WHERE ",
			"SELECT sum(success_requests) FROM channel_monitor_v2_user_metrics_rollup WHERE user_id = 1 AND ",
			"SELECT sum(error_requests) FROM channel_monitor_v2_user_metrics_rollup WHERE user_id = 1 AND ",
			"SELECT sum(sample_count) FROM channel_monitor_v2_latency_histograms_rollup WHERE user_id = 0 AND metric = 'ttft' AND ",
			"SELECT sum(sample_count) FROM channel_monitor_v2_latency_histograms_rollup WHERE user_id = 1 AND metric = 'ttft' AND ",
			"SELECT sum(error_requests) FROM channel_monitor_v2_error_metrics_rollup WHERE error_category = 'upstream_5xx' AND ",
		} {
			var n int
			err := db.QueryRowContext(ctx, "SELECT COALESCE(("+q+"bucket_start = $1 AND bucket_seconds = $2), 0)", at, int(width.Seconds())).Scan(&n)
			require.NoError(t, err)
			require.Equal(t, want, n, "%s at %s (%s)", q, at, width)
		}
	}
	const half, day = 12 * time.Hour, 24 * time.Hour
	// Walk backwards as the aggregator does. The two short chunks starting
	// on UTC boundaries must include the later minutes of the same bucket.
	start := time.Now().UTC().Truncate(day).Add(-10 * day)
	noon, end := start.Add(half), start.Add(day)
	add(1, start)
	add(2, noon.Add(-time.Microsecond))
	add(3, noon)
	add(4, end.Add(-time.Microsecond))
	add(5, end)
	recompute := func(from, to time.Time) {
		t.Helper()
		require.NoError(t, monitor.RecomputeRange(ctx, from, to))
	}
	recompute(noon.Add(time.Hour), end.Add(time.Hour))
	check(noon, half, 0)
	check(start, day, 0)
	// A disconnected repair must not move the cursor past the missing
	// middle. Even a retry must wait for the contiguous walk to reach it.
	for range 2 {
		recompute(start, start.Add(time.Hour))
		check(start, half, 0)
		check(start, day, 0)
	}
	wm, err := monitor.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.True(t, wm.BackfillCursor.Equal(noon.Add(time.Hour)))
	recompute(noon, noon.Add(time.Hour))
	check(noon, half, 2)
	check(start, day, 0)
	recompute(start.Add(time.Hour), noon)
	for range 2 {
		recompute(start, start.Add(time.Hour))
		check(start, half, 2)
		check(noon, half, 2)
		check(start, day, 4)
	}
	wm, err = monitor.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.True(t, wm.BackfillCursor.Equal(start))
	require.True(t, wm.DataThrough.Equal(end.Add(time.Hour)))

	// Once the walk finishes, simulate missing rollups with the minute
	// tables already pruned. A recent refresh cannot revisit this day.
	cursor := start.Add(-90 * day)
	exec(`UPDATE channel_monitor_v2_watermarks
		SET backfill_cursor = $1, usage_coverage_start = $1, error_coverage_start = $1`, cursor)
	kinds := []string{"metrics", "user_metrics", "latency_histograms", "error_metrics"}
	for _, kind := range kinds {
		exec("DELETE FROM channel_monitor_v2_" + kind + "_rollup WHERE bucket_seconds IN (43200, 86400)")
	}
	floor := channelMonitorV2RetentionCutoff(time.Now(), channelMonitorV2RetentionMax)
	recompute(end, end.Add(time.Hour))
	wm, err = monitor.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.False(t, wm.UsageCoverageStart.Before(floor))
	require.False(t, wm.UsageCoverageStart.After(channelMonitorV2RetentionCutoff(time.Now(), channelMonitorV2RetentionMax)))
	require.Equal(t, wm.UsageCoverageStart, wm.ErrorCoverageStart)
	check(start, half, 0)
	check(start, day, 0)
	for _, kind := range kinds {
		var remaining int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM channel_monitor_v2_"+kind+"_1m").Scan(&remaining))
		require.Zero(t, remaining, kind)
	}
	// The full UTC day is still reproducible from source. Concurrent copies
	// serialize on the watermark and must not double-publish the same facts.
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- monitor.RecomputeRange(ctx, start, end) }()
	}
	firstErr, secondErr := <-results, <-results
	require.NoError(t, firstErr)
	require.NoError(t, secondErr)
	check(start, half, 2)
	check(noon, half, 2)
	check(start, day, 4)
	wm, err = monitor.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.True(t, wm.BackfillCursor.Equal(cursor))
	require.True(t, wm.DataThrough.Equal(end.Add(time.Hour)))

	// With the minute sources pruned, neither a boundary-aligned short
	// repair nor a cross-boundary slice can replace a complete rollup.
	recompute(start, start.Add(time.Hour))
	recompute(noon.Add(-time.Minute), noon.Add(time.Minute))
	check(start, half, 2)
	check(noon, half, 2)
	check(start, day, 4)
	cfg := service.ChannelMonitorV2Config{Platforms: []service.ChannelMonitorV2PlatformConfig{{Platform: "fixture", Enabled: true}}}
	for _, width := range []time.Duration{half, day} {
		snap, err := monitor.GetSnapshot(ctx, service.ChannelMonitorV2Filter{Start: start, End: end, Bucket: width}, cfg, true)
		require.NoError(t, err)
		require.Len(t, snap.Trend, int(day/width))
		require.EqualValues(t, 4, snap.Metrics.SuccessRequests)
		require.EqualValues(t, 4, snap.Metrics.ErrorRequests)
		require.EqualValues(t, 28, snap.Metrics.InputTokens)
	}

	// Fail the final tier after changing a source sample. Readers must still
	// see the previous half days, day and watermark together.
	before, err := monitor.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	add(6, start.Add(time.Minute))
	exec(`ALTER TABLE channel_monitor_v2_metrics_rollup
		ADD CONSTRAINT block_day CHECK (bucket_seconds <> 86400) NOT VALID`)
	require.ErrorContains(t, monitor.RecomputeRange(ctx, start, end), "block_day")
	check(start, half, 2)
	check(start, day, 4)
	after, err := monitor.GetAggregationWatermark(ctx)
	require.NoError(t, err)
	require.Equal(t, before, after)
	exec(`ALTER TABLE channel_monitor_v2_metrics_rollup DROP CONSTRAINT block_day`)
	recompute(start, end)
	check(start, half, 3)
	check(noon, half, 2)
	check(start, day, 5)
}
