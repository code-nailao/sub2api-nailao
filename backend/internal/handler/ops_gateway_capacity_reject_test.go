package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zapcore"
)

type gatewayCapacityTestRepo struct {
	service.OpsRepository
	mu      sync.Mutex
	flushes int
	rows    []*service.OpsIngressRejectAggregate
}

func (r *gatewayCapacityTestRepo) BatchUpsertIngressRejects(_ context.Context, rows []*service.OpsIngressRejectAggregate) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.flushes++
	r.rows = append(r.rows, rows...)
	return nil
}

func (r *gatewayCapacityTestRepo) ListIngressRejects(context.Context, *service.OpsIngressRejectFilter) (*service.OpsIngressRejectList, error) {
	panic("unexpected read while recording ingress rejection")
}

func capacityRejectTestRouter(t *testing.T, start bool) (*gin.Engine, *service.OpsIngressRejectAggregator, *gatewayCapacityTestRepo) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	setupOpsErrorLogTestQueue(t, 8)
	t.Cleanup(func() { resetOpsErrorLoggerStateForTest(t) })
	repo := &gatewayCapacityTestRepo{}
	ops := service.NewOpsService(repo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	aggregator := service.NewOpsIngressRejectAggregator(repo)
	ops.SetIngressRejectAggregator(aggregator)
	if start {
		aggregator.Start()
	}
	t.Cleanup(aggregator.Stop)
	middleware2.SetIngressRejectRecorder(ops)
	t.Cleanup(func() { middleware2.SetIngressRejectRecorder(nil) })
	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	router.Use(middleware2.RequestLogger(), middleware2.Logger(), OpsErrorLoggerMiddleware(ops))
	return router, aggregator, repo
}

func serveCapacityRejectTestRequest(router *gin.Engine, path, id string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, path, nil)
	request.Header.Set("X-Request-ID", id)
	router.ServeHTTP(response, request)
	return response
}

func TestGatewayCapacityRejectsBatchInsteadOfQueueingDetailRows(t *testing.T) {
	router, aggregator, repo := capacityRejectTestRouter(t, true)
	gateway := &GatewayHandler{}
	router.POST("/v1/messages", func(c *gin.Context) {
		gateway.handleConcurrencyError(c, &WaitQueueFullError{SlotType: "user"}, "user", false)
	})

	const requests = 512
	for i := range requests {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		response := serveCapacityRejectTestRequest(router, "/v1/messages", id)
		require.Equal(t, http.StatusTooManyRequests, response.Code)
		require.JSONEq(t, `{"type":"error","error":{"type":"rate_limit_error","code":"gateway_queue_full","message":"Too many pending requests, please retry later"}}`, response.Body.String())
	}
	aggregator.Stop() // Drains active bucket deltas without waiting for a periodic tick.

	require.Zero(t, OpsErrorLogEnqueuedTotal())
	require.Zero(t, OpsErrorLogDroppedTotal())
	require.Equal(t, uint64(requests), aggregator.Health().Flushed)
	require.Positive(t, repo.flushes)
	require.Less(t, repo.flushes, 6, "a minute-boundary or timer flush is allowed, a write per request is not")
	var count int64
	var first, last *service.OpsIngressRejectAggregate
	for _, row := range repo.rows {
		count += row.RequestCount
		require.Equal(t, "gateway_queue_full", row.RejectReason)
		require.Equal(t, "messages", row.RouteFamily)
		require.Equal(t, "anthropic", row.Protocol)
		if first == nil || row.FirstSeen.Before(first.FirstSeen) {
			first = row
		}
		if last == nil || row.LastSeen.After(last.LastSeen) {
			last = row
		}
	}
	require.EqualValues(t, requests, count)
	require.Equal(t, &service.OpsIngressRejectSample{RequestID: "00000000-0000-4000-8000-000000000000", Scope: "user", WireStatus: 429}, first.FirstSample)
	require.Equal(t, &service.OpsIngressRejectSample{RequestID: "00000000-0000-4000-8000-000000000511", Scope: "user", WireStatus: 429}, last.LastSample)
}

func TestGatewayCapacityRejectsForSSEAndGoogleKeepTheirWireFormat(t *testing.T) {
	router, aggregator, repo := capacityRejectTestRouter(t, true)
	openai := &OpenAIGatewayHandler{}
	router.POST("/v1/responses", func(c *gin.Context) {
		c.Header("Content-Type", "text/event-stream")
		c.Writer.Flush() // A heartbeat has already committed the wire status.
		openai.handleConcurrencyError(c, &ConcurrencyError{SlotType: "account", IsTimeout: true}, "account", true)
	})
	router.POST("/v1beta/models/:model", googleQueueFullError)

	stream := serveCapacityRejectTestRequest(router, "/v1/responses", "synthetic-stream")
	require.Equal(t, http.StatusOK, stream.Code)
	require.Contains(t, stream.Body.String(), `event: response.failed`)
	require.Contains(t, stream.Body.String(), `"code":"gateway_concurrency_limit"`)
	require.Contains(t, stream.Body.String(), "Concurrency limit exceeded for account, please retry later")
	google := serveCapacityRejectTestRequest(router, "/v1beta/models/example", "synthetic-google")
	require.Equal(t, http.StatusTooManyRequests, google.Code)
	require.JSONEq(t, `{"error":{"code":429,"message":"Too many pending requests, please retry later","status":"RESOURCE_EXHAUSTED"}}`, google.Body.String())

	aggregator.Stop()
	require.Zero(t, OpsErrorLogEnqueuedTotal())
	require.Equal(t, uint64(2), aggregator.Health().Flushed)
	byProtocol := map[string]*service.OpsIngressRejectAggregate{}
	for _, row := range repo.rows {
		byProtocol[row.Protocol] = row
	}
	require.Contains(t, byProtocol, "openai")
	require.Contains(t, byProtocol, "google")
	require.Equal(t, "gateway_concurrency_limit", byProtocol["openai"].RejectReason)
	require.Equal(t, &service.OpsIngressRejectSample{Scope: "account", WireStatus: 200}, byProtocol["openai"].LastSample, "arbitrary correlation header is not persisted")
	require.Equal(t, "gateway_queue_full", byProtocol["google"].RejectReason)
	require.Equal(t, &service.OpsIngressRejectSample{Scope: "account", WireStatus: 429}, byProtocol["google"].LastSample)
}

func TestGatewayCapacityAggregationPreservesOtherFailureDetailRows(t *testing.T) {
	router, aggregator, repo := capacityRejectTestRouter(t, true)
	h := &OpenAIGatewayHandler{}
	router.POST("/v1/responses/upstream", func(c *gin.Context) {
		// Neither status nor a matching error code is proof of a local rejection.
		service.SetOpsUpstreamError(c, http.StatusTooManyRequests, "upstream rate limit", "")
		c.JSON(http.StatusTooManyRequests, gin.H{"error": gin.H{
			"type": "rate_limit_error", "code": gatewayConcurrencyLimitCode, "message": "upstream rate limit",
		}})
	})
	router.POST("/v1/responses/after-attempt", func(c *gin.Context) {
		service.SetOpsUpstreamError(c, 0, "upstream timed out before headers", "")
		h.handleConcurrencyError(c, &WaitQueueFullError{SlotType: "account"}, "account", false)
	})
	router.POST("/v1/responses/auth", func(c *gin.Context) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"type": "authentication_error", "message": "authentication failed"}})
	})
	router.POST("/v1/responses/timeout", func(c *gin.Context) {
		h.handleConcurrencyError(c, context.DeadlineExceeded, "account", false)
	})
	for _, test := range []struct {
		casePath string
		status   int
	}{
		{"upstream", http.StatusTooManyRequests}, {"after-attempt", http.StatusTooManyRequests},
		{"auth", http.StatusUnauthorized}, {"timeout", http.StatusServiceUnavailable},
	} {
		response := serveCapacityRejectTestRequest(router, "/v1/responses/"+test.casePath, test.casePath)
		require.Equal(t, test.status, response.Code)
		require.NotEmpty(t, opsErrorLogQueue)
		job := <-opsErrorLogQueue
		require.Equal(t, test.status, job.entry.StatusCode)
		require.Equal(t, test.casePath, job.entry.RequestID)
		if test.casePath == "after-attempt" {
			require.NotNil(t, job.entry.UpstreamErrorMessage)
			require.Contains(t, *job.entry.UpstreamErrorMessage, "upstream timed out")
		}
	}
	aggregator.Stop()
	require.EqualValues(t, 4, OpsErrorLogEnqueuedTotal())
	require.Zero(t, repo.flushes)
}

func TestGatewayCapacityRejectKeepsDetailWhenAggregatorIsUnavailable(t *testing.T) {
	router, _, _ := capacityRejectTestRouter(t, false)
	router.POST("/v1/messages", func(c *gin.Context) {
		(&GatewayHandler{}).handleConcurrencyError(c, &WaitQueueFullError{}, "user", false)
	})
	response := serveCapacityRejectTestRequest(router, "/v1/messages", "synthetic-fallback")
	require.Equal(t, http.StatusTooManyRequests, response.Code)
	require.EqualValues(t, 1, OpsErrorLogEnqueuedTotal())
	job := <-opsErrorLogQueue
	require.Equal(t, http.StatusTooManyRequests, job.entry.StatusCode)
}

func TestGatewayCapacityOnlySkipsSystemLogIndexForTypedRejections(t *testing.T) {
	for _, err := range []error{&WaitQueueFullError{}, &ConcurrencyError{IsTimeout: true}} {
		field := gatewayCapacitySystemLogField(fmt.Errorf("wrapped: %w", err))
		require.Equal(t, logger.OpsSystemLogSkipField, field.Key)
		require.Equal(t, zapcore.BoolType, field.Type)
		require.EqualValues(t, 1, field.Integer)
	}
	require.Equal(t, zapcore.SkipType, gatewayCapacitySystemLogField(context.DeadlineExceeded).Type)
	require.Equal(t, zapcore.SkipType, gatewayCapacitySystemLogField(fmt.Errorf("upstream: concurrency limit exceeded")).Type)
}
