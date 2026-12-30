package middleware

import (
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"net/http"
)

// Only the gateway chain containing HandleModelHub may accept a dedicated key.
// This also covers unversioned aliases and alternative protocol routers.
func MarkHubGateway(c *gin.Context) {
	c.Set("sources.hub.gateway", true)
	c.Next()
}

func admitHubGateway(c *gin.Context, k *service.APIKey) bool {
	if k == nil || k.GroupID == nil {
		return true
	}
	if _, bound := service.HubGroup(*k.GroupID); !bound {
		return true
	}
	if c.GetBool("sources.hub.gateway") && !k.IsSmartRouting() && !k.IsTeamKey() {
		return true
	}
	AbortWithError(c, http.StatusForbidden, "UNSUPPORTED_ENDPOINT", "This key requires its dedicated model endpoint")
	return false
}
