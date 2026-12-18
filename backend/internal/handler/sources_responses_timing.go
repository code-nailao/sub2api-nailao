package handler

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/gin-gonic/gin"
)

// The endpoint middleware runs immediately before API key auth and prereads.
// The handler's OpsAuthLatencyMs measures later validation, not API key auth.
func beginResponsesTiming(c *gin.Context) *timing.Recorder {
	if c.Request == nil || c.Request.Method != http.MethodPost {
		return nil
	}
	ctx, r := timing.Start(c.Request.Context())
	if r != nil {
		c.Request = c.Request.WithContext(ctx)
	}
	return r
}

func finishResponsesTiming(c *gin.Context, r *timing.Recorder) {
	key, _ := middleware.GetAPIKeyFromContext(c)
	if key == nil {
		key, _ = middleware.GetOpsFallbackAPIKey(c)
		r.AuthDone()
	}
	// Unknown credentials have no owner to correlate and must not fill the queue.
	if key == nil || key.ID <= 0 {
		return
	}
	userID := key.UserID
	if key.User != nil {
		userID = key.User.ID
	}
	_, streamError := service.GetOpsStreamError(c)
	r.Finish(c.Request.Context(), timing.Final{
		UserID: userID, APIKeyID: key.ID, AccountID: c.GetInt64(opsAccountIDKey),
		StatusCode: c.Writer.Status(), Stream: c.GetBool(opsStreamKey), StreamError: streamError,
		ResponseMs:   getContextLatencyMs(c, service.OpsResponseLatencyMsKey),
		FirstTokenMs: getContextLatencyMs(c, service.OpsTimeToFirstTokenMsKey),
	})
}
