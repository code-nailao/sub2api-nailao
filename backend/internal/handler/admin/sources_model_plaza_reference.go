package admin

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func referencePricesFullAccess(c *gin.Context) bool {
	if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Forbidden(c, "Full administrator access required")
		return false
	}
	return true
}

func (h *SettingHandler) GetModelPlazaReferencePrices(c *gin.Context) {
	if !referencePricesFullAccess(c) {
		return
	}
	settings, err := h.settingService.GetModelPlazaReferencePrices(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, settings)
}

func (h *SettingHandler) UpdateModelPlazaReferencePrices(c *gin.Context) {
	if !referencePricesFullAccess(c) {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.ModelPlazaReferenceMaxBytes)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	var settings service.ModelPlazaReferencePrices
	if err := decoder.Decode(&settings); err != nil {
		response.BadRequest(c, "Invalid reference price document")
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		response.BadRequest(c, "Expected one reference price document")
		return
	}
	updated, err := h.settingService.SetModelPlazaReferencePrices(c.Request.Context(), &settings)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}
