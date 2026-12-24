package repository

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteamkeys"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/shopspring/decimal"
)

func (r *apiKeyRepository) TeamKeyScope(ctx context.Context, keyID, groupID int64) (service.TeamKeyBinding, float64, error) {
	db, ok := r.sql.(*sql.DB)
	if !ok {
		return service.TeamKeyBinding{}, 0, service.ErrBillingServiceUnavailable
	}
	return readTeamBinding(ctx, db, keyID, groupID)
}

func readTeamBinding(ctx context.Context, q sourcesteams.Queryer, keyID, groupID int64) (service.TeamKeyBinding, float64, error) {
	var binding service.TeamKeyBinding
	scope, err := sourcesteams.CheckKey(ctx, q, keyID, false)
	if err != nil || scope == nil {
		return binding, 0, service.ErrAPIKeyNotFound
	}
	if err = sourcesteamkeys.CheckGroup(ctx, q, scope.TeamID, scope.UserID, groupID); err != nil {
		return binding, 0, service.ErrAPIKeyNotFound
	}
	binding = service.TeamKeyBinding{TeamID: scope.TeamID, MemberID: scope.UserID, WalletID: scope.WalletUserID, KeyID: keyID, GroupID: groupID}
	return binding, scope.Available, nil
}

func (r *apiKeyRepository) ReserveTeam(ctx context.Context, h service.TeamHold, estimate float64) (retErr error) {
	db, ok := r.sql.(*sql.DB)
	if !ok || h.ID == "" || h.RequestID == "" || estimate <= 0 || math.IsNaN(estimate) || math.IsInf(estimate, 0) {
		return service.ErrBillingServiceUnavailable
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	scope, err := sourcesteams.CheckKey(ctx, tx, h.KeyID, true)
	if err != nil || scope == nil || scope.TeamID != h.TeamID || scope.UserID != h.MemberID || scope.WalletUserID != h.WalletID {
		return service.ErrAPIKeyNotFound
	}
	if err = sourcesteamkeys.CheckGroup(ctx, tx, h.TeamID, h.MemberID, h.GroupID); err != nil {
		return err
	}
	amount := decimal.NewFromFloat(estimate).RoundUp(service.UsageBillingMonetaryScale)
	if amount.GreaterThan(scope.AvailableExact) {
		return service.ErrInsufficientBalance
	}
	var id int64
	err = tx.QueryRowContext(ctx, `UPDATE users SET balance=balance-$2,frozen_balance=frozen_balance+$2,updated_at=now()
 WHERE id=$1 AND balance>=$2 AND role='team_wallet' AND status='disabled' AND deleted_at IS NULL RETURNING id`, h.WalletID, amount).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrInsufficientBalance
	}
	if err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, `SELECT id FROM api_keys
 WHERE id=$1 AND user_id=$2 AND group_id=$3 AND status='active' AND deleted_at IS NULL AND key=$6
 AND (quota=0 OR quota>=quota_used+$4+(SELECT coalesce(sum(amount),0) FROM sources_team_holds
 WHERE team_id=$5 AND api_key_id=$1 AND state='held')) FOR UPDATE`, h.KeyID, h.WalletID, h.GroupID, amount, h.TeamID, h.CredentialDigest).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrInsufficientBalance
	}
	if err != nil {
		return err
	}
	// A confirmed, non-billable attempt may be retried. Preserve its identity
	// and events for receipt lookups, moving only its inactive dedup slot.
	if _, err = tx.ExecContext(ctx, `UPDATE sources_team_holds
 SET request_id='released:'||id||':'||request_id
 WHERE api_key_id=$1 AND request_id=$2 AND team_id=$3 AND user_id=$4
 AND state='released' AND phase='released' AND evidence IS NULL`, h.KeyID, h.RequestID, h.TeamID, h.MemberID); err != nil {
		return err
	}
	var inserted string
	err = tx.QueryRowContext(ctx, `INSERT INTO sources_team_holds(id,team_id,user_id,api_key_id,amount,request_id,phase)
 VALUES($1,$2,$3,$4,$5,$6,'reserved') ON CONFLICT(api_key_id,request_id) DO NOTHING
 RETURNING id`, h.ID, h.TeamID, h.MemberID, h.KeyID, amount, h.RequestID).Scan(&inserted)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrUsageBillingRequestConflict
	}
	if err != nil {
		return err
	}
	if err = teamEvent(ctx, tx, h.ID, "reserved", "", 0); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *apiKeyRepository) DispatchTeam(ctx context.Context, h service.TeamHold) (retErr error) {
	db, ok := r.sql.(*sql.DB)
	if !ok {
		return service.ErrBillingServiceUnavailable
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	scope, err := sourcesteams.CheckKey(ctx, tx, h.KeyID, true)
	if err != nil || scope == nil || scope.TeamID != h.TeamID || scope.UserID != h.MemberID || scope.WalletUserID != h.WalletID {
		return service.ErrAPIKeyNotFound
	}
	if err = sourcesteamkeys.CheckGroup(ctx, tx, h.TeamID, h.MemberID, h.GroupID); err != nil {
		return err
	}
	var id string
	err = tx.QueryRowContext(ctx, `UPDATE sources_team_holds h SET phase='sent',reason=NULL,upstream_ref=NULL,updated_at=clock_timestamp()
 FROM api_keys a
 WHERE h.id=$1 AND h.api_key_id=$2 AND h.request_id=$3 AND h.state='held' AND a.group_id=$4
 AND h.team_id=$5 AND h.user_id=$6 AND a.key=$7 AND a.id=h.api_key_id AND h.phase IN ('reserved','rejected')
 RETURNING h.id`, h.ID, h.KeyID, h.RequestID, h.GroupID, h.TeamID, h.MemberID, h.CredentialDigest).Scan(&id)
	if err != nil {
		return err
	}
	if err = teamEvent(ctx, tx, id, "sent", "dispatch_committed", 0); err != nil {
		return err
	}
	return tx.Commit()
}

// teamHoldCleanup owns the transaction until an explicit commit or rollback.
// Only a confirmed no-op can retain success after a failed rollback.
type teamHoldCleanup struct{ tx *sql.Tx }

func (c *teamHoldCleanup) take() *sql.Tx {
	tx := c.tx
	c.tx = nil
	return tx
}

func (c *teamHoldCleanup) finish(result *error) {
	if c.tx != nil {
		dbcleanup.Rollback(c.tx, result)
	}
}

func (c *teamHoldCleanup) noChange(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := c.take().Rollback(); err != nil {
		slog.Warn("team_hold_noop_rollback_failed")
	}
	return nil
}

func (r *apiKeyRepository) ReleaseTeam(ctx context.Context, h service.TeamHold) (retErr error) {
	db, ok := r.sql.(*sql.DB)
	if !ok {
		return service.ErrBillingServiceUnavailable
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	cleanup := teamHoldCleanup{tx: tx}
	defer cleanup.finish(&retErr)
	if err = unfreezeTeamHold(ctx, tx, h, "released", 0); err != nil {
		if errors.Is(err, errTeamHoldClosed) {
			return cleanup.noChange(ctx)
		}
		return err
	}
	return cleanup.take().Commit()
}

var errTeamHoldClosed = errors.New("team hold is not open")

func unfreezeTeamHold(ctx context.Context, tx *sql.Tx, h service.TeamHold, state string, actor int64) error {
	var id int64
	if err := tx.QueryRowContext(ctx, "SELECT id FROM sources_teams WHERE id=$1 AND wallet_user_id=$2 FOR UPDATE", h.TeamID, h.WalletID).Scan(&id); err != nil {
		return err
	}
	var amount decimal.Decimal
	err := tx.QueryRowContext(ctx, `UPDATE sources_team_holds SET state=$6,phase=$6,updated_at=clock_timestamp(),reason=NULL
 WHERE id=$1 AND team_id=$2 AND user_id=$3 AND api_key_id=$4 AND request_id=$5 AND state='held'
 AND (($6='released' AND phase IN ('reserved','rejected') AND evidence IS NULL)
 OR ($6='settled' AND phase IN ('recorded','failed') AND evidence IS NOT NULL))
 RETURNING amount`, h.ID, h.TeamID, h.MemberID, h.KeyID, h.RequestID, state).Scan(&amount)
	if errors.Is(err, sql.ErrNoRows) {
		return errTeamHoldClosed
	}
	if err != nil {
		return err
	}
	if err = teamEvent(ctx, tx, h.ID, state, "", actor); err != nil {
		return err
	}
	return tx.QueryRowContext(ctx, `UPDATE users SET balance=balance+$2,frozen_balance=frozen_balance-$2,updated_at=now()
 WHERE id=$1 AND frozen_balance>=$2 AND role='team_wallet' AND status='disabled' AND deleted_at IS NULL RETURNING id`, h.WalletID, amount).Scan(&id)
}

func validateTeamBill(cmd *service.UsageBillingCommand) error {
	h, log := cmd.TeamHold, cmd.TeamUsage
	if h == nil || log == nil || h.ID == "" || h.RequestID == "" || cmd.RequestID != h.RequestID || h.WalletID != cmd.UserID ||
		h.KeyID != cmd.APIKeyID || log.UserID != h.WalletID || log.APIKeyID != h.KeyID || log.RequestID != h.RequestID ||
		log.GroupID == nil || *log.GroupID != h.GroupID || log.AccountID != cmd.AccountID ||
		cmd.SubscriptionID != nil || cmd.SubscriptionCost != 0 || cmd.UpstreamRejectionReservationID != "" ||
		cmd.DeepSeekToolFingerprint != "" || cmd.ToolAccountID != 0 || cmd.APIKeyRateLimitCost != 0 ||
		cmd.BalanceCost < 0 || math.IsNaN(cmd.BalanceCost) || math.IsInf(cmd.BalanceCost, 0) ||
		service.QuantizeUsageBillingAmount(log.ActualCost) != service.QuantizeUsageBillingAmount(cmd.BalanceCost) {
		return service.ErrUsageBillingRequestConflict
	}
	// The ordinary pricing fallback may return an empty breakdown when an
	// actual upstream model has lost its price after a priced admission.
	// Never turn observed tokens into a free team withdrawal in that case.
	if log.InputTokens < 0 || log.OutputTokens < 0 || log.CacheReadTokens < 0 || log.CacheCreationTokens < 0 ||
		(h.ExplicitZero && log.TotalTokens() != 0) ||
		(cmd.BalanceCost == 0 && ((!h.ExplicitZero && log.TotalTokens() == 0) || (log.TotalTokens() > 0 && log.TotalCost == 0))) {
		return service.ErrBillingServiceUnavailable
	}
	return nil
}

// Team transactions use the same dedup key and account counters as standard
// billing. Key usage, wallet ledger and usage history commit together, including
// a final charge for a key revoked or soft-deleted during an upstream call.
func settleTeamBill(ctx context.Context, tx *sql.Tx, cmd *service.UsageBillingCommand, result *service.UsageBillingApplyResult) error {
	h := *cmd.TeamHold
	if err := unfreezeTeamHold(ctx, tx, h, "settled", h.ReconciledBy); err != nil {
		return err
	}
	balance, err := sourcesteams.Charge(ctx, tx, h.KeyID, h.WalletID, h.RequestID, cmd.BalanceCost)
	if err != nil {
		return err
	}
	result.NewBalance = &balance
	err = tx.QueryRowContext(ctx, `UPDATE api_keys SET quota_used=quota_used+$3, updated_at=now(),
 status=CASE WHEN status='active' AND quota>0 AND quota_used+$3>=quota THEN 'quota_exhausted' ELSE status END
 WHERE id=$1 AND user_id=$2 AND (quota=0 OR quota>=quota_used+$3+
 (SELECT coalesce(sum(amount),0) FROM sources_team_holds WHERE team_id=$4 AND api_key_id=$1 AND state='held'))
 RETURNING quota>0 AND quota_used>=quota`, h.KeyID, h.WalletID, cmd.BalanceCost, h.TeamID).Scan(&result.APIKeyQuotaExhausted)
	if errors.Is(err, sql.ErrNoRows) {
		return sourcesteams.ErrFunds
	}
	if err != nil {
		return err
	}
	log := *cmd.TeamUsage
	log.ActualCost = cmd.BalanceCost
	inserted, err := (&usageLogRepository{}).createSingle(ctx, tx, &log)
	if err != nil {
		return err
	}
	if !inserted {
		return service.ErrUsageBillingRequestConflict
	}
	return nil
}
