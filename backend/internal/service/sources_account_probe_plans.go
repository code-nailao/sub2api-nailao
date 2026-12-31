package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
)

const probePlanColumns = `bank_id,model,enabled,interval_minutes,revision,next_run_at,paused_reason,
guard_enabled,isolated,wrong_streak,correct_streak,streak_bank_revision,streak_model,
COALESCE(NULLIF(bank_ids,'{}'), ARRAY[bank_id]),isolated_at`

const probeRunColumns = `id,account_id,bank_id,model,actual_model,format,status,source,started_at,
first_token_ms,duration_ms,error_code,bank_name,bank_version,bank_revision,category,question,output,reviewed_at,guard_action,
COALESCE(NULLIF(bank_ids,'{}'), ARRAY[bank_id]),
(SELECT json_build_object('input_tokens',m.input_tokens,'output_tokens',m.output_tokens,
    'total_tokens',m.total_tokens,'cache_read_tokens',m.cache_read_tokens,
    'cache_write_tokens',m.cache_write_tokens)
 FROM sources_account_probe_usage m
 WHERE m.run_id=sources_account_probe_runs.id AND m.account_id=sources_account_probe_runs.account_id
   AND m.started_at=sources_account_probe_runs.started_at)`

type probeReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readProbePlan(ctx context.Context, r probeReader, id int64, lock bool) (*ProbePlan, error) {
	query := "SELECT " + probePlanColumns + " FROM sources_account_probe_plans WHERE account_id=$1"
	if lock {
		query += " FOR UPDATE"
	}
	var p ProbePlan
	err := r.QueryRowContext(ctx, query, id).Scan(&p.BankID, &p.Model, &p.Enabled, &p.IntervalMinutes, &p.Revision,
		&p.NextRunAt, &p.PausedReason, &p.GuardEnabled, &p.Isolated, &p.WrongStreak, &p.CorrectStreak, &p.streakBankRevision, &p.streakModel,
		pq.Array(&p.BankIDs), &p.IsolatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func scanProbeRun(row interface{ Scan(...any) error }) (*ProbeRun, error) {
	var r ProbeRun
	var raw, metering []byte
	err := row.Scan(&r.ID, &r.AccountID, &r.BankID, &r.Model, &r.ActualModel, &r.Format, &r.Status, &r.Source, &r.StartedAt,
		&r.FirstTokenMS, &r.DurationMS, &r.ErrorCode, &r.BankName, &r.BankVersion, &r.BankRevision, &r.Category, &raw,
		&r.Output, &r.ReviewedAt, &r.GuardAction, pq.Array(&r.BankIDs), &metering)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &r.Question); err != nil {
		return nil, err
	}
	if len(metering) > 0 {
		var usage ProbeUsage
		if json.Unmarshal(metering, &usage) == nil && usage.valid() {
			r.Usage = &usage
		}
	}
	r.DrawNo = r.ID
	return &r, nil
}

func (s *AccountQualityService) Details(ctx context.Context, id int64) (*ProbeDetails, error) {
	a, err := s.account(ctx, id)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	plan, err := readProbePlan(ctx, tx, id, false)
	if err != nil {
		return nil, err
	}
	out := &ProbeDetails{Plan: plan, Models: accountProbeModels(a), History: make([]ProbeRun, 0)}
	if plan == nil {
		out.Defaults, err = readProbeDefaults(ctx, tx)
		if err != nil {
			return nil, err
		}
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+probeRunColumns+` FROM sources_account_probe_runs
        WHERE account_id=$1 ORDER BY id DESC LIMIT $2`, id, accountProbeHistorySize)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		run, err := scanProbeRun(rows)
		if err != nil {
			return nil, err
		}
		if plan != nil && plan.Isolated && plan.IsolatedAt == nil && run.GuardAction == "isolated" {
			// A single-bank hold may predate the dedicated timestamp.
			plan.IsolatedAt = &run.StartedAt
		}
		out.History = append(out.History, *run)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

// All writers for one account take a transaction-scoped lock before reading
// its plan or claiming a draw. Never hold a lock across an upstream call.
func beginProbeTx(ctx context.Context, db *sql.DB, id int64) (*sql.Tx, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	var ok bool
	err = tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock_shared(hashtextextended('sources:quality:bulk',0))
		AND pg_try_advisory_xact_lock(hashtextextended('sources:quality:'||$1::text,0))`, id).Scan(&ok)
	if err != nil || !ok {
		_ = tx.Rollback()
		if err != nil {
			return nil, err
		}
		return nil, errProbeInProgress
	}
	return tx, nil
}

func pendingProbe(ctx context.Context, tx *sql.Tx, id int64) error {
	var status string
	err := tx.QueryRowContext(ctx, `SELECT status FROM sources_account_probe_runs
        WHERE account_id=$1 AND (status='running' OR (status='unknown' AND reviewed_at IS NULL))`, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if status == "unknown" {
		return errProbeUnresolved
	}
	return errProbeInProgress
}

// Recheck the durable scheduling flag after the repository read, before
// taking plan locks. An administrative stop takes the account row first too.
// Skip a concurrent edit rather than waiting with the probe transaction open.
func lockScheduledProbeAccount(ctx context.Context, tx *sql.Tx, id int64) error {
	var eligible bool
	err := tx.QueryRowContext(ctx, `SELECT schedulable AND status='active'
		FROM accounts WHERE id=$1 AND platform='openai' AND deleted_at IS NULL
		FOR SHARE SKIP LOCKED`, id).Scan(&eligible)
	if errors.Is(err, sql.ErrNoRows) {
		return errProbeConflict
	}
	if err != nil {
		return err
	}
	if !eligible {
		return errProbeAccount
	}
	return nil
}

func (s *AccountQualityService) SavePlan(ctx context.Context, id int64, p ProbePlan, confirmCost bool) (*ProbePlan, error) {
	p.Model = strings.TrimSpace(p.Model)
	pool, err := normalizeProbePool(p.BankID, p.BankIDs)
	if err != nil {
		return nil, err
	}
	p.BankID, p.BankIDs = pool[0], pool
	if p.Revision < 0 || p.IntervalMinutes < 3 || p.IntervalMinutes > 1440 ||
		!probeTextModel(p.Model) || (p.Enabled && !confirmCost) || (p.GuardEnabled && !p.Enabled) {
		return nil, errProbeInvalid
	}
	a, err := s.account(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.Enabled {
		if !a.IsSchedulable() || a.IsSyntheticUITest() || (!a.IsOpenAIOAuthLike() && !a.IsOpenAIApiKey()) {
			return nil, errProbeAccount
		}
		if !probeModelAvailable(a, p.Model) {
			return nil, errProbeModel
		}
	}
	tx, err := beginProbeTx(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// Disabling the guard must not implicitly acknowledge an unknown charge.
	if err = pendingProbe(ctx, tx, id); err != nil {
		return nil, err
	}
	if p.Enabled {
		if err = lockScheduledProbeAccount(ctx, tx, id); err != nil {
			return nil, err
		}
	}
	// Lock bank before plan, in the same order as library edits and claims.
	if _, err = probeBankVersions(ctx, tx, pool); err != nil {
		return nil, err
	}
	current, err := readProbePlan(ctx, tx, id, true)
	if err != nil {
		return nil, err
	}
	if (current == nil && p.Revision != 0) || (current != nil && p.Revision != current.Revision) {
		return nil, errProbeConflict
	}
	// The group policy is never a silent stop. An existing active plan
	// can still be managed and explicitly disabled. Re-enrollment and new
	// schedules, including a stale open dialog, must respect the current policy.
	if p.Enabled && (current == nil || !current.Enabled) {
		if err = checkProbeEnrollment(ctx, tx, id); err != nil {
			return nil, err
		}
	}
	if !p.Enabled {
		// A dormant draft may be disabled after a mapping has been removed.
		// The guard is never a way to turn a manual scheduling flag back on.
		p.GuardEnabled = false
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO sources_account_probe_plans AS p
        (account_id,bank_id,model,enabled,interval_minutes,guard_enabled,bank_ids,next_run_at)
        VALUES($1,$2,$3,$4,$5,$6,$7,CASE WHEN $4 THEN now()+$5::int*interval '1 minute' END)
        ON CONFLICT(account_id) DO UPDATE SET
        bank_id=EXCLUDED.bank_id,bank_ids=EXCLUDED.bank_ids,model=EXCLUDED.model,enabled=EXCLUDED.enabled,interval_minutes=EXCLUDED.interval_minutes,
        revision=p.revision+1,next_run_at=EXCLUDED.next_run_at,paused_reason='',guard_enabled=EXCLUDED.guard_enabled,
        isolated=$8,isolated_at=CASE WHEN $8 THEN p.isolated_at END,
        wrong_streak=0,correct_streak=0,streak_model='',streak_bank_revision=0`,
		id, p.BankID, p.Model, p.Enabled, p.IntervalMinutes, p.GuardEnabled, pq.Array(pool),
		current != nil && current.Isolated && p.GuardEnabled && current.Model == p.Model && slices.Equal(current.BankIDs, pool))
	if err != nil {
		return nil, err
	}
	saved, err := readProbePlan(ctx, tx, id, false)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	s.invalidateRouting()
	return saved, nil
}

func (s *AccountQualityService) invalidateRouting() {
	if s.invalidate != nil {
		s.invalidate()
	}
}

// Only blocking unknowns require a new opt-in after review.
func (s *AccountQualityService) Acknowledge(ctx context.Context, id, runID int64) error {
	if _, err := s.account(ctx, id); err != nil {
		return err
	}
	tx, err := beginProbeTx(ctx, s.db, id)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var status string
	err = tx.QueryRowContext(ctx, `UPDATE sources_account_probe_runs SET reviewed_at=now()
         WHERE id=$1 AND account_id=$2 AND reviewed_at IS NULL
           AND (status='unknown' OR (status='error' AND error_code='timeout'))
         RETURNING status`, runID, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return errProbeConflict
	}
	if err != nil {
		return err
	}
	// A newer unknown may have paused this plan since the timeout.
	if status == "error" {
		return tx.Commit()
	}
	_, err = tx.ExecContext(ctx, `UPDATE sources_account_probe_plans SET paused_reason='',revision=revision+1,
        enabled=false,next_run_at=NULL,guard_enabled=isolated,wrong_streak=0,correct_streak=0
        WHERE account_id=$1 AND paused_reason='unknown_result'`, id)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.invalidateRouting()
	return nil
}

// Return the minimum scheduling information necessary for batch execution.
type dueQualityProbe struct {
	scanAt    *time.Time // Fixed across pages, so a short deferral cannot re-enter this tick.
	AccountID int64
	BankID    int64
	BankIDs   []int64
	Model     string
	Revision  int64
	Next      time.Time
}

// StopAccountProbePlans disables scheduled probes within the scheduling transaction.
// Called after the account write, while its row is still locked. A plan
// revision fences a previously selected due job and a late guard decision.
// A routing hold must survive the stop. Never touch outstanding receipts,
// history, manual drafts or the separate upstream billing probe.
func StopAccountProbePlans(ctx context.Context, exec interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, ids []int64) error {
	_, err := exec.ExecContext(ctx, `UPDATE sources_account_probe_plans p
		SET enabled=false, next_run_at=NULL, revision=p.revision+1, guard_enabled=p.isolated,
			paused_reason=CASE WHEN p.isolated THEN 'account_unavailable' ELSE '' END,
			wrong_streak=0, correct_streak=0, streak_model='', streak_bank_revision=0
		FROM accounts a
		WHERE a.id=p.account_id AND a.id=ANY($1) AND a.deleted_at IS NULL
			AND a.platform=$2 AND NOT a.schedulable AND p.enabled AND p.paused_reason=''`,
		pq.Array(ids), PlatformOpenAI)
	return err
}
