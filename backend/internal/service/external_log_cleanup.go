package service

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// SettingKeyExternalLogCleanupEnabled assigns only log retention to the
// separately guarded maintenance operator. It does not disable aggregation,
// billing dedup, auditing or the other background services.
const SettingKeyExternalLogCleanupEnabled = "external_log_cleanup_enabled"

var (
	ErrCleanupOwnershipUnavailable = infraerrors.ServiceUnavailable("CLEANUP_OWNERSHIP_UNAVAILABLE", "cleanup ownership could not be verified")
	ErrExternalLogCleanupManaged   = infraerrors.Conflict("EXTERNAL_LOG_CLEANUP_MANAGED", "log cleanup is managed by the maintenance console")
)

// RequireNativeLogCleanup accepts only an explicit handback. Callers must
// recheck the locked setting before a manual delete, not trust a cached flag.
func RequireNativeLogCleanup(raw string, err error) error {
	if err != nil {
		return ErrCleanupOwnershipUnavailable
	}
	managed, parseErr := parseExternalLogOwner(raw)
	if parseErr != nil {
		return ErrCleanupOwnershipUnavailable
	}
	if managed {
		return ErrExternalLogCleanupManaged
	}
	return nil
}

type externalCleanupOwnership struct{ observedEnabled atomic.Bool }

func (o *externalCleanupOwnership) read(ctx context.Context, repo SettingRepository) (bool, error) {
	if repo == nil {
		if o.observedEnabled.Load() {
			return true, fmt.Errorf("external cleanup ownership repository unavailable")
		}
		return false, nil
	}
	raw, err := repo.GetValue(ctx, SettingKeyExternalLogCleanupEnabled)
	if err != nil {
		return true, fmt.Errorf("external cleanup ownership unavailable: %w", err)
	}
	managed, err := parseExternalLogOwner(raw)
	if err == nil {
		o.observedEnabled.Store(managed)
	}
	return managed, err
}

func parseExternalLogOwner(raw string) (bool, error) {
	switch strings.TrimSpace(raw) {
	case "true":
		return true, nil
	case "false":
		return false, nil // An explicit, operator-controlled handback.
	default:
		return true, fmt.Errorf("external cleanup ownership is not a boolean")
	}
}

func externallyManagedOpsTable(table string) bool {
	switch table {
	case "ops_system_logs", "ops_error_logs", "ops_metrics_hourly", "ops_metrics_daily":
		return true
	default:
		return false
	}
}
