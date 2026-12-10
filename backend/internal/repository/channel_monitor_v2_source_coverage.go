package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// The protected repair uses a single snapshot for these bounds and source
// reads. Usage's native expiry field already advances before partition drops.
const channelMonitorV2SourceBoundsSQL = `
SELECT r.expired_before, w.ops_error_source_expired_before, native.value, native.updated_at
FROM channel_monitor_v2_watermarks w
LEFT JOIN usage_group_rollup_state r ON r.id = 1
LEFT JOIN settings native ON native.key = $1
WHERE w.id = 1`

func (r *channelMonitorV2Repository) GetRecentSourceFloor(ctx context.Context, nativeSourceSince time.Time) (time.Time, error) {
	return readChannelMonitorV2SourceFloor(ctx, r.db, nativeSourceSince)
}

type channelMonitorV2SourceQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readChannelMonitorV2SourceFloor(ctx context.Context, q channelMonitorV2SourceQuery, nativeSourceSince time.Time) (time.Time, error) {
	if nativeSourceSince.IsZero() {
		return time.Time{}, fmt.Errorf("%w: there is no current native observation", service.ErrChannelMonitorV2RecoveryRetention)
	}
	var usage, errorsCutoff, ownerAt sql.NullTime
	var owner sql.NullString
	err := q.QueryRowContext(ctx, channelMonitorV2SourceBoundsSQL, service.SettingKeyExternalLogCleanupEnabled).
		Scan(&usage, &errorsCutoff, &owner, &ownerAt)
	if err != nil {
		return time.Time{}, fmt.Errorf("read channel monitor raw source bounds: %w", err)
	}
	if !usage.Valid || !owner.Valid || strings.TrimSpace(owner.String) != "false" || !ownerAt.Valid {
		return time.Time{}, fmt.Errorf("%w: native raw log retention is not verified", service.ErrChannelMonitorV2RecoveryRetention)
	}
	// Even a currently positive retention setting cannot prove old coverage:
	// an older worker could fall back to local config on a settings read error.
	floor := laterChannelMonitorV2Minute(nativeSourceSince, ownerAt.Time)
	floor = laterChannelMonitorV2Minute(floor, usage.Time)
	return laterChannelMonitorV2Minute(floor, errorsCutoff.Time), nil
}

func laterChannelMonitorV2Minute(a, b time.Time) time.Time {
	if b.After(a) {
		a = b
	}
	minute := a.UTC().Truncate(time.Minute)
	if minute.Before(a) {
		minute = minute.Add(time.Minute)
	}
	return minute
}
