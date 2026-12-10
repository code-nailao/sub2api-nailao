package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const statusClientClosedRequest = 499

const (
	gatewayQueueFullCode        = string(middleware.IngressRejectGatewayQueueFull)
	gatewayConcurrencyLimitCode = string(middleware.IngressRejectGatewayConcurrencyLimit)
)

func concurrencyErrorResponse(err error, slotType string) (int, string, string, string) {
	var waitQueueFullErr *WaitQueueFullError
	if errors.As(err, &waitQueueFullErr) {
		return http.StatusTooManyRequests, "rate_limit_error", gatewayQueueFullCode,
			"Too many pending requests, please retry later"
	}

	var concurrencyErr *ConcurrencyError
	if errors.As(err, &concurrencyErr) {
		if concurrencyErr.SlotType != "" {
			slotType = concurrencyErr.SlotType
		}
		return http.StatusTooManyRequests, "rate_limit_error", gatewayConcurrencyLimitCode,
			fmt.Sprintf("Concurrency limit exceeded for %s, please retry later", slotType)
	}

	if errors.Is(err, context.Canceled) {
		return statusClientClosedRequest, "api_error", "", "context canceled"
	}

	return http.StatusServiceUnavailable, "api_error", "", "Service temporarily unavailable, please retry later"
}

// Only the gateway's own capacity writers can opt a request into aggregation.
// Upstream responses are never classified by matching their body or status alone.
type opsGatewayCapacityRejection struct {
	reason middleware.IngressRejectReason
	scope  string
}

func markOpsGatewayCapacityReject(c *gin.Context, status int, code, scope string) {
	if status != http.StatusTooManyRequests {
		return
	}
	switch code {
	case gatewayQueueFullCode:
		c.Set(opsGatewayCapacityRejectKey, opsGatewayCapacityRejection{reason: middleware.IngressRejectGatewayQueueFull, scope: scope})
	case gatewayConcurrencyLimitCode:
		c.Set(opsGatewayCapacityRejectKey, opsGatewayCapacityRejection{reason: middleware.IngressRejectGatewayConcurrencyLimit, scope: scope})
	}
}

func capacityRejectScope(err error, slotType string) string {
	var queueFull *WaitQueueFullError
	var concurrencyLimit *ConcurrencyError
	if errors.As(err, &queueFull) && queueFull.SlotType != "" {
		return queueFull.SlotType
	}
	if errors.As(err, &concurrencyLimit) && concurrencyLimit.SlotType != "" {
		return concurrencyLimit.SlotType
	}
	return slotType
}

// Expected local capacity warnings stay in the process log but must not insert
// a second per-request database row through the system-log sink.
func gatewayCapacitySystemLogField(err error) zap.Field {
	var queueFull *WaitQueueFullError
	var concurrencyLimit *ConcurrencyError
	if errors.As(err, &queueFull) || errors.As(err, &concurrencyLimit) {
		return zap.Bool(logger.OpsSystemLogSkipField, true)
	}
	return zap.Skip()
}
