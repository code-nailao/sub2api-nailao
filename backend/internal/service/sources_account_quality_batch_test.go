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

func expectVolumes(mock sqlmock.Sqlmock, large ...int64) {
	rows := sqlmock.NewRows([]string{"id"})
	for _, id := range large {
		rows.AddRow(id)
	}
	mock.ExpectQuery(qualityMetricVolumeSQL).WillReturnRows(rows)
}

func TestAccountQualityMetricCacheOverlapAndStaleCeiling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		require.NoError(t, err)
		defer func() { _ = db.Close() }()
		var cache qualityMetricCache
		page := func(ids ...int64) *AccountQualityBatch {
			t.Helper()
			entries, readErr := cache.get(t.Context(), db, ids, 24)
			require.NoError(t, readErr)
			batch := &AccountQualityBatch{Rows: map[int64]*accountQualityRow{}, AsOf: time.Now().UTC()}
			for _, id := range ids {
				batch.Rows[id] = &accountQualityRow{}
			}
			batch.applyMetrics(entries, time.Now().UTC())
			return batch
		}
		expectVolumes(mock)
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
		expectVolumes(mock)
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
		expectVolumes(mock)
		expectQualityIDs(mock, "{1,2}").WillDelayFor(time.Second).WillReturnRows(qualityQueryRows(1, 2))
		mock.ExpectCommit()
		ctx, cancel := context.WithCancel(t.Context())
		left := make(chan error, 1)
		go func() {
			_, readErr := cache.get(ctx, db, []int64{1, 2}, 24)
			left <- readErr
		}()
		synctest.Wait()
		var shared map[int64]qualityMetricsEntry
		var sharedErr error
		go func() { shared, sharedErr = cache.get(t.Context(), db, []int64{2}, 24) }()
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
			_, readErr := cache.get(ctx, db, []int64{3}, 24)
			left <- readErr
		}()
		synctest.Wait()
		cancel()
		require.ErrorIs(t, <-left, context.Canceled)
		synctest.Wait()
		require.Empty(t, cache.pending)
		require.Zero(t, cache.active)
		require.Empty(t, cache.slots)
		require.NotContains(t, cache.entries, qualityMetricKey{3, 24})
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
		expectVolumes(mock)
		expectQualityQuery(mock).WillReturnRows(qualityQueryRows(ids[1:qualityMetricChunk]...).
			AddRow(1, 100, 0, 0, 0, nil, 0, nil, 0, 0, 0, true))
		mock.ExpectCommit()
		expectQualityQuery(mock).WillDelayFor(time.Minute).WillReturnRows(qualityQueryRows(ids[qualityMetricChunk]))
		mock.ExpectRollback()
		start := time.Now()
		values, err := cache.get(t.Context(), db, ids, 24)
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
		expectVolumes(mock)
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

func TestAccountQualityMetricCacheSeparatesWindowsAndCooldowns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		require.NoError(t, err)
		defer func() { _ = db.Close() }()
		var cache qualityMetricCache
		read := func(hours int) qualityMetricsEntry {
			entries, err := cache.get(t.Context(), db, []int64{1}, hours)
			require.NoError(t, err)
			return entries[1]
		}
		expectQualityIDs(mock, "{1}").WillReturnRows(qualityQueryRows(1))
		mock.ExpectCommit()
		six := read(6)
		require.Equal(t, "ok", six.status)
		expectQualityIDs(mock, "{1}").WillReturnError(&pq.Error{Code: "57014"})
		mock.ExpectRollback()
		one := read(1)
		require.Equal(t, "timeout", one.status)
		require.Nil(t, one.snapshot)
		require.Equal(t, six, read(6))
		require.Equal(t, one, read(1))
		time.Sleep(time.Minute - time.Millisecond)
		require.Equal(t, six, read(6))
		time.Sleep(time.Millisecond)
		expectQualityIDs(mock, "{1}").WillReturnError(&pq.Error{Code: "55P03"})
		mock.ExpectRollback()
		renewed := read(6)
		require.Equal(t, "timeout", renewed.status)
		require.Same(t, six.snapshot, renewed.snapshot)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestAccountQualityMetricsSlowWindowsDoNotEraseFastRows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		require.NoError(t, err)
		defer func() { _ = db.Close() }()
		var cache qualityMetricCache
		expectVolumes(mock, 1, 3, 5)
		expectQualityIDs(mock, "{2,4}").WillReturnRows(qualityQueryRows(2, 4))
		mock.ExpectCommit()
		expectQualityIDs(mock, "{1}").WillDelayFor(time.Second).WillReturnRows(qualityQueryRows(1))
		mock.ExpectCommit()
		// A Go deadline can discard sqlmock's only connection before the
		// next transaction starts. Use a server-side cancellation first,
		// then exercise the shorter remaining page deadline on the last read.
		expectQualityIDs(mock, "{3}").WillDelayFor(9500 * time.Millisecond).WillReturnError(&pq.Error{Code: "57014"})
		mock.ExpectRollback()
		expectQualityIDs(mock, "{5}").WillDelayFor(time.Minute).WillReturnRows(qualityQueryRows())
		mock.ExpectRollback()
		start := time.Now()
		result, err := cache.get(t.Context(), db, []int64{1, 2, 3, 4, 5}, 6)
		require.NoError(t, err)
		synctest.Wait()
		require.Equal(t, 20*time.Second, time.Since(start))
		for _, i := range []int64{1, 2, 4} {
			require.Equal(t, "ok", result[i].status)
			require.Equal(t, i, result[i].snapshot.Requests)
			require.True(t, start.Equal(result[i].snapshot.AsOf))
		}
		for _, i := range []int64{3, 5} {
			require.Equal(t, "timeout", result[i].status)
			require.Nil(t, result[i].snapshot)
		}
		require.Empty(t, cache.pending)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestAccountQualityMetricCacheWindowReadsAreIndependent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		require.NoError(t, err)
		defer func() { _ = db.Close() }()
		var cache qualityMetricCache
		mock.MatchExpectationsInOrder(false)
		start := time.Now().UTC()
		for _, hours := range []int{1, 6} {
			q := expectQualityQuery(mock).WithArgs("{7}", start.Add(-time.Duration(hours)*time.Hour), start, start.Add(-5*time.Minute), accountQualityUsageLimit, accountQualityOpsLimit)
			if hours == 6 {
				q.WillDelayFor(time.Second)
			}
			q.WillReturnRows(sqlmock.NewRows(make([]string, 12)).AddRow(7, hours, 0, 0, 0, nil, 0, nil, 0, 0, 0, false))
			mock.ExpectCommit()
		}
		var six map[int64]qualityMetricsEntry
		var sixErr error
		go func() { six, sixErr = cache.get(t.Context(), db, []int64{7}, 6) }()
		synctest.Wait()
		one, err := cache.get(t.Context(), db, []int64{7}, 1)
		require.NoError(t, err)
		require.EqualValues(t, 1, one[7].snapshot.Requests)
		require.Zero(t, time.Since(start))
		time.Sleep(time.Second)
		synctest.Wait()
		require.NoError(t, sixErr)
		require.EqualValues(t, 6, six[7].snapshot.Requests)
		require.Empty(t, cache.pending)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestAccountQualityVolumeHintFailureKeepsBoundedReads(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	ids := []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}
	for _, test := range []struct {
		name string
		fail func(*sqlmock.ExpectedQuery)
	}{
		{"timeout", func(q *sqlmock.ExpectedQuery) { q.WillReturnError(context.DeadlineExceeded) }},
		{"partial", func(q *sqlmock.ExpectedQuery) {
			q.WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1).AddRow(2).RowError(1, errors.New("partial hint")))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.fail(mock.ExpectQuery(qualityMetricVolumeSQL))
			require.Equal(t, [][]int64{ids[:10], ids[10:]}, qualityMetricBatches(t.Context(), db, ids, time.Now(), 6))
		})
	}
	require.NoError(t, mock.ExpectationsWereMet())
}
