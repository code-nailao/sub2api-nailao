package service

import (
	"context"
	"errors"
	"strconv"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var ErrOIDCSettingsChanged = infraerrors.Conflict("OIDC_SETTINGS_CHANGED", "OIDC is disabled. Refresh settings before editing it.")

// LoginSettingsWriter returns only the keys changed by a successful commit.
type LoginSettingsWriter interface {
	CommitLoginSettings(ctx context.Context, updates map[string]string, requireOIDC, oidcDefault bool) ([]string, error)
}

func (s *SettingService) commitLoginSettings(ctx context.Context, updates map[string]string, requireOIDC bool) ([]string, error) {
	writer, ok := s.settingRepo.(LoginSettingsWriter)
	if !ok {
		return nil, infraerrors.InternalServer("LOGIN_SETTINGS_UNAVAILABLE", "Atomic login settings storage unavailable")
	}
	changed, err := writer.CommitLoginSettings(ctx, updates, requireOIDC, s.cfg != nil && s.cfg.OIDC.Enabled)
	if err != nil && !errors.Is(err, ErrOIDCSettingsChanged) {
		// SQL errors can contain submitted values. Do not forward them to request logs.
		return nil, infraerrors.InternalServer("LOGIN_SETTINGS_WRITE_ERROR", "Unable to confirm settings update. Check the current settings before retrying.")
	}
	return changed, err
}

// UpdatePasskeyEnabled also persists an explicit off before the RP is configured.
func (s *SettingService) UpdatePasskeyEnabled(ctx context.Context, enabled bool) ([]string, error) {
	if enabled && !s.passkeyConfigured() {
		return nil, ErrPasskeysDisabled
	}
	return s.commitLoginSettings(ctx, map[string]string{SettingKeyPasskeyEnabled: strconv.FormatBool(enabled)}, false)
}

// UpdateLoginSettings validates the combined settings but commits only submitted
// keys. Omitted fields may come from deployment defaults or a stale admin read.
func (s *SettingService) UpdateLoginSettings(ctx context.Context, settings *SystemSettings, keys map[string]struct{}, requireOIDC bool) ([]string, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	if _, sent := keys[SettingKeyPasskeyEnabled]; sent && settings.PasskeyEnabled && !s.passkeyConfigured() {
		return nil, ErrPasskeysDisabled
	}
	validated, err := s.buildSystemSettingsUpdates(ctx, settings)
	if err != nil {
		return nil, err
	}
	updates := make(map[string]string, len(keys))
	for key := range keys {
		value, ok := validated[key]
		if !ok {
			// A separately persisted field must not leave a partial login change.
			return nil, infraerrors.BadRequest("LOGIN_SETTINGS_SEPARATE_SAVE", "Save login settings separately from other settings.")
		}
		updates[key] = value
	}
	return s.commitLoginSettings(ctx, updates, requireOIDC)
}

// ReadCommittedLoginSettings refreshes caches only after the commit has been audited.
func (s *SettingService) ReadCommittedLoginSettings(ctx context.Context, mixed bool) (*SystemSettings, error) {
	stored, err := s.GetAllSettings(ctx)
	if err == nil && mixed {
		s.refreshCachedSettings(stored)
	} else {
		s.invalidatePublicSettingsCache()
	}
	return stored, err
}
