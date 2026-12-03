//go:build unit && integration

package service

import (
	"context"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentproviderinstance"
	"github.com/Wei-Shaw/sub2api/ent/setting"
	"github.com/stretchr/testify/require"
)

func TestRechargePostgresRechecksSettingsAfterProviderWait(t *testing.T) {
	for _, change := range []struct{ name, key, value string }{
		{"disabled", SettingPaymentEnabled, "false"},
		{"fee", SettingRechargeFeeRate, "2"},
		{"new_route_setting", SettingPaymentVisibleMethodAlipaySource, "easypay_alipay"},
	} {
		t.Run(change.name, func(t *testing.T) {
			ctx := context.Background()
			client := verifiedPostgres(t)
			svc, req, user, sel := rechargeCheckoutFixture(t, client)
			if change.name == "new_route_setting" {
				_, err := client.PaymentProviderInstance.Create().SetName("second fixture").SetProviderKey("easypay").SetConfig(`{}`).SetSupportedTypes("alipay").SetEnabled(true).Save(ctx)
				require.NoError(t, err)
				cfg, err := svc.configService.GetPaymentConfig(ctx)
				require.NoError(t, err)
				req.rechargePricing, err = QuoteRechargePricing(cfg, 100, "alipay", "CNY", []string{"alipay", "easypay"})
				require.NoError(t, err)
			}
			blocker, err := client.Tx(ctx)
			require.NoError(t, err)
			defer blocker.Rollback()
			_, err = blocker.PaymentProviderInstance.Query().Where(paymentproviderinstance.ProviderKeyEQ("alipay")).ForUpdate().Only(ctx)
			require.NoError(t, err)
			type result struct {
				order *dbent.PaymentOrder
				err   error
			}
			finished := make(chan result, 1)
			go func() {
				o, err := svc.createOrderInTx(ctx, req, user, nil, &PaymentConfig{}, 100, 100, 1.5, 101.5, 0, sel)
				finished <- result{o, err}
			}()
			// Observe an actual server-side lock wait before changing config.
			require.Eventually(t, func() bool {
				rows, err := client.QueryContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%payment_provider_instances%'`)
				if err != nil {
					return false
				}
				defer rows.Close()
				var count int
				return rows.Next() && rows.Scan(&count) == nil && count > 0
			}, 5*time.Second, 10*time.Millisecond)
			_, err = client.Setting.Create().SetKey(change.key).SetValue(change.value).OnConflictColumns(setting.FieldKey).UpdateNewValues().ID(ctx)
			require.NoError(t, err)
			require.NoError(t, blocker.Commit())
			select {
			case result := <-finished:
				require.Error(t, result.err)
				require.Nil(t, result.order)
			case <-time.After(5 * time.Second):
				t.Fatal("checkout did not finish")
			}
			count, err := client.PaymentOrder.Query().Count(ctx)
			require.NoError(t, err)
			require.Zero(t, count)
		})
	}
}
