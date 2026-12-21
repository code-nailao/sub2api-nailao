package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// GET only reads the current route and its local observations. A capability
// POST must never fall through to the normal test or its recovery side effects.
func (h *AccountHandler) bindAccountTest(c *gin.Context, id int64, req *TestAccountRequest) bool {
	var raw []byte
	if c.Request.Method == http.MethodPost {
		// Keep room for the two legacy media data URLs. Capability checks
		// have a much smaller allowlisted body and cannot supply either one.
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 33<<20)
		body, err := c.GetRawData()
		raw = bytes.TrimSpace(body)
		envelope := struct {
			*TestAccountRequest
			Capability      json.RawMessage `json:"capability"`
			Protocol        json.RawMessage `json:"protocol"`
			RouteID         json.RawMessage `json:"route_id"`
			ConfirmCost     json.RawMessage `json:"confirm_cost"`
			ConfirmMaxTurns json.RawMessage `json:"confirm_max_turns"`
		}{TestAccountRequest: req}
		if err != nil || len(raw) > 0 && (raw[0] != '{' || json.Unmarshal(raw, &envelope) != nil) {
			response.BadRequest(c, "Invalid account test")
			return false
		}
		if _, duplicate := requestmodel.ConflictingField("", raw); duplicate {
			response.BadRequest(c, "Ambiguous account test")
			return false
		}
		if !strings.EqualFold(strings.TrimSpace(req.Mode), "capability") && envelope.Capability == nil &&
			envelope.RouteID == nil && envelope.Protocol == nil && envelope.ConfirmCost == nil && envelope.ConfirmMaxTurns == nil {
			return true // including the original empty-body connectivity test
		}
	}
	c.Header("Cache-Control", "no-store")
	c.Header("X-Should-Retry", "false")
	role, _ := middleware.GetUserRoleFromContext(c)
	if role != service.RoleAdmin || c.GetString("auth_method") != service.AuditAuthMethodJWT ||
		adminaccess.FromContext(c.Request.Context()) != nil || c.GetHeader("X-Admin-UI-Request") != "1" {
		response.Forbidden(c, "An interactive administrator session is required")
		return false
	}
	ctx := c.Request.Context()
	if c.Request.Method == http.MethodGet {
		report, err := h.accountTestService.AccountCapabilityStatus(ctx, id, c.Query("model_id"))
		if !response.ErrorFrom(c, err) {
			response.Success(c, report)
		}
		return false
	}
	var in struct {
		Mode string `json:"mode"`
		service.AccountCapabilityRequest
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if len(raw) > 2048 || decoder.Decode(&in) != nil || in.Mode != "capability" {
		response.BadRequest(c, "Invalid capability check")
		return false
	}
	report, err := h.accountTestService.CheckAccountCapability(ctx, id, in.AccountCapabilityRequest)
	if !response.ErrorFrom(c, err) {
		response.Success(c, report)
	}
	return false
}
