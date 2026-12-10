package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func newIngressRejectHandlerForTest() *OpsHandler {
	return NewOpsHandler(service.NewOpsService(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil))
}

func TestListIngressRejectsValidatesFilters(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, path := range []string{
		"/api/v1/admin/ops/ingress-rejections?reason=not-valid",
		"/api/v1/admin/ops/ingress-rejections?client_ip=not-an-ip",
		"/api/v1/admin/ops/ingress-rejections?user_id=0",
		"/api/v1/admin/ops/ingress-rejections?api_key_id=-1",
	} {
		t.Run(path, func(t *testing.T) {
			context, _ := gin.CreateTestContext(httptest.NewRecorder())
			context.Request = httptest.NewRequest(http.MethodGet, path, nil)
			newIngressRejectHandlerForTest().ListIngressRejects(context)
			require.Equal(t, http.StatusBadRequest, context.Writer.Status())
		})
	}
}

func TestGetIngressRejectHealthAvailable(t *testing.T) {
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/ops/ingress-rejections/health", nil)
	newIngressRejectHandlerForTest().GetIngressRejectHealth(context)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Contains(t, recorder.Body.String(), `"capacity":8192`)
}

func TestListIngressRejectsAcceptsGatewayReasons(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, reason := range []string{"gateway_queue_full", "gateway_concurrency_limit"} {
		t.Run(reason, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/ops/ingress-rejections?reason="+reason, nil)
			newIngressRejectHandlerForTest().ListIngressRejects(c)
			require.Equal(t, http.StatusOK, recorder.Code)
		})
	}
}

type capacitySummaryRepo struct {
	service.OpsRepository
	query func(context.Context, time.Time, time.Time) (*service.OpsCapacityRejectSummary, error)
}

func (r capacitySummaryRepo) SummarizeGatewayCapacityRejects(ctx context.Context, start, end time.Time) (*service.OpsCapacityRejectSummary, error) {
	return r.query(ctx, start, end)
}

func TestIngressRejectCapacitySummaryIsBoundedAndIndependent(t *testing.T) {
	for _, fail := range []bool{false, true} {
		repo := capacitySummaryRepo{query: func(ctx context.Context, start, end time.Time) (*service.OpsCapacityRejectSummary, error) {
			require.Equal(t, 5*time.Minute, end.Sub(start))
			require.Equal(t, end.Truncate(time.Minute), end)
			require.False(t, end.After(time.Now().UTC().Add(-10*time.Second)))
			deadline, ok := ctx.Deadline()
			require.True(t, ok)
			require.LessOrEqual(t, time.Until(deadline), 750*time.Millisecond)
			if fail {
				return nil, context.DeadlineExceeded
			}
			return &service.OpsCapacityRejectSummary{StartTime: start, EndTime: end, QueueFullCount: 17}, nil
		}}
		ops := service.NewOpsService(repo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		// The site-wide tile does not attempt to apply dashboard dimensions.
		c.Request = httptest.NewRequest(http.MethodGet,
			"/api/v1/admin/ops/ingress-rejections/capacity-summary?platform=example&group_id=1", nil)
		NewOpsHandler(ops).GetCapacityRejectSummary(c)
		if fail {
			require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
		} else {
			require.Equal(t, http.StatusOK, recorder.Code)
			require.Contains(t, recorder.Body.String(), `"queue_full_count":17`)
		}
	}
}
