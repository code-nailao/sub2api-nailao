package repository

import (
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
)

func TestUsageLogRepositoryRequestLookupUsesFastPagination(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &usageLogRepository{sql: db}

	query := "SELECT " + usageLogSelectColumns + " FROM (SELECT * FROM usage_logs WHERE user_id = $1 AND " +
		"(request_id = ANY($2) OR upstream_request_id = $3) OFFSET 0) AS matched ORDER BY created_at ASC, id ASC LIMIT $4 OFFSET $5"
	mock.ExpectQuery(regexp.QuoteMeta(query)).
		WithArgs(int64(42), `{"fixture-id","client:fixture-id","local:fixture-id"}`, "fixture-id", 21, 0).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	params := pagination.PaginationParams{Page: 1, PageSize: 20, SortBy: "created_at", SortOrder: "asc"}
	logs, page, err := repo.ListWithFilters(t.Context(), params, UsageLogFilters{
		UserID: 42, RequestLookup: "fixture-id", ExactTotal: true,
	})
	require.NoError(t, err)
	require.Empty(t, logs)
	require.Zero(t, page.Total)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUsageLookupAvoidsExtraWideReadOnNarrowPages(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &usageLogRepository{sql: db}
	for _, size := range []int{1, 7, 8, 20} {
		if size < 8 {
			mock.ExpectQuery(regexp.QuoteMeta("SELECT ARRAY(SELECT id FROM")).
				WillReturnRows(sqlmock.NewRows([]string{"ids"}).AddRow("{}"))
		} else {
			mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM (SELECT " + usageLogSelectColumns + " FROM usage_logs WHERE request_id = $1 LIMIT 9) AS probe")).
				WillReturnRows(sqlmock.NewRows([]string{"id"}))
		}
		filters := UsageLogFilters{RequestLookup: "fixture", RequestMatch: &usagestats.RequestMatchState{}}
		rows, page, err := repo.listUsageRequestMatches(t.Context(), "WHERE request_id = $1", []any{"fixture"},
			pagination.PaginationParams{Page: 1, PageSize: size}, filters, "")
		require.NoError(t, err)
		require.Empty(t, rows)
		require.Zero(t, page.Total)
		require.NotEmpty(t, filters.RequestMatch.Revision)
		require.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestUsageLogRepositoryLookupIntersectsLegacyAndRowIDFilters(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &usageLogRepository{sql: db}

	where := " FROM usage_logs WHERE request_id = $1 AND id = $2 AND (request_id = ANY($3) OR upstream_request_id = $4)"
	mock.ExpectQuery(regexp.QuoteMeta("SELECT "+usageLogSelectColumns+where)).
		WithArgs("fixture-id", int64(7), `{"local:fixture-id"}`, "local:fixture-id").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	logs, page, err := repo.ListWithFilters(t.Context(), pagination.PaginationParams{Page: 1, PageSize: 20}, UsageLogFilters{
		RequestID: "fixture-id", UsageLogID: 7, RequestLookup: "local:fixture-id",
	})
	require.NoError(t, err)
	require.Empty(t, logs)
	require.Zero(t, page.Total)
	require.NoError(t, mock.ExpectationsWereMet())
}
