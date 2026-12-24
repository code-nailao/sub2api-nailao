package repository

import (
	"context"
	"errors"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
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

// Called after the account write, while its row is still locked. A plan
// revision fences a previously selected due job and a late guard decision.
// A routing hold must survive the stop. Never touch outstanding receipts,
// history, manual drafts or the separate upstream billing probe.
func stopAccountProbePlans(ctx context.Context, exec sqlExecutor, ids []int64) error {
	_, err := exec.ExecContext(ctx, `UPDATE sources_account_probe_plans p
		SET enabled=false, next_run_at=NULL, revision=p.revision+1, guard_enabled=p.isolated,
			paused_reason=CASE WHEN p.isolated THEN 'account_unavailable' ELSE '' END,
			wrong_streak=0, correct_streak=0, streak_model='', streak_bank_revision=0
		FROM accounts a
		WHERE a.id=p.account_id AND a.id=ANY($1) AND a.deleted_at IS NULL
			AND a.platform=$2 AND NOT a.schedulable AND p.enabled AND p.paused_reason=''`,
		pq.Array(ids), service.PlatformOpenAI)
	return err
}
