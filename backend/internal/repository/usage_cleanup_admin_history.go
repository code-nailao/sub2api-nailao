package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

// getAdminHomeModelHistory preserves only the unfiltered admin home contract.
// Summaries contain no request IDs or bodies and are never used for billing.
func (r *usageLogRepository) getAdminHomeModelHistory(ctx context.Context, start, end time.Time, source string) (result []ModelStat, err error) {
	// The history view uses lateral VALUES even when only one dimension is
	// selected. Project that dimension directly, keeping live and deleted usage
	// in one snapshot so cleanup cannot cause missing or double-counted rows.
	query := fmt.Sprintf(`
		SELECT model, SUM(requests), SUM(input_tokens), SUM(output_tokens),
			SUM(cache_creation_tokens), SUM(cache_read_tokens),
			SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens) AS total_tokens,
			SUM(total_cost), SUM(actual_cost), SUM(account_cost)
		FROM (
			SELECT %s AS model, 1::bigint AS requests,
				input_tokens::bigint, output_tokens::bigint, cache_creation_tokens::bigint, cache_read_tokens::bigint,
				total_cost, actual_cost,
				COALESCE(account_stats_cost, total_cost) * COALESCE(account_rate_multiplier, 1) AS account_cost
			FROM usage_logs
			WHERE created_at >= $1 AND created_at < $2
			UNION ALL
			SELECT model_name, requests, input_tokens, output_tokens, cache_creation_tokens, cache_read_tokens,
				total_cost, actual_cost, account_cost
			FROM usage_cleanup_model_hourly
			WHERE sub_bucket_start >= $1 AND sub_bucket_start < $2 AND model_source = $3
		) AS model_usage
		GROUP BY model ORDER BY total_tokens DESC`, resolveModelDimensionExpression(source))
	rows, err := r.sql.QueryContext(ctx, query, start, end, usagestats.NormalizeModelSource(source))
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			result, err = nil, closeErr
		}
	}()
	return scanModelStatsRows(rows)
}
