package repository

import (
	"context"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbuser "github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// Each source owns disjoint half-open intervals in a single SQL snapshot.
// During compaction a published day can coexist with its hours. During repair
// either can be stale, so ignore both until the repair marker is cleared.
// The personal rollups are derived from live rows. A rollup that overlaps
// cleanup can include some archived requests, or none after a rebuild. For
// those intervals use the canonical live + archived view exactly once, either
// from the matching published snapshot or as part of the uncovered ranges.
// Keep the leading gap even if history predates the first published day.
const sourcesSpendParts = `
, eligible AS NOT MATERIALIZED (
	SELECT c.bucket_start, c.bucket_end, c.grain, c.zone, c.refreshed_at, a.archived
	FROM sources_user_usage_coverage c CROSS JOIN scope p
	LEFT JOIN LATERAL (
		SELECT true AS archived FROM usage_cleanup_user_hourly a
		WHERE a.sub_bucket_start >= c.bucket_start AND a.sub_bucket_start < c.bucket_end
		LIMIT 1
	) a ON true
	WHERE c.zone = p.zone AND c.bucket_end <= p.until
), days AS MATERIALIZED (
	SELECT c.bucket_start, c.bucket_end, s.costs, (c.bucket_start AT TIME ZONE c.zone)::date AS local_day
	FROM eligible c
	LEFT JOIN sources_user_spend_days s ON c.archived
	  AND s.zone = c.zone AND s.bucket_start = c.bucket_start
	  AND s.bucket_end = c.bucket_end AND s.refreshed_at = c.refreshed_at
	WHERE c.grain = 'day' AND (c.archived IS NULL OR s.bucket_start IS NOT NULL)
	  AND NOT EXISTS (
	    SELECT 1 FROM sources_user_usage_dirty x
	    WHERE x.zone = c.zone AND x.bucket_start = c.bucket_start
	  )
), hours AS MATERIALIZED (
	SELECT c.bucket_start, c.bucket_end
	FROM eligible c
	WHERE c.grain = 'hour' AND c.archived IS NULL
	  -- Local midnight may occur twice. Join on the published local date
	  -- without reconstructing an ambiguous midnight for each hour.
	  AND NOT EXISTS (
	    SELECT 1 FROM days d WHERE d.local_day = (c.bucket_start AT TIME ZONE c.zone)::date
	  )
	  AND NOT EXISTS (
	    SELECT 1 FROM sources_user_usage_dirty x
	    WHERE x.zone = c.zone
	      AND (x.bucket_start AT TIME ZONE x.zone)::date = (c.bucket_start AT TIME ZONE c.zone)::date
	  )
), gaps AS (
	SELECT lag(bucket_end, 1, '-infinity'::timestamptz) OVER (ORDER BY bucket_start) AS lo,
	       bucket_start AS hi
	FROM (
		SELECT bucket_start, bucket_end FROM days
		UNION ALL SELECT * FROM hours
		UNION ALL SELECT until, NULL::timestamptz FROM scope
	) intervals
), spend_parts AS (
	SELECT d.user_id, d.actual_cost
	FROM sources_user_usage_daily d JOIN days b USING (bucket_start) CROSS JOIN scope p
	WHERE b.costs IS NULL AND d.zone = p.zone AND (p.ids IS NULL OR d.user_id = ANY(p.ids))
	UNION ALL
	-- One user needs just one lookup per day. For a batch or a sort, expand
	-- the object once rather than fetching and decompressing it for every ID.
	SELECT p.ids[1], (d.costs -> (p.ids[1]::text))::numeric
	FROM days d CROSS JOIN scope p
	WHERE d.costs IS NOT NULL AND cardinality(p.ids) = 1
	UNION ALL
	SELECT entry.key::bigint, entry.value::numeric
	FROM days d CROSS JOIN scope p CROSS JOIN LATERAL jsonb_each(d.costs) entry
	WHERE d.costs IS NOT NULL AND cardinality(p.ids) IS DISTINCT FROM 1
	  AND (p.ids IS NULL OR entry.key::bigint = ANY(p.ids))
	UNION ALL
	SELECT h.user_id, h.actual_cost
	FROM sources_user_usage_hourly h JOIN hours USING (bucket_start) CROSS JOIN scope p
	WHERE h.zone = p.zone AND (p.ids IS NULL OR h.user_id = ANY(p.ids))
	UNION ALL
	SELECT raw.user_id, raw.actual_cost
	FROM gaps g CROSS JOIN scope p
	CROSS JOIN LATERAL (
		SELECT u.user_id, SUM(u.actual_cost) AS actual_cost
		FROM usage_cleanup_admin_source u
		WHERE u.created_at >= g.lo AND u.created_at < g.hi
		  AND (p.ids IS NULL OR u.user_id = ANY(p.ids))
		GROUP BY u.user_id
	) raw
	WHERE g.lo < g.hi
), spend_totals AS (
	SELECT user_id, SUM(actual_cost) AS cost FROM spend_parts GROUP BY user_id
)`

// Bind the same scope for a page and for global ordering. Ent may already
// have bound filters, so let its dialect builder assign parameter positions.
func sourcesSpendQuery(zone string, until time.Time, ids []int64) entsql.Querier {
	return entsql.ExprFunc(func(b *entsql.Builder) {
		b.WriteString("WITH scope AS NOT MATERIALIZED (SELECT ").Arg(zone).
			WriteString("::text AS zone, ").Arg(until).WriteString("::timestamptz AS until, ")
		if ids == nil {
			b.WriteString("NULL")
		} else {
			b.Arg(pq.Array(ids))
		}
		b.WriteString("::bigint[] AS ids)").WriteString(sourcesSpendParts)
	})
}

// The legacy date fields describe only published days, not a lower bound
// on the total. A page with no published days still has known amounts.
const sourcesSpendPage = `
, bounds AS (
	SELECT COALESCE(TO_CHAR(MIN(bucket_start) AT TIME ZONE (SELECT zone FROM scope), 'YYYY-MM-DD'), '') AS start_date,
	       COALESCE(TO_CHAR(MAX(bucket_start) AT TIME ZONE (SELECT zone FROM scope), 'YYYY-MM-DD'), '') AS end_date,
	       COUNT(*) AS covered_days FROM days
)
SELECT u.user_id, COALESCE(t.cost, 0), b.start_date, b.end_date, b.covered_days
FROM unnest((SELECT ids FROM scope)) AS u(user_id)
CROSS JOIN bounds b
LEFT JOIN spend_totals t USING (user_id)`

func (r *usageLogRepository) GetBatchUserCumulativeSpend(ctx context.Context, userIDs []int64, until time.Time) (*service.BatchUserCumulativeSpend, error) {
	ids := normalizePositiveInt64IDs(userIDs)
	result := &service.BatchUserCumulativeSpend{
		Zone:       sourcesDashboardZone(),
		AsOf:       until.UTC(),
		ActualCost: make(map[int64]float64, len(ids)),
	}
	if len(ids) == 0 {
		return result, nil
	}
	var b entsql.Builder
	b.SetDialect(dialect.Postgres)
	query, args := b.Join(sourcesSpendQuery(result.Zone, until, ids)).WriteString(sourcesSpendPage).Query()
	rows, err := r.sql.QueryContext(ctx, query, args...)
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

func sourcesCumulativeSpendOrder(order string, until time.Time) []func(*entsql.Selector) {
	return []func(*entsql.Selector){func(s *entsql.Selector) {
		s.Prefix(sourcesSpendQuery(sourcesDashboardZone(), until, nil))
		totals := entsql.Table("spend_totals")
		s.LeftJoin(totals).On(s.C(dbuser.FieldID), totals.C("user_id"))
		direction := "DESC"
		if order == pagination.SortOrderAsc {
			direction = "ASC"
		}
		s.OrderExpr(entsql.Expr("COALESCE(" + totals.C("cost") + ", 0) " + direction))
		s.OrderExpr(entsql.Expr(s.C(dbuser.FieldID) + " " + direction))
	}}
}
