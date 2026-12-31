package handler

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"io"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	hub "sources.local/modelhub"
)

func hubCatalogAdmin(c *gin.Context) bool {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	role, _ := middleware.GetUserRoleFromContext(c)
	if !ok || subject.UserID <= 0 || role != service.RoleAdmin || adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Forbidden(c, "Administrator access required")
		return false
	}
	c.Header("Cache-Control", "no-store")
	return true
}

func (h *OpenAIGatewayHandler) HubGroups(c *gin.Context) {
	if !hubCatalogAdmin(c) {
		return
	}
	groups, err := h.modelHub.HubCatalogs(c.Request.Context())
	if !response.ErrorFrom(c, err) {
		response.Success(c, groups)
	}
}

func (h *OpenAIGatewayHandler) hubCatalogGroupID(c *gin.Context) (int64, bool) {
	if !hubCatalogAdmin(c) {
		return 0, false
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid group ID")
		return 0, false
	}
	if h.modelHub == nil {
		response.NotFound(c, "Model discovery is unavailable")
		return 0, false
	}
	return id, true
}

func (h *OpenAIGatewayHandler) HubSync(c *gin.Context) {
	id, ok := h.hubCatalogGroupID(c)
	if !ok {
		return
	}
	if c.Request.Body != nil {
		data, err := io.ReadAll(io.LimitReader(c.Request.Body, 1))
		if err != nil || len(data) != 0 {
			response.BadRequest(c, "Discovery does not accept a request body")
			return
		}
	}
	snapshot, err := h.modelHub.SyncHubCatalog(c.Request.Context(), id)
	if !response.ErrorFrom(c, err) {
		response.Success(c, snapshot)
	}
}

func (h *OpenAIGatewayHandler) HubSave(c *gin.Context) {
	id, ok := h.hubCatalogGroupID(c)
	if !ok {
		return
	}
	var body struct {
		Revision int64       `json:"revision"`
		Paused   *bool       `json:"paused"`
		Models   []hub.Model `json:"models"`
	}
	data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 8<<20))
	if err != nil || !jsontext.Value(data).IsValid() {
		response.BadRequest(c, "Invalid model review")
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&body) != nil || body.Revision <= 0 || body.Models == nil || body.Paused == nil {
		response.BadRequest(c, "Invalid model review")
		return
	}
	snapshot, err := h.modelHub.SaveHubCatalog(c.Request.Context(), id, body.Revision, *body.Paused, body.Models)
	if !response.ErrorFrom(c, err) {
		response.Success(c, snapshot)
	}
}
