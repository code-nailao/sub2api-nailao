package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const nonStreamingUnsupportedCode = "non_streaming_not_supported"
const nonStreamingUnsupportedMessage = "当前分组暂无支持非流式请求的账号"
const nonStreamingGroupUnsupportedMessage = "当前分组不支持非流式请求"

// rejectGroupNonStreaming enforces the authenticated group before queueing or
// choosing any upstream account. Service selectors enforce the effective group.
func rejectGroupNonStreaming(c *gin.Context, apiKey *service.APIKey) bool {
	if apiKey == nil {
		return false
	}
	return respondGroupNonStreamingError(c, service.CheckTextGenerationStreamGroup(c.Request.Context(), apiKey.Group))
}

func respondGroupNonStreamingError(c *gin.Context, err error) bool {
	if !errors.Is(err, service.ErrNonStreamingGroupUnsupported) {
		return false
	}
	writeNonStreamingUnsupported(c, nonStreamingGroupUnsupportedMessage)
	return true
}

func respondNonStreamingSelectionError(c *gin.Context, diag service.ModelAvailabilityDiagnoser, apiKey *service.APIKey, routingModel, platform string, err error) bool {
	if c == nil || c.Request == nil || c.Writer.Written() || !nonStreamingSelectionUnsupported(c.Request.Context(), diag, apiKey, routingModel, platform, err, false) {
		return false
	}
	writeNonStreamingUnsupported(c, nonStreamingUnsupportedMessage)
	return true
}

// nonStreamingSelectionUnsupported diagnoses the configured pool instead of
// inferring capability from exhausted/failed candidates or an upstream 400.
// A busy compatible account must keep the existing retryable error.
func nonStreamingSelectionUnsupported(ctx context.Context, diag service.ModelAvailabilityDiagnoser, apiKey *service.APIKey, routingModel, platform string, err error, forceFresh bool) bool {
	if !service.IsNonStreamingTextGeneration(ctx) {
		return false
	}
	if !errors.Is(err, service.ErrNoAvailableAccounts) && !errors.Is(err, service.ErrNonStreamingAccountUnsupported) {
		return false
	}
	if diag == nil || apiKey == nil || apiKey.GroupID == nil || strings.TrimSpace(routingModel) == "" {
		return false
	}
	if !forceFresh && !diag.DiagnoseModelAvailabilityForPlatform(ctx, apiKey.GroupID, routingModel, platform).NonStreamingUnsupported {
		return false
	}
	// An administrator may have enabled a supporting account since the cached
	// diagnosis. Never turn its current cooldown into a permanent client error.
	result := diag.DiagnoseModelAvailabilityForPlatform(service.WithFreshNonStreamingDiagnosis(ctx), apiKey.GroupID, routingModel, platform)
	return result.NonStreamingUnsupported
}

// respondGroupNonStreamingOrPriorFailure terminates selection for a blocked
// group without replacing an upstream failure from an earlier attempt.
func respondGroupNonStreamingOrPriorFailure(c *gin.Context, err error, prior *service.UpstreamFailoverError, writePrior func(*service.UpstreamFailoverError)) bool {
	if !errors.Is(err, service.ErrNonStreamingGroupUnsupported) {
		return false
	}
	if prior != nil {
		writePrior(prior)
		return true
	}
	return respondGroupNonStreamingError(c, err)
}

func writeNonStreamingUnsupported(c *gin.Context, message string) {
	service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalModelConfiguration)
	c.Header("Retry-After", "")
	errorObject := gin.H{"type": "invalid_request_error", "code": nonStreamingUnsupportedCode, "message": message}
	payload := gin.H{"error": errorObject}
	path := c.Request.URL.Path
	if strings.Contains(path, "/messages") {
		payload["type"] = "error"
	}
	if strings.Contains(path, ":generateContent") {
		// Preserve Gemini's numeric error code; expose the stable reason through
		// its standard ErrorInfo detail rather than replacing code with a string.
		payload["error"] = gin.H{
			"code": http.StatusBadRequest, "status": "INVALID_ARGUMENT",
			"message": message,
			"details": []gin.H{{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": nonStreamingUnsupportedCode}},
		}
	}
	c.JSON(http.StatusBadRequest, payload)
}
