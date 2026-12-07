package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// GetAccountHourlyCosts returns per-account hourly consumption for the wallet
// overview. Cost follows the account-stat口径 used by the existing account
// statistics, so the overview reconciles with what the account page already
// reports.
func (r *usageLogRepository) GetAccountHourlyCosts(ctx context.Context, accountIDs []int64, since time.Time) ([]service.WalletHourlyCost, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	rows, err := r.sql.QueryContext(ctx, `
		SELECT account_id, date_trunc('hour', created_at) AS bucket,
			COALESCE(SUM(COALESCE(account_stats_cost, total_cost) * COALESCE(account_rate_multiplier, 1)), 0)
		FROM usage_logs
		WHERE account_id = ANY($1) AND created_at >= date_trunc('hour', $2::timestamptz)
		GROUP BY account_id, bucket
		ORDER BY account_id, bucket`, pq.Array(accountIDs), since)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var result []service.WalletHourlyCost
	for rows.Next() {
		var row service.WalletHourlyCost
		if err := rows.Scan(&row.AccountID, &row.Bucket, &row.Cost); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}
