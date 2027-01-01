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
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/stretchr/testify/require"
)

func expectAPIKeyDashboardQuery(mock sqlmock.Sqlmock, apiKeyID int64) *sqlmock.ExpectedQuery {
	now := timezone.Now()
	return mock.ExpectQuery(regexp.QuoteMeta(apiKeyDashboardSQL)).
		WithArgs(apiKeyID, timezone.StartOfDay(now).UTC(), now.Add(-apiKeyDashboardRateSpan))
}

func apiKeyDashboardRows(requests int64) *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"requests", "input", "output", "cache_write", "cache_read", "cost", "actual", "duration",
		"today_requests", "today_input", "today_output", "today_cache_write", "today_cache_read", "today_cost", "today_actual",
		"recent_requests", "recent_tokens",
	}).AddRow(requests, 3, 2, 1, 1, 2, 1, 10, 5, 3, 2, 1, 1, 2, 1, 5, 25)
}

func TestSourcesAPIKeyDashboardSharesOverlappingReadAndRetriesFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, mock := newSQLMock(t)
		repo := &usageLogRepository{sql: db}
		ctx := context.WithValue(t.Context(), ctxkey.UserID, int64(1))
		leader, cancel := context.WithCancel(ctx)
		defer cancel()

		const key = int64(5)
		expectAPIKeyDashboardQuery(mock, key).
			WillDelayFor(time.Second).
			WillReturnRows(apiKeyDashboardRows(30))
		first := make(chan error, 1)
		go func() { _, err := repo.GetAPIKeyDashboardStats(leader, key); first <- err }()
		synctest.Wait()

		type result struct {
			stats *UserDashboardStats
			err   error
		}
		joined := make(chan result, 3)
		for range cap(joined) {
			go func() {
				stats, err := repo.GetAPIKeyDashboardStats(ctx, key)
				joined <- result{stats, err}
			}()
		}
		synctest.Wait()
		cancel()
		require.ErrorIs(t, <-first, context.Canceled)
		for range cap(joined) {
			got := <-joined
			require.NoError(t, got.err)
			require.Equal(t, int64(30), got.stats.TotalRequests)
			got.stats.TotalRequests = 0 // Each caller owns its result.
		}

		failure := errors.New("fixture query failed")
		expectAPIKeyDashboardQuery(mock, key).WillReturnError(failure)
		stats, err := repo.GetAPIKeyDashboardStats(ctx, key)
		require.ErrorIs(t, err, failure)
		require.Nil(t, stats)

		expectAPIKeyDashboardQuery(mock, key).WillReturnRows(apiKeyDashboardRows(31))
		stats, err = repo.GetAPIKeyDashboardStats(ctx, key)
		require.NoError(t, err)
		require.Equal(t, int64(31), stats.TotalRequests)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestSourcesAPIKeyDashboardScopesReadsByViewerAndKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, mock := newSQLMock(t)
		repo := &usageLogRepository{sql: db}
		viewer := context.WithValue(t.Context(), ctxkey.UserID, int64(1))
		otherViewer := context.WithValue(t.Context(), ctxkey.UserID, int64(2))
		ctx, cancel := context.WithCancel(viewer)
		defer cancel()
		const key = int64(5)

		expectAPIKeyDashboardQuery(mock, key).WillDelayFor(time.Hour).WillReturnRows(apiKeyDashboardRows(30))
		slow := make(chan error, 1)
		go func() { _, err := repo.GetAPIKeyDashboardStats(ctx, key); slow <- err }()
		synctest.Wait()

		for _, tc := range []struct {
			ctx context.Context
			key int64
		}{
			{otherViewer, key}, // Different authenticated viewer
			{viewer, key + 1},  // Different key for the same viewer
			{t.Context(), key}, // Internal caller without a viewer
		} {
			expectAPIKeyDashboardQuery(mock, tc.key).WillReturnRows(apiKeyDashboardRows(7))
			stats, err := repo.GetAPIKeyDashboardStats(tc.ctx, tc.key)
			require.NoError(t, err)
			require.Equal(t, int64(7), stats.TotalRequests)
		}
		cancel()
		require.ErrorIs(t, <-slow, context.Canceled)
		synctest.Wait() // The last waiter's cancellation releases the slow connection.
		expectAPIKeyDashboardQuery(mock, key).WillReturnRows(apiKeyDashboardRows(31))
		stats, err := repo.GetAPIKeyDashboardStats(viewer, key)
		require.NoError(t, err)
		require.Equal(t, int64(31), stats.TotalRequests)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestSourcesAPIKeyDashboardBoundsReadersAndSeparatesDays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reads := &apiKeyDashboardReads{}
		ctx := t.Context()
		day := timezone.StartOfDay(time.Now())
		scope := apiKeyDashboardScope{viewerID: 1, apiKeyID: 1, dayStart: day.UTC()}
		nextDay := apiKeyDashboardScope{viewerID: 1, apiKeyID: 1, dayStart: day.AddDate(0, 0, 1).UTC()}
		release := make(chan struct{})
		stuck := func(context.Context) (*UserDashboardStats, error) {
			<-release
			return &UserDashboardStats{TotalRequests: 5}, nil
		}
		quick := func(context.Context) (*UserDashboardStats, error) {
			return &UserDashboardStats{TotalRequests: 7}, nil
		}
		failures := make(chan error, maxAPIKeyDashboardReads+1)
		read := func(scope apiKeyDashboardScope) {
			_, err := reads.read(ctx, scope, stuck)
			failures <- err
		}

		go read(scope)
		synctest.Wait()
		stats, err := reads.read(ctx, nextDay, quick)
		require.NoError(t, err)
		require.Equal(t, int64(7), stats.TotalRequests)
		for key := int64(2); key <= maxAPIKeyDashboardReads; key++ {
			go read(apiKeyDashboardScope{viewerID: 1, apiKeyID: key, dayStart: scope.dayStart})
		}
		synctest.Wait()
		defer close(release)
		// New work is refused, while an existing scope can still join.
		_, err = reads.read(ctx, nextDay, quick)
		require.ErrorIs(t, err, errAPIKeyDashboardBusy)
		go read(scope)
		synctest.Wait()
		for range cap(failures) {
			// Even a stuck driver cannot extend the waiting callers' budgets.
			require.ErrorIs(t, <-failures, context.DeadlineExceeded)
		}
		_, err = reads.read(ctx, nextDay, quick)
		require.ErrorIs(t, err, errAPIKeyDashboardBusy, "unfinished database calls retain their admission slots")
	})
}
