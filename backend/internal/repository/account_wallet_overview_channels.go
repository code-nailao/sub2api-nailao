package repository

import (
	"context"

	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// GetWalletOverviewAccounts loads only capacity and walletAccountSupported inputs.
// Preserve the stored JSON types for both legacy and dedicated query credentials.
func (r *accountRepository) GetWalletOverviewAccounts(ctx context.Context, ids []int64) ([]*service.Account, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.client.Account.Query().
		Where(dbaccount.IDIn(ids...), dbaccount.DeletedAtIsNil()).
		Select(dbaccount.FieldID, dbaccount.FieldConcurrency, dbaccount.FieldType, dbaccount.FieldPlatform,
			dbaccount.FieldParentAccountID, dbaccount.FieldCredentials, dbaccount.FieldExtra).
		All(ctx)
	if err != nil {
		return nil, err
	}
	accounts := make([]*service.Account, 0, len(rows))
	for _, row := range rows {
		accounts = append(accounts, &service.Account{
			ID: row.ID, Concurrency: row.Concurrency, Type: row.Type, Platform: row.Platform,
			ParentAccountID: row.ParentAccountID, Credentials: row.Credentials, Extra: row.Extra,
		})
	}
	return accounts, nil
}
