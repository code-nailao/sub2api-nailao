package repository

// One statement for both the background tick and an isolated warm-up transaction.
// $1 is the site zone, $2 the exclusive history boundary. A busy lock or no work
// returns no row. The transaction lock is reentrant in sourcesDashboardUnit.
// Compare local dates on either side of midnight, including short/long days.
const sourcesUserSpendFillDaySQL = `
WITH target AS MATERIALIZED (
    SELECT c.zone, c.bucket_start, c.bucket_end, c.refreshed_at
    FROM sources_user_usage_coverage c
    WHERE (SELECT pg_try_advisory_xact_lock(hashtextextended('sources_user_dashboard', 0)))
      AND c.zone = $1 AND c.grain = 'day' AND c.bucket_end <= LEAST($2::timestamptz, statement_timestamp())
      AND ((c.bucket_start - interval '1 microsecond') AT TIME ZONE $1)::date < (c.bucket_start AT TIME ZONE $1)::date
      AND ((c.bucket_end - interval '1 microsecond') AT TIME ZONE $1)::date = (c.bucket_start AT TIME ZONE $1)::date
      AND (c.bucket_end AT TIME ZONE $1)::date > (c.bucket_start AT TIME ZONE $1)::date
      AND NOT EXISTS (
        SELECT 1 FROM sources_user_usage_dirty x
        WHERE x.zone = c.zone AND x.bucket_start = c.bucket_start
      )
      AND NOT EXISTS (
        SELECT 1 FROM sources_user_spend_days s
        WHERE s.zone = c.zone AND s.bucket_start = c.bucket_start
          AND s.bucket_end = c.bucket_end AND s.refreshed_at = c.refreshed_at
      )
      AND EXISTS (
        SELECT 1 FROM usage_cleanup_user_hourly a
        WHERE a.sub_bucket_start >= c.bucket_start AND a.sub_bucket_start < c.bucket_end
      )
    ORDER BY c.bucket_start DESC LIMIT 1
)
INSERT INTO sources_user_spend_days AS old (zone, bucket_start, bucket_end, refreshed_at, costs)
SELECT d.zone, d.bucket_start, d.bucket_end, d.refreshed_at, (
    SELECT jsonb_object_agg(t.user_id::text, t.cost)
    FROM (
        SELECT user_id, SUM(actual_cost) AS cost
        FROM usage_cleanup_admin_source
        WHERE created_at >= d.bucket_start AND created_at < d.bucket_end
        GROUP BY user_id
    ) t
)
FROM target d
ON CONFLICT (zone, bucket_start) DO UPDATE
SET bucket_end = EXCLUDED.bucket_end, refreshed_at = EXCLUDED.refreshed_at, costs = EXCLUDED.costs
WHERE (old.bucket_end, old.refreshed_at) IS DISTINCT FROM (EXCLUDED.bucket_end, EXCLUDED.refreshed_at)
RETURNING bucket_start`
