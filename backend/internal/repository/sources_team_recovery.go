package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
)

func teamEvent(ctx context.Context, tx *sql.Tx, id, phase, reason string, actor int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO sources_team_hold_events(hold_id,phase,reason,actor_user_id)
 VALUES($1,$2,$3,NULLIF($4::bigint,0))`, id, phase, reason, actor)
	return err
}

var teamReceiptPattern = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)

// Headers and transport failures are observations, never authority to charge.
// A delayed callback cannot overwrite a recorded bill or reopen a closed hold.
func (r *apiKeyRepository) ObserveTeam(ctx context.Context, h service.TeamHold, phase, reason, ref string) (retErr error) {
	db, ok := r.sql.(*sql.DB)
	if !ok {
		return service.ErrBillingServiceUnavailable
	}
	if !teamReceiptPattern.MatchString(ref) {
		ref = ""
	}
	if phase != "sent" && phase != "unknown" && phase != "rejected" {
		return sourcesteams.ErrInvalid
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	cleanup := teamHoldCleanup{tx: tx}
	defer cleanup.finish(&retErr)
	res, err := tx.ExecContext(ctx, `UPDATE sources_team_holds SET phase=$4,reason=$5,
 upstream_ref=coalesce(nullif($6,''),upstream_ref),updated_at=clock_timestamp()
 WHERE id=$1 AND team_id=$2 AND api_key_id=$3 AND phase='sent' AND state='held' AND evidence IS NULL`,
		h.ID, h.TeamID, h.KeyID, phase, reason, ref)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return cleanup.noChange(ctx)
	}
	if err = teamEvent(ctx, tx, h.ID, phase, reason, 0); err != nil {
		return err
	}
	return cleanup.take().Commit()
}

// Only server-priced effects and the corresponding usage row can be retried.
// Never persist credential material, attached entities, request bodies or
// session metadata. The digest detects corrupted or incompatible checkpoints.
type teamBillReceipt struct {
	Version int
	Hold    service.TeamHold
	Command service.UsageBillingCommand
	Usage   service.UsageLog
	Digest  string
}

func (b teamBillReceipt) checksum() (string, error) {
	b.Digest = ""
	encoded, err := json.Marshal(b)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func teamReceipt(cmd *service.UsageBillingCommand) ([]byte, error) {
	b := teamBillReceipt{Version: 1, Hold: *cmd.TeamHold, Command: *cmd, Usage: *cmd.TeamUsage}
	b.Usage.User, b.Usage.APIKey, b.Usage.Group, b.Usage.Account, b.Usage.Subscription = nil, nil, nil, nil, nil
	b.Usage.UserAgent, b.Usage.IPAddress, b.Usage.SessionID = nil, nil, nil
	b.Usage.ActualCost = cmd.BalanceCost
	digest, err := b.checksum()
	if err != nil {
		return nil, err
	}
	b.Digest = digest
	return json.Marshal(b)
}

func decodeTeamReceipt(raw []byte, h service.TeamHold) (*service.UsageBillingCommand, error) {
	var b teamBillReceipt
	if json.Unmarshal(raw, &b) != nil || b.Version != 1 || b.Hold.ID != h.ID || b.Hold.RequestID != h.RequestID ||
		b.Hold.TeamID != h.TeamID || b.Hold.WalletID != h.WalletID || b.Hold.MemberID != h.MemberID ||
		b.Hold.KeyID != h.KeyID || b.Hold.GroupID <= 0 || b.Command.RequestFingerprint == "" {
		return nil, service.ErrUsageBillingRequestConflict
	}
	digest, err := b.checksum()
	if err != nil || digest != b.Digest {
		return nil, service.ErrUsageBillingRequestConflict
	}
	b.Command.TeamHold, b.Command.TeamUsage = &b.Hold, &b.Usage
	return &b.Command, validateTeamBill(&b.Command)
}

type teamHoldRecord struct {
	service.TeamHold
	state, phase string
	evidence     []byte
}

// ProvideTeamHoldCost binds the same receipt check used by settlement.
func ProvideTeamHoldCost() sourcesteams.HoldCost { return VerifiedTeamHoldCost }

// VerifiedTeamHoldCost is a read-only check for expanding a blocked budget.
// Never authorize a manually provided amount or a receipt from another scope.
func VerifiedTeamHoldCost(raw []byte, teamID, walletID, memberID, keyID int64, holdID, requestID string) (float64, error) {
	cmd, err := decodeTeamReceipt(raw, service.TeamHold{
		TeamKeyBinding: service.TeamKeyBinding{TeamID: teamID, WalletID: walletID, MemberID: memberID, KeyID: keyID},
		ID:             holdID, RequestID: requestID,
	})
	if err != nil {
		return 0, err
	}
	return cmd.BalanceCost, nil
}

// Use the same lock order for normal settlement, recovery, revocation and
// cancellation. In particular, never claim the dedup row before the team row.
func lockTeamHold(ctx context.Context, tx *sql.Tx, team int64, id string) (teamHoldRecord, error) {
	var row teamHoldRecord
	row.ID, row.TeamID = id, team
	err := tx.QueryRowContext(ctx, "SELECT wallet_user_id FROM sources_teams WHERE id=$1 AND deleted_at IS NULL FOR UPDATE", team).Scan(&row.WalletID)
	if err != nil {
		return row, err
	}
	err = tx.QueryRowContext(ctx, `SELECT h.user_id,h.api_key_id,h.request_id,h.state,h.phase,h.evidence
 FROM sources_team_holds h JOIN sources_team_keys k ON k.team_id=h.team_id AND k.user_id=h.user_id AND k.api_key_id=h.api_key_id
 WHERE h.team_id=$1 AND h.id=$2 FOR UPDATE OF h`, team, id).Scan(&row.MemberID, &row.KeyID, &row.RequestID, &row.state, &row.phase, &row.evidence)
	return row, err
}

func (row teamHoldRecord) matchesReceipt(cmd *service.UsageBillingCommand) bool {
	prior, err := decodeTeamReceipt(row.evidence, row.TeamHold)
	return err == nil && prior.RequestFingerprint == cmd.RequestFingerprint &&
		row.RequestID == cmd.RequestID && row.WalletID == cmd.TeamHold.WalletID &&
		row.KeyID == cmd.TeamHold.KeyID && row.MemberID == cmd.TeamHold.MemberID &&
		prior.TeamHold.GroupID == cmd.TeamHold.GroupID
}

// Commit evidence before applying any money effects. A failure or crash during
// settlement thus leaves a replayable receipt, not a second generation.
func (r *usageBillingRepository) recordTeamBill(ctx context.Context, cmd *service.UsageBillingCommand) (retErr error) {
	h := cmd.TeamHold
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	cleanup := teamHoldCleanup{tx: tx}
	defer cleanup.finish(&retErr)
	row, err := lockTeamHold(ctx, tx, h.TeamID, h.ID)
	if err != nil {
		return err
	}
	if row.KeyID != h.KeyID || row.MemberID != h.MemberID || row.WalletID != h.WalletID || row.RequestID != h.RequestID {
		return service.ErrUsageBillingRequestConflict
	}
	if len(row.evidence) > 0 {
		if !row.matchesReceipt(cmd) {
			return service.ErrUsageBillingRequestConflict
		}
		// A matching receipt may still need settlement in the next transaction.
		return cleanup.noChange(ctx)
	}
	if row.state != "held" || (row.phase != "sent" && row.phase != "unknown" && row.phase != "rejected") {
		return service.ErrUsageBillingRequestConflict
	}
	data, err := teamReceipt(cmd)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE sources_team_holds SET phase='recorded',evidence=$2,reason=NULL,
 updated_at=clock_timestamp() WHERE id=$1`, h.ID, string(data)); err != nil {
		return err
	}
	if err = teamEvent(ctx, tx, h.ID, "recorded", "priced_usage", 0); err != nil {
		return err
	}
	return cleanup.take().Commit()
}

func (r *usageBillingRepository) applyTeamBill(ctx context.Context, cmd *service.UsageBillingCommand) (_ *service.UsageBillingApplyResult, retErr error) {
	if err := validateTeamBill(cmd); err != nil {
		return nil, err
	}
	normalized := *cmd
	normalized.RequestFingerprint = ""
	normalized.Normalize()
	if err := r.recordTeamBill(ctx, &normalized); err != nil {
		return nil, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	cleanup := teamHoldCleanup{tx: tx}
	defer cleanup.finish(&retErr)
	row, err := lockTeamHold(ctx, tx, cmd.TeamHold.TeamID, cmd.TeamHold.ID)
	if err != nil {
		return nil, err
	}
	if !row.matchesReceipt(&normalized) {
		return nil, service.ErrUsageBillingRequestConflict
	}
	if row.state == "settled" {
		if err = cleanup.noChange(ctx); err != nil {
			return nil, err
		}
		return &service.UsageBillingApplyResult{}, nil
	}
	result, err := r.captureReceipt(ctx, tx, row, 0)
	if err != nil {
		if rollbackErr := cleanup.take().Rollback(); rollbackErr != nil {
			return nil, errors.Join(err, rollbackErr)
		}
		if noteErr := r.noteFailedTeamBill(row, err); noteErr != nil {
			return nil, errors.Join(err, noteErr)
		}
		return nil, err
	}
	if err = cleanup.take().Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *usageBillingRepository) captureReceipt(ctx context.Context, tx *sql.Tx, row teamHoldRecord, actor int64) (*service.UsageBillingApplyResult, error) {
	if row.state != "held" || (row.phase != "recorded" && row.phase != "failed") {
		return nil, sourcesteams.ErrBusy
	}
	cmd, err := decodeTeamReceipt(row.evidence, row.TeamHold)
	if err != nil {
		return nil, err
	}
	cmd.TeamHold.ReconciledBy = actor
	applied, err := r.claimUsageBillingKey(ctx, tx, cmd)
	if err != nil {
		return nil, err
	}
	// A claimed bill without its matching terminal hold would contradict the
	// atomic transaction. Never free money by inferring success from dedup alone.
	if !applied {
		return nil, service.ErrUsageBillingRequestConflict
	}
	result := &service.UsageBillingApplyResult{Applied: true}
	if err = r.applyUsageBillingEffects(ctx, tx, cmd, result); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *usageBillingRepository) noteFailedTeamBill(row teamHoldRecord, cause error) (retErr error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	if err = noteTeamFailure(ctx, tx, row, cause, 0); err != nil {
		return err
	}
	return tx.Commit()
}

func noteTeamFailure(ctx context.Context, tx *sql.Tx, row teamHoldRecord, cause error, actor int64) error {
	reason := "settlement_failed"
	if errors.Is(cause, sourcesteams.ErrFunds) {
		reason = "budget_exceeded"
	}
	if errors.Is(cause, service.ErrUsageBillingRequestConflict) {
		reason = "receipt_conflict"
	}
	var id string
	err := tx.QueryRowContext(ctx, `UPDATE sources_team_holds SET phase='failed',reason=$2,updated_at=clock_timestamp()
 WHERE id=$1 AND state='held' AND phase IN ('recorded','failed') RETURNING id`, row.ID, reason).Scan(&id)
	if err != nil {
		return err
	}
	return teamEvent(ctx, tx, id, "failed", reason, actor)
}

// ReconcileTeamHold uses the caller's already-authorized transaction. The
// boolean distinguishes an audited refusal from an error requiring rollback.
func (r *apiKeyRepository) ReconcileTeamHold(ctx context.Context, tx *sql.Tx, team, actor int64, id string) (bool, error) {
	var allowed bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND role='admin' AND status='active' AND deleted_at IS NULL)`, actor).Scan(&allowed); err != nil {
		return false, err
	}
	if !allowed {
		return false, sourcesteams.ErrForbidden
	}
	row, err := lockTeamHold(ctx, tx, team, id)
	if err != nil {
		return false, err
	}
	if row.state == "released" || row.state == "settled" {
		return true, nil
	}
	switch row.phase {
	case "reserved", "rejected":
		if len(row.evidence) > 0 {
			return false, sourcesteams.ErrBusy
		}
		return true, unfreezeTeamHold(ctx, tx, row.TeamHold, "released", actor)
	case "recorded", "failed":
		if _, err = tx.ExecContext(ctx, "SAVEPOINT team_capture"); err != nil {
			return false, err
		}
		if _, err = (&usageBillingRepository{}).captureReceipt(ctx, tx, row, actor); err != nil {
			if _, rollbackErr := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT team_capture"); rollbackErr != nil {
				return false, rollbackErr
			}
			return false, noteTeamFailure(ctx, tx, row, err, actor)
		}
		return true, nil
	default:
		return false, teamEvent(ctx, tx, row.ID, row.phase, "reconciliation_denied", actor)
	}
}
