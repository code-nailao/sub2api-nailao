package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) RegisterSourcesHealth(r *gin.RouterGroup, stepUp gin.HandlerFunc) {
	r.GET("", h.sourcesHealthAccounts)
	r.GET("/groups", h.sourcesHealthGroups)
	r.GET("/events", h.sourcesHealthEvents)
	r.PUT("/policies", stepUp, h.sourcesHealthPolicies)
	r.POST("/accounts/:id/check", stepUp, h.sourcesHealthCheck)
	r.POST("/accounts/:id/restore", stepUp, h.sourcesHealthRestore)
}

func (h *AccountHandler) sourcesHealthAccounts(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	filter, ok := parseHealthFilter(c)
	if !ok {
		return
	}
	items, total, err := s.ListHealthAccounts(c.Request.Context(), filter)
	if !healthError(c, err) {
		response.Paginated(c, items, total, filter.Page, filter.PageSize)
	}
}

func (h *AccountHandler) sourcesHealthGroups(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	filter, ok := parseHealthFilter(c)
	if !ok {
		return
	}
	items, total, err := s.ListHealthGroups(c.Request.Context(), filter)
	if !healthError(c, err) {
		response.Paginated(c, items, total, filter.Page, filter.PageSize)
	}
}

func (h *AccountHandler) sourcesHealthEvents(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	filter, ok := parseHealthFilter(c)
	if !ok {
		return
	}
	items, total, err := s.ListHealthEvents(c.Request.Context(), filter)
	if !healthError(c, err) {
		response.Paginated(c, items, total, filter.Page, filter.PageSize)
	}
}

func (h *AccountHandler) sourcesHealthPolicies(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	actor, ok := healthActor(c)
	if !ok {
		return
	}
	in, ok := decodeHealthPolicy(c)
	if !ok {
		return
	}
	changed, err := s.SaveHealthPolicies(c.Request.Context(), actor, in)
	if !healthError(c, err) {
		response.Success(c, gin.H{"changed": changed})
	}
}

func (h *AccountHandler) sourcesHealthCheck(c *gin.Context) {
	h.sourcesHealthInspect(c, false)
}

func (h *AccountHandler) sourcesHealthRestore(c *gin.Context) {
	h.sourcesHealthInspect(c, true)
}

func (h *AccountHandler) sourcesHealthInspect(c *gin.Context, restore bool) {
	s := h.operations(c)
	if s == nil {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		healthBadRequest(c)
		return
	}
	actor, ok := healthActor(c)
	if !ok {
		return
	}
	inspect := s.CheckHealthAccount
	if restore {
		inspect = s.RestoreHealthAccount
	}
	out, err := inspect(c.Request.Context(), id, actor)
	if !healthError(c, err) {
		response.Success(c, out)
	}
}

func healthActor(c *gin.Context) (int64, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Forbidden(c, "Administrator access required")
		return 0, false
	}
	return subject.UserID, true
}

func parseHealthFilter(c *gin.Context) (service.HealthPageFilter, bool) {
	page, errPage := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, errSize := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	account, errAccount := strconv.ParseInt(c.DefaultQuery("account_id", "0"), 10, 64)
	group, errGroup := strconv.ParseInt(c.DefaultQuery("group_id", "0"), 10, 64)
	if errPage != nil || errSize != nil || errAccount != nil || errGroup != nil {
		healthBadRequest(c)
		return service.HealthPageFilter{}, false
	}
	return service.HealthPageFilter{
		Page: page, PageSize: size, AccountID: account, GroupID: group,
		State: c.Query("state"), Platform: c.Query("platform"),
	}, true
}

func decodeHealthPolicy(c *gin.Context) (service.HealthPolicyInput, bool) {
	var in service.HealthPolicyInput
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&in) != nil || decoder.Decode(new(any)) != io.EOF {
		healthBadRequest(c)
		return service.HealthPolicyInput{}, false
	}
	return in, true
}

func healthBadRequest(c *gin.Context) {
	response.ErrorWithDetails(c, http.StatusBadRequest, "Invalid credential guard input", "HEALTH_INVALID_INPUT", nil)
}

func healthError(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	status, detail := infraerrors.ToHTTP(err)
	if status >= 500 {
		response.Error(c, http.StatusInternalServerError, "Credential guard unavailable")
	} else {
		response.ErrorWithDetails(c, status, detail.Message, detail.Reason, nil)
	}
	return true
}
