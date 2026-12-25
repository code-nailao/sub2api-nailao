package repository

import (
	"context"
	"database/sql"
	"time"

	"entgo.io/ent/dialect"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/shopspring/decimal"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
)

// The SQL function rechecks the balance after a concurrent transfer. Its
// second statement sees the new scope even if registration waited on a lock.
func (r *userRepository) RegisterPersonalSpend(ctx context.Context, userID int64, id string, keyID int64, correlation string) (bool, int, func(bool), error) {
	if r.client.Driver().Dialect() != dialect.Postgres {
		return false, 0, func(bool) {}, nil
	}
	db, ok := r.sql.(*sql.DB)
	if !ok {
		return false, 0, nil, service.ErrBillingServiceUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	owner, err := reserveSpendOwner(ctx, db)
	if err != nil {
		return false, 0, nil, service.ErrBillingServiceUnavailable.WithCause(err)
	}
	var funded sql.NullBool
	// A downstream cancellation must not invalidate unrelated live requests
	// or strand a committed marker before the handler receives its release.
	register, cancelRegister := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancelRegister()
	err = db.QueryRowContext(register, "SELECT sources_register_personal_spend($1,$2,$3,$4,$5)", userID, id, owner.key, keyID, correlation).Scan(&funded)
	if err != nil {
		// A lost reply may hide a committed INSERT. The caller has not
		// received its handle, so only this exact unsent marker can be closed.
		reconcileUnreturnedSpend(db, userID, id, owner.key)
		owner.release(db, true)
		return false, 0, nil, service.ErrBillingServiceUnavailable.WithCause(err)
	}
	if !funded.Valid {
		owner.release(db, false)
		return false, 0, nil, service.ErrInsufficientBalance
	}
	return funded.Bool, owner.pid, func(broken bool) { owner.release(db, broken) }, nil
}

func reconcileUnreturnedSpend(db *sql.DB, userID int64, id string, owner int64) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	// An absent or still uncommitted row is safe to leave for the ordinary
	// orphan sweep after the final owner reference drains.
	_, _ = db.ExecContext(ctx, `SELECT sources_close_personal_spend(user_id,request_id,false)
	FROM sources_personal_spends WHERE user_id=$1 AND request_id=$2
	AND owner_lock=$3 AND phase='admitted'`, userID, id, owner)
}

func (r *userRepository) FinishPersonalSpend(ctx context.Context, userID int64, id string, rejected bool) error {
	if r.client.Driver().Dialect() != dialect.Postgres {
		return nil
	}
	_, err := r.sql.ExecContext(ctx, "SELECT sources_finish_personal_spend($1,$2,$3)", userID, id, rejected)
	return err
}

func (r *userRepository) DispatchPersonalSpend(ctx context.Context, userID int64, id string, seq int64, pid int) error {
	if r.client.Driver().Dialect() != dialect.Postgres {
		return nil
	}
	// Neither a stale goroutine nor another account can reuse a sent marker.
	// A later turn must point at the exact preceding, verified attempt.
	res, err := r.sql.ExecContext(ctx, `WITH admitted AS (
	UPDATE sources_personal_spends p SET phase='sent',dispatch_seq=$3,updated_at=clock_timestamp()
	WHERE user_id=$1 AND request_id=$2 AND dispatch_seq=$3::bigint-1
	AND ((dispatch_seq=0 AND phase='admitted') OR (phase IN ('sent','charged') AND EXISTS(
	SELECT 1 FROM sources_personal_dispatches d WHERE d.user_id=p.user_id AND d.request_id=p.request_id
	AND d.seq=p.dispatch_seq AND d.outcome IN ('unsent','rejected','stream_rejected','next'))))
	AND owner_lock IS NOT NULL AND NOT pg_try_advisory_xact_lock(owner_lock)
	AND EXISTS (SELECT 1 FROM pg_locks l WHERE l.pid=$4 AND l.locktype='advisory' AND l.granted AND l.objsubid=1
	  AND l.classid::bigint=((p.owner_lock >> 32) & 4294967295) AND l.objid::bigint=(p.owner_lock & 4294967295))
	RETURNING user_id,request_id,dispatch_seq)
	INSERT INTO sources_personal_dispatches(user_id,request_id,seq,outcome)
	SELECT user_id,request_id,dispatch_seq,'sent' FROM admitted`, userID, id, seq, pid)
	if err != nil {
		return service.ErrBillingServiceUnavailable.WithCause(err)
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return service.ErrBillingServiceUnavailable
	}
	return nil
}

func (r *userRepository) ObservePersonalSpend(ctx context.Context, userID int64, id string, seq int64, outcome string, status int) error {
	if r.client.Driver().Dialect() != dialect.Postgres {
		return nil
	}
	res, err := r.sql.ExecContext(ctx, `WITH attempt AS (
	UPDATE sources_personal_dispatches SET outcome=$4,status_code=coalesce(nullif($5::int,0),status_code),
	updated_at=clock_timestamp() WHERE user_id=$1 AND request_id=$2 AND seq=$3
	AND ((outcome='sent' AND $4 IN ('received','rejected','unsent','unknown')) OR
	(outcome='received' AND $4 IN ('next','stream_rejected')))
	RETURNING user_id,request_id,seq)
	UPDATE sources_personal_spends p SET phase=CASE WHEN $4='unknown' THEN 'unknown' ELSE phase END,
	updated_at=clock_timestamp() FROM attempt d WHERE p.user_id=d.user_id AND p.request_id=d.request_id
	AND p.dispatch_seq=d.seq AND phase IN ('sent','charged')`, userID, id, seq, outcome, status)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return service.ErrBillingServiceUnavailable
	}
	return nil
}

// Protect the remaining personal balance after a partial team transfer.
// Ordinary personal accounts retain their original first-request policy.
// The marker is already committed, so a transfer cannot begin while we
// identify the funding scope and serialize simultaneous priced admissions.
func (r *userRepository) CheckPersonalEstimate(ctx context.Context, userID int64, id string, estimate float64) (retErr error) {
	if r.client.Driver().Dialect() != dialect.Postgres {
		return nil
	}
	db, ok := r.sql.(*sql.DB)
	if !ok {
		return service.ErrBillingServiceUnavailable
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return service.ErrBillingServiceUnavailable.WithCause(err)
	}
	defer dbcleanup.Rollback(tx, &retErr)
	var current decimal.Decimal
	err = tx.QueryRowContext(ctx, `SELECT balance FROM users WHERE id=$1 AND deleted_at IS NULL AND status='active' FOR NO KEY UPDATE`, userID).Scan(&current)
	if err != nil {
		return service.ErrBillingServiceUnavailable.WithCause(err)
	}
	value := decimal.NewFromFloat(estimate).RoundUp(service.UsageBillingMonetaryScale)
	result, err := tx.ExecContext(ctx, `UPDATE sources_personal_spends SET estimate=greatest(estimate,$3)
 WHERE user_id=$1 AND request_id=$2 AND greatest(estimate,$3)+(SELECT coalesce(sum(estimate),0)
 FROM sources_personal_spends WHERE user_id=$1 AND request_id<>$2) <= $4`, userID, id, value, current)
	if err != nil {
		return service.ErrBillingServiceUnavailable.WithCause(err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return service.ErrBillingServiceUnavailable.WithCause(err)
	}
	if n != 1 {
		return service.ErrInsufficientBalance
	}
	return tx.Commit()
}
