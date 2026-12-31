package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.DeepSeekUsageJournal = (*usageBillingRepository)(nil)
var _ service.DeepSeekUsageRecoverySource = (*usageBillingRepository)(nil)

func (r *usageBillingRepository) BeginDeepSeekUsage(ctx context.Context, requestID string, keyID, userID, accountID int64, deadline time.Time) error {
	if !strings.HasPrefix(requestID, "deepseek-tools:") || keyID <= 0 || userID <= 0 || accountID <= 0 {
		return service.ErrUsageBillingRequestConflict
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO deepseek_usage_journal (request_id, api_key_id, user_id, account_id, deadline) VALUES ($1,$2,$3,$4,$5)`, requestID, keyID, userID, accountID, deadline)
	return err
}

// Keep request ownership private to the journal. The recovery worker has no
// HTTP context, and the ordinary command intentionally omits these fields.
type deepSeekJournalCommand struct {
	*service.UsageBillingCommand
	SpendMarker    string `json:"personal_marker,omitempty"`
	DispatchSeq    int64  `json:"personal_dispatch_seq,omitempty"`
	DispatchDigest string `json:"personal_dispatch_digest,omitempty"`
}

func matchesDeepSeekUsage(cmd *service.UsageBillingCommand, usage *service.UsageLog) bool {
	return cmd.RequestID == usage.RequestID && cmd.APIKeyID == usage.APIKeyID &&
		cmd.UserID == usage.UserID && cmd.AccountID == usage.AccountID &&
		strings.TrimSpace(cmd.RequestFingerprint) != "" && strings.TrimSpace(cmd.DeepSeekToolFingerprint) != ""
}

// A hosted turn may finish without calling a tool. Neither a price nor a
// successful HTTP header alone proves that any work completed.
func meteredDeepSeekUsage(cmd *service.UsageBillingCommand, usage *service.UsageLog) bool {
	if cmd.InputTokens != usage.InputTokens || cmd.OutputTokens != usage.OutputTokens ||
		cmd.CacheReadTokens != usage.CacheReadTokens || cmd.CacheCreationTokens != usage.CacheCreationTokens ||
		cmd.BalanceCost+cmd.SubscriptionCost != service.QuantizeUsageBillingAmount(usage.ActualCost) {
		return false
	}
	snapshot := usage.BillingSnapshot
	if snapshot == nil || snapshot.ChargeKind != "deepseek_tools" || snapshot.DeepSeekTools == nil {
		return false
	}
	u := snapshot.DeepSeekTools
	units := u.SearchCount > 0 || u.FetchCount > 0 || u.OCRPages > 0 || u.ASRSeconds > 0 || u.TTSCharacters > 0
	if u.Standalone {
		return units && u.Cost() == usage.ActualCost
	}
	return units || cmd.InputTokens > 0 || cmd.OutputTokens > 0 || cmd.CacheReadTokens > 0 || cmd.CacheCreationTokens > 0
}

// Bind the exact attempt to the original fingerprint. Recomputing the billing
// fingerprint from rounded journal amounts would break historical retries.
func (c deepSeekJournalCommand) dispatchDigest(u *service.DeepSeekToolUsage) (string, error) {
	data, err := json.Marshal([]any{c.SpendMarker, c.DispatchSeq, c.UserID, c.APIKeyID, c.AccountID,
		c.RequestID, c.RequestFingerprint, c.DeepSeekToolFingerprint, c.BalanceCost, c.SubscriptionCost,
		c.InputTokens, c.OutputTokens, c.CacheReadTokens, c.CacheCreationTokens,
		u.Standalone, u.SearchCount, u.FetchCount, u.OCRPages, u.ASRSeconds, u.TTSCharacters})
	if err != nil {
		return "", err
	}
	return service.HashUsageRequestPayload(data), nil
}

func (c *deepSeekJournalCommand) bindDispatch(ctx context.Context, tx *sql.Tx, u *service.DeepSeekToolUsage, marker string, seq int64) error {
	if !u.Standalone {
		// A failed continuation still bills prior confirmed work. Only the
		// protocol owner can acknowledge completion of this particular turn.
		var completed bool
		if err := tx.QueryRowContext(ctx, `SELECT outcome='next' FROM sources_personal_dispatches
			WHERE user_id=$1 AND request_id=$2 AND seq=$3`, c.UserID, marker, seq).Scan(&completed); err != nil {
			return err
		}
		if !completed {
			return nil
		}
	}
	c.SpendMarker, c.DispatchSeq = marker, seq
	var err error
	c.DispatchDigest, err = c.dispatchDigest(u)
	return err
}

func (c deepSeekJournalCommand) linkDispatch(ctx context.Context, tx *sql.Tx, state string, usage *service.UsageLog) error {
	if c.SpendMarker == "" && c.DispatchSeq == 0 && c.DispatchDigest == "" {
		// Legacy and intermediate checkpoints carry no ownership. Never
		// borrow the settling caller's current (possibly later) dispatch.
		return nil
	}
	if state != "ready" || c.SpendMarker == "" || c.DispatchSeq <= 0 || !meteredDeepSeekUsage(c.UsageBillingCommand, usage) {
		return service.ErrUsageBillingRequestConflict
	}
	u := usage.BillingSnapshot.DeepSeekTools
	if c.DispatchDigest == "" {
		// Earlier journals only stored a marker for zero-cost tokenless tools.
		if usage.ActualCost != 0 || u.Cost() != 0 || c.InputTokens != 0 || c.OutputTokens != 0 || c.CacheReadTokens != 0 || c.CacheCreationTokens != 0 {
			return service.ErrUsageBillingRequestConflict
		}
	} else if digest, err := c.dispatchDigest(u); err != nil || digest != c.DispatchDigest {
		return service.ErrUsageBillingRequestConflict
	}
	cmd := *c.UsageBillingCommand
	cmd.PersonalSpendID, cmd.PersonalDispatchSeq = c.SpendMarker, c.DispatchSeq
	return linkPersonalCharge(ctx, tx, &cmd, c.SpendMarker, u)
}

func (r *usageBillingRepository) SaveDeepSeekUsage(ctx context.Context, checkpoint *service.DeepSeekUsageCheckpoint) error {
	if checkpoint == nil || checkpoint.Command == nil || checkpoint.Usage == nil || checkpoint.Revision <= 0 {
		return service.ErrUsageBillingRequestConflict
	}
	cmd, usage := checkpoint.Command, checkpoint.Usage
	cmd.Normalize()
	if !matchesDeepSeekUsage(cmd, usage) {
		return service.ErrUsageBillingRequestConflict
	}
	// Pin the sequence before waiting on the journal lock. A later turn on
	// the same admission must never inherit this operation's receipt.
	var marker string
	var seq int64
	if checkpoint.Ready && service.HasPersonalSpend(ctx) && meteredDeepSeekUsage(cmd, usage) {
		marker, seq = service.PersonalSpendID(ctx, cmd.UserID), service.PersonalDispatchSequence(ctx)
		if marker == "" || seq <= 0 {
			return service.ErrUsageBillingRequestConflict
		}
	}
	row, err := json.Marshal(usage)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var state, fingerprint string
	var revision int
	err = tx.QueryRowContext(ctx, `SELECT state, revision, COALESCE(command->>'RequestFingerprint','') FROM deepseek_usage_journal WHERE request_id=$1 AND api_key_id=$2 AND user_id=$3 AND account_id=$4 FOR UPDATE`, cmd.RequestID, cmd.APIKeyID, cmd.UserID, cmd.AccountID).Scan(&state, &revision, &fingerprint)
	if err != nil {
		return err
	}
	if state != "pending" || checkpoint.Revision <= revision {
		if fingerprint == cmd.RequestFingerprint {
			return nil
		}
		return service.ErrUsageBillingRequestConflict
	}
	stored := deepSeekJournalCommand{UsageBillingCommand: cmd}
	if checkpoint.Ready {
		state = "ready"
		if marker != "" {
			if err := stored.bindDispatch(ctx, tx, usage.BillingSnapshot.DeepSeekTools, marker, seq); err != nil {
				return err
			}
		}
	}
	command, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE deepseek_usage_journal SET command=$3, usage_log=$4, revision=$5, state=$6, updated_at=NOW() WHERE request_id=$1 AND api_key_id=$2`, cmd.RequestID, cmd.APIKeyID, command, row, checkpoint.Revision, state)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// The ordinary ledger claim, all financial effects, the one customer usage row,
// and the journal transition commit together. An ambiguous commit is safe to
// retry; model/tool operations are never part of recovery.
func (r *usageBillingRepository) SettleDeepSeekUsage(ctx context.Context, requestID string, keyID int64) (*service.DeepSeekUsageSettlement, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var state string
	var due, tracked, held bool
	var revision int
	var command, row []byte
	var userID, accountID int64
	err = tx.QueryRowContext(ctx, `SELECT j.state, j.deadline <= NOW(), j.revision, j.command, j.usage_log, j.user_id, j.account_id,
		r.event_id IS NOT NULL, COALESCE(r.revision=j.revision AND r.retry_at IS NULL AND NOT r.recheck_requested, FALSE)
		FROM deepseek_usage_journal j LEFT JOIN sources_deepseek_usage_review r ON r.event_id=`+deepSeekReviewEvent+`
		WHERE j.request_id=$1 AND j.api_key_id=$2 FOR UPDATE OF j`, requestID, keyID).
		Scan(&state, &due, &revision, &command, &row, &userID, &accountID, &tracked, &held)
	if err != nil {
		return nil, err
	}
	if state == "pending" && !due {
		return nil, nil
	}
	// An old listing cannot authorize a charge after a review hold. A
	// transient scan delay never blocks a live caller's normal settlement.
	if state != "settled" && held {
		return nil, service.ErrUsageBillingRequestConflict
	}
	out := &service.DeepSeekUsageSettlement{Result: &service.UsageBillingApplyResult{}}
	alreadySettled := func() (*service.DeepSeekUsageSettlement, error) {
		// Only a validated terminal record may retire stale scheduling state.
		if tracked {
			if err := finishDeepSeekReview(ctx, tx, requestID, keyID, revision, true); err != nil {
				return nil, err
			}
			if err := tx.Commit(); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	if command == nil || row == nil {
		// A listing is only a hint. Recheck both SQL NULLs and the original
		// revision under the same row lock used by SaveDeepSeekUsage.
		if command != nil || row != nil || revision != 0 || !due {
			return nil, deepSeekReviewError{"incomplete_checkpoint", service.ErrUsageBillingRequestConflict}
		}
		if state == "settled" {
			return alreadySettled()
		}
		if state != "pending" {
			return nil, deepSeekReviewError{"incomplete_checkpoint", service.ErrUsageBillingRequestConflict}
		}
	} else {
		out.Command, out.Usage = &service.UsageBillingCommand{}, &service.UsageLog{}
		stored := deepSeekJournalCommand{UsageBillingCommand: out.Command}
		if err = json.Unmarshal(command, &stored); err != nil {
			return nil, deepSeekReviewError{"invalid_checkpoint", err}
		}
		if err = json.Unmarshal(row, out.Usage); err != nil {
			return nil, deepSeekReviewError{"invalid_checkpoint", err}
		}
		if out.Command.RequestID != requestID || out.Command.APIKeyID != keyID || out.Command.UserID != userID ||
			out.Command.AccountID != accountID || !matchesDeepSeekUsage(out.Command, out.Usage) {
			return nil, deepSeekReviewError{"identity_conflict", service.ErrUsageBillingRequestConflict}
		}
		if state == "settled" {
			return alreadySettled()
		}
		out.Command.RestoreUsageEvidence(out.Usage)
		applied, err := r.claimUsageBillingKey(ctx, tx, out.Command)
		if err != nil {
			if errors.Is(err, service.ErrUsageBillingRequestConflict) {
				return nil, deepSeekReviewError{"dedup_conflict", err}
			}
			return nil, err
		}
		out.Result.Applied = applied
		if applied {
			if err = r.applyUsageBillingEffects(ctx, tx, out.Command, out.Result); err != nil {
				return nil, err
			}
			if err = stored.linkDispatch(ctx, tx, state, out.Usage); err != nil {
				if errors.Is(err, service.ErrUsageBillingRequestConflict) {
					return nil, deepSeekReviewError{"dispatch_conflict", err}
				}
				return nil, err
			}
		}
		if err = execUsageLogInsertNoResult(ctx, tx, prepareUsageLogInsert(out.Usage)); err != nil {
			return nil, err
		}
	}
	if err = finishDeepSeekReview(ctx, tx, requestID, keyID, revision, false); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE deepseek_usage_journal SET state='settled', updated_at=NOW() WHERE request_id=$1 AND api_key_id=$2`, requestID, keyID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// Ready rows are due on save. Intermediate checkpoints become due at the
// request deadline, even if no final checkpoint was written. Damaged rows
// must go through the normal evidence checks, never placeholder cleanup.
func (r *usageBillingRepository) ListDeepSeekUsageRecoveryPage(ctx context.Context, q service.DeepSeekUsageRecoveryQuery) ([]service.DeepSeekUsageCursor, error) {
	if q.Limit <= 0 || q.Limit > 512 {
		return nil, service.ErrUsageBillingRequestConflict
	}
	query, args := deepSeekUsageRecoveryPageSQL(q)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []service.DeepSeekUsageCursor
	for rows.Next() {
		var item service.DeepSeekUsageCursor
		if err = rows.Scan(&item.RequestID, &item.APIKeyID, &item.Revision, &item.DueAt, &item.Through); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func deepSeekUsageRecoveryPageSQL(q service.DeepSeekUsageRecoveryQuery) (string, []any) {
	kind := "checkpoint"
	if q.Placeholders {
		kind = "placeholder"
	}
	// PostgreSQL LEAST ignores NULL, so the first page sets the cutoff and
	// no continuation can include a deadline beyond the database clock.
	//
	// Keep review eligibility local to each candidate so the ordered scan
	// can stop at a full page instead of sorting a bulk anti-join. Compute
	// the digest once. The two key bounds share the statement snapshot:
	// an empty table or an out-of-range key cannot have a matching hold.
	query := `SELECT request_id, api_key_id, revision, due_at, LEAST($3::timestamptz, NOW())
		FROM (
			SELECT request_id, api_key_id, revision,
				CASE WHEN state='ready' THEN updated_at ELSE deadline END AS due_at,
				CASE WHEN state='pending' AND revision=0 AND command IS NULL AND usage_log IS NULL
					THEN 'placeholder' ELSE 'checkpoint' END AS kind
			FROM deepseek_usage_journal WHERE state <> 'settled'
		) AS j
		CROSS JOIN LATERAL (SELECT ` + deepSeekReviewEvent + ` AS id LIMIT 1) AS event
		CROSS JOIN LATERAL (
			SELECT 1 WHERE CASE WHEN event.id BETWEEN
				(SELECT event_id FROM sources_deepseek_usage_review ORDER BY event_id LIMIT 1)
				AND (SELECT event_id FROM sources_deepseek_usage_review ORDER BY event_id DESC LIMIT 1)
			THEN NOT EXISTS (
				SELECT 1 FROM sources_deepseek_usage_review r
				WHERE r.event_id=event.id AND r.revision=j.revision
				  AND NOT r.recheck_requested AND (r.retry_at IS NULL OR r.retry_at>NOW())
			) ELSE TRUE END
			LIMIT 1
		) AS eligible
		WHERE kind=$1 AND due_at <= LEAST($3::timestamptz, NOW())`
	args := []any{kind, q.Limit, nil}
	if after := q.After; after != nil {
		query += ` AND (due_at, request_id, api_key_id) > ($4, $5, $6)`
		args[2] = after.Through
		args = append(args, after.DueAt, after.RequestID, after.APIKeyID)
	}
	return query + ` ORDER BY due_at, request_id, api_key_id LIMIT $2`, args
}

func (r *usageBillingRepository) ListPendingDeepSeekUsage(ctx context.Context, limit int) ([]service.DeepSeekUsageIdentity, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT request_id, api_key_id FROM deepseek_usage_journal WHERE state='ready' OR (state='pending' AND deadline<=NOW()) ORDER BY updated_at, request_id LIMIT $1`, min(max(limit, 1), 100))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []service.DeepSeekUsageIdentity
	for rows.Next() {
		var id service.DeepSeekUsageIdentity
		if err = rows.Scan(&id.RequestID, &id.APIKeyID); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Assert the standard SQL transaction provides the shared usage insertion seam.
var _ sqlExecutor = (*sql.Tx)(nil)
