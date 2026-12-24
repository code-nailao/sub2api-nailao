package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

// Mount inside the existing authenticated and audited groups. Scoped or
// machine admin keys cannot exercise the interactive administration routes.
func registerTeams(group *gin.RouterGroup, h *handler.SourcesTeamsHandler, admin bool, step gin.HandlerFunc, limit *middleware.PanelRateLimiter) {
	if h == nil {
		return
	}
	g := group.Group("/teams", consoleSession(admin))
	endpoint := func(op string) gin.HandlerFunc { return h.Endpoint(admin, op) }
	g.GET("/:id", endpoint("detail"))
	g.GET("/:id/members", endpoint("members"))
	g.GET("/:id/wallet/ledger", limit.Heavy(), endpoint("ledger"))
	g.DELETE("/:id", limit.Heavy(), step, endpoint("dissolve"))
	g.DELETE("/:id/members/:user_id", step, endpoint("remove"))
	if admin {
		g.GET("", endpoint("search"))
		g.GET("/settings", endpoint("settings"))
		g.GET("/:id/holds", limit.Heavy(), h.AdminHolds)
		g.GET("/:id/holds/:hold_id", limit.Heavy(), h.AdminHold)
		g.POST("/:id/holds/:hold_id/reconcile", limit.Heavy(), step, h.ReconcileHold)
		g.PATCH("/settings", step, endpoint("configure"))
		g.PATCH("/:id", step, endpoint("update"))
		g.GET("/:id/usage", limit.Heavy(), h.AdminUsage)
		g.GET("/:id/usage/summary", limit.Heavy(), h.AdminUsageSummary)
		return
	}
	g.GET("", endpoint("mine"))
	g.POST("", endpoint("create"))
	g.PATCH("/:id", endpoint("update"))
	g.POST("/:id/leave", endpoint("leave"))
	g.POST("/:id/transfer-ownership", limit.Heavy(), step, endpoint("transfer"))
	g.PATCH("/:id/members/:user_id", endpoint("edit"))
	g.POST("/:id/members/:user_id/reset-quota", endpoint("reset"))
	g.POST("/:id/wallet/receipt", endpoint("receipt"))
	g.GET("/:id/groups", h.AvailableGroups)
	g.POST("/:id/wallet/deposit", limit.Heavy(), step, endpoint("deposit"))
	g.POST("/:id/wallet/withdraw", limit.Heavy(), step, endpoint("withdraw"))
	g.GET("/:id/invitations", endpoint("invitations"))
	g.POST("/:id/invitations", limit.Heavy(), endpoint("invite"))
	g.DELETE("/:id/invitations/:invite_id", endpoint("revoke"))
	g.GET("/invitations/mine", endpoint("inbox"))
	g.POST("/invitations/preview", endpoint("preview"))
	g.POST("/invitations/accept", endpoint("accept"))
	g.POST("/invitations/:invite_id/accept", endpoint("accept"))
	g.POST("/invitations/:invite_id/decline", endpoint("decline"))
	g.GET("/:id/usage", limit.Heavy(), h.Usage)
	g.GET("/:id/usage/summary", limit.Heavy(), h.UsageSummary)
	g.GET("/:id/api-keys", h.ListKeys)
	g.POST("/:id/api-keys", step, h.CreateKey)
	g.PUT("/:id/api-keys/:key_id", h.UpdateKey)
	g.POST("/:id/api-keys/:key_id/rotate", step, h.RotateKey)
	g.DELETE("/:id/api-keys/:key_id", h.DeleteKey)
}
