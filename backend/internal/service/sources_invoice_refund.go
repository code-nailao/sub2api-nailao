package service

import (
	"context"
	"database/sql"
	"fmt"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// claimRefundOrder 与申请发票、开票按相同顺序锁支付行。拿锁后另起一条
// READ COMMITTED 查询，才能看到等待期间提交的发票占用。扣款和网关调用留在提交后。
func (s *PaymentService) claimRefundOrder(ctx context.Context, oid int64, configure func(*dbent.PaymentOrderUpdate)) error {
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

	if postgres {
		_, err = tx.PaymentOrder.Query().Where(paymentorder.IDEQ(oid)).ForUpdate().OnlyID(ctx)
		if dbent.IsNotFound(err) {
			return infraerrors.Conflict("CONFLICT", "order status changed")
		}
		if err != nil {
			return fmt.Errorf("lock refund order: %w", err)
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
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit refund claim: %w", err)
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
