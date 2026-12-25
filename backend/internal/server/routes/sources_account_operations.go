package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

// Inherit authentication, administrative audit, rate limits and compliance
// checks. None of these routes are in the scoped account-key permission set.
func registerAccountOperations(admin *gin.RouterGroup, h *handler.Handlers, stepUp gin.HandlerFunc) {
	if h.Admin.Account == nil {
		return
	}
	ops := admin.Group("", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
			response.Forbidden(c, "Administrator access required")
			c.Abort()
			return
		}
		c.Next()
	})
	a := h.Admin.Account
	a.RegisterSourcesSites(ops.Group("/upstream-monitor"), stepUp)
	a.RegisterSourcesNotices(ops.Group("/account-ops"), stepUp)
	a.RegisterSourcesAutomation(ops.Group("/ops-automation"), stepUp)
	a.RegisterSourcesHealth(ops.Group("/credential-guard"), stepUp)
}
