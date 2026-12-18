//go:build integration || dashboardpg

package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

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
	db := sourcesDashboardPostgres(t)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	migration, err := migrations.FS.ReadFile("286_sources_user_dashboard.sql")
	require.NoError(t, err)
	exec(string(migration))
	// Make any accidental fallback to raw usage fail, including on no coverage.
	exec("DROP TABLE usage_logs")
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
	require.Equal(t, &service.BatchUserCumulativeSpend{Zone: zone, ActualCost: map[int64]float64{}}, load())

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
		Zone: zone, StartDate: day(-61).Format(time.DateOnly), EndDate: day(-1).Format(time.DateOnly),
		CoveredDays: 3, ActualCost: map[int64]float64{1: 0.875, 2: 0},
	}, load())
}
