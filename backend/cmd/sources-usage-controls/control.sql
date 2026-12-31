-- One closed Beijing day [$1,$2), with the caller's common cutoff $3.
-- The administrator view already unions retained contributions and live rows.
-- Keep both bounds directly on its indexed timestamp. No join to active users.
WITH contributions AS (
    SELECT date_trunc('hour', created_at, 'Asia/Shanghai') AS bucket_start,
           requests, actual_cost,
           -- Canonical binary fields avoid session formatting, floating point
           -- and ambiguous concatenation. No identity leaves this aggregate.
           sha256(timestamptz_send(created_at) || int8send(user_id) ||
                  int8send(requests) || numeric_send(trim_scale(actual_cost))) AS fingerprint
    FROM public.usage_cleanup_admin_source
    WHERE created_at >= $1 AND created_at < $2
), hours AS (
    SELECT bucket_start, sum(requests) AS requests, sum(actual_cost) AS spend,
           bool_and(requests > 0 AND actual_cost >= 0 AND actual_cost < 'Infinity'::numeric) AS valid,
           sha256(string_agg(fingerprint, ''::bytea ORDER BY fingerprint)) AS fingerprint
    FROM contributions
    GROUP BY bucket_start
), totals AS (
    SELECT coalesce(sum(requests), 0) AS requests, coalesce(sum(spend), 0) AS spend,
           coalesce(bool_and(valid), true) AS valid,
           coalesce(string_agg(fingerprint, ''::bytea ORDER BY bucket_start), ''::bytea) AS fingerprints
    FROM hours
), checks AS (
    SELECT t.*, d.total_requests, d.actual_cost, d.computed_at,
           EXISTS (
               SELECT 1 FROM public.usage_dashboard_aggregation_watermark
               WHERE id = 1 AND last_aggregated_at BETWEEN $2 AND transaction_timestamp()
           ) AS aggregated,
           EXISTS (
               SELECT 1 FROM public.usage_group_rollup_state
               WHERE id = 1 AND timezone_name = 'Asia/Shanghai' AND closed_before > $4::date
                 AND closed_before <= (transaction_timestamp() AT TIME ZONE 'Asia/Shanghai')::date
                 AND (build_dirty_from IS NULL OR build_dirty_from > $4::date)
           ) AS closed,
           EXISTS (
               SELECT 1 FROM public.sources_user_usage_dirty
               WHERE zone = 'Asia/Shanghai' AND bucket_start >= $1 AND bucket_start < $2
               UNION ALL
               SELECT 1 FROM public.sources_user_usage_deferred
               WHERE zone = 'Asia/Shanghai' AND bucket_start >= $1 AND bucket_start < $2
           ) AS dirty,
           -- Hourly retention can be shorter than daily retention. Veto any
           -- conflicting surviving hour, never add it to the day's total.
           EXISTS (
               SELECT 1 FROM public.usage_dashboard_hourly a LEFT JOIN hours h USING (bucket_start)
               WHERE a.bucket_start >= $1 AND a.bucket_start < $2
                 AND (a.total_requests IS DISTINCT FROM h.requests
                      OR a.actual_cost IS DISTINCT FROM h.spend OR a.computed_at > $3)
           ) AS conflicting_hour
    FROM totals t LEFT JOIN public.usage_dashboard_daily d ON d.bucket_date = $4::date
)
SELECT requests::text, trim_scale(spend)::text, valid, $3::timestamptz <= transaction_timestamp(),
       encode(sha256(timestamptz_send($1) || fingerprints ||
              coalesce(int8send(total_requests) || numeric_send(trim_scale(actual_cost)), ''::bytea)), 'hex'),
       array_remove(ARRAY[
           CASE WHEN NOT aggregated THEN 'watermark_invalid' END,
           CASE WHEN NOT closed THEN 'day_not_closed' END,
           CASE WHEN dirty THEN 'dirty_or_deferred' END,
           CASE WHEN computed_at IS NULL THEN 'missing_daily_rollup'
                WHEN computed_at < $2 OR computed_at > $3 THEN 'daily_rollup_outside_cutoff' END,
           CASE WHEN total_requests <> requests OR actual_cost <> spend THEN 'daily_totals_mismatch' END,
           CASE WHEN conflicting_hour THEN 'hourly_totals_mismatch' END
       ], NULL)
FROM checks
