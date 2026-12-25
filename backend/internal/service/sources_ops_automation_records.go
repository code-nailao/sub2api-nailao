package service

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
)

type AutomationQuery struct {
	AccountID int64
	Page      int
	PageSize  int
	State     string
	Kind      string
	Action    string
	AuthType  string
	Search    string
}

type AutomationAudit struct {
	ID                  int64     `json:"id"`
	PlanID              *int64    `json:"plan_id"`
	AccountID           *int64    `json:"account_id"`
	ActorID             *int64    `json:"actor_id"`
	PolicyRevision      int64     `json:"policy_revision"`
	Action              string    `json:"action"`
	Reason              string    `json:"reason"`
	PreviousConcurrency *int      `json:"previous_concurrency"`
	NewConcurrency      *int      `json:"new_concurrency"`
	CreatedAt           time.Time `json:"created_at"`
}

type AutomationAccountOption struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	AuthType    string `json:"auth_type"`
	Schedulable bool   `json:"schedulable"`
}

type AutomationOption struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type AutomationOptions struct {
	Groups []AutomationOption `json:"groups"`
	Banks  []AutomationOption `json:"banks"`
}

func (q AutomationQuery) validPage() bool {
	return q.Page >= 1 && q.Page <= 100000 && q.PageSize >= 1 && q.PageSize <= 100 && q.AccountID >= 0
}

func automationStateFilter(value string) bool {
	switch value {
	case "", "scheduled", "pausing", "paused", "restoring", "awaiting_probe", "completed", "skipped", "canceled", "review":
		return true
	default:
		return false
	}
}

func automationActionFilter(value string) bool {
	switch value {
	case "", "policy_saved", "plan_saved", "plan_canceled", "pause_applied", "pause_skipped", "restore_requested",
		"restore_applied", "restore_skipped", "admission_held", "admission_passed", "admission_blocked", "promotion_applied":
		return true
	default:
		return false
	}
}

func writeAutomationAudit(ctx context.Context, tx *sql.Tx, entry AutomationAudit) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO sources_ops_automation_audit
		(plan_id,account_id,actor_id,policy_revision,action,reason,previous_concurrency,new_concurrency)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, entry.PlanID, entry.AccountID, entry.ActorID, entry.PolicyRevision,
		entry.Action, entry.Reason, entry.PreviousConcurrency, entry.NewConcurrency)
	return err
}

func auditAutomationPlan(ctx context.Context, tx *sql.Tx, plan AutomationPlan, actor *int64, action, reason string) error {
	return writeAutomationAudit(ctx, tx, AutomationAudit{PlanID: &plan.ID, AccountID: &plan.AccountID,
		ActorID: actor, PolicyRevision: plan.PolicyRevision, Action: action, Reason: reason})
}

func (s *AccountOperationsService) ListAutomationPlans(ctx context.Context, q AutomationQuery) ([]AutomationPlan, int64, error) {
	if !q.validPage() || !automationStateFilter(q.State) || (q.Kind != "" && q.Kind != "timer" && q.Kind != "admission") {
		return nil, 0, errAutomationInvalid
	}
	out := []AutomationPlan{}
	total, err := pageAutomationRows(ctx, s.db, `sources_ops_automation_plans`, automationPlanFields,
		`($1=0 OR account_id=$1) AND ($2='' OR state=$2) AND ($3='' OR kind=$3)`, q, []any{q.AccountID, q.State, q.Kind},
		func(rows *sql.Rows) error {
			item, err := scanAutomationPlan(rows)
			if err == nil {
				out = append(out, item)
			}
			return err
		})
	return out, total, err
}

func (s *AccountOperationsService) ListAutomationAudit(ctx context.Context, q AutomationQuery) ([]AutomationAudit, int64, error) {
	if !q.validPage() || !automationActionFilter(q.Action) {
		return nil, 0, errAutomationInvalid
	}
	out := []AutomationAudit{}
	total, err := pageAutomationRows(ctx, s.db, `sources_ops_automation_audit`,
		`id,plan_id,account_id,actor_id,policy_revision,action,reason,previous_concurrency,new_concurrency,created_at`,
		`($1=0 OR account_id=$1) AND ($2='' OR action=$2)`, q, []any{q.AccountID, q.Action},
		func(rows *sql.Rows) error {
			var item AutomationAudit
			if err := rows.Scan(&item.ID, &item.PlanID, &item.AccountID, &item.ActorID, &item.PolicyRevision,
				&item.Action, &item.Reason, &item.PreviousConcurrency, &item.NewConcurrency, &item.CreatedAt); err != nil {
				return err
			}
			out = append(out, item)
			return nil
		})
	return out, total, err
}

func (s *AccountOperationsService) ListAutomationAccounts(ctx context.Context, q AutomationQuery) ([]AutomationAccountOption, int64, error) {
	q.Search = strings.TrimSpace(q.Search)
	if !q.validPage() || utf8.RuneCountInString(q.Search) > 80 || (q.AuthType != "" && !automationAuthType(q.AuthType)) {
		return nil, 0, errAutomationInvalid
	}
	out := []AutomationAccountOption{}
	total, err := pageAutomationRows(ctx, s.db, `accounts`, `id,name,type,schedulable`,
		`deleted_at IS NULL AND ($1=0 OR id=$1) AND ($2='' OR type=$2) AND ($3='' OR strpos(lower(name),lower($3))>0)`,
		q, []any{q.AccountID, q.AuthType, q.Search}, func(rows *sql.Rows) error {
			var item AutomationAccountOption
			if err := rows.Scan(&item.ID, &item.Name, &item.AuthType, &item.Schedulable); err != nil {
				return err
			}
			out = append(out, item)
			return nil
		})
	return out, total, err
}

// All fragments are internal constants. Filter values are always bound.
func pageAutomationRows(ctx context.Context, db *sql.DB, table, fields, filter string, q AutomationQuery, args []any, visit func(*sql.Rows) error) (_ int64, retErr error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return 0, err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	var total int64
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM `+table+` WHERE `+filter, args...).Scan(&total); err != nil {
		return 0, err
	}
	bounds := fmt.Sprintf(` ORDER BY id DESC LIMIT $%d OFFSET $%d`, len(args)+1, len(args)+2)
	args = append(args, q.PageSize, (q.Page-1)*q.PageSize)
	rows, err := tx.QueryContext(ctx, `SELECT `+fields+` FROM `+table+` WHERE `+filter+bounds, args...)
	if err != nil {
		return 0, err
	}
	defer dbcleanup.Close(rows, &retErr)
	for rows.Next() {
		if err = visit(rows); err != nil {
			return 0, err
		}
	}
	if err = rows.Err(); err != nil {
		return 0, err
	}
	return total, tx.Commit()
}

func (s *AccountOperationsService) AutomationOptions(ctx context.Context) (_ AutomationOptions, retErr error) {
	out := AutomationOptions{Groups: []AutomationOption{}, Banks: []AutomationOption{}}
	rows, err := s.db.QueryContext(ctx, `SELECT 'group' AS kind,id,name FROM groups WHERE deleted_at IS NULL AND status=$1 AND platform=$2
		UNION ALL SELECT 'bank',id,name FROM sources_probe_banks ORDER BY kind,name,id`, StatusActive, PlatformOpenAI)
	if err != nil {
		return out, err
	}
	defer dbcleanup.Close(rows, &retErr)
	for rows.Next() {
		var kind string
		var opt AutomationOption
		if err := rows.Scan(&kind, &opt.ID, &opt.Name); err != nil {
			return out, err
		}
		if kind == "bank" {
			out.Banks = append(out.Banks, opt)
		} else {
			out.Groups = append(out.Groups, opt)
		}
	}
	return out, rows.Err()
}
