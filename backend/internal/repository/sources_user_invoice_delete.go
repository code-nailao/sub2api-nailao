package repository

import (
	"context"
	"fmt"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/user"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 必须使用删除事务的 client，用户行锁一直持有到调用方提交或回滚。
func guardUserDeletionForInvoiceFees(ctx context.Context, exec *dbent.Client, id int64) error {
	exists := func(query string, args ...any) (bool, error) {
		rows, err := exec.QueryContext(ctx, query, args...)
		if err != nil {
			return false, err
		}
		defer func() { _ = rows.Close() }()
		return entsql.ScanBool(rows)
	}

	if exec.Driver().Dialect() == dialect.SQLite {
		// 原版 SQLite 测试只创建 Ent 表。
		installed, err := exists(`SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type='table' AND name='sources_invoices')`)
		if err != nil || !installed {
			return err
		}
	} else {
		// 与开票扣款的 UPDATE users 串行化。READ COMMITTED 下须在拿锁后
		// 另起查询，才能看到等待期间提交的申请。
		if _, err := exec.User.Query().Where(user.IDEQ(id)).ForUpdate().OnlyID(ctx); err != nil {
			return translatePersistenceError(err, service.ErrUserNotFound, nil)
		}
	}

	pending, err := exists(`SELECT EXISTS (
		SELECT 1 FROM sources_invoices WHERE user_id=$1 AND status='pending' AND fee_cents>0
	)`, id)
	if err != nil {
		return fmt.Errorf("check pending invoice fees: %w", err)
	}
	if pending {
		return infraerrors.Conflict("USER_INVOICE_CONFLICT", "该用户有待处理的收费开票申请，请先开具或驳回后再删除用户")
	}
	return nil
}
