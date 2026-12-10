package middleware

import (
	"math"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// IngressRejectReason identifies expected gateway admission failures that must
// not be treated as operational request errors.
type IngressRejectReason string

const (
	IngressRejectQueryAPIKeyDeprecated   IngressRejectReason = "query_api_key_deprecated"
	IngressRejectAPIKeyRequired          IngressRejectReason = "api_key_required"
	IngressRejectInvalidAPIKey           IngressRejectReason = "invalid_api_key"
	IngressRejectAPIKeyDisabled          IngressRejectReason = "api_key_disabled"
	IngressRejectIPRestricted            IngressRejectReason = "ip_restricted"
	IngressRejectUserInactive            IngressRejectReason = "user_inactive"
	IngressRejectGroupDeleted            IngressRejectReason = "group_deleted"
	IngressRejectGroupDisabled           IngressRejectReason = "group_disabled"
	IngressRejectGroupNotAllowed         IngressRejectReason = "group_not_allowed"
	IngressRejectGroupUnassigned         IngressRejectReason = "group_unassigned"
	IngressRejectInvalidAuthRateLimited  IngressRejectReason = "invalid_auth_rate_limited"
	IngressRejectAPIKeyAuthOverloaded    IngressRejectReason = "api_key_auth_overloaded"
	IngressRejectModelNotAllowed         IngressRejectReason = "model_not_allowed"
	IngressRejectGatewayQueueFull        IngressRejectReason = service.IngressRejectGatewayQueueFull
	IngressRejectGatewayConcurrencyLimit IngressRejectReason = service.IngressRejectGatewayConcurrencyLimit
	// IngressRejectConflictingRequestFields：请求体同名字段重复声明（GHSA-p3r4-jcm3-2hph）。
	IngressRejectConflictingRequestFields IngressRejectReason = "conflicting_request_fields"
)

const ingressRejectReasonContextKey = "ingress_reject_reason"
const ingressRejectCapacityScopeContextKey = "ingress_reject_capacity_scope"

// MarkGatewayCapacityIngressRejected is called only by the ops middleware after
// it positively identifies a local capacity rejection with no upstream error.
func MarkGatewayCapacityIngressRejected(c *gin.Context, reason IngressRejectReason, scope string) {
	MarkIngressRejected(c, reason)
	c.Set(ingressRejectCapacityScopeContextKey, scope)
}

type IngressRejectRecorder interface {
	RecordIngressReject(reason, routeFamily, protocol, clientIP string, userID, apiKeyID int64, sample *service.OpsIngressRejectSample)
}

func invalidAuthClientKey(c *gin.Context) string {
	return normalizeIngressRejectIP(SecurityClientIP(c))
}

func rejectInvalidAuthAbuse(c *gin.Context, apiKeyService interface {
	CheckInvalidAuthAbuse(string) (time.Duration, bool)
}) bool {
	if c == nil || apiKeyService == nil {
		return false
	}
	retry, blocked := apiKeyService.CheckInvalidAuthAbuse(invalidAuthClientKey(c))
	if !blocked {
		return false
	}
	retrySeconds := int(math.Ceil(retry.Seconds()))
	if retrySeconds < 1 {
		retrySeconds = 1
	}
	c.Header("Retry-After", strconv.Itoa(retrySeconds))
	MarkIngressRejected(c, IngressRejectInvalidAuthRateLimited)
	return true
}

func recordInvalidAuthFailure(c *gin.Context, apiKeyService interface {
	RecordInvalidAuthFailure(string)
}) {
	if c == nil || apiKeyService == nil {
		return
	}
	apiKeyService.RecordInvalidAuthFailure(invalidAuthClientKey(c))
}

type ingressRejectRecorderHolder struct{ recorder IngressRejectRecorder }

var activeIngressRejectRecorder atomic.Pointer[ingressRejectRecorderHolder]

func SetIngressRejectRecorder(recorder IngressRejectRecorder) {
	if recorder == nil {
		activeIngressRejectRecorder.Store(nil)
		return
	}
	activeIngressRejectRecorder.Store(&ingressRejectRecorderHolder{recorder: recorder})
}

// MarkIngressRejected marks a request as rejected before gateway admission.
func MarkIngressRejected(c *gin.Context, reason IngressRejectReason) {
	if c == nil || reason == "" {
		return
	}
	c.Set(ingressRejectReasonContextKey, reason)
}

// GetIngressRejectReason returns the admission rejection reason, if any.
func GetIngressRejectReason(c *gin.Context) (IngressRejectReason, bool) {
	if c == nil {
		return "", false
	}
	value, exists := c.Get(ingressRejectReasonContextKey)
	if !exists {
		return "", false
	}
	reason, ok := value.(IngressRejectReason)
	return reason, ok && reason != ""
}

func recordIngressReject(c *gin.Context, reason IngressRejectReason) {
	holder := activeIngressRejectRecorder.Load()
	if holder == nil || holder.recorder == nil || c == nil || c.Request == nil {
		return
	}
	routeFamily, protocol := ingressRejectRoute(c.Request.URL.Path)
	clientIP := normalizeIngressRejectIP(SecurityClientIP(c))
	var userID, apiKeyID int64
	if apiKey, ok := GetAPIKeyFromContext(c); ok && apiKey != nil {
		apiKeyID = apiKey.ID
		if apiKey.User != nil {
			userID = apiKey.User.ID
		}
	} else if apiKey, ok := GetOpsFallbackAPIKey(c); ok && apiKey != nil {
		apiKeyID = apiKey.ID
		if apiKey.User != nil {
			userID = apiKey.User.ID
		}
	}
	var sample *service.OpsIngressRejectSample
	if service.IsGatewayCapacityRejectReason(string(reason)) {
		// Incoming correlation IDs may contain arbitrary text. They are not needed
		// for identifying where and how this rejection happened.
		raw, _ := c.Request.Context().Value(ctxkey.RequestID).(string)
		requestID := ""
		if _, err := uuid.Parse(raw); err == nil && len(raw) == 36 {
			requestID = raw
		}
		scope := c.GetString(ingressRejectCapacityScopeContextKey)
		switch scope {
		case "user", "account", "image":
		default:
			scope = "unknown"
		}
		sample = &service.OpsIngressRejectSample{RequestID: requestID, Scope: scope, WireStatus: c.Writer.Status()}
	}
	holder.recorder.RecordIngressReject(string(reason), routeFamily, protocol, clientIP, userID, apiKeyID, sample)
}

func normalizeIngressRejectIP(raw string) string {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return "0.0.0.0"
	}
	addr = addr.Unmap()
	if addr.Is6() {
		return netip.PrefixFrom(addr, 64).Masked().Addr().String()
	}
	return addr.String()
}

func ingressRejectRoute(path string) (string, string) {
	path = strings.ToLower(strings.TrimSpace(path))
	switch {
	case strings.HasPrefix(path, "/antigravity/v1beta"):
		return "antigravity", "google"
	case strings.HasPrefix(path, "/v1beta"):
		return "gemini", "google"
	case strings.HasPrefix(path, "/backend-api/codex"):
		return "codex", "openai"
	case strings.HasPrefix(path, "/antigravity"):
		return "antigravity", "anthropic"
	case strings.Contains(path, "/messages"):
		return "messages", "anthropic"
	case strings.Contains(path, "/responses"):
		return "responses", "openai"
	case strings.Contains(path, "/chat/completions"):
		return "chat_completions", "openai"
	case strings.Contains(path, "/images"):
		return "images", "openai"
	case strings.Contains(path, "/videos"):
		return "videos", "openai"
	case strings.Contains(path, "/embeddings"):
		return "embeddings", "openai"
	case strings.Contains(path, "/models"):
		return "models", "openai"
	default:
		return "other", "gateway"
	}
}
