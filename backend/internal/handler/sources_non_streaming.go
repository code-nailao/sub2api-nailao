package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const nonStreamingUnsupportedCode = "non_streaming_not_supported"
const nonStreamingUnsupportedMessage = "当前分组暂无支持非流式请求的账号"

// respondNonStreamingSelectionError diagnoses the configured pool instead of
// inferring capability from exhausted/failed candidates or an upstream 400.
// A busy compatible account must keep the existing retryable error.
func respondNonStreamingSelectionError(c *gin.Context, diag service.ModelAvailabilityDiagnoser, apiKey *service.APIKey, routingModel, platform string, err error) bool {
	if c == nil || c.Request == nil || c.Writer.Written() || !service.IsNonStreamingTextGeneration(c.Request.Context()) {
		return false
	}
	if !errors.Is(err, service.ErrNoAvailableAccounts) && !errors.Is(err, service.ErrNonStreamingAccountUnsupported) {
		return false
	}
	if diag == nil || apiKey == nil || apiKey.GroupID == nil || strings.TrimSpace(routingModel) == "" {
		return false
	}
	result := diag.DiagnoseModelAvailabilityForPlatform(c.Request.Context(), apiKey.GroupID, routingModel, platform)
	if !result.NonStreamingUnsupported {
		return false
	}
	// An administrator may have enabled a supporting account since the cached
	// diagnosis. Never turn its current cooldown into a permanent client error.
	result = diag.DiagnoseModelAvailabilityForPlatform(service.WithFreshNonStreamingDiagnosis(c.Request.Context()), apiKey.GroupID, routingModel, platform)
	if !result.NonStreamingUnsupported {
		return false
	}
	writeNonStreamingUnsupported(c, nonStreamingUnsupportedMessage)
	return true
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
