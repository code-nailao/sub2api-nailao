package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// The protected repair uses a single snapshot for these bounds and source
// reads. Usage's native expiry field already advances before partition drops.
const channelMonitorV2SourceBoundsSQL = `
SELECT CURRENT_TIMESTAMP, r.expired_before, w.ops_error_source_expired_before,
       native.value, native.updated_at, advanced.value, advanced.updated_at
FROM channel_monitor_v2_watermarks w
LEFT JOIN usage_group_rollup_state r ON r.id = 1
LEFT JOIN settings native ON native.key = $1
LEFT JOIN settings advanced ON advanced.key = $2
WHERE w.id = 1`

func (r *channelMonitorV2Repository) GetRecentSourceFloor(ctx context.Context, nativeSourceSince time.Time) (time.Time, error) {
	return readChannelMonitorV2SourceFloor(ctx, r.db, nativeSourceSince)
}

type channelMonitorV2SourceQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readChannelMonitorV2SourceFloor(ctx context.Context, q channelMonitorV2SourceQuery, nativeSourceSince time.Time) (time.Time, error) {
	var now time.Time
	var usage, errorsCutoff, ownerAt, policyAt sql.NullTime
	var owner, rawPolicy sql.NullString
	err := q.QueryRowContext(ctx, channelMonitorV2SourceBoundsSQL, service.SettingKeyExternalLogCleanupEnabled, service.SettingKeyOpsAdvancedSettings).
		Scan(&now, &usage, &errorsCutoff, &owner, &ownerAt, &rawPolicy, &policyAt)
	if err != nil {
		return time.Time{}, fmt.Errorf("read channel monitor raw source bounds: %w", err)
	}
	if !usage.Valid || !owner.Valid || strings.TrimSpace(owner.String) != "false" || !ownerAt.Valid {
		return time.Time{}, fmt.Errorf("%w: native raw log retention is not verified", service.ErrChannelMonitorV2RecoveryRetention)
	}

	// Only an explicit, stable, positive database setting can prove what an
	// older native worker was allowed to delete. Inherited config can change
	// across releases and zero means full truncation, not infinite retention.
	var stablePolicy time.Time
	if rawPolicy.Valid && policyAt.Valid {
		var policy struct {
			DataRetention struct {
				Days *int `json:"error_log_retention_days"`
			} `json:"data_retention"`
		}
		if json.Unmarshal([]byte(rawPolicy.String), &policy) == nil && policy.DataRetention.Days != nil {
			if days := *policy.DataRetention.Days; days > 0 && days <= 365 {
				stablePolicy = laterChannelMonitorV2Minute(policyAt.Time, now.UTC().AddDate(0, 0, -days))
			}
		}
	}
	floor := nativeSourceSince
	if !stablePolicy.IsZero() && (floor.IsZero() || stablePolicy.Before(floor)) {
		floor = stablePolicy
	}
	if floor.IsZero() {
		return time.Time{}, fmt.Errorf("%w: no reliable source evidence across process starts", service.ErrChannelMonitorV2RecoveryRetention)
	}
	floor = laterChannelMonitorV2Minute(floor, ownerAt.Time)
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
