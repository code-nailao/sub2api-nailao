//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUserDeleteWaitsForInvoiceFeePostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	client := testEntClient(t)
	users := NewUserRepository(client, integrationDB)
	u := mustCreateUser(t, client, &service.User{Balance: 2})
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: u.ID})
	t.Cleanup(func() {
		_, _ = integrationDB.Exec("DELETE FROM sources_invoices WHERE user_id=$1", u.ID)
		_, _ = integrationDB.Exec("DELETE FROM api_keys WHERE user_id=$1", u.ID)
		_, _ = integrationDB.Exec("DELETE FROM users WHERE id=$1", u.ID)
	})

	// 模拟收费申请已经扣款但尚未提交。此时其他事务看不到申请。
	charge, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = charge.Rollback() }()
	_, err = charge.ExecContext(ctx, `INSERT INTO sources_invoices(user_id,header,amount_cents,email,fee_cents)
		VALUES ($1,'{}',100,'',100)`, u.ID)
	require.NoError(t, err)
	_, err = charge.ExecContext(ctx, "UPDATE users SET balance=balance-1 WHERE id=$1 AND deleted_at IS NULL", u.ID)
	require.NoError(t, err)

	// 按管理端的顺序先删 Key，再在同一事务中删用户。
	admin, err := client.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = admin.Rollback() }()
	opCtx := dbent.NewTxContext(ctx, admin)
	require.NoError(t, NewAPIKeyRepository(client, integrationDB).DeleteWithAudit(opCtx, key.ID))
	rows, err := admin.QueryContext(ctx, "SELECT pg_backend_pid()")
	require.NoError(t, err)
	pid, err := entsql.ScanInt64(rows)
	require.NoError(t, rows.Close())
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- users.Delete(opCtx, u.ID) }()
	require.Eventually(t, func() bool {
		var waiting bool
		err := charge.QueryRowContext(ctx, "SELECT pg_backend_pid() = ANY(pg_blocking_pids($1))", pid).Scan(&waiting)
		return err == nil && waiting
	}, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, charge.Commit())
	requirePendingInvoiceConflict(t, <-done)
	require.NoError(t, admin.Rollback())

	got, err := client.APIKey.Get(ctx, key.ID)
	require.NoError(t, err)
	require.Equal(t, key.Key, got.Key)
	saved, err := users.GetByID(ctx, u.ID)
	require.NoError(t, err)
	require.Equal(t, u.Balance-1, saved.Balance)

	// 模拟驳回退费，只有同一事务能看到申请已处理。直接注入事务 client
	// 的删除路径也须复用它查询申请，不能从连接池另取连接。
	review := testEntTx(t)
	_, err = review.ExecContext(ctx, `WITH rejected AS (
		UPDATE sources_invoices SET status='rejected', reason='test', reviewed_by=user_id, reviewed_at=now()
		WHERE user_id=$1 AND status='pending' RETURNING user_id, fee_cents
	) UPDATE users SET balance=balance+fee_cents::numeric/100
		FROM rejected WHERE users.id=rejected.user_id AND users.deleted_at IS NULL`, u.ID)
	require.NoError(t, err)
	refunded, err := review.User.Get(ctx, u.ID)
	require.NoError(t, err)
	require.Equal(t, u.Balance, refunded.Balance)
	require.NoError(t, NewUserRepository(review.Client(), integrationDB).Delete(ctx, u.ID))
}
