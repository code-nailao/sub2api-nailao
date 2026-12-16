//go:build unit

package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSourcesDashboardCalendarScope(t *testing.T) {
	today := time.Date(2026, time.April, 20, 0, 0, 0, 0, timezone.Location())
	start, end := today.AddDate(0, 0, -729), today.AddDate(0, 0, 1)
	enabled := func(filters UsageLogFilters) bool {
		return sourcesUserCalendar(filters, start, end, "day", today.UTC())
	}
	require.True(t, enabled(UsageLogFilters{UserID: 1}))
	disabled := []UsageLogFilters{
		{}, {UserID: 1, APIKeyID: 7}, {UserID: 1, GroupID: 2}, {UserID: 1, AccountID: 3},
		{UserID: 1, RequestID: "request"}, {UserID: 1, Model: "model"}, {UserID: 1, Stream: new(bool)},
		{UserID: 1, BillingType: new(int8)}, {UserID: 1, RequestType: new(int16)},
		{UserID: 1, UpstreamModelMismatch: new(bool)}, {UserID: 1, NativeCompactionV2: new(bool)},
		{UserID: 1, BillingMode: "mode"},
	}
	for _, f := range disabled {
		require.False(t, enabled(f))
	}
	user := UsageLogFilters{UserID: 1}
	require.False(t, sourcesUserCalendar(user, start, end, "hour", today))
	require.False(t, sourcesUserCalendar(user, start.Add(time.Hour), end, "day", today))
	require.False(t, sourcesUserCalendar(user, today.AddDate(0, 0, -6), end, "day", today))
	require.False(t, sourcesUserCalendar(user, start, end, "day", service.GroupUsageYesterdayStart(today)))
}

func TestSourcesDashboardMergeMoneyAndWeightedLatency(t *testing.T) {
	day := func(date string, cost float64, duration, count int64) sourcesUserDay {
		return sourcesUserDay{
			TrendDataPoint: TrendDataPoint{Date: date, Requests: count, Cost: cost, ActualCost: cost, TotalTokens: count, InputTokens: count},
			DurationSum:    float64(duration), DurationCount: count,
			ByPlatform: []PlatformDashboardStats{{Platform: "example", TotalRequests: count, TotalTokens: count, TotalActualCost: cost}},
		}
	}
	result := mergeSourcesUserDays([]sourcesUserDay{day("2026-03-02", 0.1, 12, 3), day("2026-03-03", 0.2, 16, 1)}, "2026-03-03")
	require.Equal(t, 0.3, result.TotalCost)
	require.Equal(t, 0.3, result.TotalActualCost)
	require.Equal(t, 0.2, result.TodayActualCost)
	require.Equal(t, 7.0, result.AverageDurationMs)
	require.Equal(t, []PlatformDashboardStats{{Platform: "example", TotalRequests: 4, TotalTokens: 4, TotalActualCost: 0.3, TodayRequests: 1, TodayTokens: 1, TodayActualCost: 0.2}}, result.ByPlatform)
	require.Equal(t, &UserDashboardStats{}, mergeSourcesUserDays(nil, "2026-03-03"))
}
