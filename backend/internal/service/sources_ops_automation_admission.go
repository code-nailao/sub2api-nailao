package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/lib/pq"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
)

// AutomationAdmissionForAccountCreate is used after native model/group
// validation and before the first persist. Every affected group must be in
// scope because the shared scheduling ownership is account-wide.
func (s *AccountOperationsService) AutomationAdmissionForAccountCreate(ctx context.Context, account *Account, groupIDs []int64) (*AutomationConfig, error) {
	if s == nil || account == nil || !account.IsOpenAIOAuth() || account.ParentAccountID != nil || len(groupIDs) == 0 ||
		adminaccess.RestrictedFromContext(ctx) != nil {
		return nil, nil
	}
	config, err := s.AutomationConfig(ctx)
	if err != nil || !config.Admission.Enabled {
		return nil, err
	}
	if !automationAdmissionScope(config.Admission, groupIDs) {
		return nil, nil
	}
	if s.quality == nil {
		return nil, errAutomationUnavailable
	}
	if account.IsSyntheticUITest() || !probeModelAvailable(account, config.Admission.Model) {
		return nil, errAutomationInvalid
	}
	return &config, nil
}

func automationAdmissionScope(policy AutomationAdmissionPolicy, groupIDs []int64) bool {
	if len(groupIDs) == 0 {
		return false
	}
	for _, id := range groupIDs {
		if !slices.Contains(policy.GroupIDs, id) {
			return false
		}
	}
	return true
}

// RegisterAutomationAdmission persists an initial hold alongside native
// account creation and group binding. The owner callback must use the same Ent
// transaction to register the shared scheduling ownership. Creation fails if
// a configured gate cannot be installed before the account is visible.
func (s *AccountOperationsService) RegisterAutomationAdmission(ctx context.Context, accountID, actorID int64, approved AutomationConfig,
	registerOwnership func(context.Context, int64, int64) error) error {
	tx := dbent.TxFromContext(ctx)
	if tx == nil || accountID <= 0 || !approved.Admission.Enabled || registerOwnership == nil {
		return errAutomationUnavailable
	}
	client := tx.Client()
	var policyRevision int64
	if err := automationEntScan(ctx, client, `SELECT revision FROM sources_ops_automation_policy WHERE singleton FOR SHARE`,
		nil, &policyRevision); err != nil {
		return err
	}
	if policyRevision != approved.Revision {
		return errAutomationStale
	}
	var target automationTarget
	if err := automationEntScan(ctx, client, automationTargetSQL, []any{accountID}, &target.platform, &target.authType,
		&target.status, &target.schedulable, &target.version, &target.fence, pq.Array(&target.groups)); err != nil {
		return err
	}
	if target.schedulable || target.platform != PlatformOpenAI || target.authType != AccountTypeOAuth ||
		!automationAdmissionScope(approved.Admission, target.groups) {
		return errAutomationStale
	}
	spec, err := json.Marshal(automationPlanSpec{Admission: &approved.Admission})
	if err != nil {
		return err
	}
	var planID int64
	err = automationEntScan(ctx, client, `INSERT INTO sources_ops_automation_plans
		(account_id,actor_id,policy_revision,kind,state,reason,spec,account_fence,group_ids,execute_at,hold_started_at)
		VALUES ($1,$2,$3,'admission','awaiting_probe','waiting_probe',$4::jsonb,$5,$6,clock_timestamp(),clock_timestamp()) RETURNING id`,
		[]any{accountID, actorID, approved.Revision, string(spec), target.fence, pq.Array(target.groups)}, &planID)
	if err != nil {
		return err
	}
	if err = registerOwnership(ctx, planID, accountID); err != nil {
		return err
	}
	_, err = client.ExecContext(ctx, `INSERT INTO sources_ops_automation_audit (plan_id,account_id,actor_id,policy_revision,action,reason)
		VALUES ($1,$2,NULLIF($3::bigint,0),$4,'admission_held','waiting_probe')`, planID, accountID, actorID, approved.Revision)
	return err
}

func automationEntScan(ctx context.Context, client *dbent.Client, query string, args []any, values ...any) (retErr error) {
	rows, err := client.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer dbcleanup.Close(rows, &retErr)
	if !rows.Next() {
		if err = rows.Err(); err != nil {
			return err
		}
		return sql.ErrNoRows
	}
	return rows.Scan(values...)
}

// StampAutomationProbeClaim is called in the existing claim transaction after
// the run row is reserved. Use the loaded account's version, not the current
// database row, because only the loaded account is used for the upstream call.
func StampAutomationProbeClaim(ctx context.Context, tx *sql.Tx, account *Account, runID, planRevision int64) error {
	if account == nil || !account.IsOpenAIOAuth() || account.UpdatedAt.IsZero() || runID <= 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE sources_account_probe_runs SET automation_account_version=$3,automation_plan_revision=$4
		WHERE id=$1 AND account_id=$2 AND EXISTS (SELECT 1 FROM sources_ops_automation_plans
		WHERE account_id=$2 AND kind='admission' AND state='awaiting_probe')`, runID, account.ID, account.UpdatedAt, planRevision)
	return err
}

func readAutomationAdmissionEvidence(ctx context.Context, db probeReader, plan AutomationPlan, target automationTarget, now time.Time) (int64, string, error) {
	policy := plan.spec.Admission
	if policy == nil || plan.holdStartedAt == nil || target.schedulable {
		return 0, "account_changed", nil
	}
	var unresolved, isolated bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sources_account_probe_runs
		WHERE account_id=$1 AND (status='running' OR (status='unknown' AND reviewed_at IS NULL))),
		EXISTS(SELECT 1 FROM sources_account_probe_plans WHERE account_id=$1 AND guard_enabled AND isolated)`,
		plan.AccountID).Scan(&unresolved, &isolated)
	if err != nil {
		return 0, "", err
	}
	if unresolved {
		return 0, "probe_unresolved", nil
	}
	if isolated {
		return 0, "probe_isolated", nil
	}
	var id int64
	var status string
	var current bool
	err = db.QueryRowContext(ctx, `SELECT r.id,r.status,
		COALESCE(r.automation_account_version=$5 AND r.automation_plan_revision=COALESCE(p.revision,0)
			AND r.bank_revision=b.revision AND r.started_at>$4 AND b.id IS NOT NULL
			AND ((p.account_id IS NULL AND r.source='manual') OR (p.model=r.model AND
				 r.bank_ids=COALESCE(NULLIF(p.bank_ids,'{}'),ARRAY[p.bank_id])))
			AND (r.source='manual' OR (r.source='scheduled' AND p.enabled)),false)
		FROM sources_account_probe_runs r
		LEFT JOIN sources_account_probe_plans p ON p.account_id=r.account_id
		LEFT JOIN sources_probe_banks b ON b.id=r.bank_id
		WHERE r.account_id=$1 AND r.model=$2 AND r.bank_id=ANY($3) AND r.started_at >= $6
		ORDER BY r.id DESC LIMIT 1`, plan.AccountID, policy.Model, pq.Array(policy.BankIDs),
		now.Add(-time.Duration(policy.MaximumAgeMinutes)*time.Minute), target.version, *plan.holdStartedAt).Scan(&id, &status, &current)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "waiting_probe", nil
	}
	if err != nil {
		return 0, "", err
	}
	if !current {
		return 0, "probe_stale", nil
	}
	if status != "passed" {
		return 0, "probe_not_passed", nil
	}
	return id, "", nil
}

func (s *AccountOperationsService) advanceAutomationAdmission(ctx context.Context, tx *sql.Tx, config AutomationConfig, plan *AutomationPlan, target automationTarget, now time.Time) (string, string, error) {
	plan.ExecuteAt = nil
	if !automationTargetMatches(target, *plan) || target.schedulable {
		plan.State = "review"
		return "admission_blocked", "account_changed", nil
	}
	policy := plan.spec.Admission
	if policy == nil || !config.Admission.Enabled || policy.Model != config.Admission.Model ||
		policy.MaximumAgeMinutes != config.Admission.MaximumAgeMinutes || !slices.Equal(policy.BankIDs, config.Admission.BankIDs) ||
		!automationAdmissionScope(config.Admission, target.groups) {
		plan.State = "review"
		return "admission_blocked", "policy_changed", nil
	}
	// Use the same account lock as the trusted probe runner. A concurrently
	// finishing or newly claimed probe cannot invalidate proof within this release.
	var locked bool
	if err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('sources:quality:'||$1::text,0))`, plan.AccountID).Scan(&locked); err != nil {
		return "", "", err
	}
	if !locked {
		plan.ExecuteAt = new(now.Add(time.Minute))
		return "", plan.Reason, nil
	}
	id, reason, err := readAutomationAdmissionEvidence(ctx, tx, *plan, target, now)
	if err != nil {
		return "", "", err
	}
	if id == 0 {
		plan.ExecuteAt = new(now.Add(time.Minute))
		if plan.Reason != reason {
			return "admission_blocked", reason, nil
		}
		return "", reason, nil
	}
	action := automationSchedulingContext{tx: tx, plan: *plan, successfulProbeID: id}
	changed, err := s.SetOperationalScheduling(context.WithValue(ctx, automationSchedulingContextKey{}, action),
		automationSubsystem, plan.ID, plan.AccountID, true)
	if err != nil {
		return "", "", err
	}
	if !changed {
		plan.State = "review"
		return "admission_blocked", "safety_guard", nil
	}
	plan.State, plan.holdStartedAt = "completed", nil
	return "admission_passed", "", nil
}
