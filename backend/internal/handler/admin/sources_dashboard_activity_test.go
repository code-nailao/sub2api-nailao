//go:build unit

package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type activityRepo struct {
	service.UsageLogRepository
	read func(context.Context, time.Time, time.Time) ([]usagestats.TrendDataPoint, error)
}

type activityAggregationStub struct {
	service.DashboardAggregationRepository
}

func (r activityRepo) GetDailyUsageAggregates(ctx context.Context, start, end time.Time) ([]usagestats.TrendDataPoint, error) {
	return r.read(ctx, start, end)
}

func requestActivity(h *DashboardHandler, query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/dashboard/activity"+query, nil)
	h.GetActivity(c)
	return rec
}

func TestDashboardActivitySiteDatesAndCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previous, local := timezone.Name(), time.Local
	require.NoError(t, timezone.Init("America/Santiago"))
	t.Cleanup(func() {
		time.Local = local
		require.NoError(t, timezone.Init(previous))
	})
	synctest.Test(t, func(t *testing.T) {
		// Local 23:59:30, followed by 01:00:00 on the next date (DST gap).
		time.Sleep(time.Until(time.Date(2025, 9, 7, 3, 59, 30, 0, time.UTC)))
		var bounds [][2]string
		repo := activityRepo{read: func(_ context.Context, start, end time.Time) ([]usagestats.TrendDataPoint, error) {
			bounds = append(bounds, [2]string{start.Format(time.DateOnly), end.Format(time.DateOnly)})
			return []usagestats.TrendDataPoint{{Date: "2025-09-06", Requests: 2, TotalTokens: 9, ActualCost: 0.5}}, nil
		}}
		h := NewDashboardHandler(service.NewDashboardService(repo, activityAggregationStub{}, nil, nil), nil)
		first := requestActivity(h, "?start_date=1900-01-01&end_date=2999-12-31&days=99999&timezone=UTC&granularity=hour&user_id=1")
		require.Equal(t, http.StatusOK, first.Code)
		require.Equal(t, "miss", first.Header().Get("X-Snapshot-Cache"))
		data := gjson.Get(first.Body.String(), "data")
		require.Equal(t, "2023-09-08", data.Get("start_date").Str)
		require.Equal(t, "2025-09-06", data.Get("end_date").Str)
		require.Len(t, data.Get("trend").Array(), 1)
		require.Equal(t, "2025-09-06", data.Get("trend.0.date").Str)
		require.Equal(t, int64(2), data.Get("trend.0.requests").Int())
		require.Equal(t, int64(9), data.Get("trend.0.total_tokens").Int())
		require.Equal(t, 0.5, data.Get("trend.0.actual_cost").Float())
		require.True(t, dashboardGeneratedAt(t, first).Equal(time.Now()))

		time.Sleep(10 * time.Second)
		hit := requestActivity(h, "")
		require.Equal(t, "hit", hit.Header().Get("X-Snapshot-Cache"))
		require.JSONEq(t, first.Body.String(), hit.Body.String())
		time.Sleep(20 * time.Second)
		next := requestActivity(h, "")
		require.Equal(t, "miss", next.Header().Get("X-Snapshot-Cache"))
		require.Equal(t, "2025-09-07", gjson.Get(next.Body.String(), "data.end_date").Str)
		require.Equal(t, [][2]string{{"2023-09-08", "2025-09-07"}, {"2023-09-09", "2025-09-08"}}, bounds)

		time.Sleep(2*time.Minute + time.Second)
		refreshed := requestActivity(h, "")
		require.Equal(t, "miss", refreshed.Header().Get("X-Snapshot-Cache"))
		require.True(t, dashboardGeneratedAt(t, refreshed).After(dashboardGeneratedAt(t, next)))
		require.Len(t, h.activityCache.items, 1)
	})
}

func TestDashboardActivityUnavailableWithoutAggregation(t *testing.T) {
	var calls atomic.Int32
	repo := activityRepo{read: func(context.Context, time.Time, time.Time) ([]usagestats.TrendDataPoint, error) {
		calls.Add(1)
		return nil, nil
	}}
	agg := activityAggregationStub{}
	legacy := &dashboardUsageRepoCacheProbe{}
	for _, svc := range []*service.DashboardService{
		service.NewDashboardService(repo, agg, nil, &config.Config{}),
		service.NewDashboardService(repo, nil, nil, nil),
		service.NewDashboardService(legacy, agg, nil, nil),
	} {
		rec := requestActivity(NewDashboardHandler(svc, nil), "")
		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
		require.Equal(t, "DASHBOARD_ACTIVITY_UNAVAILABLE", gjson.Get(rec.Body.String(), "reason").Str)
		require.False(t, gjson.Get(rec.Body.String(), "data").Exists())
	}
	require.Zero(t, calls.Load())
	require.Zero(t, legacy.trendCalls.Load())
}

func TestDashboardActivitySharesQueryAndRetriesAfterTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		repo := activityRepo{read: func(ctx context.Context, _, _ time.Time) ([]usagestats.TrendDataPoint, error) {
			if calls.Add(1) == 1 {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return nil, nil
		}}
		h := NewDashboardHandler(service.NewDashboardService(repo, activityAggregationStub{}, nil, nil), nil)
		start := time.Now()
		responses := make(chan *httptest.ResponseRecorder, 2)
		for range 2 {
			go func() { responses <- requestActivity(h, "") }()
		}
		for range 2 {
			require.Equal(t, http.StatusServiceUnavailable, (<-responses).Code)
		}
		require.Equal(t, 3*time.Second, time.Since(start))
		require.Equal(t, int32(1), calls.Load())
		retry := requestActivity(h, "")
		require.Equal(t, http.StatusOK, retry.Code)
		require.Equal(t, "[]", gjson.Get(retry.Body.String(), "data.trend").Raw)
		require.Equal(t, int32(2), calls.Load())
	})
}
