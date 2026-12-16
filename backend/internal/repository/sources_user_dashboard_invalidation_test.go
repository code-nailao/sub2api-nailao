//go:build integration || dashboardpg

package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestSourcesDashboardRecomputeAndRetention(t *testing.T) {
	if timezone.Name() == "Local" {
		old := time.Local
		require.NoError(t, timezone.Init("America/New_York"))
		t.Cleanup(func() { time.Local = old; require.NoError(t, timezone.Init("Local")) })
	}
	ctx := t.Context()
	db := sourcesDashboardPostgres(t)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	number := func(q string, args ...any) int64 {
		t.Helper()
		var n int64
		require.NoError(t, db.QueryRowContext(ctx, q, args...).Scan(&n))
		return n
	}
	apply := func(name string) {
		t.Helper()
		data, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		exec(string(data))
	}
	apply("034_usage_dashboard_aggregation_tables.sql")
	apply("107_add_account_cost_to_dashboard_tables.sql")
	exec(`CREATE VIEW usage_cleanup_admin_source AS
		SELECT *, 1::bigint AS requests, total_cost AS account_cost FROM usage_logs;
		CREATE FUNCTION invalidate_group_usage_rollups_at(timestamptz,text) RETURNS void
		LANGUAGE plpgsql AS $$ BEGIN RETURN; END $$;`)
	writer := newDashboardAggregationRepositoryWithSQL(db)
	first := time.Date(2022, 11, 5, 0, 0, 0, 0, timezone.Location())
	second := first.AddDate(0, 0, 1)
	third := second.AddDate(0, 0, 1)
	after := third.AddDate(0, 0, 1)
	zone := sourcesDashboardZone()
	exec("INSERT INTO usage_logs(user_id,created_at,input_tokens) VALUES(1,$1,1),(1,$2,2),(1,$3,3)", first, second, third)
	// Existing deployments may run a recompute before the new migration.
	require.NoError(t, writer.RecomputeRange(ctx, first, second))
	apply("283_sources_user_dashboard.sql")
	for h := first; h.Before(after); h = h.Add(time.Hour) {
		require.NoError(t, writer.rebuildSourcesUserDashboardHour(ctx, h))
	}
	markers := func(day time.Time) int64 {
		return number("SELECT COUNT(*) FROM sources_user_usage_coverage WHERE zone=$1 AND bucket_start >= $2 AND bucket_start < $3", zone, day, day.AddDate(0, 0, 1))
	}
	reader := newUsageLogRepositoryWithSQL(nil, db)
	before, err := reader.readSourcesUserDays(ctx, 1, time.Time{}, after)
	require.NoError(t, err)
	valid, err := reader.validateSourcesUserHistory(ctx, 1, time.Time{}, after, before)
	require.NoError(t, err)
	require.True(t, valid)
	// A correction can keep its exact original timestamp.
	exec("UPDATE usage_logs SET input_tokens=20 WHERE created_at=$1", second)
	exec("INSERT INTO sources_user_usage_dirty(zone,bucket_start,next_hour) VALUES ($1,$2,$3)", zone, second, second.Add(time.Hour))
	require.NoError(t, writer.RecomputeRange(ctx, second, second.Add(time.Minute)))
	require.EqualValues(t, 25, markers(first))
	require.Zero(t, markers(second))
	require.EqualValues(t, 25, markers(third))
	require.EqualValues(t, 1, number("SELECT COUNT(*) FROM sources_user_usage_dirty WHERE zone=$1 AND bucket_start=$2 AND next_hour IS NULL", zone, second))
	revision := func() int64 { return number("SELECT revision FROM sources_user_usage_backfill WHERE zone=$1", zone) }
	require.EqualValues(t, 1, revision())
	valid, err = reader.validateSourcesUserHistory(ctx, 1, time.Time{}, after, before)
	require.NoError(t, err)
	require.False(t, valid)
	days, err := reader.readSourcesUserDays(ctx, 1, second, third)
	require.NoError(t, err)
	require.Len(t, days, 1)
	require.EqualValues(t, 20, days[0].InputTokens)
	// The invalidation and generation update are atomic, including at the
	// exclusive midnight boundary of a day with a possible DST transition.
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	require.NoError(t, invalidateSourcesDashboardRange(ctx, tx, first, second, time.Now()))
	require.NoError(t, tx.Rollback())
	require.EqualValues(t, 25, markers(first))
	require.EqualValues(t, 1, revision())
	for range 8 {
		require.NoError(t, writer.RefreshSourcesUserDashboard(ctx, time.Now()))
		if number("SELECT COUNT(*) FROM sources_user_usage_dirty WHERE zone=$1", zone) == 0 {
			break
		}
	}
	require.EqualValues(t, 20, number("SELECT SUM(input_tokens) FROM sources_user_usage_daily WHERE zone=$1 AND bucket_start=$2", zone, second))
	require.EqualValues(t, 1, revision())
	prune := func() {
		t.Helper()
		require.NoError(t, writer.sourcesDashboardUnit(ctx, func(ctx context.Context, tx *sql.Tx) error {
			return sourcesDashboardPrune(ctx, tx, zone, service.GroupUsageYesterdayStart(time.Now()))
		}))
	}
	exec("DELETE FROM usage_logs WHERE created_at<$1", third)
	prune()
	require.Zero(t, markers(first))
	require.Positive(t, markers(second))
	prune()
	require.Zero(t, markers(second))
	prune()
	require.Positive(t, markers(third))
	require.EqualValues(t, 3, number("SELECT SUM(input_tokens) FROM sources_user_usage_daily WHERE zone=$1", zone))
	require.EqualValues(t, 1, number("SELECT COUNT(*) FROM usage_logs"))
}
