package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
)

type probeClaim struct {
	account      *Account
	run          *ProbeRun
	planRevision int64
	versions     []int64
}

type ProbeRunInput struct {
	BankID      int64   `json:"bank_id"`
	BankIDs     []int64 `json:"bank_ids"`
	Model       string  `json:"model"`
	Key         string  `json:"request_key"`
	ConfirmCost bool    `json:"confirm_cost"`
}

func (s *AccountQualityService) Run(ctx context.Context, id int64, in ProbeRunInput) (*ProbeRun, error) {
	if !in.ConfirmCost || !probeRequestKey.MatchString(in.Key) {
		return nil, errProbeInvalid
	}
	return s.execute(ctx, id, in, nil)
}

func (s *AccountQualityService) execute(ctx context.Context, id int64, in ProbeRunInput, due *dueQualityProbe) (*ProbeRun, error) {
	model := strings.TrimSpace(in.Model)
	pool, err := normalizeProbePool(in.BankID, in.BankIDs)
	if err != nil || id <= 0 || !probeTextModel(model) {
		return nil, errProbeInvalid
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return nil, errProbeCapacity
	}
	a, err := s.account(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.IsSyntheticUITest() || !a.IsActive() || (!a.IsOpenAIOAuthLike() && !a.IsOpenAIApiKey()) {
		return nil, errProbeAccount
	}
	if !probeModelAvailable(a, model) {
		return nil, errProbeModel
	}
	claim, err := s.claim(ctx, a, pool, model, in.Key, due)
	if err != nil {
		return nil, err
	}
	if claim.account == nil {
		return claim.run, nil
	} // Existing receipt or a deferred schedule, neither needs a send.
	res := s.observe(ctx, claim.account, model, claim.run.Question.Prompt)
	// A closing browser must not turn an already paid-for result into a
	// second submission. Only persist the result, never restart the request.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return s.finish(saveCtx, claim, res)
}

// Read under lockScheduledProbeAccount's row lock. The earlier repository
// snapshot may predate a renewal, a newly exhausted quota or a cleared hold.
// Leave temporary fields off the hard eligibility check and use the same
// database clock as the due scan for the latest of the three deadlines.
func scheduledProbeResume(ctx context.Context, tx *sql.Tx, a *Account, model string) (*time.Time, error) {
	current := *a
	current.Extra = nil
	current.Schedulable = true // Confirmed by the locked row, even if the earlier snapshot was stale.
	current.RateLimitResetAt, current.OverloadUntil, current.TempUnschedulableUntil = nil, nil, nil
	var extra []byte
	var until *time.Time
	var now time.Time
	err := tx.QueryRowContext(ctx, `SELECT type,extra,expires_at,auto_pause_on_expired,updated_at,
        GREATEST(rate_limit_reset_at,overload_until,temp_unschedulable_until),now()
        FROM accounts WHERE id=$1`, a.ID).Scan(&current.Type, &extra, &current.ExpiresAt, &current.AutoPauseOnExpired, &current.UpdatedAt, &until, &now)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(extra, &current.Extra); err != nil {
		return nil, err
	}
	if current.Type != a.Type {
		return nil, errProbeConflict
	}
	if current.IsSyntheticUITest() || !current.IsSchedulable() {
		return nil, errProbeAccount
	}
	if !probeModelAvailable(&current, model) {
		return nil, errProbeModel
	}
	if until != nil && until.After(now) {
		return until, nil
	}
	// Do not dispatch using credentials or a proxy superseded since hydration.
	if !a.UpdatedAt.IsZero() && !current.UpdatedAt.Equal(a.UpdatedAt) {
		return nil, errProbeConflict
	}
	return nil, nil
}

func (s *AccountQualityService) claim(ctx context.Context, a *Account, pool []int64, model, key string, due *dueQualityProbe) (*probeClaim, error) {
	tx, err := beginProbeTx(ctx, s.db, a.ID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	prior, err := scanProbeRun(tx.QueryRowContext(ctx, "SELECT "+probeRunColumns+
		" FROM sources_account_probe_runs WHERE account_id=$1 AND request_key=$2", a.ID, key))
	if err == nil {
		if !slices.Equal(prior.BankIDs, pool) || prior.Model != model {
			return nil, errProbeConflict
		}
		return &probeClaim{run: prior}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if due == nil {
		// Manual operation keys remain spent after the large history row expires.
		var retired bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sources_account_probe_receipts
            WHERE account_id=$1 AND request_key=$2)`, a.ID, key).Scan(&retired); err != nil {
			return nil, err
		}
		if retired {
			return nil, errProbeConflict
		}
	}
	if err = pendingProbe(ctx, tx, a.ID); err != nil {
		return nil, err
	}
	var resume *time.Time
	if due != nil {
		if err = lockScheduledProbeAccount(ctx, tx, a.ID); err != nil {
			return nil, err
		}
		resume, err = scheduledProbeResume(ctx, tx, a, model)
		if err != nil {
			return nil, err
		}
	}
	versions, err := probeBankVersions(ctx, tx, pool)
	if err != nil {
		return nil, err
	}
	bankID, err := nextProbeBank(ctx, tx, a.ID, model, pool)
	if err != nil {
		return nil, err
	}
	b, err := scanProbeBank(tx.QueryRowContext(ctx, "SELECT "+probeBankColumns+
		" FROM sources_probe_banks WHERE id=$1", bankID))
	if err != nil {
		return nil, err
	}
	if err = validateProbeBank(b); err != nil {
		return nil, err
	}
	plan, err := readProbePlan(ctx, tx, a.ID, true)
	if err != nil {
		return nil, err
	}
	// A hidden, unscheduled account cannot incur a new probe via a stale
	// dialog. Existing receipts have already returned above, without a send.
	if due == nil && (plan == nil || !plan.Enabled) {
		if err = checkProbeEnrollment(ctx, tx, a.ID); err != nil {
			return nil, err
		}
	}
	source := "manual"
	if due != nil {
		if plan == nil || !plan.Enabled || plan.NextRunAt == nil || !plan.NextRunAt.Equal(due.Next) ||
			plan.Revision != due.Revision || plan.Model != model || !slices.Equal(plan.BankIDs, pool) {
			return nil, errProbeConflict
		}
		result, err := tx.ExecContext(ctx, `UPDATE sources_account_probe_plans SET
            next_run_at=COALESCE($2::timestamptz,date_trunc('minute',now())+interval_minutes*interval '1 minute')
            WHERE account_id=$1 AND enabled AND next_run_at<=now()`, a.ID, resume)
		if err != nil {
			return nil, err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return nil, err
		}
		if changed != 1 {
			return nil, errProbeConflict
		}
		if resume != nil {
			// No run, receipt, draw number or interval charge for a skipped slot.
			return &probeClaim{}, tx.Commit()
		}
		source = "scheduled"
	}
	// Do not ask the same question twice in a row if there is a choice.
	var previous string
	if len(b.Questions) > 1 {
		err = tx.QueryRowContext(ctx, `SELECT question->>'code' FROM sources_account_probe_runs
            WHERE account_id=$1 AND bank_id=$2 AND bank_revision=$3 ORDER BY id DESC LIMIT 1`,
			a.ID, b.ID, b.Revision).Scan(&previous)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	choices := make([]int, 0, len(b.Questions))
	for i, q := range b.Questions {
		if q.Code != previous {
			choices = append(choices, i)
		}
	}
	pick, err := rand.Int(rand.Reader, big.NewInt(int64(len(choices))))
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(b.Questions[choices[pick.Int64()]])
	if err != nil {
		return nil, err
	}
	run, err := scanProbeRun(tx.QueryRowContext(ctx, `INSERT INTO sources_account_probe_runs
        (account_id,request_key,bank_id,bank_name,bank_version,bank_revision,category,model,source,question,bank_ids,status)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,'running') RETURNING `+probeRunColumns,
		a.ID, key, b.ID, b.Name, b.Version, b.Revision, b.Category, model, source, string(raw), pq.Array(pool)))
	if err != nil {
		return nil, err
	}
	claim := &probeClaim{account: a, run: run, versions: versions}
	if plan != nil {
		claim.planRevision = plan.Revision
	}
	if !a.Schedulable && s.operations != nil && s.operations() != nil {
		if err = StampAutomationProbeClaim(ctx, tx, a, claim.run.ID, claim.planRevision); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return claim, nil
}

func gradeProbe(r *ProbeRun, obs AccountProbeObservation) {
	r.Usage = nil
	r.ActualModel = obs.Model
	r.Format = obs.Format
	r.FirstTokenMS = obs.FirstTokenMS
	r.DurationMS = &obs.DurationMS
	r.ErrorCode = obs.ErrorCode
	if obs.detail != "" {
		r.ErrorCode = obs.detail
	}
	r.Status = "error"
	// An explicit HTTP or protocol failure is a completed diagnostic, not
	// evidence of a wrong answer. Never retry it; the next due draw is a
	// separate request. Timeout ends this draw even if charges remain uncertain.
	switch r.ErrorCode {
	case "canceled", "transport_error", "incomplete", "interrupted":
		r.Status = "unknown"
	case "":
		r.Output = trimProbeAnswer(obs.Output)
		switch {
		case r.Output == "":
			r.ErrorCode = "empty_output"
		case r.Output == trimProbeAnswer(r.Question.Answer):
			r.Status = "passed"
		default:
			r.Status = "incorrect"
		}
		if r.Output != "" && obs.Usage != nil && obs.Usage.valid() {
			r.Usage = obs.Usage
		}
	}
}

func isProbeTimeoutFailure(r *ProbeRun) bool {
	return r.Status == "error" && (r.ErrorCode == "timeout" || r.ErrorCode == "upstream_408" || r.ErrorCode == "upstream_504")
}

// Only tests matching this exact plan can change the soft routing hold.
// The legacy wrong_streak column counts consecutive failures. A timeout
// counts for routing, but never supplies an answer or changes the grade.
func updateProbeGuard(p *ProbePlan, r *ProbeRun) {
	// Any member edit resets the entire pool in SaveBank. Different banks
	// within a stable rotation need not have the same revision number.
	if (len(p.BankIDs) <= 1 && p.streakBankRevision != r.BankRevision) || p.streakModel != r.ActualModel {
		p.WrongStreak, p.CorrectStreak = 0, 0
	}
	p.streakBankRevision, p.streakModel = r.BankRevision, r.ActualModel
	switch {
	case r.Status == "incorrect" || isProbeTimeoutFailure(r):
		p.CorrectStreak = 0
		p.WrongStreak = min(p.WrongStreak+1, 2)
		if p.WrongStreak >= 2 && !p.Isolated {
			p.Isolated = true
			r.GuardAction = "isolated"
		}
	case r.Status == "passed":
		p.WrongStreak = 0
		p.CorrectStreak = min(p.CorrectStreak+1, 3)
		if p.CorrectStreak >= 3 && p.Isolated {
			p.Isolated = false
			r.GuardAction = "restored"
		}
	default:
		p.CorrectStreak, p.WrongStreak = 0, 0
	}
}

func (s *AccountQualityService) finish(ctx context.Context, c *probeClaim, obs AccountProbeObservation) (*ProbeRun, error) {
	r := c.run
	gradeProbe(r, obs)
	// Wait for short metadata writes, rather than losing a completed reply.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('sources:quality:'||$1::text,0))`, r.AccountID); err != nil {
		return nil, err
	}
	versions, err := probeBankVersions(ctx, tx, r.BankIDs)
	if err != nil && !errors.Is(err, errProbeBankMissing) {
		return nil, err
	}
	current := err == nil && slices.Equal(c.versions, versions)
	p, err := readProbePlan(ctx, tx, r.AccountID, true)
	if err != nil {
		return nil, err
	}
	if r.Status == "unknown" {
		err = pauseUncertainProbe(ctx, tx, r.AccountID)
	} else if current && p != nil && p.Enabled && p.GuardEnabled && p.Revision == c.planRevision && p.Model == r.Model && slices.Equal(p.BankIDs, r.BankIDs) {
		updateProbeGuard(p, r)
		_, err = tx.ExecContext(ctx, `UPDATE sources_account_probe_plans SET
            wrong_streak=$2,correct_streak=$3,isolated=$4,isolated_at=CASE WHEN $4 THEN COALESCE(isolated_at,clock_timestamp()) END,
            streak_bank_revision=$5,streak_model=$6 WHERE account_id=$1`,
			r.AccountID, p.WrongStreak, p.CorrectStreak, p.Isolated, p.streakBankRevision, p.streakModel)
	}
	if err != nil {
		return nil, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE sources_account_probe_runs SET
        status=$2,actual_model=$3,format=$4,output=$5,first_token_ms=$6,duration_ms=$7,error_code=$8,guard_action=$9
        WHERE id=$1 AND status='running'`, r.ID, r.Status, r.ActualModel, r.Format, r.Output, r.FirstTokenMS, r.DurationMS, r.ErrorCode, r.GuardAction)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, errProbeConflict
	}
	// Bind only to the successful running -> final transition. The compact
	// meter survives question history rotation, without storing answers,
	// upstream response IDs or charging the user.
	if r.Usage != nil {
		if err = saveProbeUsage(ctx, tx, r, obs.receiptDigest); err != nil {
			return nil, err
		}
	}
	// Retire manual operation keys in the same transaction as deleting the
	// snapshot. A scheduled request is already fenced by revision/next_run_at.
	_, err = tx.ExecContext(ctx, `WITH retired AS (
        DELETE FROM sources_account_probe_runs WHERE account_id=$1 AND id<
            (SELECT id FROM sources_account_probe_runs WHERE account_id=$1 ORDER BY id DESC OFFSET $2 LIMIT 1)
            AND status<>'running' AND (status<>'unknown' OR reviewed_at IS NOT NULL)
        RETURNING account_id,request_key,source
    ) INSERT INTO sources_account_probe_receipts (account_id,request_key)
        SELECT account_id,request_key FROM retired WHERE source='manual'
        ON CONFLICT DO NOTHING`, r.AccountID, accountProbeHistorySize-1)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if r.GuardAction != "" {
		s.invalidateRouting()
	}
	return r, nil
}

const probeUsageStatementTimeout = 500 * time.Millisecond

// A meter error cannot invalidate a finished answer or change the isolation
// decision. A broken transaction still follows the usual error path.
func saveProbeUsage(ctx context.Context, tx *sql.Tx, run *ProbeRun, receiptDigest []byte) error {
	// Earlier locks may have consumed most of the finalization deadline.
	// Leave at least another statement budget for cleanup and commit.
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= 2*probeUsageStatementTimeout {
		run.Usage = nil
		slog.WarnContext(ctx, "probe.usage_write_skipped")
		return nil
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT store_probe_usage"); err != nil {
		return err
	}
	if err := insertProbeUsage(ctx, tx, run, receiptDigest); err != nil {
		// Rolling back also restores both settings as of the savepoint.
		if _, rollbackErr := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT store_probe_usage"); rollbackErr != nil {
			return rollbackErr
		}
		run.Usage = nil
		slog.WarnContext(ctx, "probe.usage_write_failed")
	}
	_, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT store_probe_usage")
	return err
}

func insertProbeUsage(ctx context.Context, tx *sql.Tx, run *ProbeRun, receiptDigest []byte) error {
	// Let PostgreSQL cancel just the INSERT. Canceling the Go context can
	// discard the connection before the savepoint can be rolled back.
	var lockMS, statementMS int64
	if err := tx.QueryRowContext(ctx, `SELECT
		max(setting::bigint) FILTER (WHERE name='lock_timeout'),
		max(setting::bigint) FILTER (WHERE name='statement_timeout')
		FROM pg_catalog.pg_settings WHERE name IN ('lock_timeout','statement_timeout')`).Scan(&lockMS, &statementMS); err != nil {
		return err
	}
	// pg_settings reports both in milliseconds. Preserve stricter limits.
	bound := func(current int64, budget time.Duration) int64 {
		if current == 0 {
			return budget.Milliseconds()
		}
		return min(current, budget.Milliseconds())
	}
	setTimeouts := func(lock, statement int64) error {
		_, err := tx.ExecContext(ctx, `SELECT set_config('lock_timeout',$1,true),
			set_config('statement_timeout',$2,true)`, lock, statement)
		return err
	}
	if err := setTimeouts(bound(lockMS, 150*time.Millisecond), bound(statementMS, probeUsageStatementTimeout)); err != nil {
		return err
	}
	u := run.Usage
	// A typed nil byte slice can be encoded as an empty BYTEA. Bind an
	// actual SQL NULL when this account has no independently usable ID.
	var digest any
	if len(receiptDigest) > 0 {
		digest = receiptDigest
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO sources_account_probe_usage
        (run_id,account_id,started_at,model,format,input_tokens,output_tokens,total_tokens,
         cache_read_tokens,cache_write_tokens,upstream_request_digest)
        SELECT id,account_id,started_at,actual_model,format,$2,$3,$4,$5,$6,$7
        FROM sources_account_probe_runs WHERE id=$1`,
		run.ID, u.InputTokens, u.OutputTokens, u.TotalTokens, u.CacheReadTokens, u.CacheWriteTokens, digest)
	if err != nil {
		return err
	}
	// RELEASE alone would retain SET LOCAL for the history cleanup.
	return setTimeouts(lockMS, statementMS)
}

func pauseUncertainProbe(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE sources_account_probe_plans SET enabled=false,next_run_at=NULL,
        paused_reason='unknown_result',revision=revision+1,wrong_streak=0,correct_streak=0 WHERE account_id=$1`, id)
	return err
}

func (s *AccountQualityService) recoverProbe(ctx context.Context, id int64) error {
	tx, err := beginProbeTx(ctx, s.db, id)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE sources_account_probe_runs SET status='unknown',error_code='interrupted'
        WHERE account_id=$1 AND status='running' AND started_at < now()-interval '2 minutes'`, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	if err = pauseUncertainProbe(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *AccountQualityService) scheduled(ctx context.Context, d dueQualityProbe) error {
	key := fmt.Sprintf("scheduled:%d:%d", d.Revision, d.Next.UnixMicro())
	_, err := s.execute(ctx, d.AccountID, ProbeRunInput{
		BankID: d.BankID, BankIDs: d.BankIDs, Model: d.Model, Key: key,
	}, &d)
	if err == nil {
		return nil
	}
	var reason string
	switch {
	case errors.Is(err, errProbeAccount), errors.Is(err, ErrAccountNotFound):
		reason = "account_unavailable"
	case errors.Is(err, errProbeModel):
		reason = "model_unavailable"
	case errors.Is(err, errProbeBankMissing):
		reason = "bank_missing"
	default:
		return err
	}
	// An account which was manually disabled or expired never
	// becomes schedulable just because a probe was due.
	_, err = s.db.ExecContext(ctx, `UPDATE sources_account_probe_plans SET enabled=false,next_run_at=NULL,
       paused_reason=$4,revision=revision+1,guard_enabled=isolated,wrong_streak=0,correct_streak=0
       WHERE account_id=$1 AND revision=$2 AND next_run_at=$3 AND enabled`, d.AccountID, d.Revision, d.Next, reason)
	if err == nil {
		s.invalidateRouting()
	}
	return err
}
