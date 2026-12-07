//go:build unit && integration

package service

import (
	"context"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestProviderPausePostgresRejectsSelectedInstanceAfterConcurrentPause(t *testing.T) {
	for _, orderType := range []string{payment.OrderTypeBalance, payment.OrderTypeSubscription} {
		t.Run(orderType, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			client := verifiedPostgres(t)
			svc, req, user, selection := rechargeCheckoutFixture(t, client)
			req.OrderType = orderType
			if orderType == payment.OrderTypeSubscription {
				req.rechargePricing = nil
			}
			adminTx, err := client.Tx(ctx)
			require.NoError(t, err)
			defer func() { _ = adminTx.Rollback() }()
			inst, err := adminTx.PaymentProviderInstance.Query().Only(ctx)
			require.NoError(t, err)
			_, err = adminTx.PaymentProviderInstance.UpdateOneID(inst.ID).SetEnabled(false).Save(ctx)
			require.NoError(t, err)
			cfg := &PaymentConfig{Enabled: true}
			type checkoutResult struct {
				order *dbent.PaymentOrder
				err   error
			}
			finished := make(chan checkoutResult, 1)
			go func() {
				order, e := svc.createOrderInTx(ctx, req, user, nil, cfg, 100, 100, 1.5, 101.5, 0, selection)
				finished <- checkoutResult{order, e}
			}()
			require.Eventually(t, func() bool {
				rows, err := client.QueryContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%payment_provider_instances%')`)
				if err != nil {
					return false
				}
				defer func() { _ = rows.Close() }()
				var waiting bool
				return rows.Next() && rows.Scan(&waiting) == nil && waiting
			}, 5*time.Second, 10*time.Millisecond)
			require.NoError(t, adminTx.Commit())
			select {
			case result := <-finished:
				require.Error(t, result.err)
				require.Nil(t, result.order)
			case <-ctx.Done():
				t.Fatal("stale checkout did not return")
			}
			count, err := client.PaymentOrder.Query().Count(ctx)
			require.NoError(t, err)
			require.Zero(t, count, "a checkout that loses the instance lock must not accept an order")
		})
	}
}
