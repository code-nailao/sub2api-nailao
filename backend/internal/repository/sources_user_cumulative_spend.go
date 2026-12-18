package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// A withdrawn day may still have metric rows during a rebuild. Use the same
// snapshot for coverage and costs, including empty days with a valid marker.
// Without any published day there are no known amounts, even for inactive users.
const sourcesUserCumulativeSpendSQL = `
WITH covered AS (
	SELECT c.bucket_start
	FROM sources_user_usage_coverage c
	WHERE c.zone = $1 AND c.grain = 'day' AND c.bucket_end <= $2
	  AND NOT EXISTS (
	    SELECT 1 FROM sources_user_usage_dirty x
	    WHERE x.zone = c.zone AND x.bucket_start = c.bucket_start
	  )
), bounds AS (
	SELECT TO_CHAR(MIN(bucket_start) AT TIME ZONE $1, 'YYYY-MM-DD') AS start_date,
	       TO_CHAR(MAX(bucket_start) AT TIME ZONE $1, 'YYYY-MM-DD') AS end_date,
	       COUNT(*) AS covered_days
	FROM covered HAVING COUNT(*) > 0
), totals AS (
	SELECT d.user_id, SUM(d.actual_cost) AS cost
	FROM sources_user_usage_daily d
	JOIN covered USING (bucket_start)
	WHERE d.zone = $1 AND d.user_id = ANY($3::bigint[]) AND d.bucket_start < $2
	GROUP BY d.user_id
)
SELECT u.user_id, COALESCE(t.cost, 0), b.start_date, b.end_date, b.covered_days
FROM unnest($3::bigint[]) AS u(user_id)
CROSS JOIN bounds b
LEFT JOIN totals t USING (user_id)`

func (r *usageLogRepository) GetBatchUserCumulativeSpend(ctx context.Context, userIDs []int64, before time.Time) (*service.BatchUserCumulativeSpend, error) {
	ids := normalizePositiveInt64IDs(userIDs)
	result := &service.BatchUserCumulativeSpend{
		Zone:       sourcesDashboardZone(),
		ActualCost: make(map[int64]float64, len(ids)),
	}
	if len(ids) == 0 {
		return result, nil
	}
	rows, err := r.sql.QueryContext(ctx, sourcesUserCumulativeSpendSQL, result.Zone, before, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var cost float64
		if err := rows.Scan(&id, &cost, &result.StartDate, &result.EndDate, &result.CoveredDays); err != nil {
			return nil, err
		}
		result.ActualCost[id] = cost
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
