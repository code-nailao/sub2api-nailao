package repository

import (
	"context"
	"database/sql"
	"errors"
	"reflect"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// HubFinish serializes all financial decisions on the original reservation.
// Never debit a second time through BalanceCost or use a caller-supplied hold.
func (r *usageBillingRepository) HubFinish(ctx context.Context, t *service.HubTask, cmd *service.UsageBillingCommand, usage *service.UsageLog, release bool) (bool, error) {
	if t == nil {
		return false, service.ErrHubConflict
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	saved, err := lockHubTask(ctx, tx, t)
	if err != nil {
		return false, err
	}
	final := "settled"
	if release {
		final = "released"
		if saved.Result == "completed" || saved.Reason == "cost_conflict" || cmd != nil || usage != nil || t.Actual != 0 || !service.HubCostMatches("0", t.Cost) ||
			(t.Result != "failed" && t.Result != "cancelled" && t.Result != "expired") {
			return false, service.ErrHubConflict
		}
	} else if !matchesHubBill(saved, t, cmd, usage) {
		return false, service.ErrHubConflict
	}
	if saved.State == final && saved.UpstreamID == t.UpstreamID && saved.Result == t.Result && saved.Cost == t.Cost &&
		saved.Actual == t.Actual && saved.Outputs == t.Outputs && saved.ExpiresAt == t.ExpiresAt {
		return false, nil
	}
	if saved.State != t.State || saved.State == "released" || saved.State == "settled" ||
		(saved.State == "reserved" && !release) || !saved.UpdatedAt.Equal(t.UpdatedAt) || !service.HubCostMatches(saved.Cost, t.Cost) {
		return false, service.ErrHubConflict
	}

	snapshot := &service.UsageBalanceSettlement{Amount: t.Actual}
	err = tx.QueryRowContext(ctx, `UPDATE users SET balance=balance+$2-$3,
        frozen_balance=frozen_balance-$2,updated_at=NOW()
        WHERE id=$1 AND frozen_balance>=$2 RETURNING balance,frozen_balance,total_recharged`,
		saved.UserID, saved.Hold, t.Actual).Scan(&snapshot.Balance, &snapshot.Frozen, &snapshot.TotalRecharged)
	if errors.Is(err, sql.ErrNoRows) {
		return false, service.ErrHubConflict
	}
	if err != nil {
		return false, err
	}
	balance := snapshot.Balance.InexactFloat64()
	result := &service.UsageBillingApplyResult{Applied: true, Settlement: snapshot, NewBalance: &balance}
	var logID *int64
	if !release {
		bill, log := *cmd, *usage
		if err = r.recordHubBill(ctx, tx, &bill, &log, result); err != nil {
			return false, err
		}
		logID = &log.ID
	}
	updated, err := writeHubTask(ctx, tx, saved, t, final, logID)
	if err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	*t = *updated
	t.Settlement = result
	return true, nil
}

// Rebuild the command from the locked snapshot, preserving only receipt facts
// and the original observation time. This covers identity, raw cost ceiling,
// both rates, the exact debit, native quota effects and the evidence payload.
func matchesHubBill(saved, t *service.HubTask, cmd *service.UsageBillingCommand, usage *service.UsageLog) bool {
	if cmd == nil || usage == nil || usage.CreatedAt.IsZero() {
		return false
	}
	receipt := service.HubReceipt{ID: t.UpstreamID, Status: t.Result, Cost: t.Cost, Outputs: t.Outputs,
		ExpiresAt: t.ExpiresAt, InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens}
	if usage.UpstreamResponseModel != nil {
		receipt.Model = *usage.UpstreamResponseModel
	}
	replay := *saved
	expected, log, err := service.HubBilling(&replay, receipt)
	if err != nil || t.Actual != replay.Actual {
		return false
	}
	log.CreatedAt = usage.CreatedAt
	expected.Evidence.UsageCreatedAt = usage.CreatedAt.UTC()
	return reflect.DeepEqual(cmd, expected) && reflect.DeepEqual(usage, log)
}

// The original key may have moved groups, expired or been retired while a
// video was in flight. Charge the original reservation and use native handling
// for any counters that still exist; never look up a replacement key.
func (r *usageBillingRepository) recordHubBill(ctx context.Context, tx *sql.Tx, cmd *service.UsageBillingCommand, log *service.UsageLog, result *service.UsageBillingApplyResult) error {
	var quota, window, total bool
	err := tx.QueryRowContext(ctx, `SELECT quota>0,rate_limit_5h>0 OR rate_limit_1d>0 OR rate_limit_7d>0
        FROM api_keys WHERE id=$1 AND user_id=$2 FOR UPDATE`, cmd.APIKeyID, cmd.UserID).Scan(&quota, &window)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrHubConflict
	}
	if err != nil {
		return err
	}
	if !quota {
		cmd.APIKeyQuotaCost = 0
	}
	if !window {
		cmd.APIKeyRateLimitCost = 0
	}
	err = tx.QueryRowContext(ctx, `SELECT COALESCE((extra->>'quota_limit')::numeric,0)>0,
        COALESCE((extra->>'quota_daily_limit')::numeric,0)>0, COALESCE((extra->>'quota_weekly_limit')::numeric,0)>0
        FROM accounts WHERE id=$1 FOR UPDATE`, cmd.AccountID).Scan(&total, &cmd.AccountQuotaHasDailyLimit, &cmd.AccountQuotaHasWeeklyLimit)
	if err != nil {
		return err
	}
	if !total && !cmd.AccountQuotaHasDailyLimit && !cmd.AccountQuotaHasWeeklyLimit {
		cmd.AccountQuotaCost = 0
	}
	cmd.RequestFingerprint = ""
	cmd.Normalize()
	applied, err := r.claimUsageBillingKey(ctx, tx, cmd)
	if err != nil {
		return err
	}
	if !applied {
		return service.ErrHubConflict
	}

	// The common claim path permits a best-effort evidence write. For a
	// durable task missing or conflicting evidence must abort the capture.
	var evidence usageEvidenceBatch
	evidence.add(cmd.APIKeyID, cmd.RequestID, cmd.Evidence)
	if len(evidence.ids) != 1 {
		return service.ErrHubConflict
	}
	var retained bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sources_usage_evidence
        WHERE event_id=$1 AND basis=$2::jsonb)`, evidence.ids[0], evidence.bases[0]).Scan(&retained); err != nil {
		return err
	}
	if !retained {
		return service.ErrHubConflict
	}
	if err = r.applyUsageBillingEffects(ctx, tx, cmd, result); err != nil {
		return err
	}
	created, err := (&usageLogRepository{}).createSingle(ctx, tx, log)
	if err != nil {
		return err
	}
	if !created {
		return service.ErrHubConflict
	}
	return nil
}
