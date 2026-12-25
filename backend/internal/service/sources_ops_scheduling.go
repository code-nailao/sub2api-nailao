package service

import (
	"context"
	"database/sql"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
)

func (s *OpsService) refreshAccountAutomationRuntime(ctx context.Context) {
	if gateway := s.openAIGatewayService; gateway != nil {
		if ops := gateway.operations.Load(); ops != nil {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			_ = ops.RefreshAutomationRuntime(ctx)
		}
	}
}

func (s *AccountOperationsService) RegisterOperationalAdmissionOwner(ctx context.Context, planID, accountID int64) error {
	tx := dbent.TxFromContext(ctx)
	if tx == nil {
		return errAutomationUnavailable
	}
	return automationEntScan(ctx, tx.Client(), `INSERT INTO sources_ops_holds(account_id,subsystem,owner_id,account_version)
 SELECT id,'automation',$2,updated_at FROM accounts WHERE id=$1 AND NOT schedulable RETURNING account_id`, []any{accountID, planID}, &accountID)
}

func (s *AccountOperationsService) SetOperationalScheduling(ctx context.Context, source string, owner, id int64, enable bool) (_ bool, retErr error) {
	if source == automationSubsystem {
		action, ok := automationSchedulingFromContext(ctx)
		if !ok {
			return false, nil
		}
		return s.updateOperationalScheduling(ctx, action.tx, source, owner, id, enable)
	}
	if source != "health" {
		return false, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	changed, err := s.updateOperationalScheduling(ctx, tx, source, owner, id, enable)
	if err != nil || !changed {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

const operationalEligible = `a.deleted_at IS NULL AND a.parent_account_id IS NULL AND a.status='active'
 AND (NOT a.auto_pause_on_expired OR a.expires_at IS NULL OR a.expires_at>now())
 AND (a.rate_limit_reset_at IS NULL OR a.rate_limit_reset_at<=now())
 AND (a.overload_until IS NULL OR a.overload_until<=now())
 AND (a.temp_unschedulable_until IS NULL OR a.temp_unschedulable_until<=now())`

func (s *AccountOperationsService) updateOperationalScheduling(ctx context.Context, tx *sql.Tx, source string, owner, id int64, enable bool) (bool, error) {
	// Serialize competing pauses before checking the last candidate of each group.
	var locked bool
	if err := tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock(425,316)").Scan(&locked); err != nil || !locked {
		return false, err
	}
	var current, eligible bool
	err := tx.QueryRowContext(ctx, `SELECT schedulable,`+operationalEligible+` FROM accounts a WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&current, &eligible)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil || current == enable || enable && !eligible {
		return false, err
	}
	var valid bool
	if source == automationSubsystem {
		valid, err = checkAutomationScheduling(ctx, tx, owner, id, enable)
	} else {
		valid, err = s.ValidateHealthScheduling(ctx, tx, owner, id, enable)
	}
	if err != nil || !valid {
		return false, err
	}
	if enable {
		err = tx.QueryRowContext(ctx, `DELETE FROM sources_ops_holds h USING accounts a WHERE h.account_id=$1 AND a.id=h.account_id AND h.subsystem=$2 AND h.owner_id=$3 AND a.updated_at=h.account_version RETURNING true`, id, source, owner).Scan(&valid)
		if err == sql.ErrNoRows {
			return false, nil
		}
	} else {
		err = tx.QueryRowContext(ctx, `SELECT count(*)>0 AND bool_and(EXISTS(
 SELECT 1 FROM account_groups peer JOIN accounts a ON a.id=peer.account_id
 WHERE peer.group_id=ag.group_id AND a.id<>ag.account_id AND a.platform=target.platform AND a.schedulable AND `+operationalEligible+`))
 FROM account_groups ag JOIN accounts target ON target.id=ag.account_id WHERE ag.account_id=$1`, id).Scan(&valid)
	}
	if err != nil || !valid {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE accounts SET schedulable=$2,updated_at=clock_timestamp() WHERE id=$1`, id, enable); err != nil {
		return false, err
	}
	if !enable {
		if err = StopAccountProbePlans(ctx, tx, []int64{id}); err != nil {
			return false, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO sources_ops_holds(account_id,subsystem,owner_id,account_version)
 SELECT id,$2,$3,updated_at FROM accounts WHERE id=$1
 ON CONFLICT(account_id) DO UPDATE SET subsystem=excluded.subsystem,owner_id=excluded.owner_id,account_version=excluded.account_version`, id, source, owner)
		if err != nil {
			return false, err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO scheduler_outbox(event_type,account_id) VALUES($1,$2)`, SchedulerOutboxEventAccountChanged, id)
	return err == nil, err
}
