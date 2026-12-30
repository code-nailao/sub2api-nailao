package handler

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	hub "sources.local/modelhub"
)

func RejectUnboundModelHub(c *gin.Context) {
	c.AbortWithStatusJSON(404, gin.H{"error": gin.H{"type": "not_found_error", "message": "Endpoint unavailable for this key"}})
}

// HandleModelHub runs after key authentication. Bound groups cannot fall
// through to a default provider, including for an unrecognized endpoint.
func (h *OpenAIGatewayHandler) HandleModelHub(c *gin.Context) {
	k, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || k == nil || k.GroupID == nil {
		return
	}
	if _, bound := service.HubGroup(*k.GroupID); !bound {
		return
	}
	path := strings.TrimPrefix(c.Request.URL.Path, "/v1")
	if path == "/usage" && c.Request.Method == http.MethodGet {
		return
	}
	defer c.Abort()
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	if h == nil || h.modelHub == nil || k.Group == nil || k.IsTeamKey() || k.IsSmartRouting() || k.SmartRoutePrimaryID != 0 || k.IsExpired() {
		RejectUnboundModelHub(c)
		return
	}
	if c.Request.Method == http.MethodGet {
		h.readModelHub(c, k, path)
		return
	}
	if c.Request.Method != http.MethodPost || hub.Capability(path) == "" || strings.HasSuffix(path, "/jobs") {
		RejectUnboundModelHub(c)
		return
	}
	media, _, err := mime.ParseMediaType(c.ContentType())
	if err != nil || media != "application/json" || len(c.Request.Header.Values("Idempotency-Key")) > 1 || c.Request.URL.RawQuery != "" {
		writeHubError(c, service.ErrHubInvalid)
		return
	}
	if c.GetHeader("Content-Encoding") != "" && !strings.EqualFold(c.GetHeader("Content-Encoding"), "identity") {
		writeHubError(c, service.ErrHubInvalid)
		return
	}
	// The shared field-conflict middleware has already installed a budgeted preread body.
	raw, err := pkghttputil.ReadRequestBodyWithPrealloc(c.Request)
	if err != nil {
		if h.handleForwardRequestBodyMemoryOverload(c, err, false) {
			return
		}
		writeHubError(c, service.ErrHubInvalid)
		return
	}
	sub, err := h.modelHub.PrepareSubmission(c.Request.Context(), k, path, c.GetHeader("Idempotency-Key"), raw)
	if err != nil {
		writeHubError(c, err)
		return
	}
	cap, model, body := sub.Input()
	release, ok := h.admitHub(c, k, cap, model, body)
	if !ok {
		return
	}
	defer release()
	c.Header("X-Should-Retry", "false")
	out, err := h.modelHub.Submit(c.Request.Context(), k, sub, c.Writer)
	if c.Writer.Written() {
		return
	}
	if out.Task != nil {
		c.Header("X-Request-ID", out.Task.ID)
	}
	if err != nil {
		writeHubError(c, err)
		return
	}
	if cap == hub.Video {
		c.JSON(http.StatusAccepted, hubVideoView(out.Task))
		return
	}
	if out.Task.State == "running" {
		c.Header("X-Billing-Status", "pending")
	}
	c.Data(http.StatusOK, out.ContentType, out.Data)
}

func (h *OpenAIGatewayHandler) readModelHub(c *gin.Context, k *service.APIKey, path string) {
	switch {
	case path == "/models", path == "/videos/models", strings.HasPrefix(path, "/models/"):
		pub, err := h.modelHub.Visible(c.Request.Context(), *k.GroupID)
		if err != nil || pub == nil {
			writeHubError(c, service.ErrHubUnavailable)
			return
		}
		models := make([]gin.H, 0, len(pub.Models))
		for _, v := range pub.Models {
			if path == "/videos/models" && v.Capability != hub.Video {
				continue
			}
			row := gin.H{"object": "model", "id": v.ID, "name": v.Name, "capability": v.Capability, "params": v.Params}
			if path == "/models/"+v.ID {
				c.JSON(200, row)
				return
			}
			models = append(models, row)
		}
		if strings.HasPrefix(path, "/models/") {
			writeHubError(c, service.ErrHubMissing)
			return
		}
		c.JSON(200, gin.H{"object": "list", "data": models})
	case strings.HasPrefix(path, "/videos/"):
		id := strings.TrimPrefix(path, "/videos/")
		id, content := strings.CutSuffix(id, "/content")
		operation := ""
		if id == "lookup" {
			if content || len(c.Request.Header.Values("Idempotency-Key")) != 1 {
				writeHubError(c, service.ErrHubInvalid)
				return
			}
			operation = c.GetHeader("Idempotency-Key")
		}
		task, err := h.modelHub.VideoTask(c.Request.Context(), k, id, operation)
		if err != nil {
			writeHubError(c, err)
			return
		}
		if !content {
			c.JSON(200, hubVideoView(task))
			return
		}
		index, err := strconv.Atoi(c.DefaultQuery("index", "0"))
		if err != nil || index < 0 || len(c.QueryArray("index")) > 1 {
			writeHubError(c, service.ErrHubInvalid)
			return
		}
		resp, err := h.modelHub.Content(c.Request.Context(), task, index)
		if err != nil {
			writeHubError(c, err)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		for _, key := range []string{"Content-Type", "Content-Length"} {
			if v := resp.Header.Get(key); v != "" {
				c.Header(key, v)
			}
		}
		c.Header("X-Accel-Buffering", "no")
		c.Status(http.StatusOK)
		if _, err := io.Copy(c.Writer, resp.Body); err != nil {
			// Do not finalize a truncated chunked response as a successful file.
			_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(-time.Second))
			c.Abort()
		}
	default:
		RejectUnboundModelHub(c)
	}
}

func hubVideoView(t *service.HubTask) gin.H {
	path := "/v1/videos/" + t.ID
	out := gin.H{"id": t.ID, "generation_id": t.ID, "polling_url": path, "model": t.Model, "status": "in_progress", "billing_status": "held", "reserved_credits": t.Hold}
	switch t.State {
	case "reserved", "sending":
		out["status"] = "queued"
	case "review":
		out["status"] = "review"
		out["billing_status"] = "review"
	case "settled", "released":
		out["status"] = t.Result
		out["billing_status"] = t.State
		out["charged_credits"] = t.Actual
		if t.State == "settled" && t.Result == "completed" {
			links := make([]string, 0, t.Outputs)
			for i := 0; i < t.Outputs; i++ {
				links = append(links, fmt.Sprintf("%s/content?index=%d", path, i))
			}
			out["urls"] = links
			if t.ExpiresAt > 0 {
				out["expires_at"] = t.ExpiresAt
			}
		} else {
			out["error"] = "Video unavailable. Check the billing status before starting a new task."
		}
	}
	return out
}

func writeHubError(c *gin.Context, err error) {
	code, kind, message := http.StatusServiceUnavailable, "service_error", "Request unavailable. Check the original operation before resubmitting."
	switch {
	case errors.Is(err, service.ErrHubInvalid):
		code, kind, message = 400, "invalid_request_error", "Check model parameters, reference inputs and the idempotency key."
	case errors.Is(err, service.ErrHubUnavailable), errors.Is(err, service.ErrHubPlatformQuota):
		code, kind, message = 403, "permission_error", "This model or billing mode is unavailable for this key."
	case errors.Is(err, service.ErrHubMissing):
		code, kind, message = 404, "not_found_error", "Task or model not found."
	case errors.Is(err, service.ErrHubConflict), errors.Is(err, service.ErrHubDuplicate):
		code, kind, message = 409, "conflict_error", "Operation already submitted or changed. Do not replay."
	case errors.Is(err, service.ErrHubFunds):
		code, kind, message = 402, "insufficient_balance", "Insufficient available balance or quota."
	case errors.Is(err, service.ErrHubBusy):
		code, kind, message = 429, "capacity_error", "Capacity currently unavailable."
	case errors.Is(err, service.ErrHubPending):
		code, kind, message = 503, "billing_pending", "Result unknown. Check the original task. Do not resubmit."
	case errors.Is(err, service.ErrHubRejected):
		code, kind, message = 422, "generation_error", "Generation rejected or failed. Check billing before resubmitting."
	case errors.Is(err, service.ErrHubContentGone):
		code, kind, message = 410, "content_gone", "The original video is no longer available."
	}
	c.AbortWithStatusJSON(code, gin.H{"error": gin.H{"type": kind, "message": message}})
}

func (h *OpenAIGatewayHandler) HubReviewList(c *gin.Context) {
	if !hubCatalogAdmin(c) {
		return
	}
	tasks, next, err := h.modelHub.PendingReview(c.Request.Context(), c.Query("before"))
	if err != nil {
		response.Error(c, 503, "Review queue unavailable")
		return
	}
	out := make([]gin.H, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, gin.H{"id": t.ID, "model": t.Model, "capability": t.Capability, "group_id": t.GroupID, "state": t.State, "hold": t.Hold, "reason": t.Reason, "has_upstream_id": t.UpstreamID != "", "created_at": t.CreatedAt})
	}
	response.Success(c, gin.H{"items": out, "next_cursor": next})
}
func (h *OpenAIGatewayHandler) HubReviewAction(c *gin.Context) {
	if !hubCatalogAdmin(c) {
		return
	}
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	var input struct {
		Action     string `json:"action"`
		UpstreamID string `json:"upstream_id"`
		Reason     string `json:"reason"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err != nil || !jsontext.Value(body).IsValid() || decoder.Decode(&input) != nil {
		response.BadRequest(c, "Invalid review action")
		return
	}
	if err := h.modelHub.Review(c.Request.Context(), c.Param("id"), input.Action, input.UpstreamID, input.Reason, subject.UserID); err != nil {
		response.Error(c, 409, "Unable to confirm this task. Refresh and verify the original receipt.")
		return
	}
	response.Success(c, gin.H{"ok": true})
}
