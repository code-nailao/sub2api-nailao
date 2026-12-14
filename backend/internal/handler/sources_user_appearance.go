package handler

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// GetAppearance returns the signed-in user's saved overrides, even while editing is disabled.
func (h *UserHandler) GetAppearance(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	appearance, err := h.userService.GetAppearance(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	response.Success(c, appearance)
}

// UpdateAppearance uses the site's existing settings service supplied by the user routes.
func (h *UserHandler) UpdateAppearance(settings *service.SettingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		subject, ok := middleware.GetAuthSubjectFromContext(c)
		if !ok || subject.UserID <= 0 {
			response.Unauthorized(c, "User not authenticated")
			return
		}
		ctx := c.Request.Context()
		role, _ := middleware.GetUserRoleFromContext(c)
		if role != service.RoleAdmin && (settings == nil || !settings.IsConsoleThemeCustomizable(ctx)) {
			response.Forbidden(c, "Appearance customization is disabled")
			return
		}

		// A map distinguishes explicit null from an omitted field and enforces exact key names.
		var fields map[string]*string
		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
		if err != nil || !hasUniqueJSONMembers(body) || json.Unmarshal(body, &fields) != nil || fields == nil {
			response.BadRequest(c, "Invalid appearance request")
			return
		}
		for key, value := range fields {
			if (key != "color" && key != "mode") || value == nil {
				response.BadRequest(c, "Expected color or mode as a string")
				return
			}
		}
		appearance, err := h.userService.UpdateAppearance(ctx, subject.UserID, service.UserAppearancePatch{
			Color: fields["color"], Mode: fields["mode"],
		})
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		response.Success(c, appearance)
	}
}
