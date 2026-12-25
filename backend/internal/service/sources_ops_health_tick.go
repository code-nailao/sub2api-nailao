package service

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
)

type HealthCheckResult struct {
	State               string     `json:"state"`
	Reason              string     `json:"reason"`
	UpstreamAuth        string     `json:"upstream_auth"`
	EvidenceSource      string     `json:"evidence_source"`
	ObservedAt          time.Time  `json:"observed_at"`
	ConfiguredExpiresAt *time.Time `json:"configured_expires_at"`
	SchedulingResult    string     `json:"scheduling_result,omitempty"`
}

type healthActionContextKey struct{}

type healthSchedule func(context.Context, string, int64, int64, bool) (bool, error)

type healthAction struct {
	id, accountID, policyID, policyRevision int64
	kind                                    string
	manual                                  bool
}

func (s *AccountOperationsService) TickHealth(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.id FROM accounts a`+healthPolicyJoins+`
		WHERE a.deleted_at IS NULL AND EXISTS (SELECT 1 FROM sources_ops_health_policies WHERE enabled)
		AND (`+healthCheckDue+`) <= $1
		ORDER BY (`+healthCheckDue+`),a.id LIMIT $2`, time.Now().UTC(), healthTickLimit)
	if err != nil {
		return err
	}
	ids, err := scanHealthRows(rows, func(rows *sql.Rows) (int64, error) {
		var id int64
		err := rows.Scan(&id)
		return id, err
	})
	if err != nil {
		return err
	}
	var firstErr error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := s.observeHealthAccount(ctx, id, 0, false, s.SetOperationalScheduling)
		if err != nil && !errors.Is(err, errHealthMissing) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *AccountOperationsService) CheckHealthAccount(ctx context.Context, accountID, actorID int64) (HealthCheckResult, error) {
	if accountID <= 0 || actorID <= 0 {
		return HealthCheckResult{}, errHealthInvalid
	}
	return s.observeHealthAccount(ctx, accountID, actorID, false, s.SetOperationalScheduling)
}

func (s *AccountOperationsService) RestoreHealthAccount(ctx context.Context, accountID, actorID int64) (HealthCheckResult, error) {
	if accountID <= 0 || actorID <= 0 {
		return HealthCheckResult{}, errHealthInvalid
	}
	return s.observeHealthAccount(ctx, accountID, actorID, true, s.SetOperationalScheduling)
}

func (s *AccountOperationsService) observeHealthAccount(ctx context.Context, accountID, actorID int64, restore bool, schedule healthSchedule) (_ HealthCheckResult, retErr error) {
	tx, err := beginHealthMutation(ctx, s.db)
	if err != nil {
		return HealthCheckResult{}, err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	o, due, err := readHealthEvidence(ctx, tx, accountID, 0)
	if err != nil {
		return HealthCheckResult{}, err
	}
	now := time.Now().UTC()
	if actorID == 0 && (due == nil || due.After(now)) {
		return HealthCheckResult{}, nil
	}

	state, reason := o.assess(now)
	out := HealthCheckResult{State: state, Reason: reason, UpstreamAuth: healthUnknown, EvidenceSource: healthLocalSource,
		ObservedAt: now, ConfiguredExpiresAt: o.expiresAt}
	if restore && (state != healthHealthy || !o.canRestore()) {
		return out, errHealthRestore
	}

	episode := o.invalidEpisode
	if healthInvalid(state) && !healthInvalid(o.lastState) {
		episode++
	}
	action := healthAction{accountID: accountID, policyID: o.policyID, policyRevision: o.policyRevision, manual: restore}
	queueKey := o.lastAutoAction
	if restore {
		action.kind = "restore"
	} else if actorID == 0 {
		if kind, key := o.autoAction(state, episode); kind != "" {
			action.kind, queueKey = kind, key
		}
	}
	possible := o.pausePossible || action.kind == "pause"
	var actor *int64
	if actorID > 0 {
		actor = &actorID
	}
	if actor != nil || state != o.lastState || reason != o.lastReason {
		kind := "scheduled_check"
		if actor != nil {
			kind = "manual_check"
		}
		if state == healthHealthy && o.lastState != "" && o.lastState != healthUnknown && o.lastState != healthHealthy {
			kind = "recovered"
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO sources_ops_health_events (account_id,actor_id,kind,previous_state,state,reason,created_at)
			VALUES ($1,$2,$3,NULLIF($4,''),$5,$6,$7)`, accountID, actor, kind, o.lastState, state, reason, now); err != nil {
			return out, err
		}
	}
	var actionID *int64
	if action.kind != "" {
		err := tx.QueryRowContext(ctx, `
			INSERT INTO sources_ops_health_events (account_id,actor_id,kind,state,reason,result,policy_revision,created_at)
			VALUES ($1,$2,$3,$4,$5,'unconfirmed',NULLIF($6,0),$7) RETURNING id`,
			accountID, actor, action.kind, state, reason, action.policyRevision, now).Scan(&action.id)
		if err != nil {
			return out, err
		}
		actionID = &action.id
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO sources_ops_health_observations
			(account_id,state,reason,checked_at,expires_at,invalid_episode,last_auto_action,last_action_id,pause_possible)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (account_id) DO UPDATE SET state=EXCLUDED.state,reason=EXCLUDED.reason,
			checked_at=EXCLUDED.checked_at,expires_at=EXCLUDED.expires_at,invalid_episode=EXCLUDED.invalid_episode,
			last_auto_action=EXCLUDED.last_auto_action,last_action_id=COALESCE(EXCLUDED.last_action_id,sources_ops_health_observations.last_action_id),
			pause_possible=EXCLUDED.pause_possible`, accountID, state, reason, now, o.expiresAt, episode, queueKey, actionID, possible)
	if err != nil {
		return out, err
	}
	if err := tx.Commit(); err != nil {
		return out, err
	}
	if action.id == 0 {
		return out, nil
	}
	out.SchedulingResult, err = s.applyHealthScheduling(ctx, action, schedule)
	return out, err
}

func readHealthEvidence(ctx context.Context, tx *sql.Tx, accountID, actionID int64) (healthObserved, *time.Time, error) {
	var o healthObserved
	var due *time.Time
	// Only fixed local presence classifications leave PostgreSQL, never a
	// credential value, provider response, or account error message.
	err := tx.QueryRowContext(ctx, `
		SELECT a.status,a.schedulable,a.parent_account_id IS NOT NULL,a.expires_at,a.overload_until,
			a.rate_limit_reset_at,a.temp_unschedulable_until,
			CASE
				WHEN a.type='apikey' THEN CASE WHEN jsonb_path_exists(a.credentials,
					'$.api_key ? (@.type() == "string" && @ like_regex "[^[:space:]]")') THEN 'present' ELSE 'missing' END
				WHEN a.type IN ('oauth','setup-token') AND
					(jsonb_path_exists(a.credentials, '$.access_token ? (@.type() == "string" && @ like_regex "[^[:space:]]")') OR
					jsonb_path_exists(a.credentials, '$.refresh_token ? (@.type() == "string" && @ like_regex "[^[:space:]]")')) THEN 'present'
				WHEN a.credentials='{}'::jsonb THEN 'missing'
				ELSE 'unknown'
			END,COALESCE(o.pause_possible,false),
			`+healthEnabled+`,COALESCE(CASE WHEN ap.enabled IS NOT NULL THEN ap.pause_on_invalid END,gp.pause_on_invalid,false),
			COALESCE(CASE WHEN ap.enabled IS NOT NULL THEN ap.id END,gp.id,0),
			COALESCE(CASE WHEN ap.enabled IS NOT NULL THEN ap.revision END,gp.revision,0),
			COALESCE(o.state,''),COALESCE(o.reason,''),COALESCE(o.invalid_episode,0),COALESCE(o.last_auto_action,''),
			COALESCE(le.kind,''),COALESCE(le.result,''),`+healthCheckDue+`
		FROM accounts a`+healthPolicyJoins+` WHERE a.id=$1 AND a.deleted_at IS NULL
			AND ($2::bigint=0 OR (o.last_action_id=$2 AND le.result='unconfirmed'))`, accountID, actionID).
		Scan(&o.status, &o.schedulable, &o.shadow, &o.expiresAt, &o.overloadUntil,
			&o.rateLimitUntil, &o.temporaryUntil, &o.presence, &o.pausePossible,
			&o.enabled, &o.autoPause, &o.policyID, &o.policyRevision,
			&o.lastState, &o.lastReason, &o.invalidEpisode, &o.lastAutoAction, &o.lastActionKind, &o.lastActionResult, &due)
	if errors.Is(err, sql.ErrNoRows) {
		err = errHealthMissing
	}
	return o, due, err
}

func (s *AccountOperationsService) applyHealthScheduling(ctx context.Context, action healthAction, schedule healthSchedule) (_ string, retErr error) {
	enable := action.kind == "restore"
	ctxWithAction := context.WithValue(ctx, healthActionContextKey{}, action)
	changed, err := schedule(ctxWithAction, "health", action.accountID, action.accountID, enable)
	if err != nil {
		// The durable unconfirmed event is never automatically replayed.
		return "unconfirmed", errHealthAction
	}
	result := "skipped"
	if changed {
		result = "applied"
	}
	tx, err := beginHealthMutation(ctx, s.db)
	if err != nil {
		return "unconfirmed", errHealthAction
	}
	defer dbcleanup.Rollback(tx, &retErr)
	if _, err := tx.ExecContext(ctx, `UPDATE sources_ops_health_events SET result=$2 WHERE id=$1`, action.id, result); err != nil {
		return "unconfirmed", errHealthAction
	}
	if (!enable && !changed) || (enable && changed) {
		if _, err := tx.ExecContext(ctx, `
			UPDATE sources_ops_health_observations SET pause_possible=false WHERE account_id=$1 AND last_action_id=$2`,
			action.accountID, action.id); err != nil {
			return "unconfirmed", errHealthAction
		}
	}
	if err := tx.Commit(); err != nil {
		return "unconfirmed", errHealthAction
	}
	return result, nil
}

// ValidateHealthScheduling is called by the shared scheduling owner in its
// transaction with the target account locked. It fences superseded claims,
// revoked policy and changes to the local evidence before any scheduling write.
func (s *AccountOperationsService) ValidateHealthScheduling(ctx context.Context, tx *sql.Tx, ownerID, accountID int64, enable bool) (bool, error) {
	action, ok := ctx.Value(healthActionContextKey{}).(healthAction)
	if !ok || ownerID != accountID || action.accountID != accountID || (action.kind == "restore") != enable {
		return false, nil
	}
	o, _, err := readHealthEvidence(ctx, tx, accountID, action.id)
	if errors.Is(err, errHealthMissing) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !action.manual && (!o.enabled || !o.autoPause || o.policyID != action.policyID || o.policyRevision != action.policyRevision) {
		return false, nil
	}
	state, _ := o.assess(time.Now().UTC())
	if enable {
		return state == healthHealthy && o.pausePossible, nil
	}
	return healthInvalid(state) && !o.shadow && o.schedulable, nil
}
