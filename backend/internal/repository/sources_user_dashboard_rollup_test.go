//go:build unit || integration || dashboardpg

package repository

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Force a specific historical hour through the normal locking and publication path.
func (r *dashboardAggregationRepository) rebuildSourcesUserDashboardHour(ctx context.Context, start time.Time) error {
	b := sourcesDashboardHourAt(start)
	now := r.now()
	if b.end.After(now) {
		return nil
	}
	return r.sourcesDashboardUnit(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return sourcesDashboardPublishHour(ctx, tx, sourcesDashboardZone(), b, now)
	})
}

func TestSourcesDashboardWriterSkipsOpenAndLockedHours(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	r := newDashboardAggregationRepositoryWithSQL(db)
	now := service.GroupUsageTodayStart(time.Now()).Add(10*time.Hour + time.Minute)
	r.clock = func() time.Time { return now }
	require.NoError(t, r.rebuildSourcesUserDashboardHour(t.Context(), now))
	require.NoError(t, r.rebuildSourcesUserDashboardHour(t.Context(), now.Add(time.Hour)))
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(sourcesDashboardLockSQL)).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(false))
	mock.ExpectRollback()
	require.NoError(t, r.rebuildSourcesUserDashboardHour(t.Context(), now.Add(-time.Hour)))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestSourcesDashboardWriterRetriesBusyHoursOnly(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	r := newDashboardAggregationRepositoryWithSQL(db)
	zone := sourcesDashboardZone()
	start := service.GroupUsageYesterdayStart(time.Now())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, r.deferSourcesDashboardHour(ctx, zone, start, context.DeadlineExceeded), context.DeadlineExceeded)
	fault := errors.New("unexpected database error")
	require.ErrorIs(t, r.deferSourcesDashboardHour(t.Context(), zone, start, fault), fault)
	for _, cause := range []error{context.DeadlineExceeded, &pq.Error{Code: "57014"}, &pq.Error{Code: "55P03"}} {
		mock.ExpectBegin()
		mock.ExpectQuery(regexp.QuoteMeta(sourcesDashboardLockSQL)).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(true))
		mock.ExpectExec("SET LOCAL lock_timeout").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectExec("INSERT INTO sources_user_usage_deferred").WithArgs(zone, start).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		require.ErrorIs(t, r.deferSourcesDashboardHour(t.Context(), zone, start, cause), cause)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestSourcesDashboardWriterRollsBackBeforePublishing(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	r := newDashboardAggregationRepositoryWithSQL(db)
	b := sourcesDashboardHourAt(service.GroupUsageYesterdayStart(time.Now()))
	zone := sourcesDashboardZone()
	fault := errors.New("hour write failed")
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(sourcesDashboardLockSQL)).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(true))
	mock.ExpectExec("SET LOCAL lock_timeout").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("DELETE FROM sources_user_usage_hourly").WithArgs(zone, b.start).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec("INSERT INTO sources_user_usage_hourly").WithArgs(zone, b.start, b.end).WillReturnError(fault)
	mock.ExpectRollback()
	require.ErrorIs(t, r.rebuildSourcesUserDashboardHour(t.Context(), b.start), fault)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestSourcesDashboardHourBoundaries(t *testing.T) {
	day := service.GroupUsageTodayStart(time.Now())
	for h := day; h.Before(day.Add(48 * time.Hour)); h = h.Add(time.Hour) {
		b := sourcesDashboardHourAt(h)
		require.False(t, b.start.After(h))
		require.True(t, b.end.After(h))
		require.False(t, b.tomorrow.Before(b.end))
		require.Equal(t, b.end, sourcesDashboardHourAt(b.end).start)
		require.Equal(t, b.start, sourcesDashboardHourAt(b.end.Add(-time.Microsecond)).start)
	}
}
