package repository

import (
	"context"
	"errors"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// An explicit scheduling stop and its paid probe plan must commit together.
// The caller already selected the transaction-scoped client when applicable.
// The regular enable path never opts the account back into paid probes.
func (r *accountRepository) writeSchedulingFlag(ctx context.Context, id int64, enabled bool) error {
	client := r.client
	var tx *dbent.Tx
	if !enabled && dbent.TxFromContext(ctx) == nil {
		var err error
		tx, err = client.Tx(ctx)
		if err != nil && !errors.Is(err, dbent.ErrTxStarted) {
			return err
		}
		if tx != nil {
			defer func() { _ = tx.Rollback() }()
			client = tx.Client()
		}
	}
	n, err := client.Account.Update().Where(dbaccount.IDEQ(id)).SetSchedulable(enabled).Save(ctx)
	if err != nil {
		return err
	}
	if n > 0 && !enabled {
		if err := stopAccountProbePlans(ctx, client, []int64{id}); err != nil {
			return err
		}
	}
	if tx != nil {
		return tx.Commit()
	}
	return nil
}

func stopAccountProbePlans(ctx context.Context, exec sqlExecutor, ids []int64) error {
	return service.StopAccountProbePlans(ctx, exec, ids)
}
