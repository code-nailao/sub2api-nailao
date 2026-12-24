//go:build integration || dashboardpg

package repository

import (
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

// The recompute fixture defines its own live-only administrator view.
func sourcesDashboardPostgres(t *testing.T) *sql.DB {
	t.Helper()
	db := sourcesUserPostgres(t)
	_, err := db.Exec("CREATE TABLE usage_cleanup_user_hourly (sub_bucket_start timestamptz NOT NULL)")
	require.NoError(t, err)
	return db
}

// The same test runs in the integration suite and with -tags=dashboardpg on a
// development machine. All connections go to a new Unix-socket-only cluster.
func sourcesTemporaryPostgres(t *testing.T) *sql.DB {
	t.Helper()
	bin, err := exec.Command("pg_config", "--bindir").Output()
	require.NoError(t, err)
	bindir := strings.TrimSpace(string(bin))
	require.True(t, filepath.IsAbs(bindir))
	root, err := os.MkdirTemp("/tmp", "dashboard-pg-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	data := filepath.Join(root, "data")
	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(filepath.Join(bindir, name), args...)
		cmd.Env = []string{"LC_ALL=C", "HOME=" + root, "PATH=" + os.Getenv("PATH")}
		require.NoError(t, cmd.Run(), name)
	}
	run("initdb", "-D", data, "-U", "dashboard_test", "--no-sync", "-E", "UTF8", "--auth-local=trust", "--auth-host=reject")
	run("pg_ctl", "-D", data, "-l", filepath.Join(root, "log"), "-o", "-F -h '' -k "+root, "-w", "start")
	t.Cleanup(func() { run("pg_ctl", "-D", data, "-m", "fast", "-w", "stop") })
	t.Setenv("PGPASSFILE", os.DevNull)
	db, err := sql.Open("postgres", "host="+root+" user=dashboard_test dbname=postgres sslmode=disable TimeZone=UTC statement_timeout=10000")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}

func sourcesUserPostgres(t *testing.T) *sql.DB {
	t.Helper()
	db := sourcesTemporaryPostgres(t)
	_, err := db.Exec(`
		CREATE TABLE accounts (id bigint PRIMARY KEY, platform text);
		CREATE TABLE api_keys (user_id bigint, status text, deleted_at timestamptz);
		INSERT INTO api_keys VALUES (1,'active',NULL), (1,'inactive',NULL), (1,'active',now()), (2,'active',NULL);
		CREATE TABLE groups (id bigint PRIMARY KEY, platform text);
		CREATE TABLE usage_logs (
			id bigserial PRIMARY KEY, created_at timestamptz NOT NULL, user_id bigint NOT NULL,
			group_id bigint, account_id bigint, duration_ms integer,
			input_tokens integer NOT NULL DEFAULT 0, output_tokens integer NOT NULL DEFAULT 0,
			cache_creation_tokens integer NOT NULL DEFAULT 0, cache_read_tokens integer NOT NULL DEFAULT 0,
			total_cost numeric(20,10) NOT NULL DEFAULT 0, actual_cost numeric(20,10) NOT NULL DEFAULT 0
		);
		CREATE INDEX ON usage_logs (created_at);
		CREATE INDEX ON usage_logs (user_id, created_at);
		INSERT INTO groups VALUES (1,'direct'), (2,'composite'), (3,'');
		INSERT INTO accounts VALUES (1,'resolved'), (2,'other');`)
	require.NoError(t, err)
	schema, err := migrations.FS.ReadFile("294_sources_user_spend_days.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(schema))
	require.NoError(t, err)
	return db
}

func TestSourcesUserDashboardPostgres(t *testing.T) {
	// The integration harness sets UTC. Standalone runs also cover a 25-hour
	// local day while the database session remains in UTC.
	if timezone.Name() == "Local" {
		old := time.Local
		require.NoError(t, timezone.Init("America/New_York"))
		t.Cleanup(func() {
			time.Local = old
			require.NoError(t, timezone.Init("Local"))
		})
	}
	db := sourcesSpendPostgres(t)
	ctx := t.Context()
	execSQL := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	number := func(q string, args ...any) int64 {
		t.Helper()
		var value int64
		require.NoError(t, db.QueryRowContext(ctx, q, args...).Scan(&value))
		return value
	}
	today := timezone.Today()
	now := today.Add(10*time.Hour + 30*time.Minute)
	day := time.Date(2022, time.November, 6, 0, 0, 0, 0, timezone.Location())
	end := day.AddDate(0, 0, 1)
	last := end.Add(-time.Hour)
	execSQL(`INSERT INTO usage_logs
		(user_id,created_at,group_id,account_id,duration_ms,input_tokens,output_tokens,cache_creation_tokens,cache_read_tokens,total_cost,actual_cost)
		VALUES
		 (1,$1,1,1,10,1,2,3,4,1,0.5),
		 (1,$1::timestamptz+interval '90 minutes',2,1,NULL,3,4,5,6,1,0.25),
		 (1,$1::timestamptz+interval '150 minutes',3,1,20,4,5,6,7,1,0.125),
		 (1,$2::timestamptz-interval '1 microsecond',NULL,NULL,0,1,0,0,0,1,0.125),
		 (1,$2::timestamptz-interval '1 minute',1,2,NULL,2,0,0,0,0,0),
		 (2,$1,1,2,100,777,0,0,0,100,100),
		 (1,$3,1,2,5,9,0,0,0,1,1),
		 (1,$4,1,2,6,11,0,0,0,1,1)`, day, end, today, now)
	reader := newUsageLogRepositoryWithSQL(nil, db)
	days := func(id int64, start, stop time.Time) []sourcesUserDay {
		t.Helper()
		got, err := reader.readSourcesUserDays(ctx, id, start, stop)
		require.NoError(t, err)
		return got
	}
	cold := days(1, time.Time{}, time.Time{})
	require.Len(t, cold, 2)
	require.Equal(t, TrendDataPoint{
		Date: day.Format(time.DateOnly), Requests: 5, InputTokens: 11, OutputTokens: 11,
		CacheCreationTokens: 14, CacheReadTokens: 17, TotalTokens: 53, Cost: 4, ActualCost: 1,
	}, cold[0].TrendDataPoint)
	require.EqualValues(t, 30, cold[0].DurationSum)
	require.EqualValues(t, 3, cold[0].DurationCount)
	require.ElementsMatch(t, []PlatformDashboardStats{
		{Platform: "direct", TotalRequests: 1, TotalTokens: 10, TotalActualCost: 0.5},
		{Platform: "resolved", TotalRequests: 2, TotalTokens: 40, TotalActualCost: 0.375},
	}, cold[0].ByPlatform)
	require.EqualValues(t, 20, cold[1].TotalTokens)
	legacy, err := reader.GetUserDashboardStats(ctx, 1)
	require.NoError(t, err)

	migration, err := migrations.FS.ReadFile("286_sources_user_dashboard.sql")
	require.NoError(t, err)
	execSQL(string(migration))
	execSQL(string(migration))
	require.Equal(t, cold, days(1, time.Time{}, time.Time{}))
	newWriter := func() *dashboardAggregationRepository {
		w := newDashboardAggregationRepositoryWithSQL(db)
		w.clock = func() time.Time { return now }
		return w
	}
	writer := newWriter()
	rebuild := func(hour time.Time) {
		t.Helper()
		require.NoError(t, writer.rebuildSourcesUserDashboardHour(ctx, hour))
	}
	// A concurrent background tick cannot double-publish a bucket.
	lock, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = lock.Rollback() }()
	_, err = lock.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('sources_user_dashboard', 0))")
	require.NoError(t, err)
	rebuild(day)
	require.NoError(t, lock.Rollback())
	rebuild(now)
	require.Zero(t, number("SELECT count(*) FROM sources_user_usage_coverage"))
	rebuild(day)
	rebuild(today)
	require.Equal(t, cold, days(1, time.Time{}, time.Time{}))
	require.Equal(t, cold[1:], days(1, today.AddDate(0, 0, -729), today.AddDate(0, 0, 1)))

	// A fresh writer resumes partial coverage. One missing hour must keep
	// the day unpublished, even when most hours contain no data.
	writer = newWriter()
	for h := day.Add(time.Hour); h.Before(last); h = h.Add(time.Hour) {
		rebuild(h)
	}
	require.Zero(t, number("SELECT count(*) FROM sources_user_usage_coverage WHERE grain='day'"))
	execSQL("ALTER TABLE sources_user_usage_daily ADD CONSTRAINT block_publish CHECK(false) NOT VALID")
	require.Error(t, writer.rebuildSourcesUserDashboardHour(ctx, last))
	require.Zero(t, number("SELECT count(*) FROM sources_user_usage_coverage WHERE bucket_start=$1", last))
	require.Zero(t, number("SELECT count(*) FROM sources_user_usage_hourly WHERE bucket_start=$1", last))
	require.Equal(t, cold[:1], days(1, day, end))
	execSQL("ALTER TABLE sources_user_usage_daily DROP CONSTRAINT block_publish")
	rebuild(last)
	rebuild(last)
	require.EqualValues(t, 1, number("SELECT count(*) FROM sources_user_usage_coverage WHERE grain='day' AND bucket_start=$1 AND bucket_end=$2", day, end))
	const requests = "SELECT COALESCE(sum(requests),0) FROM sources_user_usage_daily WHERE user_id=1 AND bucket_start=$1"
	require.EqualValues(t, 5, number(requests, day))
	require.Equal(t, cold, days(1, time.Time{}, time.Time{}))
	other := days(2, day, end)
	require.Len(t, other, 1)
	require.EqualValues(t, 777, other[0].TotalTokens)
	fast := newUsageLogRepositoryWithSQL(nil, db)
	fast.userDashboard = newSourcesDashboardCache(nil, fast.validateSourcesUserHistory)
	optimized, err := fast.GetUserDashboardStats(ctx, 1)
	require.NoError(t, err)
	// RPM and TPM are live and can cross their moving boundary between reads.
	legacy.Rpm, legacy.Tpm = optimized.Rpm, optimized.Tpm
	require.Equal(t, legacy, optimized)
	cal, err := fast.GetUsageTrendWithUsageFilters(ctx, today.AddDate(0, 0, -729), today.AddDate(0, 0, 1), "day", UsageLogFilters{UserID: 1})
	require.NoError(t, err)
	require.Equal(t, []TrendDataPoint{cold[1].TrendDataPoint}, cal)
	require.Empty(t, days(3, day, end))

	// A late insert or deletion overrides a stale rollup until repaired.
	execSQL("INSERT INTO usage_logs(user_id,created_at,input_tokens) VALUES(1,$1,17)", day.Add(time.Minute))
	late := days(1, day, end)
	require.Len(t, late, 1)
	require.EqualValues(t, 70, late[0].TotalTokens)
	require.EqualValues(t, 1, number("SELECT count(*) FROM sources_user_usage_dirty WHERE bucket_start=$1", day))
	rebuild(day)
	require.EqualValues(t, 6, number(requests, day))
	require.Equal(t, late, days(1, day, end))
	// The same number of source rows does not imply the same history.
	execSQL("DELETE FROM usage_logs WHERE user_id=1 AND input_tokens=17")
	execSQL("INSERT INTO usage_logs(user_id,created_at,input_tokens) VALUES(1,$1,23)", day.Add(2*time.Minute))
	replaced := days(1, day, end)
	require.Len(t, replaced, 1)
	require.EqualValues(t, 76, replaced[0].TotalTokens)
	valid, err := reader.validateSourcesUserHistory(ctx, 1, time.Time{}, today, late)
	require.NoError(t, err)
	require.False(t, valid)
	execSQL("DELETE FROM usage_logs WHERE user_id=1 AND input_tokens=23")
	require.Equal(t, cold[:1], days(1, day, end))
	rebuild(day)
	require.EqualValues(t, 5, number(requests, day))
	valid, err = reader.validateSourcesUserHistory(ctx, 1, time.Time{}, today, cold[:1])
	require.NoError(t, err)
	require.True(t, valid)
	execSQL("UPDATE accounts SET platform='remapped' WHERE id=1")
	valid, err = reader.validateSourcesUserHistory(ctx, 1, time.Time{}, today, cold[:1])
	require.NoError(t, err)
	require.False(t, valid)
	current := days(1, day, end)
	require.Len(t, current, 1)
	require.Contains(t, current[0].ByPlatform, PlatformDashboardStats{Platform: "remapped", TotalRequests: 2, TotalTokens: 40, TotalActualCost: 0.375})
	execSQL("DELETE FROM usage_logs WHERE user_id=1 AND created_at < $1", end)
	require.Empty(t, days(1, day, end))
	require.Equal(t, other, days(2, day, end))
	// Repair is resumable even if a day lost every row for the user.
	for range 16 {
		require.NoError(t, newWriter().RefreshSourcesUserDashboard(ctx, now))
		if number("SELECT count(*) FROM sources_user_usage_dirty WHERE bucket_start=$1", day) == 0 {
			break
		}
	}
	require.Zero(t, number("SELECT count(*) FROM sources_user_usage_dirty WHERE bucket_start=$1", day))
	require.Zero(t, number(requests, day))
	require.Equal(t, cold[1:], days(1, time.Time{}, time.Time{}))

	// A shorter spring day must publish without waiting for a nonexistent hour.
	spring := time.Date(2022, time.March, 13, 0, 0, 0, 0, timezone.Location())
	next := spring.AddDate(0, 0, 1)
	execSQL("INSERT INTO usage_logs(user_id, created_at,input_tokens) VALUES (1,$1,1),(1,$2,3)", next.Add(-time.Second), next)
	for h := spring; h.Before(next); h = h.Add(time.Hour) {
		rebuild(h)
	}
	require.EqualValues(t, 1, number(requests, spring))
	springDays := days(1, spring, next)
	require.Len(t, springDays, 1)
	require.EqualValues(t, 1, springDays[0].TotalTokens)
	require.Equal(t, spring.Format(time.DateOnly), springDays[0].Date)
}

func TestSourcesUserDashboardSpendFill(t *testing.T) {
	sourcesSpendTestZone(t, "America/New_York")
	db := sourcesSpendPostgres(t)
	ctx := t.Context()
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	count := func(query string, want int) {
		t.Helper()
		var n int
		require.NoError(t, db.QueryRowContext(ctx, query).Scan(&n))
		require.Equal(t, want, n)
	}
	schema, err := migrations.FS.ReadFile("286_sources_user_dashboard.sql")
	require.NoError(t, err)
	exec(string(schema))
	zone := sourcesDashboardZone()
	first := time.Date(2022, time.March, 13, 0, 0, 0, 0, timezone.Location())
	day := func(n int) time.Time { return first.AddDate(0, 0, n) }
	now := day(4).Add(10 * time.Hour)
	for _, n := range []int{0, 1} {
		exec(sourcesUserDashboardCoveredSQL, zone, "day", day(n), day(n+1))
		exec("INSERT INTO usage_logs(user_id,created_at,actual_cost) VALUES (1,$1,2)", day(n))
		exec(`INSERT INTO usage_cleanup_user_hourly(bucket_start,sub_bucket_start,user_id,actual_cost)
			VALUES ($1,$1,1,3)`, day(n))
	}
	const cached = "SELECT COUNT(*) FROM sources_user_spend_days"
	writer := newDashboardAggregationRepositoryWithSQL(db)
	// A cache failure is reported only after the normal work has committed.
	exec("ALTER TABLE sources_user_spend_days ADD CONSTRAINT block_fill CHECK(false) NOT VALID")
	require.Error(t, writer.RefreshSourcesUserDashboard(ctx, now))
	count("SELECT COUNT(*) FROM sources_user_usage_coverage WHERE grain='hour'", 8)
	count(cached, 0)
	exec("ALTER TABLE sources_user_spend_days DROP CONSTRAINT block_fill")
	require.NoError(t, writer.RefreshSourcesUserDashboard(ctx, now))
	count(cached, 1)
	require.NoError(t, writer.RefreshSourcesUserDashboard(ctx, now))
	count(cached, 2)
	count(`SELECT COUNT(*) FROM sources_user_spend_days s JOIN sources_user_usage_coverage c
		USING(zone,bucket_start,bucket_end,refreshed_at)
		WHERE c.grain='day' AND s.costs='{"1":5}'::jsonb`, 2)
	// Expired source days follow the original coverage retention policy.
	exec("DELETE FROM usage_logs WHERE created_at < $1", day(1))
	require.NoError(t, writer.RefreshSourcesUserDashboard(ctx, now))
	count(cached, 1)
}
