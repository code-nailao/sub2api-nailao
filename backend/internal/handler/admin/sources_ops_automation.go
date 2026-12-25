package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) RegisterSourcesAutomation(r *gin.RouterGroup, stepUp gin.HandlerFunc) {
	r.GET("/config", h.getAutomationConfig)
	r.GET("/options", h.automationOptions)
	r.GET("/accounts", h.automationAccounts)
	r.GET("/plans", h.automationPlans)
	r.GET("/audit", h.automationAudit)
	r.POST("/plans/preview", h.previewAutomationPlan)
	r.PUT("/config", stepUp, h.saveAutomationConfig)
	r.POST("/plans", stepUp, h.saveAutomationPlan)
	r.POST("/plans/:id/cancel", stepUp, h.updateAutomationPlan(false))
	r.POST("/plans/:id/restore", stepUp, h.updateAutomationPlan(true))
}

func automationJSON(c *gin.Context, dest any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil || decoder.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "Invalid automation input")
		return false
	}
	return true
}

func (h *AccountHandler) getAutomationConfig(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	out, err := s.AutomationConfig(c.Request.Context())
	qualityResponse(c, out, err)
}

func (h *AccountHandler) automationOptions(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	out, err := s.AutomationOptions(c.Request.Context())
	qualityResponse(c, out, err)
}

func (h *AccountHandler) saveAutomationConfig(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	var body service.AutomationConfig
	if !automationJSON(c, &body) {
		return
	}
	out, err := s.SaveAutomationConfig(c.Request.Context(), walletAdminID(c), body)
	qualityResponse(c, out, err)
}

func (h *AccountHandler) previewAutomationPlan(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	var body service.AutomationPlanRequest
	if !automationJSON(c, &body) {
		return
	}
	out, err := s.PreviewAutomationPlan(c.Request.Context(), walletAdminID(c), body)
	qualityResponse(c, out, err)
}

func (h *AccountHandler) saveAutomationPlan(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	var body service.AutomationPlanConfirmation
	if !automationJSON(c, &body) {
		return
	}
	out, err := s.SaveAutomationPlan(c.Request.Context(), walletAdminID(c), body)
	qualityResponse(c, out, err)
}

func (h *AccountHandler) updateAutomationPlan(restore bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		s := h.operations(c)
		if s == nil {
			return
		}
		id, ok := qualityID(c, "id")
		if !ok {
			return
		}
		var body struct {
			Revision int64 `json:"revision"`
			Confirm  bool  `json:"confirm"`
		}
		if !automationJSON(c, &body) {
			return
		}
		if !body.Confirm {
			response.BadRequest(c, "Confirmation required")
			return
		}
		out, err := s.UpdateAutomationPlan(c.Request.Context(), walletAdminID(c), id, body.Revision, restore)
		qualityResponse(c, out, err)
	}
}

func automationQuery(c *gin.Context) (service.AutomationQuery, bool) {
	page, size := response.ParsePagination(c)
	var id int64
	if v := c.Query("account_id"); v != "" {
		var err error
		id, err = strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			response.BadRequest(c, "Invalid account identifier")
			return service.AutomationQuery{}, false
		}
	}
	return service.AutomationQuery{AccountID: id, Page: page, PageSize: size, State: c.Query("state"),
		Kind: c.Query("kind"), Action: c.Query("action"), AuthType: c.Query("auth_type"), Search: c.Query("search")}, true
}

func (h *AccountHandler) automationPlans(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	if query, ok := automationQuery(c); ok {
		items, total, err := s.ListAutomationPlans(c.Request.Context(), query)
		if !response.ErrorFrom(c, err) {
			response.Paginated(c, items, total, query.Page, query.PageSize)
		}
	}
}

func (h *AccountHandler) automationAudit(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	if query, ok := automationQuery(c); ok {
		items, total, err := s.ListAutomationAudit(c.Request.Context(), query)
		if !response.ErrorFrom(c, err) {
			response.Paginated(c, items, total, query.Page, query.PageSize)
		}
	}
}

func (h *AccountHandler) automationAccounts(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	if query, ok := automationQuery(c); ok {
		items, total, err := s.ListAutomationAccounts(c.Request.Context(), query)
		if !response.ErrorFrom(c, err) {
			response.Paginated(c, items, total, query.Page, query.PageSize)
		}
	}
}
