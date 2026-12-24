package service

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lib/pq"
)

// AccountQualityMetrics describes observed gateway traffic, not active probes.
// A nil rate means no eligible sample. Rates other than AvgTPS are percentages.
type AccountQualityMetrics struct {
	AvgTPS        *float64 `json:"avg_tps"`
	CacheRate     *float64 `json:"cache_rate"`
	ErrorRate5m   *float64 `json:"error_rate_5m"`
	ErrorRate     *float64 `json:"error_rate"`
	BurstRate     *float64 `json:"burst_rate"`
	TPSSamples    int64    `json:"tps_samples"`
	CacheSamples  int64    `json:"cache_samples"`
	Requests5m    int64    `json:"requests_5m"`
	Errors5m      int64    `json:"errors_5m"`
	Requests      int64    `json:"requests"`
	Errors        int64    `json:"errors"`
	StreamSamples int64    `json:"stream_samples"`
	Bursts        int64    `json:"bursts"`
}

// LoadAccountQualityMetrics reads one consistent snapshot for the supplied
// page. Both windows are rolling, start-inclusive and end-exclusive. Request
// totals include eligible usage and attributable failures, not retries. AvgTPS is
// the mean of per-stream output rates after TTFT. CacheRate is prompt-token
// weighted; CacheSamples counts contributing requests, not tokens.
func LoadAccountQualityMetrics(ctx context.Context, db *sql.DB, ids []int64, now time.Time) (map[int64]AccountQualityMetrics, error) {
	ids = normalizeInt64IDs(ids)
	result := make(map[int64]AccountQualityMetrics, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	if db == nil {
		return nil, errors.New("account quality: database unavailable")
	}
	for _, id := range ids {
		result[id] = AccountQualityMetrics{}
	}

	now = now.UTC()
	rows, err := db.QueryContext(ctx, accountQualityMetricsSQL, pq.Array(ids), now.Add(-24*time.Hour), now, now.Add(-5*time.Minute))
	if err != nil {
		// lib/pq may report only a server-side query cancellation.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var m AccountQualityMetrics
		if err := rows.Scan(&id, &m.Requests, &m.Errors, &m.Requests5m, &m.Errors5m,
			&m.AvgTPS, &m.TPSSamples, &m.CacheRate, &m.CacheSamples, &m.StreamSamples, &m.Bursts); err != nil {
			return nil, err
		}
		m.ErrorRate = accountQualityPercent(m.Errors, m.Requests)
		m.ErrorRate5m = accountQualityPercent(m.Errors5m, m.Requests5m)
		m.BurstRate = accountQualityPercent(m.Bursts, m.StreamSamples)
		result[id] = m
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func accountQualityPercent(n, total int64) *float64 {
	if total == 0 {
		return nil
	}
	return new(100 * float64(n) / float64(total))
}

// Scope both scans by (account_id, created_at). Only the ops side needs
// deduplication: usage_logs is unique by (request_id, api_key_id). The
// request-type exclusions mirror channel monitor V2, including cyber blocks.
// Use resolveUsageBillingRequestID's namespaces, never a provider ID or time
// proximity. A terminal failure can have billable partial usage; it wins over
// that usage. A recovered attempt (final status < 400) must not mask success.
const accountQualityMetricsSQL = `
WITH ops_window AS (
    SELECT account_id, api_key_id, id, created_at,
           -- A streamed policy block can have a 2xx wire status. Unlike a
           -- recovered attempt it also disqualifies matching paid usage.
           status_code >= 400 OR request_type IN (4, 6)
               OR error_type IN ('cyber_policy', 'claude_safeguard', 'content_policy') AS terminal,
           COALESCE('client:' || NULLIF(btrim(client_request_id), ''),
                    'local:' || NULLIF(btrim(request_id), '')) AS billing_id,
           NOT is_business_limited AND COALESCE(request_type, 0) NOT IN (4, 6)
           AND error_phase IN ('upstream', 'account_auth', 'network')
           AND (error_owner IS NULL OR error_owner = 'provider')
           AND COALESCE(error_source, '') NOT IN ('client_request', 'gateway_local')
           -- Count provider authentication failures, timeouts and rate limits,
           -- not a wrapped client 4xx, even if the gateway emitted a 502.
           AND (status_code BETWEEN 500 AND 599 OR status_code IN (401, 403, 408, 429))
           AND (COALESCE(upstream_status_code, 0) NOT BETWEEN 400 AND 499
                OR upstream_status_code IN (401, 403, 408, 429))
           -- Some upstream denials arrive wrapped as generic gateway failures.
           -- Inspect only short labels/messages, not bodies or attempt JSON.
           AND lower(replace(replace(concat_ws(' ',
                   error_type, error_source, provider_error_code, provider_error_type,
                   left(error_message, 512), left(upstream_error_message, 512)
               ), '_', ' '), '-', ' ')) NOT LIKE ALL (ARRAY[
               '%policy%', '%moderation%', '%safety%', '%safeguard%', '%blocked keyword%', '%refusal%',
               '%content filter%', '%content rejection%', '%upstream rejection%',
               '%invalid request%', '%bad request%', '%invalid input%', '%invalid prompt%', '%invalid argument%',
               '%context length%', '%context window%', '%context too large%', '%too many tokens%', '%max tokens%',
               '%missing required parameter%', '%failed to deserialize%', '%tool choice%',
               '%unsupported model%', '%model not found%', '%model not supported%',
               '%billing%', '%subscription%', '%quota%', '%credit%', '%usage limit%',
               '%insufficient balance%', '%insufficient account balance%', '%insufficient funds%',
               '%downstream%', '%client cancel%', '%context cancel%', '%client disconnect%',
               '%client closed%', '%client abort%'
           ]) AS attributable
    FROM ops_error_logs
    WHERE account_id IS NOT NULL AND account_id = ANY($1::bigint[])
      AND created_at >= $2 AND created_at < $3 AND NOT is_count_tokens
    -- Project flags before ranking; do not sort wide error messages.
    OFFSET 0
), ranked_ops AS (
    -- Keep unidentified rows separate without generating correlation keys.
    SELECT account_id, api_key_id, billing_id, created_at, terminal, attributable,
           row_number() OVER (
               PARTITION BY account_id, api_key_id, billing_id, CASE WHEN billing_id IS NULL THEN id END
               ORDER BY created_at DESC, id DESC
           ) AS seq
    FROM ops_window
), usage_window AS (
    -- Same success proxy as usageLogSuccessFilterUL; even zero-cost policy
    -- rows can rule out an otherwise attributable error. Project only the
    -- denial flag rather than carrying billing snapshots through the join.
    SELECT account_id, api_key_id, request_id, created_at, actual_cost > 0 AS paid,
           request_type IN (4, 6) OR COALESCE(billing_snapshot->>'charge_kind', '')
               IN ('upstream_rejection', 'content_rejection') AS denied,
           cache_read_tokens, output_tokens, first_token_ms, duration_ms,
           CASE WHEN input_tokens >= 0 AND cache_creation_tokens >= 0 AND cache_read_tokens >= 0
                THEN input_tokens::float8 + cache_creation_tokens + cache_read_tokens END AS prompt_tokens,
           -- Explicit SSE/WS types win over legacy flags. Live sessions and
           -- generated media must not be mistaken for text generation.
           CASE WHEN output_tokens > 0
                     AND (request_type IN (2, 3) OR (request_type = 0 AND (stream OR openai_ws_mode)))
                     AND COALESCE(image_count, 0) = 0 AND image_output_tokens = 0 AND video_count = 0
                     AND COALESCE(billing_mode, '') NOT IN ('image', 'video')
                     AND duration_ms > 0 AND first_token_ms BETWEEN 0 AND duration_ms
                THEN duration_ms - first_token_ms END AS tail_ms
    FROM usage_logs
    WHERE account_id = ANY($1::bigint[]) AND created_at >= $2 AND created_at < $3
), samples AS (
    SELECT COALESCE(e.account_id, u.account_id) AS account_id,
           COALESCE(e.created_at, u.created_at) AS created_at,
           e.account_id IS NOT NULL AS failed,
           u.cache_read_tokens, u.output_tokens, u.first_token_ms, u.duration_ms,
           CASE WHEN e.account_id IS NULL THEN u.prompt_tokens END AS prompt_tokens,
           CASE WHEN e.account_id IS NULL THEN u.tail_ms END AS tail_ms
    FROM usage_window u
    FULL JOIN (
        SELECT account_id, api_key_id, billing_id, created_at, attributable
        FROM ranked_ops WHERE seq = 1 AND terminal
    ) e
      ON e.account_id = u.account_id AND e.api_key_id = u.api_key_id AND e.billing_id = u.request_id
    WHERE u.denied IS NOT TRUE
      AND CASE WHEN e.account_id IS NULL THEN u.paid ELSE e.attributable END
    -- Keep the narrow projection before aggregation. Inlining the full join
    -- can cause PostgreSQL to sort every usage row instead of hashing by page.
    OFFSET 0
)
SELECT account_id,
       count(*), count(*) FILTER (WHERE failed),
       count(*) FILTER (WHERE created_at >= $4), count(*) FILTER (WHERE created_at >= $4 AND failed),
       avg(1000::float8 * output_tokens / NULLIF(tail_ms, 0)), count(*) FILTER (WHERE tail_ms > 0),
       100::float8 * sum(cache_read_tokens) FILTER (WHERE prompt_tokens > 0) / NULLIF(sum(prompt_tokens), 0),
       count(*) FILTER (WHERE prompt_tokens > 0),
       -- A measured zero tail is meaningful for buffering, not for division.
       count(*) FILTER (WHERE output_tokens >= 64 AND tail_ms IS NOT NULL),
       count(*) FILTER (WHERE output_tokens >= 64 AND tail_ms <= 1000 AND first_token_ms >= 5000
                        AND first_token_ms::bigint * 10 >= duration_ms::bigint * 9)
FROM samples
GROUP BY account_id`
