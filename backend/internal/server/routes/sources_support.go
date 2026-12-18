package routes

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

// Attach to the authenticated console groups only. Private conversations and
// billing records are outside the scope of automation and management keys.
func registerConsoleSupport(h *handler.Handlers, group *gin.RouterGroup, admin bool) {
	scoped := group.Group("", consoleSession(admin))
	if h.Notifications != nil {
		if admin {
			h.Notifications.Register(nil, scoped)
		} else {
			h.Notifications.Register(scoped, nil)
		}
	}
	if admin {
		if h.Diagnostics != nil {
			h.Diagnostics.Register(scoped)
		}
		if h.OfficialStatus != nil {
			scoped.GET("/official-status", h.OfficialStatus.GetConfig)
			scoped.PUT("/official-status", h.OfficialStatus.PutConfig)
		}
		if h.Tickets != nil {
			h.Tickets.Register(nil, scoped)
		}
		if h.Invoices != nil {
			h.Invoices.Register(nil, scoped)
		}
		if h.InvoiceCredits != nil {
			h.InvoiceCredits.Register(nil, scoped)
		}
		return
	}
	if h.Billing != nil {
		h.Billing.Register(scoped)
	}
	if h.Rebates != nil {
		h.Rebates.Register(scoped.Group("/user"))
	}
	if h.OfficialStatus != nil {
		scoped.GET("/official-status", h.OfficialStatus.List)
	}
	if h.Tickets != nil {
		h.Tickets.Register(scoped, nil)
	}
	if h.Invoices != nil {
		h.Invoices.Register(scoped, nil)
	}
}

func consoleSession(admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		method := c.GetString("auth_method")
		subject, ok := middleware.GetAuthSubjectFromContext(c)
		if !ok || subject.UserID <= 0 || (method != "" && method != "jwt") || (admin && method != "jwt") {
			middleware.AbortWithError(c, http.StatusForbidden, "CONSOLE_SESSION_REQUIRED", "Sign in to the console to access this resource")
			return
		}
		c.Next()
	}
}
