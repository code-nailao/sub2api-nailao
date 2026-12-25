package admin

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) operations(c *gin.Context) *service.AccountOperationsService {
	c.Header("Cache-Control", "no-store")
	if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Forbidden(c, "Administrator access required")
		return nil
	}
	if h != nil {
		if ops := h.accountTestService.AccountOperations(); ops != nil {
			return ops
		}
	}
	response.Error(c, http.StatusServiceUnavailable, "Account operations unavailable")
	return nil
}
