package service

import (
	"context"
	"database/sql"
	"fmt"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// claimRefundOrder 与申请发票、开票按相同顺序锁支付行。拿锁后另起一条
// READ COMMITTED 查询，才能看到等待期间提交的发票占用。余额扣回和回执同事务提交，网关调用留在提交后。
func (s *PaymentService) claimRefundOrder(ctx context.Context, oid int64, plan *RefundPlan, configure func(*dbent.PaymentOrderUpdate)) error {
	postgres := paymentAuditDialect(s.entClient) == dialect.Postgres
	opts := &sql.TxOptions{}
	if postgres {
		opts.Isolation = sql.LevelReadCommitted
	}
	tx, err := s.entClient.BeginTx(ctx, opts)
	if err != nil {
		return fmt.Errorf("begin refund claim: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// A failed claim must not leak an uncommitted timestamp or debit
	// into a caller that subsequently retries the same plan.
	var staged RefundPlan
	if plan != nil {
		staged = *plan
	}
	if postgres || plan != nil {
		q := tx.PaymentOrder.Query().Where(paymentorder.IDEQ(oid))
		if postgres {
			q = q.ForUpdate()
		}
		current, err := q.Only(ctx)
		if dbent.IsNotFound(err) {
			return infraerrors.Conflict("CONFLICT", "order status changed")
		}
		if err != nil {
			return fmt.Errorf("lock refund order: %w", err)
		}
		if plan != nil {
			old := plan.Order
			if !current.UpdatedAt.Equal(old.UpdatedAt) && (current.Status != OrderStatusRefundRequested || old.Status != OrderStatusCompleted) {
				return infraerrors.Conflict("CONFLICT", "order status changed")
			}
			staged.Order = current
		}
	}
	claimed, err := hasActiveInvoiceClaim(ctx, tx, oid)
	if err != nil {
		return fmt.Errorf("check invoice claim: %w", err)
	}
	if claimed {
		return infraerrors.Conflict("ORDER_INVOICE_CONFLICT", "该订单开票申请处理中或已开票，无法退款")
	}
	update := tx.PaymentOrder.Update().Where(paymentorder.IDEQ(oid))
	configure(update)
	n, err := update.Save(ctx)
	if err != nil {
		return fmt.Errorf("update refund order: %w", err)
	}
	if n == 0 {
		return infraerrors.Conflict("CONFLICT", "order status changed")
	}
	if plan != nil {
		// Preserve the pre-claim status for an explicit rejection, but
		// match late responses against this dispatch generation.
		if staged.Order.OrderType == payment.OrderTypeBalance {
			claimedOrder, readErr := tx.PaymentOrder.Get(ctx, oid)
			if readErr != nil {
				return readErr
			}
			staged.Order.UpdatedAt = claimedOrder.UpdatedAt
		}
		if err = s.stageRefund(dbent.NewTxContext(ctx, tx), tx, &staged); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit refund claim: %w", err)
	}
	if plan != nil {
		*plan = staged
	}
	return nil
}

func hasActiveInvoiceClaim(ctx context.Context, tx *dbent.Tx, oid int64) (bool, error) {
	exists := func(query string, args ...any) (bool, error) {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return false, err
		}
		defer func() { _ = rows.Close() }()
		return entsql.ScanBool(rows)
	}
	// 原版 SQLite 测试仅创建 Ent 表。PostgreSQL 缺少发票表时必须中止退款。
	if paymentAuditDialect(tx.Client()) == dialect.SQLite {
		installed, err := exists(`SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type='table' AND name='sources_invoice_orders')`)
		if err != nil || !installed {
			return false, err
		}
	}
	return exists(`SELECT EXISTS (SELECT 1 FROM sources_invoice_orders WHERE order_id=$1 AND released_at IS NULL)`, oid)
}
