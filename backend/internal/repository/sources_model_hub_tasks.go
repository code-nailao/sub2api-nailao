package repository

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"regexp"

	"github.com/Wei-Shaw/sub2api/internal/service"
	hub "sources.local/modelhub"
)

var _ service.HubLedger = (*usageBillingRepository)(nil)

const hubColumns = `id,user_id,api_key_id,group_id,account_id,account_ref,capability,path,model,
    stream,fingerprint,rate,hold,max_cost,account_rate,account_default,account_concurrency,user_concurrency,
    state,upstream_id,poll_origin,reason,result,cost,actual,expires_at,outputs,attempts,next_at,created_at,updated_at`
const hubSelect = "SELECT " + hubColumns + " FROM sources_model_hub_tasks"

func scanHubTask(row rowScanner) (*service.HubTask, error) {
	var t service.HubTask
	err := row.Scan(&t.ID, &t.UserID, &t.KeyID, &t.GroupID, &t.AccountID, &t.AccountRef, &t.Capability, &t.Path, &t.Model,
		&t.Stream, &t.Fingerprint, &t.Rate, &t.Hold, &t.MaxCost, &t.AccountRate, &t.AccountDefault, &t.AccountConcurrency, &t.UserConcurrency,
		&t.State, &t.UpstreamID, &t.PollOrigin, &t.Reason, &t.Result, &t.Cost, &t.Actual, &t.ExpiresAt, &t.Outputs, &t.Attempts, &t.NextAt, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrHubMissing
	}
	if isUniqueViolation(err) {
		return nil, service.ErrHubConflict
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *usageBillingRepository) HubGet(ctx context.Context, id string) (*service.HubTask, error) {
	return scanHubTask(r.db.QueryRowContext(ctx, hubSelect+" WHERE id=$1", id))
}

func (r *usageBillingRepository) HubDue(ctx context.Context, limit int) ([]service.HubTask, error) {
	return r.hubList(ctx, hubSelect+` WHERE state IN ('reserved','sending','running')
        AND next_at<=NOW() ORDER BY next_at,id LIMIT $1`, limit)
}

func (r *usageBillingRepository) HubReview(ctx context.Context, limit int, before string) ([]service.HubTask, error) {
	// Stable ordering across operator actions. The cursor can itself be settled
	// between pages and still marks the same place in the queue.
	return r.hubList(ctx, hubSelect+` WHERE state='review'
    AND ($2::text='' OR (created_at,id) < (SELECT created_at,id FROM sources_model_hub_tasks WHERE id=$2))
    ORDER BY created_at DESC,id DESC LIMIT $1`, limit, before)
}

func (r *usageBillingRepository) hubList(ctx context.Context, query string, limit int, args ...any) ([]service.HubTask, error) {
	rows, err := r.db.QueryContext(ctx, query, append([]any{max(0, limit)}, args...)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	tasks := make([]service.HubTask, 0)
	for rows.Next() {
		t, err := scanHubTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, *t)
	}
	return tasks, rows.Err()
}

// An idempotent retry can select a different account or see a price change.
// It must retrieve the first reservation, never replace its authorization.
func hubSameRequest(a, b *service.HubTask) bool {
	return a.ID == b.ID && a.UserID == b.UserID && a.KeyID == b.KeyID && a.GroupID == b.GroupID &&
		a.Fingerprint == b.Fingerprint && a.Capability == b.Capability && a.Model == b.Model && a.Path == b.Path && a.Stream == b.Stream
}

func lockHubTask(ctx context.Context, tx *sql.Tx, t *service.HubTask) (*service.HubTask, error) {
	saved, err := scanHubTask(tx.QueryRowContext(ctx, hubSelect+" WHERE id=$1 FOR UPDATE", t.ID))
	if err != nil {
		return nil, err
	}
	if !hubSameRequest(saved, t) || t.AccountID != saved.AccountID || t.AccountRef != saved.AccountRef ||
		t.AccountRate != saved.AccountRate || t.AccountDefault != saved.AccountDefault || t.Rate != saved.Rate ||
		t.MaxCost != saved.MaxCost || t.Hold != saved.Hold || !t.CreatedAt.Equal(saved.CreatedAt) ||
		(saved.UpstreamID != "" && t.UpstreamID != saved.UpstreamID) ||
		(saved.PollOrigin != "" && t.PollOrigin != saved.PollOrigin) {
		return nil, service.ErrHubConflict
	}
	return saved, nil
}

var hubAudit = regexp.MustCompile(`^admin:(query|bind|release):[1-9][0-9]*:[a-f0-9]{64}$`)
var hubReason = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{0,128}$`)

func hubValidOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && origin == "https://"+u.Host
}

// The version also guards same-state updates (including polling and review).
// A late response must not overwrite a newer receipt or reopen a terminal task.
func writeHubTask(ctx context.Context, tx *sql.Tx, saved, t *service.HubTask, state string, logID *int64) (*service.HubTask, error) {
	if !t.UpdatedAt.Equal(saved.UpdatedAt) || t.Attempts < saved.Attempts || t.Outputs < 0 ||
		!hubReason.MatchString(t.Reason) || (t.UpstreamID != "" && !hub.ValidID(t.UpstreamID)) || !hubValidOrigin(t.PollOrigin) {
		return nil, service.ErrHubConflict
	}
	if !service.HubCostMatches(saved.Cost, t.Cost) {
		return nil, service.ErrHubConflict
	}
	if saved.State == "review" && t.ReviewAudit == "" {
		return nil, service.ErrHubConflict
	}
	if t.ReviewAudit != "" {
		if saved.State != "review" || !hubAudit.MatchString(t.ReviewAudit) {
			return nil, service.ErrHubConflict
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sources_model_hub_review_events(task_id,audit,state)
            VALUES ($1,$2,$3)`, t.ID, t.ReviewAudit, state); err != nil {
			return nil, err
		}
	}
	return scanHubTask(tx.QueryRowContext(ctx, `UPDATE sources_model_hub_tasks SET
        state=$2,upstream_id=$3,poll_origin=$4,reason=$5,result=$6,cost=$7,actual=$8,expires_at=$9,
        outputs=$10,attempts=$11,next_at=$12,usage_log_id=$13,
        updated_at=GREATEST(clock_timestamp(),updated_at+interval '1 microsecond')
        WHERE id=$1 RETURNING `+hubColumns, t.ID, state, t.UpstreamID, t.PollOrigin, t.Reason, t.Result,
		t.Cost, t.Actual, t.ExpiresAt, t.Outputs, t.Attempts, t.NextAt, logID))
}

func (r *usageBillingRepository) HubUpdate(ctx context.Context, t *service.HubTask, from string) error {
	if t == nil {
		return service.ErrHubConflict
	}
	switch from {
	case "reserved":
		if t.State != "sending" || t.UpstreamID != "" {
			return service.ErrHubConflict
		}
	case "sending", "running", "review":
		if t.State != "running" && t.State != "review" || t.State == "running" && t.UpstreamID == "" {
			return service.ErrHubConflict
		}
	default:
		return service.ErrHubConflict
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	saved, err := lockHubTask(ctx, tx, t)
	if err != nil {
		return err
	}
	if saved.State != from {
		return service.ErrHubConflict
	}
	next := *t
	next.Actual = saved.Actual

	updated, err := writeHubTask(ctx, tx, saved, &next, t.State, nil)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	*t = *updated
	return nil
}
