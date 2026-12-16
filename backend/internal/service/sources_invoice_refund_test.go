//go:build unit

package service

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type invoiceRefundFixture struct {
	svc      *PaymentService
	order    *dbent.PaymentOrder
	plan     *RefundPlan
	wallet   *refundHoldWallet
	provider *successRefundProviderTestDouble
}

func newInvoiceRefundFixture(t *testing.T, client *dbent.Client, suffix string) *invoiceRefundFixture {
	t.Helper()
	ctx := t.Context()
	order := createCompletedRefundableOrderForTest(t, ctx, client, suffix)
	id, err := strconv.ParseInt(*order.ProviderInstanceID, 10, 64)
	require.NoError(t, err)
	require.NoError(t, client.PaymentProviderInstance.UpdateOneID(id).SetAllowUserRefund(true).Exec(ctx))

	wallet := &refundHoldWallet{balance: order.Amount}
	provider := &successRefundProviderTestDouble{}
	t.Cleanup(replacePaymentProviderFactoryForTest(t, provider))
	svc := &PaymentService{entClient: client, userRepo: wallet.repo(order.UserID), loadBalancer: &captureLoadBalancer{}}
	// 计划在申请发票前生成，管理员强制退款也必须在执行时复查占用。
	plan, early, err := svc.PrepareRefund(ctx, order.ID, 0, "refund", true, true)
	require.NoError(t, err)
	require.Nil(t, early)
	return &invoiceRefundFixture{svc, order, plan, wallet, provider}
}

func (f *invoiceRefundFixture) request(ctx context.Context) error {
	return f.svc.RequestRefund(ctx, f.order.ID, f.order.UserID, "refund")
}

func (f *invoiceRefundFixture) execute(ctx context.Context) error {
	_, err := f.svc.ExecuteRefund(ctx, f.plan)
	return err
}

func (f *invoiceRefundFixture) requireUnchanged(t *testing.T) {
	t.Helper()
	client := f.svc.entClient
	order, err := client.PaymentOrder.Get(t.Context(), f.order.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusCompleted, order.Status)
	require.Nil(t, order.RefundRequestedAt)
	require.Zero(t, order.RefundAmount)
	require.Zero(t, countRefundAuditsForTest(t, t.Context(), client, order.ID, "REFUND_REQUESTED"))
	require.Zero(t, f.wallet.deductCalls)
	require.Zero(t, f.provider.refundCalls)
}

func requireInvoiceRefundConflict(t *testing.T, err error) {
	t.Helper()
	require.Equal(t, http.StatusConflict, infraerrors.Code(err))
	require.Equal(t, "ORDER_INVOICE_CONFLICT", infraerrors.Reason(err))
	require.Contains(t, infraerrors.Message(err), "无法退款")
}

func TestInvoiceRefundSQLite(t *testing.T) {
	ctx := t.Context()
	client := newPaymentConfigServiceTestClient(t)
	f := newInvoiceRefundFixture(t, client, "invoice-refund")
	_, err := client.ExecContext(ctx, `CREATE TABLE sources_invoice_orders (order_id INTEGER, released_at TIMESTAMP)`)
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, `INSERT INTO sources_invoice_orders(order_id) VALUES ($1), (-$1)`, f.order.ID)
	require.NoError(t, err)

	err = f.svc.RequestRefund(ctx, f.order.ID, f.order.UserID+1, "")
	require.Equal(t, "FORBIDDEN", infraerrors.Reason(err))
	requireInvoiceRefundConflict(t, f.request(ctx))
	requireInvoiceRefundConflict(t, f.execute(ctx))
	f.requireUnchanged(t)

	_, err = client.ExecContext(ctx, `UPDATE sources_invoice_orders SET released_at=CURRENT_TIMESTAMP WHERE order_id=$1`, f.order.ID)
	require.NoError(t, err)
	require.NoError(t, f.request(ctx))
	require.Equal(t, 1, countRefundAuditsForTest(t, ctx, client, f.order.ID, "REFUND_REQUESTED"))
	require.NoError(t, f.execute(ctx))
	require.Equal(t, "CONFLICT", infraerrors.Reason(f.execute(ctx)))
	require.Equal(t, 1, f.wallet.deductCalls)
	require.Equal(t, 1, f.provider.refundCalls)
}
