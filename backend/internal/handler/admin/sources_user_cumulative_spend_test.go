//go:build unit

package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type cumulativeSpendRepo struct {
	service.UsageLogRepository
	ids            []int64
	before         time.Time
	daily, rolling int
}

func (r *cumulativeSpendRepo) GetBatchUserCumulativeSpend(_ context.Context, ids []int64, before time.Time) (*service.BatchUserCumulativeSpend, error) {
	r.ids, r.before = ids, before
	r.daily++
	return &service.BatchUserCumulativeSpend{
		AsOf: before.UTC(), Zone: "UTC", StartDate: "2025-01-01", EndDate: "2025-01-01", CoveredDays: 1,
		ActualCost: map[int64]float64{1: 0, 2: 0.125},
	}, nil
}

func (r *cumulativeSpendRepo) GetBatchUserUsageStats(_ context.Context, _ []int64, _, _ time.Time) (map[int64]*usagestats.BatchUserUsageStats, error) {
	r.rolling++
	return map[int64]*usagestats.BatchUserUsageStats{1: {UserID: 1, TotalActualCost: 1}}, nil
}

func TestSourcesUserCumulativeSpendBatch(t *testing.T) {
	repo := &cumulativeSpendRepo{}
	h := NewDashboardHandler(service.NewDashboardService(repo, activityAggregationStub{}, nil, nil), nil)
	request := func(ids []int64, cumulative bool) *httptest.ResponseRecorder {
		t.Helper()
		body := gin.H{"user_ids": ids}
		if cumulative {
			body["cumulative_only"] = true
		}
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/dashboard/users-usage?timezone=UTC", bytes.NewReader(raw))
		h.GetBatchUsersUsage(c)
		return rec
	}
	ids := []int64{1, 2}
	earliest := timezone.Now()
	rec := request([]int64{2, 1, -1, 2}, true)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, ids, repo.ids)
	require.False(t, repo.before.Before(earliest))
	require.False(t, repo.before.After(timezone.Now()))
	data := gjson.Get(rec.Body.String(), "data")
	require.Equal(t, "UTC", data.Get("zone").String())
	require.Equal(t, repo.before.UTC().Format(time.RFC3339Nano), data.Get("as_of").String())
	require.Equal(t, "2025-01-01", data.Get("start_date").String())
	require.Equal(t, "2025-01-01", data.Get("end_date").String())
	require.Equal(t, int64(1), data.Get("covered_days").Int())
	require.JSONEq(t, `{"1":0,"2":0.125}`, data.Get("cumulative_actual_cost").Raw)
	require.Equal(t, "hit", request(ids, true).Header().Get("X-Snapshot-Cache"))
	require.Equal(t, 1, repo.daily)
	require.Zero(t, repo.rolling)

	// The default request retains its old shape and cannot hit the daily cache.
	previous := dashboardBatchUsersUsageCache
	dashboardBatchUsersUsageCache = newSnapshotCache(time.Minute)
	t.Cleanup(func() { dashboardBatchUsersUsageCache = previous })
	rec = request(ids, false)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 1.0, gjson.Get(rec.Body.String(), "data.stats.1.total_actual_cost").Float())
	require.Equal(t, 1, repo.rolling)

	large := make([]int64, 1001)
	for i := range large {
		large[i] = int64(i + 1)
	}
	require.Equal(t, http.StatusBadRequest, request(large, true).Code)
	h = NewDashboardHandler(service.NewDashboardService(repo, nil, nil, nil), nil)
	require.Equal(t, http.StatusServiceUnavailable, request(ids, true).Code)
	require.Equal(t, 1, repo.daily)
	require.Equal(t, 1, repo.rolling)
}
