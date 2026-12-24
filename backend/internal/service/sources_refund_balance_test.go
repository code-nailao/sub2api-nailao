//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/ent/paymentauditlog"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

type uncertainRefund struct {
	refundProviderTestDouble
	calls   int
	queries int
	status  string
	cancel  context.CancelFunc
}

func (p *uncertainRefund) Refund(ctx context.Context, _ payment.RefundRequest) (*payment.RefundResponse, error) {
	p.calls++
	p.cancel()
	return nil, ctx.Err()
}
func (p *uncertainRefund) QueryRefund(context.Context, payment.RefundQueryRequest) (*payment.RefundResponse, error) {
	p.queries++
	return &payment.RefundResponse{Status: p.status, RefundID: "earlier"}, nil
}

func TestSourcesRefundUnknownDoesNotResubmit(t *testing.T) {
	ctx := t.Context()
	client := newPaymentConfigServiceTestClient(t)
	order := createCompletedRefundableOrderForTest(t, ctx, client, "uncertain-refund")
	wallet := &refundHoldWallet{balance: order.Amount}
	request, cancel := context.WithCancel(ctx)
	defer cancel()
	prov := &uncertainRefund{cancel: cancel}
	t.Cleanup(replacePaymentProviderFactoryForTest(t, prov))
	svc := &PaymentService{entClient: client, userRepo: wallet.repo(order.UserID), loadBalancer: &captureLoadBalancer{}}
	p, early, err := svc.PrepareRefund(request, order.ID, 0, "fixture", false, true)
	require.NoError(t, err)
	require.Nil(t, early)
	result, err := svc.ExecuteRefund(request, p)
	require.NoError(t, err)
	require.False(t, result.Success)
	require.Zero(t, wallet.balance)
	require.Equal(t, 1, countRefundAuditsForTest(t, ctx, client, order.ID, "REFUND_DISPATCH"))
	_, err = svc.ExecuteRefund(ctx, p)
	require.Error(t, err)
	_, _, err = svc.PrepareRefund(ctx, order.ID, 0, "fixture", true, true)
	require.Error(t, err)
	for _, status := range []string{"unknown", "", payment.ProviderStatusPending} {
		prov.status = status
		result, err = svc.QueryAndFinalizeRefund(ctx, order.ID)
		require.NoError(t, err)
		require.False(t, result.Success)
		require.Zero(t, wallet.restoreCalls)
	}
	prov.status = payment.ProviderStatusSuccess
	result, err = svc.QueryAndFinalizeRefund(ctx, order.ID)
	require.NoError(t, err)
	require.False(t, result.Success)
	require.Zero(t, wallet.balance)
	saved, err := client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusRefundPending, saved.Status)
	require.Equal(t, 1, prov.calls)
	require.Zero(t, prov.queries)
	require.Equal(t, 1, wallet.deductCalls)
	require.Zero(t, wallet.restoreCalls)
}

func TestSourcesRefundStrictPendingShortfall(t *testing.T) {
	ctx := t.Context()
	client := newPaymentConfigServiceTestClient(t)
	order := createPendingRefundOrderForTest(t, ctx, client, "strict-legacy")
	wallet := &refundHoldWallet{balance: order.Amount / 2}
	svc := &PaymentService{entClient: client, userRepo: wallet.repo(order.UserID), loadBalancer: &captureLoadBalancer{}}
	provider := &pendingRefundProviderTestDouble{queryStatus: payment.ProviderStatusSuccess}
	t.Cleanup(replacePaymentProviderFactoryForTest(t, provider))
	result, err := svc.QueryAndFinalizeRefund(ctx, order.ID)
	require.True(t, errors.Is(err, ErrRefundShortfall))
	require.Nil(t, result)
	saved, err := client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusRefundPending, saved.Status)
	require.Zero(t, countRefundAuditsForTest(t, ctx, client, order.ID, "REFUND_SUCCESS"))
	require.Zero(t, provider.refundCalls)
}

func TestSourcesRefundQueryRejectsUnrelatedReceipt(t *testing.T) {
	ctx := t.Context()
	client := newPaymentConfigServiceTestClient(t)
	order := createPendingRefundOrderForTest(t, ctx, client, "receipt-mismatch")
	wallet := &refundHoldWallet{balance: order.Amount}
	svc := &PaymentService{entClient: client, userRepo: wallet.repo(order.UserID), loadBalancer: &captureLoadBalancer{}}
	t.Cleanup(replacePaymentProviderFactoryForTest(t, &refundQueryProviderTestDouble{
		refundResponse: &payment.RefundResponse{RefundID: "different", Status: payment.ProviderStatusSuccess},
	}))
	result, err := svc.QueryAndFinalizeRefund(ctx, order.ID)
	require.Error(t, err)
	require.Nil(t, result)
	require.Zero(t, wallet.deductCalls)
	saved, err := client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusRefundPending, saved.Status)
}

func TestSourcesRefundMissingPendingSnapshotCannotDowngrade(t *testing.T) {
	ctx := t.Context()
	client := newPaymentConfigServiceTestClient(t)
	order := createCompletedRefundableOrderForTest(t, ctx, client, "snapshot-loss")
	wallet := &refundHoldWallet{balance: order.Amount}
	prov := &pendingRefundProviderTestDouble{queryStatus: payment.ProviderStatusFailed}
	t.Cleanup(replacePaymentProviderFactoryForTest(t, prov))
	svc := &PaymentService{entClient: client, loadBalancer: &captureLoadBalancer{}, userRepo: wallet.repo(order.UserID)}
	plan, early, err := svc.PrepareRefund(ctx, order.ID, 0, "fixture", false, true)
	require.NoError(t, err)
	require.Nil(t, early)
	_, err = svc.ExecuteRefund(ctx, plan)
	require.NoError(t, err)
	entry := client.PaymentAuditLog.Query().Where(paymentauditlog.ActionEQ("REFUND_PENDING")).OnlyX(ctx)
	var detail map[string]any
	require.NoError(t, json.Unmarshal([]byte(entry.Detail), &detail))
	require.NotEmpty(t, detail["attemptID"])
	for _, field := range []string{"attemptID", "dispatchedAt", "providerAmount", "currency", "tradeNo", "outTradeNo"} {
		delete(detail, field)
	}
	raw, err := json.Marshal(detail)
	require.NoError(t, err)
	require.NoError(t, client.PaymentAuditLog.UpdateOneID(entry.ID).SetDetail(string(raw)).Exec(ctx))
	for _, status := range []string{payment.ProviderStatusFailed, payment.ProviderStatusSuccess} {
		prov.queryStatus = status
		result, err := svc.QueryAndFinalizeRefund(ctx, order.ID)
		require.NoError(t, err)
		require.False(t, result.Success)
		require.Equal(t, OrderStatusRefundPending, client.PaymentOrder.GetX(ctx, order.ID).Status)
		require.Zero(t, wallet.balance)
		require.Zero(t, wallet.restoreCalls)
		require.Equal(t, 1, prov.refundCalls)
	}
}
