//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func qualityQueryRows(ids ...int64) *sqlmock.Rows {
	rows := sqlmock.NewRows(make([]string, 12))
	for _, id := range ids {
		rows.AddRow(id, id, 0, 0, 0, nil, 0, nil, 0, 0, 0, false)
	}
	return rows
}

func expectQualityIDs(mock sqlmock.Sqlmock, ids string) *sqlmock.ExpectedQuery {
	return expectQualityQuery(mock).WithArgs(ids, sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		accountQualityUsageLimit, accountQualityOpsLimit)
}

func TestAccountQualityMetricCacheOverlapAndStaleCeiling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		require.NoError(t, err)
		defer func() { _ = db.Close() }()
		var cache qualityMetricCache
		page := func(ids ...int64) *AccountQualityBatch {
			t.Helper()
			entries, readErr := cache.get(t.Context(), db, ids)
			require.NoError(t, readErr)
			batch := &AccountQualityBatch{Rows: map[int64]*accountQualityRow{}, AsOf: time.Now().UTC()}
			for _, id := range ids {
				batch.Rows[id] = &accountQualityRow{}
			}
			batch.applyMetrics(entries, time.Now().UTC())
			return batch
		}
		expectQualityIDs(mock, "{1,2}").WillReturnRows(qualityQueryRows(1, 2))
		mock.ExpectCommit()
		first := page(1, 2)
		require.False(t, first.MetricsUnavailable)

		time.Sleep(5 * time.Second)
		expectQualityIDs(mock, "{3}").WillReturnRows(qualityQueryRows(3))
		mock.ExpectCommit()
		next := page(2, 3)
		require.Equal(t, first.Rows[2].Metrics, next.Rows[2].Metrics)
		require.Equal(t, first.AsOf, next.AsOf)
		require.True(t, next.Rows[3].Metrics.AsOf.After(next.AsOf))

		time.Sleep(qualityMetricFresh - 5*time.Second)
		expectQualityIDs(mock, "{2,4}").WillReturnError(&pq.Error{Code: "57014"})
		mock.ExpectRollback()
		failure := page(2, 3, 4)
		require.True(t, failure.MetricsUnavailable)
		require.Equal(t, "timeout", failure.Rows[2].MetricsStatus)
		require.True(t, failure.Rows[2].Metrics.Stale)
		require.Equal(t, first.AsOf, failure.Rows[2].Metrics.AsOf)
		require.False(t, first.Rows[2].Metrics.Stale)
		require.Equal(t, "ok", failure.Rows[3].MetricsStatus)
		require.Nil(t, failure.Rows[4].Metrics)
		require.Equal(t, failure.Rows[2], page(2).Rows[2], "cool down failed reads")

		time.Sleep(qualityMetricMaxAge - qualityMetricFresh)
		expectQualityIDs(mock, "{2}").WillReturnError(errors.New("read failed"))
		mock.ExpectRollback()
		expired := page(2)
		require.True(t, expired.MetricsUnavailable)
		require.Nil(t, expired.Rows[2].Metrics)
		require.Equal(t, "error", expired.Rows[2].MetricsStatus)

		time.Sleep(4 * time.Second)
		expectQualityIDs(mock, "{2}").WillReturnRows(qualityQueryRows(2))
		mock.ExpectCommit()
		recovered := page(2)
		require.False(t, recovered.MetricsUnavailable)
		require.False(t, recovered.Rows[2].Metrics.Stale)
		require.True(t, recovered.Rows[2].Metrics.AsOf.After(first.AsOf))
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestAccountQualityMetricCacheSharesOnlyLiveReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		require.NoError(t, err)
		defer func() { _ = db.Close() }()
		var cache qualityMetricCache
		expectQualityIDs(mock, "{1,2}").WillDelayFor(time.Second).WillReturnRows(qualityQueryRows(1, 2))
		mock.ExpectCommit()
		ctx, cancel := context.WithCancel(t.Context())
		left := make(chan error, 1)
		go func() {
			_, readErr := cache.get(ctx, db, []int64{1, 2})
			left <- readErr
		}()
		synctest.Wait()
		var shared map[int64]qualityMetricsEntry
		var sharedErr error
		go func() { shared, sharedErr = cache.get(t.Context(), db, []int64{2}) }()
		synctest.Wait()
		cancel()
		require.ErrorIs(t, <-left, context.Canceled)
		time.Sleep(time.Second)
		synctest.Wait()
		require.NoError(t, sharedErr)
		require.Len(t, shared, 1)
		require.EqualValues(t, 2, shared[2].snapshot.Requests)

		// Once the only remaining caller navigates away the DB slot must
		// be returned without waiting for the query timeout.
		expectQualityIDs(mock, "{3}").WillDelayFor(time.Minute).WillReturnRows(qualityQueryRows(3))
		mock.ExpectRollback()
		ctx, cancel = context.WithCancel(t.Context())
		go func() {
			_, readErr := cache.get(ctx, db, []int64{3})
			left <- readErr
		}()
		synctest.Wait()
		cancel()
		require.ErrorIs(t, <-left, context.Canceled)
		synctest.Wait()
		require.Empty(t, cache.pending)
		require.Zero(t, cache.active)
		require.Empty(t, cache.slots)
		require.NotContains(t, cache.entries, int64(3))
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestAccountQualityMetricCacheBoundedChunks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		require.NoError(t, err)
		defer func() { _ = db.Close() }()
		var cache qualityMetricCache
		ids := make([]int64, qualityMetricChunk+1)
		for i := range ids {
			ids[i] = int64(i + 1)
		}
		expectQualityQuery(mock).WillReturnRows(qualityQueryRows(ids[1:qualityMetricChunk]...).
			AddRow(1, 100, 0, 0, 0, nil, 0, nil, 0, 0, 0, true))
		mock.ExpectCommit()
		expectQualityQuery(mock).WillDelayFor(time.Minute).WillReturnRows(qualityQueryRows(ids[qualityMetricChunk]))
		mock.ExpectRollback()
		start := time.Now()
		values, err := cache.get(t.Context(), db, ids)
		require.NoError(t, err)
		synctest.Wait()
		require.Equal(t, accountQualityQueryTimeout, time.Since(start))
		require.Equal(t, "limit", values[1].status)
		require.Nil(t, values[1].snapshot)
		require.Equal(t, "ok", values[2].status)
		require.Equal(t, "timeout", values[ids[qualityMetricChunk]].status)
		require.Nil(t, values[ids[qualityMetricChunk]].snapshot)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestAccountQualityMetricsBatchBoundaryAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		require.NoError(t, err)
		defer func() { _ = db.Close() }()
		svc := &AccountQualityService{db: db}
		ids := make([]int64, 100)
		rows := sqlmock.NewRows([]string{"id", "hidden"})
		for i := range ids {
			ids[i] = int64(i + 1)
			rows.AddRow(ids[i], false)
		}
		mock.ExpectQuery(accountMetricsVisibilitySQL).WillReturnRows(rows)
		for start := 0; start < len(ids); start += 10 {
			expectQualityQuery(mock).WillReturnRows(qualityQueryRows(ids[start : start+10]...))
			mock.ExpectCommit()
		}
		batch, err := svc.MetricsBatch(t.Context(), ids)
		require.NoError(t, err)
		require.Len(t, batch.Rows, 100)
		require.False(t, batch.MetricsUnavailable)
		require.Equal(t, "ok", batch.Rows[100].MetricsStatus)
		mock.ExpectQuery(accountMetricsVisibilitySQL).WillReturnError(errors.New("visibility unavailable"))
		batch, err = svc.MetricsBatch(t.Context(), ids)
		require.Error(t, err)
		require.Nil(t, batch)
		mock.ExpectQuery(accountMetricsVisibilitySQL).WillReturnRows(sqlmock.NewRows([]string{"id", "hidden"}).AddRow(101, false))
		expectQualityIDs(mock, "{101}").WillDelayFor(time.Minute).WillReturnRows(qualityQueryRows(101))
		mock.ExpectRollback()
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			_, err := svc.MetricsBatch(ctx, []int64{101})
			done <- err
		}()
		synctest.Wait()
		cancel()
		require.ErrorIs(t, <-done, context.Canceled)
		synctest.Wait()
		require.Empty(t, svc.metricCache.pending)
		require.Zero(t, svc.metricCache.active)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}
