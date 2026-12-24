//go:build unit && integration

package service

import (
	"context"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestInvoiceRefundPostgres(t *testing.T) {
	client := verifiedPostgres(t)
	t.Run("missing invoice table blocks refunds", func(t *testing.T) {
		f := newInvoiceRefundFixture(t, client, "missing-invoices")
		require.ErrorContains(t, f.request(t.Context()), "check invoice claim")
		require.ErrorContains(t, f.execute(t.Context()), "check invoice claim")
		f.requireUnchanged(t)
	})

	raw, err := migrations.FS.ReadFile("281_sources_invoices.sql")
	require.NoError(t, err)
	_, err = client.ExecContext(t.Context(), string(raw))
	require.NoError(t, err)

	for _, role := range []string{"user", "admin"} {
		t.Run(role+" waits for invoice", func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			f := newInvoiceRefundFixture(t, client, "invoice-"+role)
			refund := f.request
			if role == "admin" {
				refund = f.execute
			}

			// 模拟发票申请已锁住订单、尚未写入占用的窗口。
			tx, err := client.Tx(ctx)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback() }()
			_, err = tx.PaymentOrder.Query().Where(paymentorder.IDEQ(f.order.ID)).ForUpdate().OnlyID(ctx)
			require.NoError(t, err)
			holderRows, err := tx.QueryContext(ctx, `SELECT pg_backend_pid()`)
			require.NoError(t, err)
			require.True(t, holderRows.Next())
			var holder int
			require.NoError(t, holderRows.Scan(&holder))
			require.NoError(t, holderRows.Close())
			done := make(chan error, 1)
			go func() { done <- refund(ctx) }()
			require.Eventually(t, func() bool {
				// Observe this exact lock holder. The server may truncate SQL text.
				rows, err := client.QueryContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity
 WHERE datname=current_database() AND wait_event_type='Lock'
 AND $1=ANY(pg_blocking_pids(pid)))`, holder)
				if err != nil {
					return false
				}
				defer func() { _ = rows.Close() }()
				waiting, err := entsql.ScanBool(rows)
				return err == nil && waiting
			}, 5*time.Second, 10*time.Millisecond)

			_, err = tx.ExecContext(ctx, `WITH invoice AS (
				INSERT INTO sources_invoices(user_id, header, amount_cents, email)
				SELECT user_id, '{}', (pay_amount*100)::bigint, user_email FROM payment_orders WHERE id=$1
				RETURNING id, amount_cents)
				INSERT INTO sources_invoice_orders(invoice_id, order_id, order_no, paid_cents)
				SELECT i.id, p.id, p.out_trade_no, i.amount_cents FROM invoice i, payment_orders p WHERE p.id=$1`, f.order.ID)
			require.NoError(t, err)
			require.NoError(t, tx.Commit())
			requireInvoiceRefundConflict(t, <-done)
			f.requireUnchanged(t)

			if role == "user" {
				_, err = client.ExecContext(ctx, `UPDATE sources_invoices SET status='issued', number='test',
					reviewed_by=user_id, reviewed_at=now() WHERE user_id=$1`, f.order.UserID)
				require.NoError(t, err)
				requireInvoiceRefundConflict(t, f.request(ctx))
				requireInvoiceRefundConflict(t, f.execute(ctx))
				f.requireUnchanged(t)
				return
			}

			_, err = client.ExecContext(ctx, `WITH rejected AS (
				UPDATE sources_invoices SET status='rejected', reason='test', reviewed_by=user_id, reviewed_at=now()
				WHERE user_id=$1 RETURNING id)
				UPDATE sources_invoice_orders SET released_at=now() WHERE invoice_id IN (SELECT id FROM rejected)`, f.order.UserID)
			require.NoError(t, err)
			require.NoError(t, f.request(ctx))
			require.NoError(t, f.execute(ctx))
			order, err := client.PaymentOrder.Get(ctx, f.order.ID)
			require.NoError(t, err)
			require.Equal(t, OrderStatusRefunded, order.Status)
			require.Equal(t, 1, f.wallet.deductCalls)
			require.Zero(t, f.wallet.balance)
			require.Equal(t, 1, countRefundAuditsForTest(t, ctx, client, f.order.ID, "REFUND_DISPATCH"))
			require.Equal(t, 1, countRefundAuditsForTest(t, ctx, client, f.order.ID, "REFUND_SUCCESS"))
			require.Equal(t, 1, f.provider.refundCalls)
		})
	}

	t.Run("failed commit prevents side effects", func(t *testing.T) {
		ctx := t.Context()
		f := newInvoiceRefundFixture(t, client, "refund-commit")
		// This fixture must perform a real transactional debit: a counter cannot
		// be rolled back when the deferred constraint aborts COMMIT.
		require.NoError(t, client.User.UpdateOneID(f.order.UserID).SetBalance(f.order.Amount).Exec(ctx))
		attempted := 0
		f.svc.userRepo = &mockUserRepo{
			getByIDUser: &User{ID: f.order.UserID, Balance: f.order.Amount},
			deductAvailableBalanceFn: func(ctx context.Context, id int64, value float64) (float64, error) {
				tx := dbent.TxFromContext(ctx)
				require.NotNil(t, tx)
				attempted++
				require.NoError(t, tx.User.UpdateOneID(id).AddBalance(-value).Exec(ctx))
				require.Zero(t, tx.User.GetX(ctx, id).Balance)
				return value, nil
			},
		}
		_, err := client.ExecContext(ctx, `CREATE FUNCTION reject_claim() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN RAISE EXCEPTION 'reject commit'; END $$;
			CREATE CONSTRAINT TRIGGER reject_claim AFTER UPDATE ON payment_orders
			DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_claim()`)
		require.NoError(t, err)
		require.ErrorContains(t, f.request(ctx), "commit refund claim")
		require.ErrorContains(t, f.execute(ctx), "commit refund claim")
		require.Equal(t, 1, attempted)
		require.Equal(t, f.order.Amount, client.User.GetX(ctx, f.order.UserID).Balance)
		require.Zero(t, countRefundAuditsForTest(t, ctx, client, f.order.ID, "REFUND_DISPATCH"))
		require.Zero(t, countRefundAuditsForTest(t, ctx, client, f.order.ID, "REFUND_SUCCESS"))
		f.requireUnchanged(t)
	})
}
