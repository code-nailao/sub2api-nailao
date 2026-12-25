package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
	"github.com/lib/pq"
)

const automationPlanFields = `id,account_id,actor_id,revision,policy_revision,kind,state,reason,spec,account_fence,
	group_ids,execute_at,restore_at,hold_started_at,created_at,updated_at`

type automationPlanSpec struct {
	Schedule  *AutomationSchedule        `json:"schedule,omitempty"`
	Admission *AutomationAdmissionPolicy `json:"admission,omitempty"`
}

type AutomationPlan struct {
	ID             int64               `json:"id"`
	AccountID      int64               `json:"account_id"`
	ActorID        int64               `json:"actor_id"`
	Revision       int64               `json:"revision"`
	PolicyRevision int64               `json:"policy_revision"`
	Kind           string              `json:"kind"`
	State          string              `json:"state"`
	Reason         string              `json:"reason"`
	GroupIDs       []int64             `json:"group_ids"`
	Schedule       *AutomationSchedule `json:"schedule,omitempty"`
	ProbeModel     string              `json:"probe_model,omitempty"`
	ProbeBankIDs   []int64             `json:"probe_bank_ids,omitempty"`
	ExecuteAt      *time.Time          `json:"execute_at"`
	RestoreAt      *time.Time          `json:"restore_at"`
	CreatedAt      time.Time           `json:"created_at"`
	UpdatedAt      time.Time           `json:"updated_at"`

	spec          automationPlanSpec
	fence         string
	holdStartedAt *time.Time
}

type AutomationPlanRequest struct {
	AccountID int64              `json:"account_id"`
	Schedule  AutomationSchedule `json:"schedule"`
}

type AutomationPlanConfirmation struct {
	AutomationPlanRequest
	IssuedAt     time.Time `json:"issued_at"`
	Confirmation string    `json:"confirmation"`
	Confirm      bool      `json:"confirm"`
}

type AutomationPlanPreview struct {
	AccountID      int64      `json:"account_id"`
	PolicyRevision int64      `json:"policy_revision"`
	Schedulable    bool       `json:"schedulable"`
	GroupIDs       []int64    `json:"group_ids"`
	GroupRisks     []int64    `json:"group_risks"`
	TimeZone       string     `json:"time_zone"`
	ExecuteAt      time.Time  `json:"execute_at"`
	RestoreAt      *time.Time `json:"restore_at"`
	CanSave        bool       `json:"can_save"`
	Reason         string     `json:"reason"`
	IssuedAt       time.Time  `json:"issued_at"`
	Confirmation   string     `json:"confirmation"`
}

type automationTarget struct {
	id          int64
	platform    string
	authType    string
	status      string
	schedulable bool
	fence       string
	version     time.Time
	groups      []int64
}

// The schedule fence excludes traffic writebacks and rolling usage snapshots.
// Schedulable is tracked separately by the shared scheduling owner. Comparing
// credentials here catches credential replacement without retaining a copy.
const automationTargetSQL = `SELECT a.platform,a.type,a.status,a.schedulable,a.updated_at,
	md5(jsonb_build_array(a.name,a.platform,a.type,a.status,a.credentials,a.proxy_id,a.parent_account_id,
		a.concurrency,a.priority,a.load_factor,a.rate_multiplier,a.expires_at,a.auto_pause_on_expired,
		(SELECT jsonb_agg(jsonb_build_array(ag.group_id,ag.priority,ag.request_speed_tiers) ORDER BY ag.group_id)
		 FROM account_groups ag WHERE ag.account_id=a.id))::text),
	ARRAY(SELECT ag.group_id FROM account_groups ag JOIN groups g ON g.id=ag.group_id
		WHERE ag.account_id=a.id AND g.deleted_at IS NULL AND g.status='active' ORDER BY ag.group_id)
	FROM accounts a WHERE a.id=$1 AND a.deleted_at IS NULL`

func readAutomationTarget(ctx context.Context, db probeReader, id int64) (automationTarget, error) {
	target := automationTarget{id: id}
	err := db.QueryRowContext(ctx, automationTargetSQL, id).Scan(&target.platform, &target.authType,
		&target.status, &target.schedulable, &target.version, &target.fence, pq.Array(&target.groups))
	if errors.Is(err, sql.ErrNoRows) {
		return automationTarget{}, ErrAccountNotFound
	}
	return target, err
}

func scanAutomationPlan(row interface{ Scan(...any) error }) (AutomationPlan, error) {
	var plan AutomationPlan
	var spec []byte
	err := row.Scan(&plan.ID, &plan.AccountID, &plan.ActorID, &plan.Revision, &plan.PolicyRevision,
		&plan.Kind, &plan.State, &plan.Reason, &spec, &plan.fence, pq.Array(&plan.GroupIDs),
		&plan.ExecuteAt, &plan.RestoreAt, &plan.holdStartedAt, &plan.CreatedAt, &plan.UpdatedAt)
	if err != nil {
		return AutomationPlan{}, err
	}
	if err = json.Unmarshal(spec, &plan.spec); err != nil {
		return AutomationPlan{}, err
	}
	plan.Schedule = plan.spec.Schedule
	if plan.spec.Admission != nil {
		plan.ProbeModel = plan.spec.Admission.Model
		plan.ProbeBankIDs = plan.spec.Admission.BankIDs
	}
	return plan, nil
}

func getAutomationPlan(ctx context.Context, tx *sql.Tx, id int64) (AutomationPlan, error) {
	plan, err := scanAutomationPlan(tx.QueryRowContext(ctx, `SELECT `+automationPlanFields+
		` FROM sources_ops_automation_plans WHERE id=$1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = errAutomationNotFound
	}
	return plan, err
}

var automationPreviewKey = sync.OnceValues(func() ([]byte, error) {
	key := make([]byte, 32)
	_, err := rand.Read(key)
	return key, err
})

func signAutomationPreview(actorID int64, request AutomationPlanRequest, out AutomationPlanPreview, fence string) (string, error) {
	key, err := automationPreviewKey()
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(struct {
		ActorID int64
		Request AutomationPlanRequest
		Preview AutomationPlanPreview
		Fence   string
	}{actorID, request, out, fence})
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func inspectAutomationPlan(ctx context.Context, db probeReader, actorID int64, request AutomationPlanRequest, at time.Time) (AutomationPlanPreview, automationTarget, error) {
	out := AutomationPlanPreview{AccountID: request.AccountID, TimeZone: request.Schedule.TimeZone, IssuedAt: at}
	if request.AccountID <= 0 || actorID <= 0 {
		return out, automationTarget{}, errAutomationInvalid
	}
	next, restore, err := automationNextSchedule(request.Schedule, at)
	if err != nil {
		return out, automationTarget{}, err
	}
	config, err := readAutomationConfig(ctx, db, false)
	if err != nil {
		return out, automationTarget{}, err
	}
	target, err := readAutomationTarget(ctx, db, request.AccountID)
	if err != nil {
		return out, automationTarget{}, err
	}
	out.PolicyRevision, out.Schedulable, out.GroupIDs = config.Revision, target.schedulable, target.groups
	out.ExecuteAt, out.RestoreAt = next, restore
	// This preview is conservative about platform/group scope. The shared
	// writer makes its own current eligibility check immediately before pausing.
	err = db.QueryRowContext(ctx, `SELECT ARRAY(SELECT g.id FROM unnest($1::bigint[]) AS g(id)
		WHERE NOT EXISTS(SELECT 1 FROM account_groups ag JOIN accounts a ON a.id=ag.account_id
			LEFT JOIN sources_account_probe_plans p ON p.account_id=a.id
			WHERE ag.group_id=g.id AND a.id<>$2 AND a.deleted_at IS NULL AND a.platform=$3
			AND a.status='active' AND a.schedulable AND a.parent_account_id IS NULL
			AND (NOT a.auto_pause_on_expired OR a.expires_at IS NULL OR a.expires_at>now())
			AND (a.temp_unschedulable_until IS NULL OR a.temp_unschedulable_until<=now())
			AND (a.rate_limit_reset_at IS NULL OR a.rate_limit_reset_at<=now())
			AND (a.overload_until IS NULL OR a.overload_until<=now())
			AND NOT COALESCE(p.guard_enabled AND p.isolated,false)) ORDER BY g.id)`,
		pq.Array(target.groups), target.id, target.platform).Scan(pq.Array(&out.GroupRisks))
	if err != nil {
		return out, automationTarget{}, err
	}
	var open bool
	err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sources_ops_automation_plans WHERE account_id=$1
		AND state IN ('scheduled','pausing','paused','restoring','awaiting_probe'))`, target.id).Scan(&open)
	if err != nil {
		return out, automationTarget{}, err
	}
	switch {
	case !config.TimerEnabled:
		out.Reason = "disabled"
	case open:
		out.Reason = "plan_exists"
	case !target.schedulable || target.status != StatusActive:
		out.Reason = "account_unavailable"
	case len(out.GroupRisks) != 0:
		out.Reason = "last_candidate"
	default:
		out.CanSave = true
	}
	if out.CanSave {
		out.Confirmation, err = signAutomationPreview(actorID, request, out, target.fence)
	}
	return out, target, err
}

func (s *AccountOperationsService) PreviewAutomationPlan(ctx context.Context, actorID int64, request AutomationPlanRequest) (_ AutomationPlanPreview, retErr error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return AutomationPlanPreview{}, err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	out, _, err := inspectAutomationPlan(ctx, tx, actorID, request, time.Now().UTC().Truncate(time.Microsecond))
	if err != nil {
		return AutomationPlanPreview{}, err
	}
	return out, tx.Commit()
}

func (s *AccountOperationsService) SaveAutomationPlan(ctx context.Context, actorID int64, in AutomationPlanConfirmation) (_ AutomationPlan, retErr error) {
	if actorID <= 0 || !in.Confirm || len(in.Confirmation) != sha256.Size*2 || in.IssuedAt.IsZero() {
		return AutomationPlan{}, errAutomationInvalid
	}
	now := time.Now()
	if in.IssuedAt.After(now) || now.Sub(in.IssuedAt) > automationPreviewLifetime {
		return AutomationPlan{}, errAutomationStale
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AutomationPlan{}, err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	// Duplicate submissions serialize before rechecking for an open plan.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('sources:automation:'||$1::text,0))`, in.AccountID); err != nil {
		return AutomationPlan{}, err
	}
	plan, err := scanAutomationPlan(tx.QueryRowContext(ctx, `SELECT `+automationPlanFields+`
		FROM sources_ops_automation_plans WHERE account_id=$1 AND actor_id=$2 AND confirmation=$3`,
		in.AccountID, actorID, in.Confirmation))
	if err == nil {
		if plan.Schedule == nil || !sameAutomationSchedule(*plan.Schedule, in.Schedule) {
			return AutomationPlan{}, errAutomationStale
		}
		return plan, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return AutomationPlan{}, err
	}
	config, err := readAutomationConfig(ctx, tx, true)
	if err != nil {
		return AutomationPlan{}, err
	}
	if !config.TimerEnabled {
		return AutomationPlan{}, errAutomationDisabled
	}
	preview, target, err := inspectAutomationPlan(ctx, tx, actorID, in.AutomationPlanRequest, in.IssuedAt.UTC())
	if err != nil {
		return AutomationPlan{}, err
	}
	if !preview.CanSave || !preview.ExecuteAt.After(now) || !hmac.Equal([]byte(in.Confirmation), []byte(preview.Confirmation)) {
		return AutomationPlan{}, errAutomationStale
	}
	spec, err := json.Marshal(automationPlanSpec{Schedule: &in.Schedule})
	if err != nil {
		return AutomationPlan{}, err
	}
	plan, err = scanAutomationPlan(tx.QueryRowContext(ctx, `INSERT INTO sources_ops_automation_plans
		(account_id,actor_id,policy_revision,kind,state,spec,account_fence,group_ids,execute_at,restore_at,confirmation)
		VALUES ($1,$2,$3,'timer','scheduled',$4::jsonb,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING RETURNING `+automationPlanFields,
		target.id, actorID, preview.PolicyRevision, string(spec), target.fence, pq.Array(target.groups),
		preview.ExecuteAt, preview.RestoreAt, in.Confirmation))
	if errors.Is(err, sql.ErrNoRows) {
		return AutomationPlan{}, errAutomationHold
	}
	if err != nil {
		return AutomationPlan{}, err
	}
	if err = auditAutomationPlan(ctx, tx, plan, &actorID, "plan_saved", ""); err != nil {
		return AutomationPlan{}, err
	}
	return plan, tx.Commit()
}

func sameAutomationSchedule(left, right AutomationSchedule) bool {
	return left.Mode == right.Mode && left.TimeZone == right.TimeZone && left.AtLocal == right.AtLocal &&
		left.AfterMinutes == right.AfterMinutes && left.DurationMinutes == right.DurationMinutes &&
		left.StartMinute == right.StartMinute && left.EndMinute == right.EndMinute && slices.Equal(left.Weekdays, right.Weekdays)
}

func (s *AccountOperationsService) UpdateAutomationPlan(ctx context.Context, actorID, id, revision int64, restore bool) (_ AutomationPlan, retErr error) {
	if actorID <= 0 || id <= 0 || revision <= 0 {
		return AutomationPlan{}, errAutomationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AutomationPlan{}, err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	plan, err := getAutomationPlan(ctx, tx, id)
	if err != nil {
		return AutomationPlan{}, err
	}
	if plan.Kind != "timer" || plan.Revision != revision {
		return AutomationPlan{}, errAutomationStale
	}
	action := "plan_canceled"
	if restore {
		if plan.State != "paused" {
			return AutomationPlan{}, errAutomationStale
		}
		plan.ExecuteAt = new(time.Now().UTC())
		action = "restore_requested"
	} else {
		if plan.State != "scheduled" {
			return AutomationPlan{}, errAutomationStale
		}
		plan.State, plan.Reason, plan.ExecuteAt = "canceled", "admin_canceled", nil
	}
	plan, err = saveAutomationPlanState(ctx, tx, plan)
	if err != nil {
		return AutomationPlan{}, err
	}
	if err = auditAutomationPlan(ctx, tx, plan, &actorID, action, plan.Reason); err != nil {
		return AutomationPlan{}, err
	}
	return plan, tx.Commit()
}

func saveAutomationPlanState(ctx context.Context, tx *sql.Tx, plan AutomationPlan) (AutomationPlan, error) {
	return scanAutomationPlan(tx.QueryRowContext(ctx, `UPDATE sources_ops_automation_plans SET
		state=$2,reason=$3,execute_at=$4,restore_at=$5,hold_started_at=$6,revision=revision+1,updated_at=clock_timestamp()
		WHERE id=$1 RETURNING `+automationPlanFields, plan.ID, plan.State, plan.Reason, plan.ExecuteAt, plan.RestoreAt, plan.holdStartedAt))
}
