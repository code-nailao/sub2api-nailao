package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// LatestGroupRateChanges reads at most one event per authorized group in a
// single statement. Apply the time filter after selecting the latest event:
// a stale or inconsistent event must not reveal an older change instead.
func (r *groupRepository) LatestGroupRateChanges(ctx context.Context, userID int64, groupIDs []int64, since time.Time) (map[int64]service.GroupRateChange, error) {
	if r == nil || r.sql == nil || userID <= 0 || len(groupIDs) == 0 {
		return nil, nil
	}
	rows, err := r.sql.QueryContext(ctx, `
		SELECT visible.group_id, latest.previous_rate, latest.current_rate, latest.changed_at
		FROM unnest($1::bigint[]) AS visible(group_id)
		CROSS JOIN LATERAL (
		    SELECT previous_rate, current_rate, changed_at
		    FROM sources_group_rate_changes
		    WHERE group_id = visible.group_id
		    ORDER BY id DESC
		    LIMIT 1
		) AS latest
		WHERE latest.changed_at > $2
		  AND NOT EXISTS (
		      SELECT 1 FROM user_group_rate_multipliers AS personal
		      WHERE personal.user_id = $3 AND personal.group_id = visible.group_id
		        AND personal.rate_multiplier IS NOT NULL
		  )`, pq.Array(groupIDs), since.UTC(), userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	changes := make(map[int64]service.GroupRateChange)
	for rows.Next() {
		var id int64
		var c service.GroupRateChange
		if err := rows.Scan(&id, &c.PreviousRate, &c.CurrentRate, &c.ChangedAt); err != nil {
			return nil, err
		}
		changes[id] = c
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return changes, nil
}
