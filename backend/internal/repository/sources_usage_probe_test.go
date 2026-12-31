//go:build unit

package repository

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestUsageExactProbeRebindsArguments(t *testing.T) {
	db, mock := newSQLMock(t)
	r := newUsageLogRepositoryWithSQL(nil, db)
	page := pagination.PaginationParams{Page: 1, PageSize: 20, SortBy: "created_at"}
	require.Len(t, usageProbeQueries, 3)
	for i, query := range usageProbeQueries {
		prepared := mock.ExpectPrepare(regexp.QuoteMeta(query)).WillBeClosed()
		for j, term := range []string{"first", "second"} {
			f := UsageLogFilters{RequestMatch: &usagestats.RequestMatchState{}}
			expected := prepared.ExpectQuery().WillReturnRows(sqlmock.NewRows([]string{"id"})).RowsWillBeClosed()
			switch i {
			case 0:
				term = "client:" + term
				expected.WithArgs(pq.Array([]string{term}), term)
			case 1:
				id := int64(j + 1)
				f.RequestAliases = usagestats.RequestAliases{id: "gateway"}
				expected.WithArgs(pq.Array(usageBillingIDs(term)), term, pq.Array([]int64{id}))
			case 2:
				term = "msg_" + term
				expected.WithArgs(pq.Array(usageBillingIDs(term)), term, timing.MessageIDDigest(term))
			}
			f.RequestLookup = term
			rows, result, err := r.ListWithFilters(t.Context(), page, f)
			require.NoError(t, err)
			require.Empty(t, rows)
			require.Zero(t, result.Total)
			require.NotEmpty(t, f.RequestMatch.Revision)
			require.NotNil(t, r.exactProbes[i].stmt)
		}
	}
	mock.ExpectClose()
	require.NoError(t, db.Close())
	require.NoError(t, mock.ExpectationsWereMet())
	_, _, err := r.ListWithFilters(t.Context(), page, UsageLogFilters{RequestLookup: "fixture", RequestMatch: &usagestats.RequestMatchState{}})
	require.Error(t, err)
}

func TestUsageExactProbeColdCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, mock := newSQLMock(t)
		r := &usageLogRepository{db: db, sql: db}
		query := usageProbeQueries[0]
		pattern := regexp.QuoteMeta(query)
		read := func(ctx context.Context, id string) error {
			rows, err := r.queryUsageMatchPage(ctx, query, []any{pq.Array(usageBillingIDs(id)), id}, usageProbeRows)
			if err != nil {
				return err
			}
			return rows.Close()
		}
		// A second caller has its own deadline and must not wait on the first.
		mock.ExpectPrepare(pattern).WillDelayFor(time.Hour)
		ctx, cancel := context.WithCancel(t.Context())
		first := make(chan error, 1)
		go func() { first <- read(ctx, "slow") }()
		synctest.Wait()
		mock.ExpectQuery(pattern).WithArgs(pq.Array(usageBillingIDs("independent")), "independent").
			WillReturnRows(sqlmock.NewRows([]string{"id"}))
		require.NoError(t, read(t.Context(), "independent"))
		cancel()
		require.ErrorIs(t, <-first, context.Canceled)
		require.Nil(t, r.exactProbes[0].stmt)

		// A prepare error falls back once. A query error must not execute twice.
		mock.ExpectPrepare(pattern).WillReturnError(errors.New("prepare unavailable"))
		mock.ExpectQuery(pattern).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		require.NoError(t, read(t.Context(), "fallback"))
		require.Nil(t, r.exactProbes[0].stmt)
		failure := errors.New("query failed")
		stmt := mock.ExpectPrepare(pattern)
		stmt.ExpectQuery().WillReturnError(failure)
		require.ErrorIs(t, read(t.Context(), "fail"), failure)
		require.ErrorIs(t, read(ctx, "canceled"), context.Canceled)
		stmt.ExpectQuery().WillReturnRows(sqlmock.NewRows([]string{"id"}))
		require.NoError(t, read(t.Context(), "fresh"))
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestUsageExactProbeBypassesAlternateExecutors(t *testing.T) {
	db, mock := newSQLMock(t)
	ctx := t.Context()
	query := usageProbeQueries[0]
	// Leave a successful prepare available. An unexpected prepare must not
	// be hidden by a mock error followed by a successful direct query.
	mock.MatchExpectationsInOrder(false)
	mock.ExpectPrepare(".*")
	read := func(ctx context.Context, sqlq sqlExecutor, limit int, text string) {
		t.Helper()
		r := &usageLogRepository{db: db, sql: sqlq}
		mock.ExpectQuery(regexp.QuoteMeta(text)).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		rows, err := r.queryUsageMatchPage(ctx, text, []any{pq.Array(usageBillingIDs("fixture")), "fixture"}, limit)
		require.NoError(t, err)
		require.NoError(t, rows.Close())
		for i := range r.exactProbes {
			require.Nil(t, r.exactProbes[i].stmt)
		}
	}
	read(dbent.NewTxContext(ctx, &dbent.Tx{}), db, usageProbeRows, query)
	read(adminaccess.WithPrincipal(ctx, &adminaccess.Principal{}), db, usageProbeRows, query)
	read(ctx, struct{ sqlExecutor }{db}, usageProbeRows, query)
	read(ctx, db, 0, query)
	read(ctx, db, usageProbeRows, query+" LIMIT 1")
	mock.ExpectBegin()
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	read(ctx, tx, usageProbeRows, query)
	mock.ExpectRollback()
	require.NoError(t, tx.Rollback())
	var probes usageProbeStatements
	require.NotNil(t, probes.prepare(ctx, db, query))
	require.NoError(t, mock.ExpectationsWereMet())
}
