package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// One statement keeps the publication markers, source checks and uncovered
// ranges on the same PostgreSQL snapshot. Each published period checks only
// user_id and created_at, the columns of idx_usage_logs_user_created. The
// timestamp signature also catches a deletion and a late insert that leave
// the count unchanged. Usage events are append-only apart from cleanup.
const sourcesUserDashboardReadSQL = `
WITH coverage AS (
	SELECT bucket_start, bucket_end, grain
	FROM sources_user_usage_coverage
	WHERE zone = $2
	  AND bucket_start >= COALESCE($3::timestamptz, '-infinity')
	  AND bucket_end <= COALESCE($4::timestamptz, 'infinity')
	  AND ((grain = 'day' AND bucket_end <= $5)
	    OR (grain = 'hour' AND bucket_start >= $5 AND bucket_end <= CURRENT_TIMESTAMP))
), published AS MATERIALIZED (
	SELECT * FROM sources_user_usage_daily
	WHERE zone = $2 AND user_id = $1
	  AND bucket_start >= COALESCE($3::timestamptz, '-infinity')
	  AND bucket_start < LEAST($4::timestamptz, $5)
	UNION ALL
	SELECT * FROM sources_user_usage_hourly
	WHERE zone = $2 AND user_id = $1
	  AND bucket_start >= GREATEST($3::timestamptz, $5)
	  AND bucket_start < COALESCE($4::timestamptz, 'infinity')
), checked AS MATERIALIZED (
	SELECT c.bucket_start, c.bucket_end, c.grain,
	       COALESCE(p.requests, 0) = v.requests
	       AND p.signature IS NOT DISTINCT FROM v.signature AS valid
	FROM coverage c
	LEFT JOIN (
		SELECT bucket_start, SUM(requests) AS requests, SUM(source_signature) AS signature
		FROM published GROUP BY bucket_start
	) p USING (bucket_start)
	CROSS JOIN LATERAL (
		SELECT COUNT(*) AS requests, ` + sourcesUserDashboardSignatureSQL + ` AS signature
		FROM usage_logs
		WHERE user_id = $1 AND created_at >= c.bucket_start AND created_at < c.bucket_end
	) v
), gaps AS (
	SELECT LAG(bucket_end, 1, COALESCE($3::timestamptz, '-infinity'))
	         OVER (ORDER BY bucket_start) AS lo, bucket_start AS hi
	FROM (
		SELECT bucket_start, bucket_end FROM checked WHERE valid
		UNION ALL SELECT COALESCE($4::timestamptz, 'infinity'), NULL::timestamptz
	) accepted
), parts AS (
	SELECT (p.bucket_start AT TIME ZONE $2)::date AS day, p.group_id, p.account_id,
	       p.requests, p.input_tokens, p.output_tokens, p.cache_creation_tokens, p.cache_read_tokens,
	       p.total_cost, p.actual_cost, p.duration_sum, p.duration_count,
	       p.paid_requests, p.paid_tokens, p.paid_cost, p.source_signature
	FROM published p JOIN checked c USING (bucket_start)
	WHERE c.valid
	UNION ALL
	` + sourcesUserDashboardRawGaps + sourcesUserDashboardDayTotals + `, COALESCE((SELECT revision FROM sources_user_usage_backfill WHERE zone=$2),0)
    FROM totals t LEFT JOIN sources s USING (day)
	UNION ALL
	-- A fully deleted day still needs repair, even though it has no totals.
	SELECT TO_CHAR(bucket_start AT TIME ZONE $2, 'YYYY-MM-DD'),
	       0,0,0,0,0,0,0,0,0,0,'',NULL,NULL,bucket_start,0
	FROM checked WHERE NOT valid AND grain = 'day'
	ORDER BY 1`

// Before the additive migration, or inside a caller-owned transaction,
// keep the same projection and read the entire requested range from source.
const sourcesUserDashboardRawSQL = `
WITH gaps AS (
	SELECT COALESCE($3::timestamptz, '-infinity') AS lo, COALESCE($4::timestamptz, 'infinity') AS hi
), parts AS (
	` + sourcesUserDashboardRawGaps + sourcesUserDashboardDayTotals + `, 0 FROM totals t LEFT JOIN sources s USING (day) ORDER BY 1`

// Group raw events before joining live platform metadata. The lateral
// aggregate uses disjoint index ranges, avoiding a second full-history scan.
const sourcesUserDashboardRawGaps = `
	SELECT raw.* FROM gaps g
	CROSS JOIN LATERAL (
		SELECT (created_at AT TIME ZONE $2)::date AS day,
		       COALESCE(group_id,0) AS group_id, COALESCE(account_id,0) AS account_id,
		       COUNT(*) AS requests, SUM(input_tokens) AS input_tokens, SUM(output_tokens) AS output_tokens,
		       SUM(cache_creation_tokens) AS cache_creation_tokens, SUM(cache_read_tokens) AS cache_read_tokens,
		       SUM(total_cost) AS total_cost, SUM(actual_cost) AS actual_cost,
		       COALESCE(SUM(duration_ms),0) AS duration_sum, COUNT(duration_ms) AS duration_count,
		       COUNT(*) FILTER (WHERE ` + usageLogSuccessFilterUL + `) AS paid_requests,
		       SUM(input_tokens::bigint + output_tokens + cache_creation_tokens + cache_read_tokens)
		         FILTER (WHERE ` + usageLogSuccessFilterUL + `) AS paid_tokens,
		       SUM(actual_cost) FILTER (WHERE ` + usageLogSuccessFilterUL + `) AS paid_cost,
		       ` + sourcesUserDashboardSignatureSQL + ` AS source_signature
		FROM usage_logs ul
		WHERE user_id = $1 AND created_at >= g.lo AND created_at < g.hi
		GROUP BY 1, 2, 3
	) raw WHERE g.lo < g.hi`

// Preserve exact numeric sums through both groupings. Zero-cost attempts
// contribute to day totals but are deliberately absent from ByPlatform.
const sourcesUserDashboardDayTotals = `
), attributed AS MATERIALIZED (
	SELECT p.*, COALESCE(` + usageLogEffectivePlatformExpr + `, '') AS platform
	FROM parts p
	LEFT JOIN groups g ON g.id = NULLIF(p.group_id, 0)
	LEFT JOIN accounts a ON a.id = NULLIF(p.account_id, 0)
), sources AS (
	-- Include unresolved paid sources too. A future mapping may give them a platform.
	SELECT TO_CHAR(day, 'YYYY-MM-DD') AS day, JSONB_AGG(JSONB_BUILD_OBJECT('g', group_id, 'a', account_id, 'p', platform)
	                      ORDER BY group_id, account_id) AS refs
	FROM (SELECT DISTINCT day, group_id, account_id, platform FROM attributed WHERE paid_requests > 0) paid
	GROUP BY day
), platforms AS (
	SELECT day, platform,
	       SUM(requests) AS requests, SUM(input_tokens) AS input_tokens, SUM(output_tokens) AS output_tokens,
	       SUM(cache_creation_tokens) AS cache_creation_tokens, SUM(cache_read_tokens) AS cache_read_tokens,
	       SUM(total_cost) AS total_cost, SUM(actual_cost) AS actual_cost,
	       SUM(duration_sum) AS duration_sum, SUM(duration_count) AS duration_count,
	       SUM(paid_requests) AS paid_requests, SUM(paid_tokens) AS paid_tokens, SUM(paid_cost) AS paid_cost,
	       SUM(source_signature) AS source_signature
	FROM attributed
	GROUP BY day, platform
), totals AS (
	SELECT TO_CHAR(day, 'YYYY-MM-DD') AS day, SUM(requests), SUM(input_tokens), SUM(output_tokens),
	       SUM(cache_creation_tokens), SUM(cache_read_tokens),
	       SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens),
	       SUM(total_cost), SUM(actual_cost), SUM(duration_sum), SUM(duration_count), SUM(source_signature)::text,
	       JSONB_AGG(JSONB_BUILD_OBJECT(
	          'platform', platform, 'total_requests', paid_requests,
	          'total_tokens', paid_tokens, 'total_actual_cost', paid_cost
	       ) ORDER BY paid_cost DESC, platform) FILTER (WHERE paid_requests > 0 AND platform <> '')
	FROM platforms GROUP BY day
)
SELECT t.*, s.refs, NULL::timestamptz`

const sourcesUserDashboardRepairSQL = `
	INSERT INTO sources_user_usage_dirty (zone, bucket_start)
	SELECT $1, d FROM unnest($2::timestamptz[]) d
	ON CONFLICT DO NOTHING`

func (r *usageLogRepository) readSourcesUserDays(ctx context.Context, userID int64, start, end time.Time) ([]sourcesUserDay, error) {
	if userID <= 0 {
		return nil, errors.New("dashboard requires a user")
	}
	zone := sourcesDashboardZone()
	bound := func(t time.Time) any {
		if t.IsZero() {
			return nil
		}
		return t
	}
	args := []any{userID, zone, bound(start), bound(end)}
	var rows *sql.Rows
	var err error
	if r.db != nil {
		rows, err = r.sql.QueryContext(ctx, sourcesUserDashboardReadSQL, append(args, service.GroupUsageTodayStart(timezone.Now()))...)
		var pgErr *pq.Error
		if err != nil && (!errors.As(err, &pgErr) || pgErr == nil || pgErr.Code != "42P01") {
			return nil, err
		}
	}
	if rows == nil {
		rows, err = r.sql.QueryContext(ctx, sourcesUserDashboardRawSQL, args...)
		if err != nil {
			return nil, err
		}
	}
	days, dirty, err := scanSourcesUserDays(rows)
	if err != nil {
		return nil, err
	}
	if len(dirty) > 0 && r.db != nil {
		// Repairs are optional. The result already includes fresh raw data.
		repairCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
		defer cancel()
		_, _ = r.db.ExecContext(repairCtx, sourcesUserDashboardRepairSQL, zone, pq.Array(dirty))
	}
	return days, nil
}

func scanSourcesUserDays(rows *sql.Rows) (days []sourcesUserDay, dirty []time.Time, err error) {
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var d sourcesUserDay
		var platforms, refs []byte
		var stale sql.NullTime
		if err := rows.Scan(&d.Date, &d.Requests, &d.InputTokens, &d.OutputTokens,
			&d.CacheCreationTokens, &d.CacheReadTokens, &d.TotalTokens, &d.Cost, &d.ActualCost,
			&d.DurationSum, &d.DurationCount, &d.SourceSignature, &platforms, &refs, &stale, &d.Revision); err != nil {
			return nil, nil, err
		}
		if stale.Valid {
			if len(dirty) < 16 {
				dirty = append(dirty, stale.Time)
			}
			continue
		}
		if len(platforms) != 0 {
			if err := json.Unmarshal(platforms, &d.ByPlatform); err != nil {
				return nil, nil, err
			}
		}
		if len(refs) != 0 {
			if err := json.Unmarshal(refs, &d.PlatformSources); err != nil {
				return nil, nil, err
			}
		}
		days = append(days, d)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return days, dirty, nil
}
