package sourcesinvoices

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var (
	errConfirmFee       = errors.New("请确认从余额扣除本次开票费用")
	errLowBalance       = errors.New("当前余额不足，申请未提交")
	errAlreadySubmitted = errors.New("该申请已经提交，请核对开票记录")
)

type authInvalidator interface {
	InvalidateAuthCacheByUserID(context.Context, int64)
}
type balanceInvalidator interface {
	InvalidateUserBalance(context.Context, int64) error
}

func (h *Handler) WithBalanceCaches(balance balanceInvalidator, auth authInvalidator) *Handler {
	h.balanceCache = balance
	h.authCache = auth
	return h
}

// Eviction is safe even for an ambiguous commit. Never repeat the charge.
func (h *Handler) invalidateBalance(ctx context.Context, uid int64) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if h.balanceCache != nil {
		_ = h.balanceCache.InvalidateUserBalance(ctx, uid)
	}
	if h.authCache != nil {
		h.authCache.InvalidateAuthCacheByUserID(ctx, uid)
	}
}

// Only called after inserting a new invoice or winning its pending -> rejected
// transition. Never accept a delta from a client. Both mutations share the
// invoice transaction and use the existing wallet and balance history.
func changeInvoiceBalance(ctx context.Context, tx *sql.Tx, uid, id, fee int64, refund bool) error {
	if fee <= 0 {
		return errInput
	}
	delta, kind := -fee, service.RedeemTypeInvoiceFee
	if refund {
		delta, kind = fee, service.RedeemTypeInvoiceRefund
	}
	// Express the amount as an exact decimal. A frozen amount was already
	// deducted when the corresponding hold was created.
	res, err := tx.ExecContext(ctx, `UPDATE users SET balance=balance+$2::numeric/100,updated_at=now()
     WHERE id=$1 AND deleted_at IS NULL AND balance <> 'NaN'::numeric
       AND ($2::numeric>0 OR (status='active' AND balance >= (-$2::numeric/100)))`, uid, delta)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		if refund {
			return sql.ErrNoRows
		}
		return errLowBalance
	}
	code, err := service.GenerateRedeemCode()
	if err != nil {
		return err
	}
	var event int64
	if err = tx.QueryRowContext(ctx, `INSERT INTO redeem_codes(code,type,value,status,used_by,used_at,notes)
      VALUES ($1,$2,$3::numeric/100,'used',$4,now(),$5) RETURNING id`,
		code, kind, delta, uid, fmt.Sprintf("#%d", id)).Scan(&event); err != nil {
		return err
	}
	query := `UPDATE sources_invoices SET fee_debit_id=$1
   WHERE id=$2 AND user_id=$3 AND fee_cents=$4 AND status='pending'
     AND fee_debit_id IS NULL AND fee_refund_id IS NULL`
	if refund {
		query = `UPDATE sources_invoices SET fee_refund_id=$1
   WHERE id=$2 AND user_id=$3 AND fee_cents=$4 AND status='rejected'
     AND fee_debit_id IS NOT NULL AND fee_refund_id IS NULL`
	}
	res, err = tx.ExecContext(ctx, query, event, id, uid, fee)
	if err != nil {
		return err
	}
	n, err = res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errReviewed
	}
	// Repair authentication caches after a lost post-commit notification,
	// using the existing durable queue for balance-only changes.
	_, err = tx.ExecContext(ctx, "SELECT enqueue_auth_cache_invalidation(key) FROM api_keys WHERE user_id=$1 AND deleted_at IS NULL", uid)
	return err
}
