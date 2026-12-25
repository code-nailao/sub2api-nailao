package service

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
)

const automationTickLimit = 40

type automationSchedulingContextKey struct{}

type automationSchedulingContext struct {
	tx                *sql.Tx
	plan              AutomationPlan
	successfulProbeID int64
}

// automationSchedulingFromContext allows the shared scheduler writer to use
// the plan's transaction. Account state, ownership, scheduler outbox and audit
// must commit together. The caller commits and owns rollback.
func automationSchedulingFromContext(ctx context.Context) (automationSchedulingContext, bool) {
	action, ok := ctx.Value(automationSchedulingContextKey{}).(automationSchedulingContext)
	return action, ok
}

// Called inside the shared writer after taking its native account/owner locks.
// The calling transaction already holds the plan and current policy stable.
func checkAutomationScheduling(ctx context.Context, tx *sql.Tx, ownerID, accountID int64, enable bool) (bool, error) {
	action, ok := automationSchedulingFromContext(ctx)
	if !ok || action.tx != tx || action.plan.ID != ownerID || action.plan.AccountID != accountID {
		return false, errAutomationInvalid
	}
	target, err := readAutomationTarget(ctx, tx, accountID)
	if errors.Is(err, ErrAccountNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !automationTargetMatches(target, action.plan) {
		return false, nil
	}
	if action.plan.Kind == "admission" {
		if !enable || action.successfulProbeID == 0 {
			return false, nil
		}
		evidence, _, err := readAutomationAdmissionEvidence(ctx, tx, action.plan, target, time.Now())
		return evidence == action.successfulProbeID, err
	}
	return (enable && !target.schedulable) || (!enable && target.schedulable), nil
}

func automationTargetMatches(target automationTarget, plan AutomationPlan) bool {
	return target.status == StatusActive && target.fence == plan.fence && slices.Equal(target.groups, plan.GroupIDs)
}

func (s *AccountOperationsService) TickAutomation(ctx context.Context) error {
	config, err := s.AutomationConfig(ctx)
	if err != nil {
		return err
	}
	if config.Revision == 0 {
		return nil
	}
	ids, err := s.dueAutomationPlans(ctx)
	if err != nil {
		return err
	}
	var tickErr error
	for _, id := range ids {
		if ctx.Err() != nil {
			return errors.Join(tickErr, ctx.Err())
		}
		tickErr = errors.Join(tickErr, s.advanceAutomationPlan(ctx, id))
	}
	if config.Promotion.Enabled {
		tickErr = errors.Join(tickErr, s.tickAutomationPromotion(ctx, config))
	}
	if config.Promotion.Enabled || config.Ranking.Enabled || config.Ranking.FallbackEnabled {
		tickErr = errors.Join(tickErr, s.pruneAutomationCompletions(ctx))
	}
	return tickErr
}

func (s *AccountOperationsService) dueAutomationPlans(ctx context.Context) (_ []int64, retErr error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM sources_ops_automation_plans
		WHERE state IN ('scheduled','paused','awaiting_probe') AND execute_at<=now() ORDER BY execute_at,id LIMIT $1`, automationTickLimit)
	if err != nil {
		return nil, err
	}
	defer dbcleanup.Close(rows, &retErr)
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *AccountOperationsService) advanceAutomationPlan(ctx context.Context, id int64) (retErr error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	config, err := readAutomationConfig(ctx, tx, true)
	if err != nil {
		return err
	}
	plan, err := getAutomationPlan(ctx, tx, id)
	if errors.Is(err, errAutomationNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if plan.ExecuteAt == nil || plan.ExecuteAt.After(now) {
		return nil
	}
	target, err := readAutomationTarget(ctx, tx, plan.AccountID)
	if err != nil && !errors.Is(err, ErrAccountNotFound) {
		return err
	}
	var action, reason string
	switch plan.State {
	case "scheduled":
		action, reason, err = s.pauseAutomationTimer(ctx, tx, config, &plan, target, now)
	case "paused":
		action, reason, err = s.restoreAutomationTimer(ctx, tx, config, &plan, target, now)
	case "awaiting_probe":
		action, reason, err = s.advanceAutomationAdmission(ctx, tx, config, &plan, target, now)
	default:
		return nil
	}
	if err != nil {
		return err
	}
	plan.Reason = reason
	if _, err = saveAutomationPlanState(ctx, tx, plan); err != nil {
		return err
	}
	if action != "" {
		if err = auditAutomationPlan(ctx, tx, plan, nil, action, reason); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *AccountOperationsService) pauseAutomationTimer(ctx context.Context, tx *sql.Tx, config AutomationConfig, plan *AutomationPlan, target automationTarget, now time.Time) (string, string, error) {
	plan.ExecuteAt = nil
	plan.State = "skipped"
	if !config.TimerEnabled || config.Revision != plan.PolicyRevision {
		return "pause_skipped", "policy_changed", nil
	}
	if !automationTargetMatches(target, *plan) || !target.schedulable {
		return "pause_skipped", "account_changed", nil
	}
	if plan.RestoreAt != nil && !plan.RestoreAt.After(now) {
		rearmAutomationTimer(config, plan, now)
		return "pause_skipped", "window_elapsed", nil
	}
	action := automationSchedulingContext{tx: tx, plan: *plan}
	changed, err := s.SetOperationalScheduling(context.WithValue(ctx, automationSchedulingContextKey{}, action),
		automationSubsystem, plan.ID, plan.AccountID, false)
	if err != nil {
		return "", "", err
	}
	if !changed {
		rearmAutomationTimer(config, plan, now)
		return "pause_skipped", "safety_guard", nil
	}
	plan.State, plan.ExecuteAt, plan.holdStartedAt = "paused", plan.RestoreAt, &now
	return "pause_applied", "", nil
}

func (s *AccountOperationsService) restoreAutomationTimer(ctx context.Context, tx *sql.Tx, config AutomationConfig, plan *AutomationPlan, target automationTarget, now time.Time) (string, string, error) {
	plan.ExecuteAt = nil
	if !automationTargetMatches(target, *plan) || target.schedulable {
		plan.State = "review"
		return "restore_skipped", "account_changed", nil
	}
	action := automationSchedulingContext{tx: tx, plan: *plan}
	changed, err := s.SetOperationalScheduling(context.WithValue(ctx, automationSchedulingContextKey{}, action),
		automationSubsystem, plan.ID, plan.AccountID, true)
	if err != nil {
		return "", "", err
	}
	if !changed {
		// Keep the plan visible and offer a fresh explicit attempt after the
		// administrator has checked the account. Do not repeatedly enable it.
		return "restore_skipped", "safety_guard", nil
	}
	plan.State = "completed"
	plan.holdStartedAt = nil
	rearmAutomationTimer(config, plan, now)
	return "restore_applied", "", nil
}

func rearmAutomationTimer(config AutomationConfig, plan *AutomationPlan, now time.Time) {
	if !config.TimerEnabled || plan.PolicyRevision != config.Revision || plan.Schedule == nil || plan.Schedule.Mode != "weekly" {
		return
	}
	next, end, err := automationNextSchedule(*plan.Schedule, now)
	if err == nil {
		plan.State, plan.ExecuteAt, plan.RestoreAt = "scheduled", &next, end
	}
}
