//go:build integration

package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

// Every connection, including the command's unprivileged reader, uses a
// disposable socket-only cluster. No application configuration or DSN.
func fixture(t *testing.T) *sql.DB {
	t.Helper()
	root, err := os.MkdirTemp("", "usage-pg-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	bin, err := exec.Command("pg_config", "--bindir").Output()
	require.NoError(t, err)
	data := filepath.Join(root, "data")
	pg := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(filepath.Join(strings.TrimSpace(string(bin)), name), args...)
		cmd.Env = []string{"LC_ALL=C", "HOME=" + root, "PATH=" + os.Getenv("PATH")}
		require.NoError(t, cmd.Run(), name)
	}
	pg("initdb", "-D", data, "-U", "fixture", "--no-sync", "-E", "UTF8", "--auth-local=trust", "--auth-host=reject")
	pg("pg_ctl", "-D", data, "-l", filepath.Join(root, "log"), "-o", "-F -h '' -k '"+root+"'", "-w", "start")
	t.Cleanup(func() { pg("pg_ctl", "-D", data, "-m", "fast", "-w", "stop") })
	t.Setenv("PGHOST", root)
	t.Setenv("PGDATABASE", "postgres")
	t.Setenv("PGUSER", "controls_reader")
	t.Setenv("PGPASSFILE", os.DevNull)
	t.Setenv("PGPASSWORD", "")
	db, err := sql.Open("postgres", "user=fixture TimeZone=Asia/Shanghai")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	for _, file := range []string{
		"001_init.sql", "003_subscription.sql", "034_usage_dashboard_aggregation_tables.sql",
		"037_add_account_rate_multiplier.sql", "075_add_usage_log_upstream_model.sql",
		"077_add_usage_log_requested_model.sql", "081_create_channels.sql", "101_add_account_stats_pricing.sql",
		"107_add_account_cost_to_dashboard_tables.sql", "222_group_usage_daily_rollups.sql",
		"223_group_usage_rollup_timezone.sql", "248_usage_cleanup_statistics.sql",
		"251_group_usage_rollup_nonblocking_build.sql", "286_sources_user_dashboard.sql",
	} {
		raw, err := migrations.FS.ReadFile(file)
		require.NoError(t, err)
		_, err = db.Exec(string(raw))
		require.NoError(t, err, file)
	}
	_, err = db.Exec(`
		CREATE ROLE controls_reader LOGIN;
		ALTER ROLE controls_reader SET TimeZone = 'America/New_York';
		GRANT SELECT ON usage_cleanup_admin_source, usage_dashboard_daily, usage_dashboard_hourly,
			usage_dashboard_aggregation_watermark, usage_group_rollup_state, sources_user_usage_dirty,
			sources_user_usage_deferred TO controls_reader;
		INSERT INTO users(email,password_hash) VALUES ('fixture','unused');
		INSERT INTO api_keys(user_id,key,name) VALUES (1,'fixture','test');
		INSERT INTO accounts(name,platform,type) VALUES ('test','test','test');
		INSERT INTO groups(name) VALUES ('test');
		INSERT INTO usage_logs(user_id,api_key_id,account_id,model,created_at,total_cost,actual_cost) VALUES
			(1,1,1,'test','2024-02-28 15:59:59.999999Z',9,7),
			(1,1,1,'test','2024-02-28 16:00Z',9,0.0000000001),
			(1,1,1,'test','2024-02-28 16:00Z',9,0.5),
			(1,1,1,'test','2024-02-29 15:59:59.999999Z',9,0),
			(1,1,1,'test','2024-02-29 16:00Z',9,4);
		INSERT INTO usage_cleanup_user_hourly(bucket_start,sub_bucket_start,user_id,requests,actual_cost) VALUES
			('2024-02-28 16:00Z','2024-02-28 16:00Z',-1,9007199254740993,1.25),
			('2024-02-29 15:00Z','2024-02-29 15:45Z',1,2,0.125),
			('2024-02-29 16:00Z','2024-02-29 16:00Z',-1,8,1);
		INSERT INTO usage_dashboard_daily(bucket_date,total_requests,actual_cost,computed_at) VALUES
			('2024-02-29',9007199254740998,1.8750000001,'2024-03-01 00:00+08'),
			('2024-03-01',9,5,'2024-03-02 00:00+08');
		INSERT INTO usage_dashboard_hourly(bucket_start,total_requests,actual_cost,computed_at) VALUES
			('2024-02-28 16:00Z',9007199254740995,1.7500000001,'2024-02-29 01:00+08'),
			('2024-02-29 15:00Z',3,0.125,'2024-03-01 00:00+08');
		UPDATE usage_group_rollup_state SET closed_before='2024-03-02';
		UPDATE usage_dashboard_aggregation_watermark SET last_aggregated_at='2024-03-02 00:00+08';`)
	require.NoError(t, err)
	return db
}

func TestPostgresControls(t *testing.T) {
	db := fixture(t)
	execSQL := func(q string) {
		t.Helper()
		_, err := db.Exec(q)
		require.NoError(t, err)
	}
	args := []string{"-date", "2024-02-29", "-as-of", "2024-03-02T00:00:00+08:00"}
	read := func(a []string, diagnostic string) record {
		t.Helper()
		var out, diag bytes.Buffer
		require.NoError(t, run(a, &out, &diag))
		var result record
		result.revision = &revision{}
		require.NoError(t, json.Unmarshal(out.Bytes(), &result))
		require.Equal(t, diagnostic == "", result.Matched)
		if diagnostic == "" {
			require.Empty(t, diag.String())
		} else {
			require.Contains(t, diag.String(), diagnostic)
		}
		return result
	}

	// Make the target selective on both sides of the real UNION ALL view.
	execSQL(`INSERT INTO usage_logs(user_id,api_key_id,account_id,model,created_at)
		SELECT 1,1,1,'past',h FROM generate_series('2020-01-01'::timestamptz,'2021-01-01','1 hour') h;
		INSERT INTO usage_cleanup_user_hourly(bucket_start,sub_bucket_start,user_id,requests)
		SELECT h,h,1,1 FROM generate_series('2019-01-01'::timestamptz,'2020-01-01','1 hour') h;
		ANALYZE usage_logs;
		ANALYZE usage_cleanup_user_hourly;`)
	o, err := parseOptions(args)
	require.NoError(t, err)
	var plan string
	require.NoError(t, db.QueryRow("EXPLAIN (ANALYZE, FORMAT JSON) "+controlSQL,
		o.start, o.end, o.cutoff, o.date).Scan(&plan))
	require.Contains(t, plan, "idx_usage_logs_created_at")
	require.Contains(t, plan, "usage_cleanup_user_sub_bucket_idx")

	day := read(args, "")
	require.Equal(t, "9007199254740998", day.Requests.String())
	require.Equal(t, "1.8750000001", day.Spend)
	require.Equal(t, args[3], day.AsOf)
	require.True(t, day.Complete)
	require.Regexp(t, revisionForm, day.SourceRevision)
	require.Equal(t, day, read(args, ""))
	other := read([]string{"-date", "2024-03-01", "-as-of", args[3]}, "")
	require.Equal(t, "9", other.Requests.String())
	require.Equal(t, "5", other.Spend)
	atEnd := read([]string{"-date", args[1], "-as-of", "2024-02-29T16:00:00Z"}, "")
	require.Equal(t, day.SourceRevision, atEnd.SourceRevision)
	check := append(args, "-expect-revision", day.SourceRevision)
	require.Equal(t, day, read(check, ""))

	for _, tc := range []struct{ set, undo, gap string }{
		{`INSERT INTO sources_user_usage_dirty(zone,bucket_start) VALUES ('Asia/Shanghai','2024-02-29')`,
			`DELETE FROM sources_user_usage_dirty`, "dirty_or_deferred"},
		{`INSERT INTO sources_user_usage_deferred VALUES ('Asia/Shanghai','2024-02-29 23:00',now())`,
			`DELETE FROM sources_user_usage_deferred`, "dirty_or_deferred"},
		{`UPDATE usage_dashboard_aggregation_watermark SET last_aggregated_at='2024-02-29'`,
			`UPDATE usage_dashboard_aggregation_watermark SET last_aggregated_at='2024-03-02'`, "watermark_invalid"},
		{`UPDATE usage_dashboard_aggregation_watermark SET last_aggregated_at='infinity'`,
			`UPDATE usage_dashboard_aggregation_watermark SET last_aggregated_at='2024-03-02'`, "watermark_invalid"},
		{`UPDATE usage_group_rollup_state SET closed_before='infinity'`,
			`UPDATE usage_group_rollup_state SET closed_before='2024-03-02'`, "day_not_closed"},
		{`UPDATE usage_group_rollup_state SET timezone_name='UTC'`,
			`UPDATE usage_group_rollup_state SET timezone_name='Asia/Shanghai'`, "day_not_closed"},
		{`UPDATE usage_group_rollup_state SET build_dirty_from='2024-02-29'`,
			`UPDATE usage_group_rollup_state SET build_dirty_from=NULL`, "day_not_closed"},
		{`UPDATE usage_dashboard_daily SET computed_at='2024-03-02 00:00:00.000001' WHERE bucket_date='2024-02-29'`,
			`UPDATE usage_dashboard_daily SET computed_at='2024-03-01' WHERE bucket_date='2024-02-29'`, "daily_rollup_outside_cutoff"},
		{`UPDATE usage_dashboard_hourly SET actual_cost=actual_cost+1`,
			`UPDATE usage_dashboard_hourly SET actual_cost=actual_cost-1`, "hourly_totals_mismatch"},
	} {
		execSQL(tc.set)
		require.False(t, read(args, tc.gap).Complete)
		execSQL(tc.undo)
	}
	require.Equal(t, day, read(check, ""))
	require.False(t, read([]string{"-date", "2024-02-27", "-as-of", args[3]}, "missing_daily_rollup").Complete)

	// The real group trigger withdraws publication even if day totals agree.
	execSQL(`UPDATE usage_logs SET group_id=1 WHERE created_at='2024-02-28 16:00Z'`)
	require.False(t, read(check, "day_not_closed").Complete)
	execSQL(`UPDATE usage_logs SET group_id=NULL WHERE group_id=1;
		UPDATE usage_group_rollup_state SET closed_before='2024-03-02'`)

	// A late, ungrouped zero-cost record bypasses group invalidation.
	execSQL(`INSERT INTO usage_logs(user_id,api_key_id,account_id,model,created_at)
		VALUES (1,1,1,'late','2024-02-29 12:00')`)
	late := read(args, "daily_totals_mismatch")
	require.Equal(t, "9007199254740999", late.Requests.String())
	require.NotEqual(t, day.SourceRevision, late.SourceRevision)
	execSQL(`DELETE FROM usage_logs WHERE model='late'`)

	// A daily correction can also retain the original computed_at.
	execSQL(`UPDATE usage_dashboard_daily SET actual_cost=actual_cost+0.0000000001 WHERE bucket_date='2024-02-29'`)
	stale := read(check, "daily_totals_mismatch")
	require.Equal(t, day.Spend, stale.Spend)
	require.NotEqual(t, day.SourceRevision, stale.SourceRevision)
	execSQL(`UPDATE usage_dashboard_daily SET actual_cost=actual_cost-0.0000000001 WHERE bucket_date='2024-02-29'`)

	// Equal timestamps and offsetting corrections keep both day and hour totals.
	execSQL(`UPDATE usage_logs SET actual_cost=CASE WHEN actual_cost=0.5 THEN 0.25 ELSE 0.2500000001 END
		WHERE created_at='2024-02-28 16:00Z'`)
	revised := read(check, "revision_changed")
	require.Equal(t, day.Spend, revised.Spend)
	require.NotEqual(t, day.SourceRevision, revised.SourceRevision)
	require.True(t, revised.Complete)
	legacy := read(append(check, "-legacy"), "revision_changed")
	require.Empty(t, legacy.SourceRevision)

	// A retention transaction moves, rather than copies, the remaining source.
	moving, err := db.Begin()
	require.NoError(t, err)
	defer func() { _ = moving.Rollback() }()
	_, err = moving.Exec(`WITH moved AS (
		DELETE FROM usage_logs WHERE created_at>='2024-02-29' AND created_at<'2024-03-01'
		RETURNING created_at,user_id,actual_cost)
		INSERT INTO usage_cleanup_user_hourly(bucket_start,sub_bucket_start,user_id,requests,actual_cost)
		SELECT date_trunc('hour',created_at),date_bin('15 minutes',created_at,'2024-02-29'),user_id,count(*),sum(actual_cost)
		FROM moved GROUP BY 1,2,3
		ON CONFLICT(bucket_start,sub_bucket_start,user_id) DO UPDATE SET
			requests=usage_cleanup_user_hourly.requests+excluded.requests,
			actual_cost=usage_cleanup_user_hourly.actual_cost+excluded.actual_cost;
		DELETE FROM usage_dashboard_hourly;`)
	require.NoError(t, err)
	require.Equal(t, revised.SourceRevision, read(args, "").SourceRevision)
	require.NoError(t, moving.Commit())
	archived := read(args, "")
	require.Equal(t, day.Requests, archived.Requests)
	require.Equal(t, day.Spend, archived.Spend)
	require.NotEqual(t, revised.SourceRevision, archived.SourceRevision)

	var out, diag bytes.Buffer
	require.Error(t, run([]string{"-date", args[1], "-as-of", "9999-01-01T00:00:00Z"}, &out, &diag))
	execSQL(`REVOKE SELECT ON usage_cleanup_admin_source FROM controls_reader`)
	require.Error(t, run(args, &out, &diag))
	execSQL(`GRANT SELECT ON usage_cleanup_admin_source TO controls_reader;
		UPDATE usage_cleanup_user_hourly SET requests=-1 WHERE sub_bucket_start='2024-02-29'`)
	require.Error(t, run(args, &out, &diag))
	execSQL(`UPDATE usage_cleanup_user_hourly SET requests=1,actual_cost='NaN' WHERE sub_bucket_start='2024-02-29'`)
	require.Error(t, run(args, &out, &diag))
	require.Empty(t, out.String())
	require.Empty(t, diag.String())
}
