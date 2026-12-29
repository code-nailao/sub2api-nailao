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

const (
	accountQualityPageLimit          = 100
	accountQualityDefaultWindowHours = 24
	accountQualityQueryTimeout       = 10 * time.Second
	// Raw rows, before filtering or deduplication. Never publish a truncated
	// window as an exact rate. These are per-account limits, not sample sizes.
	accountQualityUsageLimit = 1_000_000
	accountQualityOpsLimit   = 100_000
)

// ValidAccountMetricsWindow reports whether hours is a supported rolling window.
func ValidAccountMetricsWindow(hours int) bool {
	switch hours {
	case 1, 3, 6, 12, accountQualityDefaultWindowHours:
		return true
	default:
		return false
	}
}

// LoadAccountQualityMetrics reads one consistent snapshot. Both rolling windows
// are start-inclusive and end-exclusive. A missing reading is not a zero count.
// AvgTPS divides total output by total elapsed seconds (including TTFT) for the
// same successful text streams. Only burst detection requires a valid TTFT.
func LoadAccountQualityMetrics(ctx context.Context, db *sql.DB, ids []int64, now time.Time) (map[int64]AccountQualityMetrics, error) {
	ids = normalizeInt64IDs(ids)
	if len(ids) == 0 {
		return map[int64]AccountQualityMetrics{}, nil
	}
	values, err := queryAccountQualityMetrics(ctx, db, ids, now, accountQualityUsageLimit, accountQualityOpsLimit)
	if err != nil {
		return nil, err
	}
	if len(values) != len(ids) {
		return nil, errors.New("account quality: window exceeds read budget")
	}
	return values, nil
}

func queryAccountQualityMetrics(ctx context.Context, db *sql.DB, ids []int64, now time.Time, usageLimit, opsLimit int) (map[int64]AccountQualityMetrics, error) {
	return queryAccountQualityMetricsWindow(ctx, db, ids, now, usageLimit, opsLimit, accountQualityDefaultWindowHours)
}

// The list can use complete readings for other accounts if one window is too
// large. Any SQL, scan or cancellation error still invalidates the entire query.
func queryAccountQualityMetricsWindow(ctx context.Context, db *sql.DB, ids []int64, now time.Time, usageLimit, opsLimit, windowHours int) (map[int64]AccountQualityMetrics, error) {
	if db == nil || len(ids) == 0 || len(ids) > accountQualityPageLimit || !ValidAccountMetricsWindow(windowHours) {
		return nil, errors.New("account quality: invalid metrics read")
	}
	ctx, cancel := context.WithTimeout(ctx, accountQualityQueryTimeout)
	defer cancel()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// Scope these choices to this read only. A bitmap + sort may visit every
	// matching row before LIMIT, even on a very hot account. Prefer ordered
	// range scans on the existing (account_id, created_at) indexes.
	if _, err = tx.ExecContext(ctx, accountQualityReadSettings); err != nil {
		return nil, err
	}
	now = now.UTC()
	rows, err := tx.QueryContext(ctx, accountQualityMetricsSQL, pq.Array(ids),
		now.Add(-time.Duration(windowHours)*time.Hour), now, now.Add(-5*time.Minute), usageLimit, opsLimit)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make(map[int64]AccountQualityMetrics, len(ids))
	pending := make(map[int64]bool, len(ids))
	for _, id := range ids {
		pending[id] = true
	}
	for rows.Next() {
		var id int64
		var m AccountQualityMetrics
		var tooLarge bool
		if err := rows.Scan(&id, &m.Requests, &m.Errors, &m.Requests5m, &m.Errors5m,
			&m.AvgTPS, &m.TPSSamples, &m.CacheRate, &m.CacheSamples, &m.StreamSamples, &m.Bursts, &tooLarge); err != nil {
			return nil, err
		}
		if !pending[id] {
			return nil, errors.New("account quality: unexpected metrics row")
		}
		delete(pending, id)
		if tooLarge {
			continue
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
	if len(pending) != 0 {
		return nil, errors.New("account quality: incomplete metrics read")
	}
	if err := tx.Commit(); err != nil {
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

const accountQualityReadSettings = `
SET LOCAL lock_timeout = '250ms';
SET LOCAL statement_timeout = '10s';
SET LOCAL jit = off;
SET LOCAL enable_bitmapscan = off;
SET LOCAL enable_seqscan = off`

// Keep the batch ID predicate alongside the correlated ID. The explicit
// array lets PostgreSQL estimate sparse accounts from column statistics
// instead of scanning a full time range even for an empty singleton.
// Deduplicate before checking terminal status: a later recovery wins. Correlate
// only in resolveUsageBillingRequestID's namespaces. A terminal failure trumps
// partial paid usage; even unpaid denials must disqualify matching errors. These
// correlations use rows in the selected window. The five-minute counts use the
// same outcomes with their own fixed time cutoff.
const accountQualityMetricsSQL = `
SELECT page.id, metrics.*
FROM unnest($1::bigint[]) AS page(id)
CROSS JOIN LATERAL (
WITH ops_window AS MATERIALIZED (
    SELECT api_key_id, id, created_at, is_count_tokens,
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
    WHERE account_id = page.id AND account_id = ANY($1::bigint[])
      AND created_at >= $2 AND created_at < $3
    ORDER BY created_at DESC LIMIT ($6::bigint + 1)
), latest_ops AS (
    -- Keep unidentified events separate, even with a missing API key.
    SELECT DISTINCT ON (api_key_id, billing_id, CASE WHEN billing_id IS NULL THEN id END)
           api_key_id, billing_id, created_at, terminal, attributable
    FROM ops_window
    WHERE NOT is_count_tokens
    ORDER BY api_key_id, billing_id, CASE WHEN billing_id IS NULL THEN id END, created_at DESC, id DESC
), usage_window AS (
    SELECT api_key_id, request_id, created_at, actual_cost > 0 AS paid,
           request_type IN (4, 6) OR COALESCE(billing_snapshot->>'charge_kind', '')
               IN ('upstream_rejection', 'content_rejection') AS denied,
           cache_read_tokens, output_tokens, first_token_ms,
           CASE WHEN input_tokens >= 0 AND cache_creation_tokens >= 0 AND cache_read_tokens >= 0
                THEN input_tokens::float8 + cache_creation_tokens + cache_read_tokens END AS prompt_tokens,
           -- Explicit SSE/WS types win over legacy flags. Live sessions and
           -- generated media must not be mistaken for text generation.
           CASE WHEN output_tokens > 0
                     AND (request_type IN (2, 3) OR (request_type = 0 AND (stream OR openai_ws_mode)))
                     AND COALESCE(image_count, 0) = 0 AND image_output_tokens = 0 AND video_count = 0
                     AND COALESCE(billing_mode, '') NOT IN ('image', 'video')
                     AND duration_ms > 0 THEN duration_ms END AS text_ms
    FROM usage_logs
    WHERE account_id = page.id AND account_id = ANY($1::bigint[])
      AND created_at >= $2 AND created_at < $3
    ORDER BY created_at DESC LIMIT ($5::bigint + 1)
), samples AS (
    -- Keep ineligible rows until the final overflow check. Each usage row
    -- can match at most one latest event, so used counts the raw input.
    SELECT u.created_at IS NOT NULL AS used,
           COALESCE(e.created_at, u.created_at) AS created_at,
           e.created_at IS NULL AND u.denied IS NOT TRUE AND u.paid AS success,
           e.created_at IS NOT NULL AND u.denied IS NOT TRUE AND e.attributable AS failed,
           u.cache_read_tokens, u.prompt_tokens, u.output_tokens, u.first_token_ms, u.text_ms,
           CASE WHEN u.output_tokens >= 64 AND u.first_token_ms BETWEEN 0 AND u.text_ms
                THEN u.text_ms - u.first_token_ms END AS tail_ms
    FROM usage_window u
    FULL JOIN (SELECT * FROM latest_ops WHERE terminal) e
      ON e.api_key_id = u.api_key_id AND e.billing_id = u.request_id
    OFFSET 0
)
SELECT count(*) FILTER (WHERE success OR failed), count(*) FILTER (WHERE failed),
       count(*) FILTER (WHERE (success OR failed) AND created_at >= $4),
       count(*) FILTER (WHERE failed AND created_at >= $4),
       -- Both sums use exactly the same successful streams.
       1000::float8 * sum(output_tokens) FILTER (WHERE success AND text_ms IS NOT NULL)
           / NULLIF(sum(text_ms) FILTER (WHERE success), 0),
       count(text_ms) FILTER (WHERE success),
       100::float8 * sum(cache_read_tokens) FILTER (WHERE success AND prompt_tokens > 0)
           / NULLIF(sum(prompt_tokens) FILTER (WHERE success), 0),
       count(*) FILTER (WHERE success AND prompt_tokens > 0),
       count(tail_ms) FILTER (WHERE success),
       count(*) FILTER (WHERE success AND tail_ms <= 1000 AND first_token_ms >= 5000
                        AND first_token_ms::bigint * 10 >= text_ms::bigint * 9),
       count(*) FILTER (WHERE used) > $5 OR EXISTS (SELECT FROM ops_window OFFSET $6 LIMIT 1) AS too_large
FROM samples
) metrics`
