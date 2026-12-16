//go:build unit

package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestSourcesUserDashboardReader(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	repo := newUsageLogRepositoryWithSQL(nil, db)
	zone := sourcesDashboardZone()
	day := time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)
	columns := []string{"day", "requests", "input", "output", "creation", "read", "tokens", "cost", "actual", "duration", "measured", "signature", "platforms", "refs", "repair", "revision"}
	expected := sourcesUserDay{
		TrendDataPoint: TrendDataPoint{Date: "2025-03-01", Requests: 2, InputTokens: 3, OutputTokens: 4, CacheCreationTokens: 1, CacheReadTokens: 2, TotalTokens: 10, Cost: 1, ActualCost: 0.5},
		DurationSum:    7, DurationCount: 1, SourceSignature: "9223372036854775808",
		PlatformSources: []sourcesDashboardPlatformSource{{GroupID: 3, AccountID: 4, Platform: "direct"}},
		ByPlatform:      []PlatformDashboardStats{{Platform: "direct", TotalRequests: 1, TotalTokens: 10, TotalActualCost: 0.5}},
	}
	result := func() *sqlmock.Rows {
		return sqlmock.NewRows(columns).AddRow("2025-03-01", 2, 3, 4, 1, 2, 10, "1", "0.5", 7, 1, "9223372036854775808",
			[]byte(`[{"platform":"direct","total_requests":1,"total_tokens":10,"total_actual_cost":0.5}]`), []byte(`[{"g":3,"a":4,"p":"direct"}]`), nil, 0)
	}

	t.Run("reject an absent user", func(t *testing.T) {
		got, err := repo.readSourcesUserDays(t.Context(), 0, time.Time{}, time.Time{})
		require.Error(t, err)
		require.Nil(t, got)
	})
	t.Run("before migration use uncapped source history", func(t *testing.T) {
		mock.ExpectQuery(sourcesUserDashboardReadSQL).WithArgs(1, zone, nil, nil, sqlmock.AnyArg()).WillReturnError(&pq.Error{Code: "42P01"})
		mock.ExpectQuery(sourcesUserDashboardRawSQL).WithArgs(1, zone, nil, nil).WillReturnRows(result()).RowsWillBeClosed()
		got, err := repo.readSourcesUserDays(t.Context(), 1, time.Time{}, time.Time{})
		require.NoError(t, err)
		require.Equal(t, []sourcesUserDay{expected}, got)
	})
	t.Run("do not cache a partially read history", func(t *testing.T) {
		want := errors.New("read failed")
		mock.ExpectQuery(sourcesUserDashboardReadSQL).WillReturnRows(result().AddRow("2025-03-02", 1, 1, 0, 0, 0, 1, "0", "0", 0, 0, "0", nil, nil, nil, 0).RowError(1, want)).RowsWillBeClosed()
		got, err := repo.readSourcesUserDays(t.Context(), 1, day, time.Time{})
		require.ErrorIs(t, err, want)
		require.Nil(t, got)
	})
	t.Run("cancellation does not rerun the aggregate", func(t *testing.T) {
		want := &pq.Error{Code: "57014"}
		mock.ExpectQuery(sourcesUserDashboardReadSQL).WillReturnError(want)
		got, err := repo.readSourcesUserDays(t.Context(), 1, day, time.Time{})
		require.ErrorIs(t, err, want)
		require.Nil(t, got)
	})
	t.Run("a failed repair hint does not discard valid source data", func(t *testing.T) {
		mock.ExpectQuery(sourcesUserDashboardReadSQL).WithArgs(1, zone, day, nil, sqlmock.AnyArg()).
			WillReturnRows(result().AddRow("2025-03-01", 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, "", nil, nil, day, 0)).RowsWillBeClosed()
		mock.ExpectExec(sourcesUserDashboardRepairSQL).WithArgs(zone, pq.Array([]time.Time{day})).WillReturnError(errors.New("busy"))
		got, err := repo.readSourcesUserDays(t.Context(), 1, day, time.Time{})
		require.NoError(t, err)
		require.Equal(t, []sourcesUserDay{expected}, got)
	})
	require.NoError(t, mock.ExpectationsWereMet())
}
