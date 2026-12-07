package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// Upstream balance samples are display-only history. They let the overview page
// estimate how fast an upstream wallet is actually drained instead of guessing
// from catalog cost alone.
type accountWalletSamplesRepository struct{ sql sqlExecutor }

func NewAccountWalletSamplesRepository(db *sql.DB) service.AccountWalletSamplesRepository {
	return &accountWalletSamplesRepository{sql: db}
}

func (r *accountWalletSamplesRepository) Record(ctx context.Context, sample service.WalletBalanceSample) error {
	_, err := r.sql.ExecContext(ctx, `INSERT INTO sources_account_wallet_samples
		(account_id, checked_at, identity, remaining, unit, balance_account_id)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (account_id, checked_at) DO NOTHING`,
		sample.AccountID, sample.CheckedAt, sample.Identity, sample.Remaining, sample.Unit, sample.BalanceAccountID)
	return err
}

func (r *accountWalletSamplesRepository) Since(ctx context.Context, accountIDs []int64, since time.Time) ([]service.WalletBalanceSample, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	rows, err := r.sql.QueryContext(ctx, `SELECT account_id, checked_at, identity, remaining, unit, balance_account_id
		FROM sources_account_wallet_samples
		WHERE account_id = ANY($1) AND checked_at >= $2
		ORDER BY account_id, checked_at`, pq.Array(accountIDs), since)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var result []service.WalletBalanceSample
	for rows.Next() {
		var sample service.WalletBalanceSample
		if err := rows.Scan(&sample.AccountID, &sample.CheckedAt, &sample.Identity,
			&sample.Remaining, &sample.Unit, &sample.BalanceAccountID); err != nil {
			return nil, err
		}
		result = append(result, sample)
	}
	return result, rows.Err()
}

func (r *accountWalletSamplesRepository) Prune(ctx context.Context, before time.Time) (int64, error) {
	result, err := r.sql.ExecContext(ctx, `DELETE FROM sources_account_wallet_samples WHERE checked_at < $1`, before)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
