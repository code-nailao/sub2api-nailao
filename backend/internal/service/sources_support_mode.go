package service

import (
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	SettingKeyInvoiceMode = "invoice_mode"
	SettingKeyTicketMode  = "ticket_mode"

	SupportModeEnabled  = "enabled"
	SupportModePaused   = "paused"
	SupportModeDisabled = "disabled"
)

// ParseSupportMode keeps existing sites enabled when no mode has been stored.
func ParseSupportMode(raw string) string {
	mode := strings.TrimSpace(raw)
	if ValidSupportMode(mode) {
		return mode
	}
	return SupportModeEnabled
}

func ValidSupportMode(mode string) bool {
	return mode == SupportModeEnabled || mode == SupportModePaused || mode == SupportModeDisabled
}

func addSupportModeUpdate(updates map[string]string, key, mode string) error {
	// Older Go callers omit these fields. HTTP rejects explicitly empty modes.
	if mode == "" {
		return nil
	}
	if !ValidSupportMode(mode) {
		return infraerrors.BadRequest("INVALID_SUPPORT_MODE", "Invalid "+key)
	}
	updates[key] = mode
	return nil
}
