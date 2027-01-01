package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestUsageUnrestrictedIncludesWeeklyWindowStart(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/usage", nil)

	weeklyWindowStart := time.Date(2026, time.July, 13, 0, 30, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	c.Set(string(middleware.ContextKeySubscription), &service.UserSubscription{
		WeeklyWindowStart: &weeklyWindowStart,
	})

	handler := &GatewayHandler{}
	handler.usageUnrestricted(
		c,
		context.Background(),
		&service.APIKey{Group: &service.Group{
			Name:             "Weekly plan",
			SubscriptionType: service.SubscriptionTypeSubscription,
		}},
		middleware.AuthSubject{},
		nil,
		nil,
		nil,
	)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Subscription struct {
			WeeklyWindowStart *time.Time `json:"weekly_window_start"`
		} `json:"subscription"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.NotNil(t, response.Subscription.WeeklyWindowStart)
	require.True(t, weeklyWindowStart.Equal(*response.Subscription.WeeklyWindowStart))
}

type gatewayUsageSummaryFailureRepo struct {
	dailyUsageRepoStub
	modelStart, modelEnd time.Time
}

func (*gatewayUsageSummaryFailureRepo) GetAPIKeyDashboardStats(context.Context, int64) (*usagestats.UserDashboardStats, error) {
	return nil, errors.New("fixture summary unavailable")
}

func (r *gatewayUsageSummaryFailureRepo) GetModelStatsWithFilters(_ context.Context, start, end time.Time, _, _, _, _ int64, _ *int16, _ *bool, _ *int8) ([]usagestats.ModelStat, error) {
	r.modelStart, r.modelEnd = start, end
	return []usagestats.ModelStat{{Model: "fixture-model"}}, nil
}

func TestGatewayUsageSummaryFailureKeepsQuotaAndWindowedStats(t *testing.T) {
	record := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(record)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/usage?days=7&timezone=UTC&start_date=2025-01-02&end_date=2025-01-03", nil)
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 5, UserID: 1, Quota: 1, Status: service.StatusAPIKeyActive})
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
	repo := &gatewayUsageSummaryFailureRepo{}
	h := &GatewayHandler{usageService: service.NewUsageService(repo, nil, nil, nil)}
	h.Usage(c)

	require.Equal(t, http.StatusOK, record.Code)
	var response map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(record.Body.Bytes(), &response))
	require.Contains(t, response, "quota")
	require.NotContains(t, response, "usage") // Unavailable is not a measured zero.
	require.Contains(t, response, "daily_usage")
	require.Contains(t, response, "model_stats")
	require.Equal(t, int64(1), repo.userID)
	require.Equal(t, int64(5), repo.apiKeyID)
	require.True(t, repo.startTime.AddDate(0, 0, 7).Equal(repo.endTime))
	require.Equal(t, "2025-01-02", repo.modelStart.Format(time.DateOnly))
	require.Equal(t, "2025-01-04", repo.modelEnd.Format(time.DateOnly))
}
