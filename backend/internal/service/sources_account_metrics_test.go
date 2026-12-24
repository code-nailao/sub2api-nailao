//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestLoadAccountQualityMetricsEmpty(t *testing.T) {
	got, err := LoadAccountQualityMetrics(t.Context(), nil, []int64{-1, 0}, time.Now())
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Empty(t, got)

	got, err = LoadAccountQualityMetrics(t.Context(), nil, []int64{1}, time.Now())
	require.Error(t, err)
	require.Nil(t, got)
}

func TestLoadAccountQualityMetricsBatch(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	ids := []int64{3, 1, 3, 0, -1, 2}
	rows := sqlmock.NewRows([]string{"account_id", "requests", "errors", "requests_5m", "errors_5m",
		"avg_tps", "tps_samples", "cache_rate", "cache_samples", "stream_samples", "bursts"}).
		AddRow(1, 8, 2, 2, 1, 3.25, 5, 0.0, 6, 4, 0).
		AddRow(2, 1, 0, 0, 0, nil, 0, nil, 0, 0, 0)
	mock.ExpectQuery(accountQualityMetricsSQL).
		WithArgs("{1,2,3}", now.Add(-24*time.Hour), now, now.Add(-5*time.Minute)).
		WillReturnRows(rows).RowsWillBeClosed()
	got, err := LoadAccountQualityMetrics(t.Context(), db, ids, now)
	require.NoError(t, err)
	require.Equal(t, []int64{3, 1, 3, 0, -1, 2}, ids)
	require.Len(t, got, 3)
	encoded, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"1":{"avg_tps":3.25,"cache_rate":0,"error_rate_5m":50,"error_rate":25,"burst_rate":0,
		     "tps_samples":5,"cache_samples":6,"requests_5m":2,"errors_5m":1,"requests":8,"errors":2,"stream_samples":4,"bursts":0},
		"2":{"avg_tps":null,"cache_rate":null,"error_rate_5m":null,"error_rate":0,"burst_rate":null,
		     "tps_samples":0,"cache_samples":0,"requests_5m":0,"errors_5m":0,"requests":1,"errors":0,"stream_samples":0,"bursts":0},
		"3":{"avg_tps":null,"cache_rate":null,"error_rate_5m":null,"error_rate":null,"burst_rate":null,
		     "tps_samples":0,"cache_samples":0,"requests_5m":0,"errors_5m":0,"requests":0,"errors":0,"stream_samples":0,"bursts":0}
	}`, string(encoded))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestLoadAccountQualityMetricsNeverReturnsPartialResults(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, err := LoadAccountQualityMetrics(ctx, db, []int64{1}, time.Now())
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, got)

	failure := errors.New("interrupted statistics read")
	rows := sqlmock.NewRows(make([]string, 11)).
		AddRow(1, 1, 1, 1, 1, nil, 0, nil, 0, 0, 0).
		AddRow(2, 1, 1, 1, 1, nil, 0, nil, 0, 0, 0).
		RowError(1, failure)
	mock.ExpectQuery("WITH ops_window").WillReturnRows(rows).RowsWillBeClosed()
	got, err = LoadAccountQualityMetrics(t.Context(), db, []int64{1, 2}, time.Now())
	require.ErrorIs(t, err, failure)
	require.Nil(t, got)
	mock.ExpectQuery("WITH ops_window").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1)).RowsWillBeClosed()
	got, err = LoadAccountQualityMetrics(t.Context(), db, []int64{1}, time.Now())
	require.Error(t, err)
	require.Nil(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}
