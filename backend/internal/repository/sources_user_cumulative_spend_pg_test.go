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
	db := sourcesUserPostgres(t)
	_, err := db.Exec(`ALTER TABLE usage_logs ADD COLUMN account_stats_cost numeric, ADD COLUMN account_rate_multiplier numeric,
  ADD COLUMN requested_model text, ADD COLUMN upstream_model text, ADD COLUMN model text`)
	require.NoError(t, err)
	schema, err := migrations.FS.ReadFile("248_usage_cleanup_statistics.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(schema))
	require.NoError(t, err)
	return db
}

// Standalone tests may inherit a non-UTC OS timezone while the repository
// maps an unconfigured "Local" zone to UTC. Use an explicit site zone.
func sourcesSpendTestZone(t *testing.T, zone string) {
	t.Helper()
	if timezone.Name() == "Local" {
		previous := time.Local
		require.NoError(t, timezone.Init(zone))
		t.Cleanup(func() {
			time.Local = previous
			require.NoError(t, timezone.Init("Local"))
		})
	}
}

func TestSourcesUserCumulativeSpendPublishedDays(t *testing.T) {
	sourcesSpendTestZone(t, "Europe/Berlin")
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
	sourcesSpendTestZone(t, "Asia/Shanghai")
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

	// The archived day replaces the entire published amount. Compare values
	// beyond float64 precision: converting before the ORDER BY would tie them.
	exec(`INSERT INTO usage_cleanup_user_hourly(bucket_start,sub_bucket_start,user_id,actual_cost)
		VALUES($1,$1,2,0.00000000000000000001),($1,$1,3,5)`, day(-1))
	exec("INSERT INTO usage_logs(user_id,created_at,actual_cost) VALUES(1,$1,1),(6,$1,4.999)", day(-1))
	require.Equal(t, []int64{2, 3}, page("total_spent", "desc", 3))
	require.NoError(t, db.QueryRowContext(ctx, sourcesUserSpendFillDaySQL, zone, today).Scan(new(time.Time)))
	require.Equal(t, []int64{2, 3}, page("total_spent", "desc", 3))
	require.Equal(t, []int64{3, 2}, page("total_spent", "asc", 0))
	// A correction and its invalidation become visible together. Even before
	// repopulation, the order and displayed amount must use the new source.
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, "UPDATE usage_logs SET actual_cost=30 WHERE user_id=6 AND created_at=$1", day(-1))
	require.NoError(t, err)
	require.NoError(t, invalidateSourcesDashboardRange(ctx, tx, day(-1), today, timezone.Now()))
	require.Equal(t, []int64{1, 4}, page("total_spent", "desc", 0))
	require.NoError(t, tx.Commit())
	require.Equal(t, []int64{6, 1}, page("total_spent", "desc", 0))
	costs, err = reader.GetBatchUserCumulativeSpend(ctx, []int64{6}, timezone.Now())
	require.NoError(t, err)
	require.Equal(t, map[int64]float64{6: 32}, costs.ActualCost)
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
	var filled time.Time
	require.NoError(t, db.QueryRowContext(ctx, sourcesUserSpendFillDaySQL, zone, until).Scan(&filled))
	require.True(t, day.Equal(filled))
	check(want)
	// Rebuilding the user rollup from live rows excludes its archived part.
	exec("UPDATE sources_user_usage_daily SET actual_cost=3 WHERE user_id=1")
	check(want)
	move(1, day.Add(time.Hour))
	move(2, day)
	move(2, h)
	check(want)
	require.ErrorIs(t, db.QueryRowContext(ctx, sourcesUserSpendFillDaySQL, zone, until).Scan(&filled), sql.ErrNoRows)
	exec("TRUNCATE sources_user_usage_coverage,sources_user_usage_daily,sources_user_usage_hourly")
	check(want)
}

func TestSourcesUserCumulativeSpendDaySnapshot(t *testing.T) {
	// The clocks repeat midnight on this date in Havana.
	sourcesSpendTestZone(t, "America/Havana")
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
	first := service.GroupUsageTodayStart(time.Date(2022, 11, 6, 12, 0, 0, 0, loc)).In(loc)
	day := func(n int) time.Time { return first.AddDate(0, 0, n) }
	publish := func(n int) { exec(sourcesUserDashboardCoveredSQL, zone, "day", day(n), day(n+1)) }
	fill := func(before time.Time, want time.Time) {
		t.Helper()
		var filled time.Time
		err := db.QueryRowContext(ctx, sourcesUserSpendFillDaySQL, zone, before).Scan(&filled)
		if want.IsZero() {
			require.ErrorIs(t, err, sql.ErrNoRows)
		} else {
			require.NoError(t, err)
			require.True(t, filled.Equal(want))
		}
	}
	reader := newUsageLogRepositoryWithSQL(nil, db)
	check := func(until time.Time, want float64) {
		t.Helper()
		got, err := reader.GetBatchUserCumulativeSpend(ctx, []int64{1, 3}, until)
		require.NoError(t, err)
		require.Equal(t, map[int64]float64{1: want, 3: 0}, got.ActualCost)
		for _, id := range []int64{1, 3} {
			one, err := reader.GetBatchUserCumulativeSpend(ctx, []int64{id}, until)
			require.NoError(t, err)
			require.Equal(t, map[int64]float64{id: got.ActualCost[id]}, one.ActualCost)
		}
	}
	exec(`INSERT INTO usage_logs(user_id,created_at,actual_cost) VALUES
		(1,$1,1),(2,$1,50),(1,$2::timestamptz-interval '1 microsecond',2),(1,$2,4)`, first, day(1))
	exec(`INSERT INTO usage_cleanup_user_hourly(bucket_start,sub_bucket_start,user_id,actual_cost) VALUES
		($1,$1,1,8),($2,$2,1,16),($3,$3,1,32),($4,$4,1,64)`, first, day(1), day(2), day(3))
	// No published day, mismatched zone, partial day, dirty day, and clean
	// live-only day must not be selected by a warm-up.
	exec(sourcesUserDashboardCoveredSQL, "other", "day", first, day(1))
	exec(sourcesUserDashboardCoveredSQL, zone, "day", first, first.Add(time.Hour))
	publish(2)
	exec("INSERT INTO sources_user_usage_dirty(zone,bucket_start) VALUES ($1,$2)", zone, day(2))
	publish(4)
	fill(day(5), time.Time{})
	publish(0)
	publish(1)
	exec(sourcesUserDashboardCoveredSQL, zone, "hour", first, first.Add(time.Hour))
	exec("INSERT INTO sources_user_usage_hourly "+sourcesUserDashboardColumns+
		" VALUES($1,$2,1,1,1,1,0,0,0,0,1,100,0,0,0,0,0,0)", zone, first)
	// The last hour has no archived rows. Until the day is cached it can
	// serve its own range, then the complete day must suppress it.
	last := day(1).Add(-time.Hour)
	exec(sourcesUserDashboardCoveredSQL, zone, "hour", last, day(1))
	exec("INSERT INTO sources_user_usage_hourly "+sourcesUserDashboardColumns+
		" VALUES($1,$2,1,1,1,1,0,0,0,0,1,2,0,0,0,0,0,0)", zone, last)
	fill(day(1).Add(-time.Microsecond), time.Time{})
	check(day(4), 127)
	// Standalone warming and the scheduler use the same transaction lock.
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	var filled time.Time
	require.NoError(t, tx.QueryRowContext(ctx, sourcesUserSpendFillDaySQL, zone, day(4)).Scan(&filled))
	require.True(t, filled.Equal(day(1)))
	fill(day(4), time.Time{})
	require.NoError(t, tx.Rollback())
	fill(day(4), day(1))
	fill(day(4), first)
	fill(day(4), time.Time{})
	var numeric bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT jsonb_typeof(costs->'1')='number' AND costs='{"1":11,"2":50}'::jsonb
		FROM sources_user_spend_days WHERE zone=$1 AND bucket_start=$2`, zone, first).Scan(&numeric))
	require.True(t, numeric)
	check(day(4), 127)
	check(day(1).Add(-time.Microsecond), 9)

	// Deliberately change a live value without invalidating the day to prove
	// the fast path actually reads its snapshot. Normal corrections withdraw
	// coverage in the same transaction (covered by the sort test above).
	exec("UPDATE usage_logs SET actual_cost=10 WHERE user_id=1 AND created_at=$1", first)
	check(day(1), 11)
	exec("UPDATE sources_user_spend_days SET bucket_end=bucket_end-interval '1 second' WHERE bucket_start=$1", first)
	check(day(1), 20)
	fill(day(1), first)
	exec("UPDATE usage_logs SET actual_cost=11 WHERE user_id=1 AND created_at=$1", first)
	exec("INSERT INTO sources_user_usage_dirty(zone,bucket_start) VALUES ($1,$2)", zone, first)
	exec("UPDATE sources_user_usage_hourly SET actual_cost=999 WHERE bucket_start=$1", last)
	check(day(1), 21)
	fill(day(1), time.Time{})
	exec("UPDATE sources_user_usage_hourly SET actual_cost=2 WHERE bucket_start=$1", last)
	publish(0)
	exec("DELETE FROM sources_user_usage_dirty WHERE zone=$1 AND bucket_start=$2", zone, first)
	check(day(1), 21)
	fill(day(1), first)
	check(day(1), 21)
	exec("UPDATE usage_logs SET actual_cost=12 WHERE user_id=1 AND created_at=$1", first)
	exec("DELETE FROM sources_user_usage_coverage WHERE zone=$1 AND grain='day' AND bucket_start=$2", zone, first)
	check(day(1), 22)
	fill(day(1), time.Time{})
}
