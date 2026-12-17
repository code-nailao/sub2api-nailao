package admin

import (
	"encoding/json"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func onlyConsoleSettings(fields map[string]json.RawMessage) bool {
	for key := range fields {
		switch key {
		case service.SettingKeyConsoleCornerRadius, service.SettingKeyBillingMenuOrder,
			service.SettingKeyInvoiceMode, service.SettingKeyTicketMode, service.SettingKeyTicketDailyLimit,
			service.SettingKeyKeyRecommendedEnabled, service.SettingKeyKeyRecommendedGroupIDs, service.SettingKeyKeyRecommendedLabel,
			service.SettingKeyConsoleThemeColor, service.SettingKeyConsoleThemeNeutral,
			service.SettingKeyConsoleThemeMode, service.SettingKeyConsoleThemeCustomizable,
			service.SettingKeyUserSidebarOrder, service.SettingKeyAdminSidebarOrder, service.SettingKeyCustomMenuItems:
		default:
			return false
		}
	}
	return len(fields) > 0
}

// Keep the effective value for audit, but don't overwrite an omitted key with
// its read-time fallback (or a stale value from a concurrent admin save).
func consoleSettingValue[T any](key string, value *T, previous T, omitted service.OmittedSettingKeys) T {
	if value == nil {
		omitted[key] = struct{}{}
		return previous
	}
	return *value
}

func (req *UpdateSettingsRequest) mergeConsoleSettings(dst, previous *service.SystemSettings, omitted service.OmittedSettingKeys) {
	dst.InvoiceMode = consoleSettingValue(service.SettingKeyInvoiceMode, req.InvoiceMode, previous.InvoiceMode, omitted)
	dst.TicketMode = consoleSettingValue(service.SettingKeyTicketMode, req.TicketMode, previous.TicketMode, omitted)
	dst.TicketDailyLimit = consoleSettingValue(service.SettingKeyTicketDailyLimit, req.TicketDailyLimit, previous.TicketDailyLimit, omitted)
	dst.KeyRecommendedEnabled = consoleSettingValue(service.SettingKeyKeyRecommendedEnabled, req.KeyRecommendedEnabled, previous.KeyRecommendedEnabled, omitted)
	dst.KeyRecommendedGroupIDs = service.NormalizeKeyRecommendedGroupIDs(consoleSettingValue(service.SettingKeyKeyRecommendedGroupIDs, req.KeyRecommendedGroupIDs, previous.KeyRecommendedGroupIDs, omitted))
	dst.KeyRecommendedLabel = service.NormalizeKeyRecommendedLabel(consoleSettingValue(service.SettingKeyKeyRecommendedLabel, req.KeyRecommendedLabel, previous.KeyRecommendedLabel, omitted))
	dst.ConsoleCornerRadius = consoleSettingValue(service.SettingKeyConsoleCornerRadius, req.ConsoleCornerRadius, previous.ConsoleCornerRadius, omitted)
	dst.BillingMenuOrder = service.NormalizeBillingMenuOrder(consoleSettingValue(service.SettingKeyBillingMenuOrder, req.BillingMenuOrder, previous.BillingMenuOrder, omitted))
	dst.ConsoleThemeColor = consoleSettingValue(service.SettingKeyConsoleThemeColor, req.ConsoleThemeColor, previous.ConsoleThemeColor, omitted)
	dst.ConsoleThemeNeutral = consoleSettingValue(service.SettingKeyConsoleThemeNeutral, req.ConsoleThemeNeutral, previous.ConsoleThemeNeutral, omitted)
	dst.ConsoleThemeMode = consoleSettingValue(service.SettingKeyConsoleThemeMode, req.ConsoleThemeMode, previous.ConsoleThemeMode, omitted)
	dst.ConsoleThemeCustomizable = consoleSettingValue(service.SettingKeyConsoleThemeCustomizable, req.ConsoleThemeCustomizable, previous.ConsoleThemeCustomizable, omitted)
	dst.UserSidebarOrder = consoleSettingValue(service.SettingKeyUserSidebarOrder, req.UserSidebarOrder, previous.UserSidebarOrder, omitted)
	dst.AdminSidebarOrder = consoleSettingValue(service.SettingKeyAdminSidebarOrder, req.AdminSidebarOrder, previous.AdminSidebarOrder, omitted)
}

// Both update paths use the same menu validation and generated IDs. Never
// re-serialize legacy menus when an editor omitted the list or sent null.
func (req *UpdateSettingsRequest) customMenuJSON(previous string, omitted service.OmittedSettingKeys) (string, error) {
	if req.CustomMenuItems == nil {
		omitted[service.SettingKeyCustomMenuItems] = struct{}{}
		return previous, nil
	}
	const (
		maxCustomMenuItems    = 20
		maxMenuItemLabelLen   = 50
		maxMenuItemURLLen     = 2048
		maxMenuItemIconSVGLen = 10 * 1024 // 10KB
		maxMenuItemIDLen      = 32
	)

	items := *req.CustomMenuItems
	if len(items) > maxCustomMenuItems {
		return "", infraerrors.BadRequest("", "Too many custom menu items (max 20)")
	}
	for i, item := range items {
		if strings.TrimSpace(item.Label) == "" {
			return "", infraerrors.BadRequest("", "Custom menu item label is required")
		}
		if len(item.Label) > maxMenuItemLabelLen {
			return "", infraerrors.BadRequest("", "Custom menu item label is too long (max 50 characters)")
		}
		urlTrimmed := strings.TrimSpace(item.URL)
		if strings.HasPrefix(urlTrimmed, "md:") {
			// Markdown page mode: URL = "md:<slug>"
			slug := strings.TrimPrefix(urlTrimmed, "md:")
			if slug == "" {
				return "", infraerrors.BadRequest("", "Custom menu item markdown slug cannot be empty (use md:slug format)")
			}
		} else {
			if urlTrimmed == "" {
				return "", infraerrors.BadRequest("", "Custom menu item URL is required (use md:slug for markdown pages)")
			}
			if len(item.URL) > maxMenuItemURLLen {
				return "", infraerrors.BadRequest("", "Custom menu item URL is too long (max 2048 characters)")
			}
			if err := config.ValidateAbsoluteHTTPURL(urlTrimmed); err != nil {
				return "", infraerrors.BadRequest("", "Custom menu item URL must be an absolute http(s) URL or md:<slug>")
			}
		}
		if item.Visibility != "user" && item.Visibility != "admin" {
			return "", infraerrors.BadRequest("", "Custom menu item visibility must be 'user' or 'admin'")
		}
		if len(item.IconSVG) > maxMenuItemIconSVGLen {
			return "", infraerrors.BadRequest("", "Custom menu item icon SVG is too large (max 10KB)")
		}
		// Auto-generate ID if missing
		if strings.TrimSpace(item.ID) == "" {
			id, err := generateMenuItemID()
			if err != nil {
				return "", infraerrors.InternalServer("", "Failed to generate menu item ID").WithCause(err)
			}
			items[i].ID = id
		} else if len(item.ID) > maxMenuItemIDLen {
			return "", infraerrors.BadRequest("", "Custom menu item ID is too long (max 32 characters)")
		} else if !menuItemIDPattern.MatchString(item.ID) {
			return "", infraerrors.BadRequest("", "Custom menu item ID contains invalid characters (only a-z, A-Z, 0-9, - and _ are allowed)")
		}
	}
	// ID uniqueness check
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		if _, exists := seen[item.ID]; exists {
			return "", infraerrors.BadRequest("", "Duplicate custom menu item ID: "+item.ID)
		}
		seen[item.ID] = struct{}{}
	}
	menuBytes, err := json.Marshal(items)
	if err != nil {
		return "", infraerrors.BadRequest("", "Failed to serialize custom menu items")
	}
	return string(menuBytes), nil
}
