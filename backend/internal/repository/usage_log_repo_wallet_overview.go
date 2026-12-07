package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// GetAccountHourlyCosts returns per-account hourly cost references and request
// counts, aligned to start and excluding the end boundary. It uses the account
// statistics pricing calculation, not observed upstream debits.
func (r *usageLogRepository) GetAccountHourlyCosts(ctx context.Context, accountIDs []int64, start, end time.Time) ([]service.WalletHourlyCost, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	rows, err := r.sql.QueryContext(ctx, `
		SELECT account_id, date_bin(INTERVAL '1 hour', created_at, $2::timestamptz) AS bucket,
			COALESCE(SUM(COALESCE(account_stats_cost, total_cost) * COALESCE(account_rate_multiplier, 1)), 0),
			COUNT(*)
		FROM usage_logs
		WHERE account_id = ANY($1) AND created_at >= $2 AND created_at < $3
		GROUP BY account_id, bucket
		ORDER BY account_id, bucket`, pq.Array(accountIDs), start, end)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var result []service.WalletHourlyCost
	for rows.Next() {
		var row service.WalletHourlyCost
		if err := rows.Scan(&row.AccountID, &row.Bucket, &row.Cost, &row.Requests); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}
