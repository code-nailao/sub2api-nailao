package service

import (
	"context"
	"errors"
	"strconv"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	SettingKeyConsoleThemeColor        = "console_theme_color"
	SettingKeyConsoleThemeNeutral      = "console_theme_neutral"
	SettingKeyConsoleThemeMode         = "console_theme_mode"
	SettingKeyConsoleThemeCustomizable = "console_theme_customizable"
	defaultConsoleThemeColor           = "tide-blue"
	defaultConsoleThemeNeutral         = "auto"
	defaultConsoleThemeMode            = "system"
)

// ValidConsoleThemeColor matches the palette keys in extensions/sources-brand/tokens.mjs.
func ValidConsoleThemeColor(color string) bool {
	switch color {
	case "tide-blue", "ink", "sources-blue", "teal", "warm-natural", "forest-green", "orange", "yellow", "red", "slate":
		return true
	}
	return false
}

// ValidConsoleThemeNeutral checks the site-wide neutral palette independently of the accent color.
func ValidConsoleThemeNeutral(neutral string) bool {
	switch neutral {
	case "auto", "fog", "neutral", "cool", "graphite", "warm":
		return true
	}
	return false
}

// ValidConsoleThemeMode checks both site and account theme modes.
func ValidConsoleThemeMode(mode string) bool {
	return mode == "system" || mode == "light" || mode == "dark"
}

func parseConsoleThemeColor(raw string) string {
	if ValidConsoleThemeColor(raw) {
		return raw
	}
	return defaultConsoleThemeColor
}

func parseConsoleThemeNeutral(raw string) string {
	if ValidConsoleThemeNeutral(raw) {
		return raw
	}
	return defaultConsoleThemeNeutral
}

func parseConsoleThemeMode(raw string) string {
	if ValidConsoleThemeMode(raw) {
		return raw
	}
	return defaultConsoleThemeMode
}

// IsConsoleThemeCustomizable preserves the old default for missing settings.
// A storage failure must not bypass an administrator's explicit restriction.
func (s *SettingService) IsConsoleThemeCustomizable(ctx context.Context) bool {
	value, err := s.settingRepo.GetValue(ctx, SettingKeyConsoleThemeCustomizable)
	if err != nil {
		return errors.Is(err, ErrSettingNotFound)
	}
	return !isFalseSettingValue(value)
}

func addConsoleSettingsUpdates(updates map[string]string, settings *SystemSettings) error {
	if err := addConsoleCornerRadiusUpdate(updates, settings.ConsoleCornerRadius); err != nil {
		return err
	}
	if err := addSupportModeUpdate(updates, SettingKeyInvoiceMode, settings.InvoiceMode); err != nil {
		return err
	}
	if err := addSupportModeUpdate(updates, SettingKeyTicketMode, settings.TicketMode); err != nil {
		return err
	}
	if err := ValidateTicketDailyLimit(settings.TicketDailyLimit); err != nil {
		return err
	}
	updates[SettingKeyTicketDailyLimit] = strconv.Itoa(settings.TicketDailyLimit)
	updates[SettingKeyKeyRecommendedEnabled] = strconv.FormatBool(settings.KeyRecommendedEnabled)
	updates[SettingKeyKeyRecommendedGroupIDs] = FormatKeyRecommendedGroupIDs(settings.KeyRecommendedGroupIDs)
	updates[SettingKeyKeyRecommendedLabel] = NormalizeKeyRecommendedLabel(settings.KeyRecommendedLabel)
	updates[SettingKeyBillingMenuOrder] = strings.Join(NormalizeBillingMenuOrder(settings.BillingMenuOrder), ",")
	// An explicit clear is serialized as []. A zero-value Go field has no menu payload.
	if settings.CustomMenuItems != "" {
		updates[SettingKeyCustomMenuItems] = settings.CustomMenuItems
	}

	// Legacy Go callers construct SystemSettings without theme fields. HTTP
	// updates merge against the loaded defaults and reject explicit empty strings.
	if settings.ConsoleThemeColor != "" {
		if !ValidConsoleThemeColor(settings.ConsoleThemeColor) {
			return infraerrors.BadRequest("INVALID_CONSOLE_THEME_COLOR", "Invalid console_theme_color")
		}
		updates[SettingKeyConsoleThemeColor] = settings.ConsoleThemeColor
	}
	if settings.ConsoleThemeNeutral != "" {
		if !ValidConsoleThemeNeutral(settings.ConsoleThemeNeutral) {
			return infraerrors.BadRequest("INVALID_CONSOLE_THEME_NEUTRAL", "Invalid console_theme_neutral")
		}
		updates[SettingKeyConsoleThemeNeutral] = settings.ConsoleThemeNeutral
	}
	if settings.ConsoleThemeMode != "" {
		if !ValidConsoleThemeMode(settings.ConsoleThemeMode) {
			return infraerrors.BadRequest("INVALID_CONSOLE_THEME_MODE", "Invalid console_theme_mode")
		}
		updates[SettingKeyConsoleThemeMode] = settings.ConsoleThemeMode
	}
	if settings.ConsoleThemeColor != "" || settings.ConsoleThemeMode != "" || settings.ConsoleThemeCustomizable {
		updates[SettingKeyConsoleThemeCustomizable] = strconv.FormatBool(settings.ConsoleThemeCustomizable)
	}
	if err := addSidebarOrderUpdate(updates, SettingKeyUserSidebarOrder, &settings.UserSidebarOrder, settings.CustomMenuItems); err != nil {
		return err
	}
	return addSidebarOrderUpdate(updates, SettingKeyAdminSidebarOrder, &settings.AdminSidebarOrder, settings.CustomMenuItems)
}

// UpdateConsoleSettings shares validation and storage with mixed settings saves,
// but never rewrites unrelated legacy settings or refreshes gateway runtimes.
func (s *SettingService) UpdateConsoleSettings(ctx context.Context, settings *SystemSettings, omitted OmittedSettingKeys) error {
	updates := make(map[string]string)
	if err := addConsoleSettingsUpdates(updates, settings); err != nil {
		return err
	}
	omitted.dropFrom(updates)
	return s.saveConsoleSettings(ctx, updates)
}

func (s *SettingService) saveConsoleSettings(ctx context.Context, updates map[string]string) error {
	if len(updates) == 0 {
		return nil
	}
	if err := s.settingRepo.SetMultiple(ctx, updates); err != nil {
		return err
	}
	s.invalidatePublicSettingsCache()
	return nil
}
