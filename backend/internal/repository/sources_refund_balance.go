package repository

import (
	"context"
	"errors"

	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
)

// The order and invoice checks already hold the order lock in this transaction.
// A separate statement after the user lock observes concurrent admissions.
func (r *userRepository) HoldRefundBalance(ctx context.Context, id int64, amount float64, force bool) (float64, error) {
	tx := dbent.TxFromContext(ctx)
	if tx == nil {
		return 0, errors.New("refund requires order transaction")
	}
	if _, err := tx.User.Query().Where(user.IDEQ(id), user.RoleNEQ("team_wallet")).ForUpdate().OnlyID(ctx); err != nil {
		return 0, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT sources_personal_spend_busy($1)
 OR EXISTS(SELECT 1 FROM batch_image_jobs WHERE user_id=$1 AND status NOT IN ('completed','failed','cancelled','output_deleted'))`, id)
	if err != nil {
		return 0, err
	}
	busy, scanErr := entsql.ScanBool(rows)
	if err = rows.Close(); err != nil {
		return 0, err
	}
	if scanErr != nil {
		return 0, scanErr
	}
	if busy {
		return 0, sourcesteams.ErrBusy
	}
	if force {
		return r.DeductAvailableBalance(ctx, id, amount)
	}
	result, err := tx.ExecContext(ctx, `UPDATE users SET balance=balance-$2,updated_at=now()
 WHERE id=$1 AND deleted_at IS NULL AND role<>'team_wallet' AND balance>=$2 AND frozen_balance=0`, id, amount)
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if n != 1 {
		return 0, service.ErrRefundShortfall
	}
	return amount, nil
}

// A returned hold is never a new recharge or a bonus.
func (r *userRepository) ReturnRefundBalance(ctx context.Context, id int64, amount float64) error {
	n, err := clientFromContext(ctx, r.client).User.Update().Where(user.IDEQ(id), user.RoleNEQ("team_wallet")).AddBalance(amount).Save(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return service.ErrUserNotFound
	}
	return nil
}
