//go:build integration || dashboardpg

package repository

import (
	"database/sql"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

// Use the production administrator view to exercise retention, not a mock
// that treats the remaining raw rows as the entire history.
func sourcesSpendPostgres(t *testing.T) *sql.DB {
	t.Helper()
	db := sourcesDashboardPostgres(t)
	_, err := db.Exec(`ALTER TABLE usage_logs ADD COLUMN account_stats_cost numeric, ADD COLUMN account_rate_multiplier numeric,
  ADD COLUMN requested_model text, ADD COLUMN upstream_model text, ADD COLUMN model text`)
	require.NoError(t, err)
	schema, err := migrations.FS.ReadFile("248_usage_cleanup_statistics.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(schema))
	require.NoError(t, err)
	return db
}

func TestSourcesUserCumulativeSpendPublishedDays(t *testing.T) {
	if timezone.Name() == "Local" {
		previous := time.Local
		require.NoError(t, timezone.Init("Europe/Berlin"))
		t.Cleanup(func() {
			time.Local = previous
			require.NoError(t, timezone.Init("Local"))
		})
	}
	ctx := t.Context()
	db := sourcesSpendPostgres(t)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	migration, err := migrations.FS.ReadFile("286_sources_user_dashboard.sql")
	require.NoError(t, err)
	exec(string(migration))
	reader := newUsageLogRepositoryWithSQL(nil, db)
	zone := sourcesDashboardZone()
	before := time.Date(2025, 10, 27, 0, 0, 0, 0, timezone.Location())
	day := func(n int) time.Time { return before.AddDate(0, 0, n) }
	load := func() *service.BatchUserCumulativeSpend {
		t.Helper()
		got, err := reader.GetBatchUserCumulativeSpend(ctx, []int64{2, 1, 2, -1}, before.UTC())
		require.NoError(t, err)
		return got
	}
	mark := func(z string, n int) {
		t.Helper()
		exec(sourcesUserDashboardCoveredSQL, z, "day", day(n), day(n+1))
	}
	insert := func(z string, n int, user, group int, cost float64) {
		t.Helper()
		exec("INSERT INTO sources_user_usage_daily "+sourcesUserDashboardColumns+
			" VALUES($1,$2,$3,$4,1,1,0,0,0,0,9,$5,0,0,1,0,8,0)", z, day(n), user, group, cost)
	}
	// Wrong zone, unpublished, hourly-only, withdrawn, and open days.
	mark("other", -1)
	insert("other", -1, 1, 1, 1)
	insert(zone, -4, 1, 1, 1)
	exec(sourcesUserDashboardCoveredSQL, zone, "hour", day(-3), day(-3).Add(time.Hour))
	insert(zone, -3, 1, 1, 1)
	mark(zone, -2)
	exec("INSERT INTO sources_user_usage_dirty(zone,bucket_start) VALUES ($1,$2)", zone, day(-2))
	insert(zone, -2, 1, 1, 1)
	mark(zone, 0)
	insert(zone, 0, 1, 1, 1)
	require.Equal(t, &service.BatchUserCumulativeSpend{Zone: zone, AsOf: before.UTC(), ActualCost: map[int64]float64{1: 0, 2: 0}}, load())

	// A published empty day means zero. A gap between days is not coverage.
	mark(zone, -61)
	require.Equal(t, map[int64]float64{1: 0, 2: 0}, load().ActualCost)
	mark(zone, -60)
	insert(zone, -60, 1, 1, 0.125)
	mark(zone, -1)
	insert(zone, -1, 1, 1, 0.25)
	insert(zone, -1, 1, 2, 0.5)
	insert(zone, -1, 3, 1, 1)
	require.Equal(t, &service.BatchUserCumulativeSpend{
		Zone: zone, AsOf: before.UTC(), StartDate: day(-61).Format(time.DateOnly), EndDate: day(-1).Format(time.DateOnly),
		CoveredDays: 3, ActualCost: map[int64]float64{1: 0.875, 2: 0},
	}, load())
}

func TestSourcesUserAmountSortBeforePagination(t *testing.T) {
	db := sourcesSpendPostgres(t)
	ctx := t.Context()
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(`
		CREATE TABLE users(id bigint PRIMARY KEY, status text, total_recharged numeric NOT NULL);
		INSERT INTO users VALUES (1,'active',9), (2,'active',2), (3,'active',2),
			(4,'active',0), (5,'disabled',100), (6,'active',8);`)
	page := func(key, direction string, offset int) []int64 {
		t.Helper()
		b := entsql.Dialect(dialect.Postgres)
		u := b.Table("users")
		q := b.Select(u.C("id")).From(u).Where(entsql.EQ(u.C("status"), "active"))
		for _, order := range userListOrder(pagination.PaginationParams{SortBy: key, SortOrder: direction}) {
			order(q)
		}
		sql, args := q.Limit(2).Offset(offset).Query()
		rows, err := db.QueryContext(ctx, sql, args...)
		require.NoError(t, err, sql)
		defer func() { _ = rows.Close() }()
		var ids []int64
		for rows.Next() {
			var id int64
			require.NoError(t, rows.Scan(&id))
			ids = append(ids, id)
		}
		require.NoError(t, rows.Err())
		return ids
	}
	// The native total must work without dashboard tables.
	require.Equal(t, []int64{1, 6}, page("total_recharged", "desc", 0))
	require.Equal(t, []int64{4, 2}, page("total_recharged", "asc", 0))
	require.Equal(t, []int64{3, 6}, page("total_recharged", "asc", 2))

	migration, err := migrations.FS.ReadFile("286_sources_user_dashboard.sql")
	require.NoError(t, err)
	exec(string(migration))
	zone := sourcesDashboardZone()
	today := service.GroupUsageTodayStart(timezone.Now()).In(timezone.Location())
	day := func(n int) time.Time { return today.AddDate(0, 0, n) }
	add := func(z string, n int, uid, group int, cost string) {
		t.Helper()
		exec("INSERT INTO sources_user_usage_daily "+sourcesUserDashboardColumns+
			" VALUES($1,$2,$3,$4,1,1,0,0,0,0,1,$5,0,0,0,0,0,0)", z, day(n), uid, group, cost)
	}
	add(zone, -1, 1, 1, "1")
	add(zone, -1, 3, 1, "2")
	add(zone, -1, 3, 2, "3")
	add(zone, -60, 2, 1, "5")
	add(zone, -1, 5, 1, "10")
	add(zone, -1, 6, 1, "4.999")
	add(zone, 0, 4, 1, "10")
	add(zone, -2, 4, 1, "10")
	add(zone, -3, 4, 1, "10")
	add("other", -1, 4, 1, "10")
	require.Equal(t, []int64{6, 4}, page("total_spent", "desc", 0))
	for _, n := range []int{-60, -2, -1, 0} {
		exec(sourcesUserDashboardCoveredSQL, zone, "day", day(n), day(n+1))
	}
	exec("INSERT INTO sources_user_usage_dirty(zone,bucket_start) VALUES ($1,$2)", zone, day(-2))
	exec(sourcesUserDashboardCoveredSQL, "other", "day", day(-1), day(0))
	// The two highest totals tie across groups and dates. The next one
	// rounds to the same displayed value but must sort by exact cost.
	require.Equal(t, []int64{3, 2}, page("total_spent", "desc", 0))
	require.Equal(t, []int64{6, 1}, page("total_spent", "desc", 2))
	require.Equal(t, []int64{4}, page("total_spent", "desc", 4))
	require.Equal(t, []int64{4, 1}, page("total_spent", "asc", 0))
	require.Equal(t, []int64{6, 2}, page("total_spent", "asc", 2))
	require.Equal(t, []int64{3}, page("total_spent", "asc", 4))

	// A newly active user with only today's raw usage ranks ahead of all
	// published spend. An older uncovered range also affects the order.
	exec("INSERT INTO usage_logs(user_id,created_at,actual_cost) VALUES(4,$1,7),(6,$2,2),(1,$3,80),(5,$1,10)", today, day(-850), day(1))
	require.Equal(t, []int64{4, 6}, page("total_spent", "desc", 0))
	require.Equal(t, []int64{3, 2}, page("total_spent", "desc", 2))
	require.Equal(t, []int64{1, 2}, page("total_spent", "asc", 0))
	reader := newUsageLogRepositoryWithSQL(nil, db)
	costs, err := reader.GetBatchUserCumulativeSpend(ctx, []int64{4, 6, 3, 2, 1}, timezone.Now())
	require.NoError(t, err)
	require.Equal(t, map[int64]float64{4: 7, 6: 6.999, 3: 5, 2: 5, 1: 1}, costs.ActualCost)
	exec(`INSERT INTO usage_cleanup_user_hourly(bucket_start,sub_bucket_start,user_id,actual_cost)
		VALUES($1,$1,1,20)`, day(-900))
	require.Equal(t, []int64{1, 4}, page("total_spent", "desc", 0))
	require.Equal(t, []int64{2, 3}, page("total_spent", "asc", 0))

}

// A complete day takes precedence over its still-present hours. Unpublished,
// withdrawn, and current intervals fall back only to the uncovered raw range.
func TestSourcesUserCumulativeSpendAllAvailable(t *testing.T) {
	db := sourcesSpendPostgres(t)
	ctx := t.Context()
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	migration, err := migrations.FS.ReadFile("286_sources_user_dashboard.sql")
	require.NoError(t, err)
	exec(string(migration))
	zone := sourcesDashboardZone()
	location, err := time.LoadLocation(zone)
	require.NoError(t, err)
	day := time.Date(2025, 10, 27, 0, 0, 0, 0, location)
	old := day.AddDate(-4, 0, 0)
	prev := day.AddDate(0, 0, -1)
	dirty := day.AddDate(0, 0, -2)
	until := day.Add(2*time.Hour + time.Minute)
	reader := newUsageLogRepositoryWithSQL(nil, db)
	load := func() *service.BatchUserCumulativeSpend {
		t.Helper()
		got, err := reader.GetBatchUserCumulativeSpend(ctx, []int64{2, 1, 2, 0}, until)
		require.NoError(t, err)
		require.Equal(t, until.UTC(), got.AsOf)
		return got
	}
	raw := func(at time.Time, cost int) {
		exec("INSERT INTO usage_logs(user_id,created_at,actual_cost) VALUES(1,$1,$2)", at, cost)
	}
	raw(old, 1)
	raw(dirty, 2)
	raw(prev, 4)
	raw(day, 8)
	raw(day.Add(time.Hour), 16)
	raw(day.Add(2*time.Hour), 32)
	raw(until, 64) // upper boundary excluded
	exec("INSERT INTO usage_logs(user_id,created_at,actual_cost) VALUES(3,$1,128)", old)
	got := load()
	require.Zero(t, got.CoveredDays)
	require.Equal(t, map[int64]float64{1: 63, 2: 0}, got.ActualCost)
	publish := func(grain string, start, end time.Time, cost int) {
		t.Helper()
		exec(sourcesUserDashboardCoveredSQL, zone, grain, start, end)
		table := "sources_user_usage_hourly"
		if grain == "day" {
			table = "sources_user_usage_daily"
		}
		exec("INSERT INTO "+table+" "+sourcesUserDashboardColumns+" VALUES($1,$2,1,1,1,1,0,0,0,0,99,$3,0,0,1,0,0,0)", zone, start, cost)
	}
	publish("day", prev, day, 4)
	publish("hour", prev, prev.Add(time.Hour), 1024)
	publish("day", dirty, prev, 2048)
	publish("hour", dirty, dirty.Add(time.Hour), 4096)
	exec("INSERT INTO sources_user_usage_dirty(zone,bucket_start) VALUES($1,$2)", zone, dirty)
	publish("hour", day, day.Add(time.Hour), 8)
	publish("hour", day.Add(2*time.Hour), day.Add(3*time.Hour), 512)
	got = load()
	require.Equal(t, 1, got.CoveredDays)
	require.Equal(t, map[int64]float64{1: 63, 2: 0}, got.ActualCost)
	// A retained summary remains usable without its source, and an additional
	// record in the unsealed hour is reflected at the next read.
	exec("DELETE FROM usage_logs WHERE created_at = $1 OR created_at=$2", prev, day)
	raw(day.Add(2*time.Hour+time.Second), 128)
	require.Equal(t, map[int64]float64{1: 191, 2: 0}, load().ActualCost)
}

// Match the administrator's canonical source as a cleanup moves only some
// records and then the rest, even while a stale complete day is still visible.
func TestSourcesUserCumulativeSpendCleanup(t *testing.T) {
	db := sourcesSpendPostgres(t)
	ctx := t.Context()
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	schema, err := migrations.FS.ReadFile("286_sources_user_dashboard.sql")
	require.NoError(t, err)
	exec(string(schema))
	zone := sourcesDashboardZone()
	loc, err := time.LoadLocation(zone)
	require.NoError(t, err)
	day := time.Date(2025, 5, 5, 0, 0, 0, 0, loc)
	until := day.AddDate(0, 0, 1).Add(2 * time.Hour)
	old := day.AddDate(-2, 0, 0)
	h := day.AddDate(0, 0, 1)
	reader := newUsageLogRepositoryWithSQL(nil, db)
	check := func(want map[int64]float64) {
		t.Helper()
		page, err := reader.GetBatchUserCumulativeSpend(ctx, []int64{1, 2, 3}, until)
		require.NoError(t, err)
		require.Equal(t, want, page.ActualCost)
		rows, err := db.Query("SELECT user_id,SUM(actual_cost) FROM usage_cleanup_admin_source WHERE created_at<$1 GROUP BY user_id", until)
		require.NoError(t, err)
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var id int64
			var amount float64
			require.NoError(t, rows.Scan(&id, &amount))
			require.Equal(t, amount, page.ActualCost[id])
		}
		require.NoError(t, rows.Err())
	}
	exec("INSERT INTO usage_logs(user_id,created_at,actual_cost) VALUES(1,$1,2),(1,$2,3),(2,$1,4),(2,$3,5)", day, day.Add(time.Hour), h)
	exec(sourcesUserDashboardCoveredSQL, zone, "day", day, h)
	exec(sourcesUserDashboardCoveredSQL, zone, "hour", h, h.Add(time.Hour))
	exec("INSERT INTO sources_user_usage_daily "+sourcesUserDashboardColumns+" VALUES($1,$2,1,1,1,2,0,0,0,0,5,5,0,0,0,0,0,0),($1,$2,2,1,1,1,0,0,0,0,4,4,0,0,0,0,0,0)", zone, day)
	exec("INSERT INTO sources_user_usage_hourly "+sourcesUserDashboardColumns+" VALUES($1,$2,2,1,1,1,0,0,0,0,5,5,0,0,0,0,0,0)", zone, h)
	check(map[int64]float64{1: 5, 2: 9, 3: 0})
	exec("INSERT INTO usage_cleanup_user_hourly(bucket_start,sub_bucket_start,user_id,actual_cost) VALUES($1,$1,1,16),($1,$1,3,32),($2,$2,1,99)", old, until)
	move := func(uid int, at time.Time) {
		t.Helper()
		exec(`WITH moved AS (DELETE FROM usage_logs WHERE user_id=$1 AND created_at=$2 RETURNING *)
 INSERT INTO usage_cleanup_user_hourly(bucket_start,sub_bucket_start,user_id,actual_cost)
 SELECT date_trunc('hour',created_at),created_at,user_id,actual_cost FROM moved`, uid, at)
	}
	want := map[int64]float64{1: 21, 2: 9, 3: 32}
	move(1, day)
	check(want)
	// Rebuilding the user rollup from live rows excludes its archived part.
	exec("UPDATE sources_user_usage_daily SET actual_cost=3 WHERE user_id=1")
	check(want)
	move(1, day.Add(time.Hour))
	move(2, day)
	move(2, h)
	check(want)
	exec("TRUNCATE sources_user_usage_coverage,sources_user_usage_daily,sources_user_usage_hourly")
	check(want)
}
