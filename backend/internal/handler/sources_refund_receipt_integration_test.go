//go:build integration

package handler

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	stripe "github.com/stripe/stripe-go/v85"
)

// Only the SDK transport is replaced. No fallback client or remote credentials.
type receiptFixtureConfig struct{ payment.LoadBalancer }

func (receiptFixtureConfig) GetInstanceConfig(context.Context, int64) (map[string]string, error) {
	return map[string]string{"secretKey": uuid.NewString(), "currency": payment.DefaultPaymentCurrency}, nil
}

type refundTransport struct {
	stripe.Backend
	posts, queries atomic.Int32
	lost           bool
	receipt        stripe.Refund
}

func (b *refundTransport) Call(method, path, _ string, params stripe.ParamsContainer, target stripe.LastResponseSetter) error {
	r, ok := target.(*stripe.Refund)
	if !ok {
		return errors.New("unexpected refund list")
	}
	switch method {
	case "POST":
		b.posts.Add(1)
		p := params.(*stripe.RefundCreateParams)
		if p.Metadata["refund_attempt"] == "" || *p.IdempotencyKey != "re-"+p.Metadata["refund_attempt"] {
			return errors.New("attempt not bound")
		}
		b.receipt = stripe.Refund{ID: "re_fixture", Status: stripe.RefundStatusPending, PaymentIntent: &stripe.PaymentIntent{ID: *p.PaymentIntent}, Metadata: p.Metadata, Created: time.Now().Unix(), Amount: *p.Amount, Currency: "cny"}
		if b.lost {
			return context.DeadlineExceeded
		}
	case "GET":
		b.queries.Add(1)
		if path != "/v1/refunds/re_fixture" {
			return errors.New("unbound query")
		}
	default:
		return errors.New("unexpected SDK method")
	}
	*r = b.receipt
	return nil
}
func (b *refundTransport) CallRaw(string, string, string, []byte, *stripe.Params, stripe.LastResponseSetter) error {
	b.queries.Add(1)
	return errors.New("payment-wide queries forbidden")
}

func TestSourcesRefundBoundReceiptPostgres(t *testing.T) {
	for _, outcome := range []string{"lost", "success", "failure", "abort", "interrupted"} {
		t.Run(outcome, func(t *testing.T) {
			ctx := t.Context()
			db, restart := restartableTeamDatabase(t)
			f := fundsForTrial(t, trialWithDatabase(t, db))
			original := stripe.GetBackend(stripe.APIBackend)
			b := &refundTransport{lost: outcome == "lost"}
			stripe.SetBackend(stripe.APIBackend, b)
			t.Cleanup(func() { stripe.SetBackend(stripe.APIBackend, original) })
			p := f.plan(t, false)
			id, err := strconv.ParseInt(*p.Order.ProviderInstanceID, 10, 64)
			require.NoError(t, err)
			require.NoError(t, f.client.PaymentProviderInstance.UpdateOneID(id).SetProviderKey(payment.TypeStripe).SetSupportedTypes(payment.TypeStripe).Exec(ctx))
			require.NoError(t, f.client.PaymentOrder.UpdateOneID(p.OrderID).SetPaymentType(payment.TypeStripe).SetPaymentTradeNo("pi_fixture").Exec(ctx))
			newService := func() *service.PaymentService {
				return service.NewPaymentService(f.client, nil, receiptFixtureConfig{}, nil, nil, nil, f.users, nil, nil)
			}
			pay := newService()
			p, early, err := pay.PrepareRefund(ctx, p.OrderID, 10, "fixture", false, true)
			require.NoError(t, err)
			require.Nil(t, early)
			if outcome == "abort" {
				f.exec(t, `CREATE FUNCTION abort_claim() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'fixture'; END $$;
 CREATE CONSTRAINT TRIGGER abort_payment_order AFTER UPDATE ON payment_orders DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION abort_claim()`)
				_, err = pay.ExecuteRefund(ctx, p)
				require.ErrorContains(t, err, "commit refund claim")
				require.Equal(t, service.OrderStatusCompleted, f.client.PaymentOrder.GetX(ctx, p.OrderID).Status)
				require.Equal(t, 10., f.money(t, f.owner))
				require.Zero(t, b.posts.Load())
				var count int
				require.NoError(t, db.QueryRow("SELECT count(*) FROM payment_audit_logs WHERE order_id=$1", fmt.Sprint(p.OrderID)).Scan(&count))
				require.Zero(t, count)
				return
			}
			if outcome == "interrupted" {
				f.exec(t, `CREATE FUNCTION abort_pending() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'fixture';END $$;
 CREATE TRIGGER fail_pending BEFORE INSERT ON payment_audit_logs FOR EACH ROW WHEN(NEW.action='REFUND_PENDING') EXECUTE FUNCTION abort_pending()`)
			}
			result, err := pay.ExecuteRefund(ctx, p)
			if outcome == "interrupted" {
				require.Error(t, err)
				require.Equal(t, service.OrderStatusRefunding, f.client.PaymentOrder.GetX(ctx, p.OrderID).Status)
				require.Zero(t, f.money(t, f.owner))
				f.exec(t, "DROP TRIGGER fail_pending ON payment_audit_logs")
				f.exec(t, "UPDATE payment_orders SET updated_at=now()-interval '1 hour' WHERE id=$1", p.OrderID)
			} else {
				require.NoError(t, err)
				require.False(t, result.Success)
			}
			require.Equal(t, int32(1), b.posts.Load())
			require.NotEmpty(t, b.receipt.Metadata["refund_attempt"])
			f.db = restart()
			f.h.DB = f.db
			f = fundsForTrial(t, f.teamTrial)
			pay = newService()
			if outcome == "interrupted" {
				result, err = pay.QueryAndFinalizeRefund(ctx, p.OrderID)
				require.NoError(t, err)
				require.False(t, result.Success)
			}
			// An unrelated later recharge also cannot be moved while this claim is pending.
			f.exec(t, "UPDATE users SET balance=balance+1 WHERE id=$1", f.owner)
			unchanged := func() {
				require.Equal(t, service.OrderStatusRefundPending, f.client.PaymentOrder.GetX(ctx, p.OrderID).Status)
				require.Equal(t, 1., f.money(t, f.owner))
				f.want(t, f.owner, "deposit", 0, f.amount(1), 409)
				_, _, err := pay.PrepareRefund(ctx, p.OrderID, 10, "retry", true, true)
				require.Error(t, err)
			}
			unchanged()
			initial := b.receipt
			for _, bad := range []string{"unrelated", "stale", "attempt", "wrong-order", "currency", "amount", "contradictory", "missing", "unknown"} {
				b.receipt = initial
				b.receipt.Status = stripe.RefundStatusSucceeded
				switch bad {
				case "unrelated":
					b.receipt.ID = "previous"
					b.receipt.Status = stripe.RefundStatusFailed
				case "stale":
					b.receipt.Created -= 3600
				case "attempt":
					b.receipt.Metadata = map[string]string{"refund_attempt": "previous", "order_id": p.Order.OutTradeNo}
				case "wrong-order":
					b.receipt.PaymentIntent = &stripe.PaymentIntent{ID: "other"}
				case "currency":
					b.receipt.Currency = "usd"
				case "amount":
					b.receipt.Amount--
				case "contradictory":
					b.receipt.FailureReason = "fixture"
				case "missing":
					b.receipt = stripe.Refund{}
				case "unknown":
					b.receipt.Status = "unknown"
				}
				result, err = pay.QueryAndFinalizeRefund(ctx, p.OrderID)
				require.NoError(t, err, bad)
				require.False(t, result.Success, bad)
				unchanged()
			}
			b.receipt = initial
			if outcome == "lost" || outcome == "interrupted" {
				for _, st := range []stripe.RefundStatus{stripe.RefundStatusFailed, stripe.RefundStatusSucceeded} {
					b.receipt.Status = st
					result, err = pay.QueryAndFinalizeRefund(ctx, p.OrderID)
					require.NoError(t, err)
					require.False(t, result.Success)
					unchanged()
				}
				require.Zero(t, b.queries.Load())
				return
			}
			b.receipt.Status = stripe.RefundStatusSucceeded
			finalStatus, finalMoney := service.OrderStatusRefunded, 1.
			if outcome == "failure" {
				b.receipt.Status = stripe.RefundStatusFailed
				finalStatus = service.OrderStatusRefundFailed
				finalMoney = 11
			}
			var wg sync.WaitGroup
			var completed atomic.Int32
			for range 5 {
				wg.Go(func() {
					r, e := pay.QueryAndFinalizeRefund(ctx, p.OrderID)
					if e == nil && r != nil {
						completed.Add(1)
					}
				})
			}
			wg.Wait()
			require.Equal(t, int32(1), completed.Load())
			var terminalCount int
			require.NoError(t, f.db.QueryRow("SELECT count(*) FROM payment_audit_logs WHERE order_id=$1 AND action IN ('REFUND_FAILED','REFUND_SUCCESS')", fmt.Sprint(p.OrderID)).Scan(&terminalCount))
			require.Equal(t, 1, terminalCount)
			require.Equal(t, finalStatus, f.client.PaymentOrder.GetX(ctx, p.OrderID).Status)
			require.Equal(t, finalMoney, f.money(t, f.owner))
			require.Zero(t, f.client.User.GetX(ctx, f.owner).TotalRecharged)
			_, err = pay.QueryAndFinalizeRefund(ctx, p.OrderID)
			require.Error(t, err)
			require.Equal(t, finalMoney, f.money(t, f.owner))
			require.Equal(t, finalStatus, f.client.PaymentOrder.GetX(ctx, p.OrderID).Status)
			require.Equal(t, int32(1), b.posts.Load())
		})
	}
}
