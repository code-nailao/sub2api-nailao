package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"entgo.io/ent/dialect"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentauditlog"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	app "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
)

// Match the generation even if another query failed and an administrator
// subsequently submitted a new attempt for the same order.
func checkRefundVersion(ctx context.Context, tx *dbent.Tx, old *dbent.PaymentOrder, status string) error {
	q := tx.PaymentOrder.Query().Where(paymentorder.IDEQ(old.ID))
	if paymentAuditDialect(tx.Client()) == dialect.Postgres {
		q = q.ForUpdate()
	}
	current, err := q.Only(ctx)
	if err != nil {
		return err
	}
	if current.Status != status || !current.UpdatedAt.Equal(old.UpdatedAt) {
		return app.Conflict("CONFLICT", "order status changed")
	}
	return nil
}

// The original audit index is unique per (order,action). Preserve the
// canonical first event and append subsequent attempts under a new suffix.
// Call only with the order row locked. Success remains unique across attempts.
func refundAuditAction(ctx context.Context, client *dbent.Client, oid int64, action string) (string, error) {
	switch action {
	case "REFUND_DISPATCH", "REFUND_PENDING", "REFUND_GATEWAY_FAILED", "REFUND_FAILED":
	default:
		return action, nil
	}
	last, err := client.PaymentAuditLog.Query().Where(paymentauditlog.OrderIDEQ(strconv.FormatInt(oid, 10)),
		paymentauditlog.Or(paymentauditlog.ActionEQ(action), paymentauditlog.ActionHasPrefix(action+"#"))).
		Order(dbent.Desc(paymentauditlog.FieldID)).First(ctx)
	if dbent.IsNotFound(err) {
		return action, nil
	}
	if err != nil {
		return "", err
	}
	return action + "#" + strconv.FormatInt(last.ID, 10), nil
}

var ErrRefundShortfall = app.Conflict("REFUND_SHORTFALL", "可用余额已经变化，未足额扣回，请重新核对")

type refundBalanceStore interface {
	HoldRefundBalance(context.Context, int64, float64, bool) (float64, error)
	ReturnRefundBalance(context.Context, int64, float64) error
}

func (s *PaymentService) holdRefund(ctx context.Context, p *RefundPlan) (float64, error) {
	var deducted float64
	var err error
	if repo, ok := s.userRepo.(refundBalanceStore); ok {
		deducted, err = repo.HoldRefundBalance(ctx, p.Order.UserID, p.BalanceToDeduct, p.Force)
	} else {
		deducted, err = s.deductAvailableBalance(ctx, p.Order.UserID, p.BalanceToDeduct)
	}
	if err != nil {
		return 0, err
	}
	if !p.Force && deducted != p.RefundAmount {
		return 0, ErrRefundShortfall
	}
	return deducted, nil
}

func (s *PaymentService) refundCredit(ctx context.Context, p *RefundPlan) error {
	if repo, ok := s.userRepo.(refundBalanceStore); ok {
		return repo.ReturnRefundBalance(ctx, p.Order.UserID, p.BalanceToDeduct)
	}
	return s.userRepo.UpdateBalance(ctx, p.Order.UserID, p.BalanceToDeduct)
}

// Stage the exact debit and its durable receipt before leaving the database.
// An interrupted dispatch remains non-retryable even if the process never
// receives the gateway response.
func (s *PaymentService) stageRefund(ctx context.Context, tx *dbent.Tx, p *RefundPlan) error {
	if p.Order.OrderType != payment.OrderTypeBalance {
		return nil
	}
	if p.DeductBalance && !p.Force && p.DeductionType != payment.DeductionTypeBalance {
		return ErrRefundShortfall
	}
	if p.DeductionType == payment.DeductionTypeBalance && QuantizeUsageBillingAmount(p.BalanceToDeduct) != p.BalanceToDeduct {
		return ErrRefundShortfall
	}
	if p.DeductionType == payment.DeductionTypeBalance {
		old, err := tx.PaymentAuditLog.Query().Where(paymentauditlog.OrderIDEQ(strconv.FormatInt(p.OrderID, 10)), paymentauditlog.ActionEQ("REFUND_ROLLBACK_FAILED")).Order(dbent.Desc(paymentauditlog.FieldID)).First(ctx)
		switch {
		case err == nil:
			var prev refundPendingAuditDetail
			if json.Unmarshal([]byte(old.Detail), &prev) != nil || prev.BalanceDeducted <= 0 || !p.Force && prev.BalanceDeducted != p.RefundAmount {
				return ErrRefundShortfall
			}
			// Preserve the old audit as the sole personal-history debit.
			p.BalanceToDeduct = 0
		case !dbent.IsNotFound(err):
			return err
		case p.BalanceToDeduct > 0:
			actual, err := s.holdRefund(ctx, p)
			if err != nil {
				return err
			}
			p.BalanceToDeduct = actual
		case !p.Force:
			return ErrRefundShortfall
		}
	}
	p.attemptID = uuid.NewString()
	p.dispatchedAt = time.Now().UTC()
	return createPaymentAuditLogTx(ctx, tx.Client(), p.OrderID, "REFUND_DISPATCH", map[string]any{
		"attemptID": p.attemptID, "dispatchedAt": p.dispatchedAt, "providerAmount": formatGatewayRefundAmount(p.GatewayAmount, p.Order), "currency": PaymentOrderCurrency(p.Order),
		"tradeNo": p.Order.PaymentTradeNo, "outTradeNo": p.Order.OutTradeNo,
		"refundAmount": p.RefundAmount, "balanceDeducted": p.BalanceToDeduct, "deductionType": p.DeductionType,
		"deductionHeld": true, "force": p.Force, "reason": p.Reason,
	})
}

// A confirmed rejection is the only outcome that can restore the prior state.
// If the local transaction fails, the original debit and dispatch remain intact.
func (s *PaymentService) cancelBalanceRefund(ctx context.Context, p *RefundPlan) (_ *RefundResult, retErr error) {
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	txCtx := dbent.NewTxContext(ctx, tx)
	if err = checkRefundVersion(txCtx, tx, p.Order, OrderStatusRefunding); err != nil {
		return nil, err
	}
	n, err := tx.PaymentOrder.Update().Where(paymentorder.IDEQ(p.OrderID), paymentorder.StatusEQ(OrderStatusRefunding)).
		SetStatus(p.Order.Status).Save(txCtx)
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, app.Conflict("CONFLICT", "order status changed")
	}
	if p.BalanceToDeduct > 0 {
		if err = s.refundCredit(txCtx, p); err != nil {
			return nil, err
		}
	}
	if err = createPaymentAuditLogTx(txCtx, tx.Client(), p.OrderID, "REFUND_GATEWAY_FAILED", map[string]any{"deductionReturned": p.BalanceToDeduct}); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	s.invalidateRefundBalanceCache(ctx, p.Order.UserID)
	return &RefundResult{Warning: "refund rejected, deduction returned"}, nil
}

func (s *PaymentService) completeBalanceRefund(ctx context.Context, p *RefundPlan) (_ *RefundResult, retErr error) {
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	if err = checkRefundVersion(ctx, tx, p.Order, OrderStatusRefunding); err != nil {
		return nil, err
	}
	result, err := s.markRefundOkTx(ctx, tx.Client(), p)
	if err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

// After a crash only an explicit status query can resume an abandoned
// dispatch. No result is inferred from elapsed time. Older orders without
// a durable receipt must be reconciled separately.
func (s *PaymentService) recoverRefundDispatch(ctx context.Context, o *dbent.PaymentOrder) (retErr error) {
	if o.OrderType != payment.OrderTypeBalance || time.Since(o.UpdatedAt) < 15*time.Minute {
		return app.Conflict("REFUND_IN_PROGRESS", "refund dispatch is still in progress")
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	entry, err := tx.PaymentAuditLog.Query().Where(paymentauditlog.OrderIDEQ(strconv.FormatInt(o.ID, 10)), paymentauditlog.Or(paymentauditlog.ActionEQ("REFUND_DISPATCH"), paymentauditlog.ActionHasPrefix("REFUND_DISPATCH#"))).Order(dbent.Desc(paymentauditlog.FieldID)).First(ctx)
	if err != nil {
		return fmt.Errorf("load refund dispatch: %w", err)
	}
	var d refundPendingAuditDetail
	if err = json.Unmarshal([]byte(entry.Detail), &d); err != nil {
		return err
	}
	if !d.DeductionHeld || d.RefundAmount <= 0 || entry.CreatedAt.Before(o.UpdatedAt.Add(-time.Second)) {
		return errors.New("inconsistent refund dispatch")
	}
	n, err := tx.PaymentOrder.Update().Where(paymentorder.IDEQ(o.ID), paymentorder.StatusEQ(OrderStatusRefunding), paymentorder.UpdatedAtEQ(o.UpdatedAt)).
		SetStatus(OrderStatusRefundPending).SetRefundAmount(d.RefundAmount).SetForceRefund(d.Force).SetRefundReason(d.Reason).Save(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return app.Conflict("CONFLICT", "order status changed")
	}
	action, err := refundAuditAction(ctx, tx.Client(), o.ID, "REFUND_PENDING")
	if err != nil {
		return err
	}
	if _, err = tx.PaymentAuditLog.Create().SetOrderID(entry.OrderID).SetOperator("admin").SetAction(action).SetCreatedAt(entry.CreatedAt).SetDetail(entry.Detail).Save(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

// The pending receipt and pre-network dispatch are distinct records. Never
// finalize a stale receipt left behind by an older attempt for this order.
func (s *PaymentService) matchesRefundDispatch(ctx context.Context, o *dbent.PaymentOrder, d refundPendingAuditDetail, amount, currency string) bool {
	// A legacy receipt is usable only when the dispatch is also legacy.
	// Losing all the attempt fields in a pending audit must not downgrade
	// verification for a payment that already has an attempt identifier.
	legacy := d.AttemptID == "" && d.DispatchedAt.IsZero() && d.ProviderAmount == "" &&
		d.Currency == "" && d.TradeNo == "" && d.OutTradeNo == ""
	entry, err := s.entClient.PaymentAuditLog.Query().Where(paymentauditlog.OrderIDEQ(strconv.FormatInt(o.ID, 10)), paymentauditlog.Or(paymentauditlog.ActionEQ("REFUND_DISPATCH"), paymentauditlog.ActionHasPrefix("REFUND_DISPATCH#"))).Order(dbent.Desc(paymentauditlog.FieldID)).First(ctx)
	if err != nil {
		return legacy && dbent.IsNotFound(err)
	}
	var staged refundPendingAuditDetail
	if json.Unmarshal([]byte(entry.Detail), &staged) != nil || staged.AttemptID != d.AttemptID {
		return false
	}
	if d.AttemptID == "" {
		return legacy && staged.DispatchedAt.IsZero() && staged.ProviderAmount == "" &&
			staged.Currency == "" && staged.TradeNo == "" && staged.OutTradeNo == ""
	}
	if d.DispatchedAt.IsZero() || d.ProviderAmount != amount || d.Currency != currency || d.TradeNo != o.PaymentTradeNo ||
		d.OutTradeNo != o.OutTradeNo || d.RefundAmount != o.RefundAmount || d.Force != o.ForceRefund || !d.DeductionHeld {
		return false
	}
	return staged.DispatchedAt.Equal(d.DispatchedAt) &&
		staged.ProviderAmount == amount && staged.Currency == currency && staged.TradeNo == d.TradeNo && staged.OutTradeNo == d.OutTradeNo &&
		staged.DeductionType == d.DeductionType && staged.BalanceDeducted == d.BalanceDeducted && staged.RefundAmount == d.RefundAmount && staged.Force == d.Force && staged.DeductionHeld
}
