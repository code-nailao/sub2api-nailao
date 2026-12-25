package service

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
	"github.com/lib/pq"
)

func (s *AccountOperationsService) tickAutomationPromotion(ctx context.Context, config AutomationConfig) error {
	policy := config.Promotion
	rows, err := s.db.QueryContext(ctx, `SELECT a.id FROM accounts a
		JOIN LATERAL (
			SELECT count(*) AS proven FROM (
				SELECT 1 FROM sources_ops_automation_completions c JOIN account_groups ag
				ON ag.account_id=c.account_id AND ag.group_id=c.group_id
				WHERE c.account_id=a.id AND c.group_id=ANY($1) AND c.policy_revision=$2
				AND c.concurrency=a.concurrency AND c.started_at>=GREATEST(a.created_at,$3,now()-interval '24 hours',
					COALESCE((SELECT activated_at FROM sources_ops_automation_promotions p WHERE p.account_id=a.id
					AND p.policy_revision=$2),a.created_at)) LIMIT $4
			) samples
		) observed ON observed.proven>=$4
		WHERE a.deleted_at IS NULL AND a.created_at>=$3 AND a.platform=$5 AND a.status='active' AND a.schedulable
		AND a.parent_account_id IS NULL AND a.concurrency>0 AND a.concurrency<$6
		ORDER BY a.id LIMIT $7`, pq.Array(policy.GroupIDs), config.Revision, config.ChangedAt,
		policy.Successes, PlatformOpenAI, policy.Maximum, automationTickLimit)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	var joined error
	for _, id := range ids {
		if ctx.Err() != nil {
			return errors.Join(joined, ctx.Err())
		}
		joined = errors.Join(joined, s.applyAutomationPromotion(ctx, id, config.Revision))
	}
	return joined
}

func (s *AccountOperationsService) applyAutomationPromotion(ctx context.Context, id, revision int64) (retErr error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	config, err := readAutomationConfig(ctx, tx, true)
	if err != nil {
		return err
	}
	if !config.Promotion.Enabled || config.Revision != revision {
		return nil
	}
	policy, now := config.Promotion, time.Now()
	var before int
	var createdAt time.Time
	err = tx.QueryRowContext(ctx, `SELECT concurrency,created_at FROM accounts a WHERE id=$1 AND deleted_at IS NULL
		AND platform=$2 AND parent_account_id IS NULL AND created_at>=$3 AND status='active' AND schedulable
		AND (NOT auto_pause_on_expired OR expires_at IS NULL OR expires_at>$4)
		AND (overload_until IS NULL OR overload_until<=$4) AND (rate_limit_reset_at IS NULL OR rate_limit_reset_at<=$4)
		AND (temp_unschedulable_until IS NULL OR temp_unschedulable_until<=$4)
		AND NOT EXISTS(SELECT 1 FROM sources_account_probe_plans p WHERE p.account_id=a.id AND p.guard_enabled AND p.isolated)
		FOR NO KEY UPDATE`, id, PlatformOpenAI, config.ChangedAt, now).Scan(&before, &createdAt)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (before <= 0 || before >= policy.Maximum) {
		return nil
	}
	if err != nil {
		return err
	}
	var last time.Time
	var observedConcurrency int
	err = tx.QueryRowContext(ctx, `SELECT activated_at,observed_concurrency FROM sources_ops_automation_promotions
		WHERE account_id=$1 AND policy_revision=$2`, id, config.Revision).Scan(&last, &observedConcurrency)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if last.IsZero() {
		last = createdAt
	}
	cooldown := time.Duration(policy.CooldownMinutes) * time.Minute
	if now.Before(last.Add(cooldown)) {
		return nil
	}
	if observedConcurrency > 0 && observedConcurrency != before {
		// Rebase after an operator changed the concurrency. Existing evidence
		// collected before observing the override cannot consume the next step.
		if err = saveAutomationPromotionState(ctx, tx, id, config.Revision, now, before); err != nil {
			return err
		}
		return tx.Commit()
	}
	var successes int
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT 1 FROM sources_ops_automation_completions c
		JOIN account_groups ag ON ag.account_id=c.account_id AND ag.group_id=c.group_id
		JOIN groups g ON g.id=ag.group_id AND g.deleted_at IS NULL AND g.status='active' AND g.platform=$6
		WHERE c.account_id=$1 AND c.policy_revision=$2 AND c.concurrency=$3 AND c.group_id=ANY($4)
		AND c.started_at>=$5 AND c.started_at<=$7 LIMIT $8) samples`,
		id, revision, before, pq.Array(policy.GroupIDs), last, PlatformOpenAI, now, policy.Successes).Scan(&successes)
	if err != nil || successes < policy.Successes {
		return err
	}
	after := min(before+policy.Step, policy.Maximum)
	if _, err = tx.ExecContext(ctx, `UPDATE accounts SET concurrency=$2,updated_at=clock_timestamp() WHERE id=$1`, id, after); err != nil {
		return err
	}
	if err = saveAutomationPromotionState(ctx, tx, id, config.Revision, now, after); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO scheduler_outbox (event_type,account_id) VALUES ($1,$2)`, SchedulerOutboxEventAccountChanged, id); err != nil {
		return err
	}
	if err = writeAutomationAudit(ctx, tx, AutomationAudit{AccountID: &id, PolicyRevision: revision,
		Action: "promotion_applied", PreviousConcurrency: &before, NewConcurrency: &after}); err != nil {
		return err
	}
	return tx.Commit()
}

func saveAutomationPromotionState(ctx context.Context, tx *sql.Tx, id, revision int64, now time.Time, concurrency int) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO sources_ops_automation_promotions (account_id,policy_revision,activated_at,observed_concurrency)
		VALUES ($1,$2,$3,$4) ON CONFLICT(account_id) DO UPDATE SET policy_revision=EXCLUDED.policy_revision,
		activated_at=EXCLUDED.activated_at,observed_concurrency=EXCLUDED.observed_concurrency`, id, revision, now, concurrency)
	return err
}
