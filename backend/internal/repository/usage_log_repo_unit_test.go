//go:build unit

package repository

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGetDailyUsageAggregatesOnlyReadsDailyBuckets(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	start := time.Date(2024, 2, 29, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 2)
	missing := errors.New("missing daily table")
	for _, tc := range []struct {
		name string
		want []TrendDataPoint
		err  error
	}{
		{"sparse", []TrendDataPoint{{Date: "2024-03-01", Requests: 2, InputTokens: 3, OutputTokens: 4, CacheCreationTokens: 5, CacheReadTokens: 6, TotalTokens: 18, Cost: 1, ActualCost: 0.5}}, nil},
		{"empty", []TrendDataPoint{}, nil},
		{"missing", nil, missing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newSQLMock(t)
			var sql string
			repo := &usageLogRepository{sql: captureQuerySQL{db: db, captured: &sql}}
			query := mock.ExpectQuery(`^SELECT TO_CHAR\(bucket_date::timestamp, 'YYYY-MM-DD'\) as date, .* FROM usage_dashboard_daily WHERE bucket_date >= \$1::date AND bucket_date < \$2::date ORDER BY bucket_date ASC$`).
				WithArgs("2024-02-29", "2024-03-02")
			if tc.err != nil {
				query.WillReturnError(tc.err)
			} else {
				rows := sqlmock.NewRows([]string{"date", "requests", "input_tokens", "output_tokens", "cache_creation_tokens", "cache_read_tokens", "total_tokens", "cost", "actual_cost"})
				if len(tc.want) > 0 {
					rows.AddRow("2024-03-01", 2, 3, 4, 5, 6, 18, 1, 0.5)
				}
				query.WillReturnRows(rows).RowsWillBeClosed()
			}
			got, err := repo.GetDailyUsageAggregates(context.Background(), start, end)
			require.ErrorIs(t, err, tc.err)
			require.Equal(t, tc.want, got)
			require.NotContains(t, sql, "usage_logs")
			require.NotContains(t, sql, "usage_cleanup")
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestSafeDateFormat(t *testing.T) {
	tests := []struct {
		name        string
		granularity string
		expected    string
	}{
		// 合法值
		{"hour", "hour", "YYYY-MM-DD HH24:00"},
		{"day", "day", "YYYY-MM-DD"},
		{"week", "week", "IYYY-IW"},
		{"month", "month", "YYYY-MM"},

		// 非法值回退到默认
		{"空字符串", "", "YYYY-MM-DD"},
		{"未知粒度 year", "year", "YYYY-MM-DD"},
		{"未知粒度 minute", "minute", "YYYY-MM-DD"},

		// 恶意字符串
		{"SQL 注入尝试", "'; DROP TABLE users; --", "YYYY-MM-DD"},
		{"带引号", "day'", "YYYY-MM-DD"},
		{"带括号", "day)", "YYYY-MM-DD"},
		{"Unicode", "日", "YYYY-MM-DD"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := safeDateFormat(tc.granularity)
			require.Equal(t, tc.expected, got, "safeDateFormat(%q)", tc.granularity)
		})
	}
}

func TestBuildUsageLogBatchInsertQuery_UsesConflictDoNothing(t *testing.T) {
	log := &service.UsageLog{
		UserID:       1,
		APIKeyID:     2,
		AccountID:    3,
		RequestID:    "req-batch-no-update",
		Model:        "gpt-5",
		InputTokens:  10,
		OutputTokens: 5,
		TotalCost:    1.2,
		ActualCost:   1.2,
		CreatedAt:    time.Now().UTC(),
	}
	prepared := prepareUsageLogInsert(log)

	query, _ := buildUsageLogBatchInsertQuery([]string{usageLogBatchKey(log.RequestID, log.APIKeyID)}, map[string]usageLogInsertPrepared{
		usageLogBatchKey(log.RequestID, log.APIKeyID): prepared,
	})

	require.Contains(t, query, "ON CONFLICT (request_id, api_key_id) DO NOTHING")
	require.NotContains(t, strings.ToUpper(query), "DO UPDATE")
}
