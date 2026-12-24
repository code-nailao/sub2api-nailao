package admin

import (
	"log/slog"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// The transaction already committed. Record the exact keys before a fallible
// readback and never turn a successful write into an instruction to retry it.
func (h *SettingHandler) respondCommittedLoginSettings(c *gin.Context, changed []string, mixed bool) {
	auditChangedSettings(c, changed)
	ctx := c.Request.Context()
	settings, err := h.settingService.ReadCommittedLoginSettings(ctx, mixed)
	if err == nil {
		if h.opsService != nil && slices.Contains(changed, service.SettingKeyOpsMonitoringEnabled) {
			h.opsService.SetMonitoringEnabled(settings.OpsMonitoringEnabled)
		}
		if slices.ContainsFunc(changed, func(key string) bool { return strings.HasPrefix(key, "dingtalk_connect_") }) {
			h.ensureDingTalkSyncAttributes(ctx, settings)
		}
		if defaults, readErr := h.settingService.GetAuthSourceDefaultSettings(ctx); readErr == nil {
			h.respondSettings(c, settings, defaults)
			return
		}
	}
	slog.Warn("login settings committed but readback unavailable")
	response.Success(c, gin.H{"settings_committed": true, "settings_refresh_required": true, "changed_keys": changed})
}
