//go:build unit

package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestAdminOrderUSDTFilter(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	user := client.User.Create().SetEmail("orders@example.invalid").SetPasswordHash("fixture").SetUsername("orders").SaveX(ctx)
	other := client.User.Create().SetEmail("other@example.invalid").SetPasswordHash("fixture").SetUsername("other").SaveX(ctx)
	provider := client.PaymentProviderInstance.Create().SetName("disabled fixture").SetProviderKey("bepusdt").SetConfig("{}").SetEnabled(false).SaveX(ctx)
	serial := 0
	add := func(method, status, orderType string, owner *dbent.User) *dbent.PaymentOrder {
		serial++
		return client.PaymentOrder.Create().SetUserID(owner.ID).SetUserEmail(owner.Email).SetUserName(owner.Username).
			SetAmount(1).SetPayAmount(1).SetRechargeCode(fmt.Sprintf("filter-%d", serial)).
			SetOutTradeNo(fmt.Sprintf("filter-%d", serial)).SetPaymentType(method).SetPaymentTradeNo("").
			SetStatus(status).SetOrderType(orderType).SetProviderInstanceID(fmt.Sprint(provider.ID)).
			SetExpiresAt(time.Now().Add(time.Hour)).SetClientIP("127.0.0.1").SetSrcHost("example.invalid").
			SetCreatedAt(time.Date(2026, 1, 1, 0, 0, serial, 0, time.UTC)).SaveX(ctx)
	}
	methods := []string{"usdt", "usdt_bsc", "usdt_bep20", "usdt_tron", "usdt_trc20", "usdt_ethereum", "usdt_erc20", "usdt_arbitrum", "usdt_xlayer", "usdt_polygon", "usdt_solana", "usdt_aptos", "usdt_plasma", "usdt-custom", "USDT_custom"}
	for _, method := range methods {
		add(method, OrderStatusCompleted, payment.OrderTypeBalance, user)
	}
	for _, method := range []string{"alipay", "alipay_direct", "wxpay", "stripe", "usdtXbsc", "not_usdt_bsc"} {
		add(method, OrderStatusCompleted, payment.OrderTypeBalance, user)
	}
	svc := &PaymentService{entClient: client}

	t.Run("aggregate includes historical networks and escapes delimiters", func(t *testing.T) {
		rows, total, err := svc.AdminListOrders(ctx, user.ID, OrderListParams{PaymentType: "usdt", PageSize: 100})
		require.NoError(t, err)
		require.Equal(t, len(methods), total)
		got := make([]string, 0, len(rows))
		for _, row := range rows {
			got = append(got, row.PaymentType)
		}
		require.ElementsMatch(t, methods, got)
	})

	t.Run("network aliases do not include other networks", func(t *testing.T) {
		for _, aliases := range [][]string{{"usdt_bsc", "usdt_bep20"}, {"usdt_tron", "usdt_trc20"}, {"usdt_ethereum", "usdt_erc20"}} {
			for _, filter := range aliases {
				rows, total, err := svc.AdminListOrders(ctx, user.ID, OrderListParams{PaymentType: filter})
				require.NoError(t, err)
				require.Equal(t, len(aliases), total)
				got := make([]string, 0, len(rows))
				for _, row := range rows {
					got = append(got, row.PaymentType)
				}
				require.ElementsMatch(t, aliases, got)
			}
		}
	})

	t.Run("ordinary methods retain exact matching", func(t *testing.T) {
		rows, total, err := svc.AdminListOrders(ctx, user.ID, OrderListParams{PaymentType: "alipay"})
		require.NoError(t, err)
		require.Equal(t, 1, total)
		require.Equal(t, "alipay", rows[0].PaymentType)
	})

	t.Run("pagination counts the complete filtered result", func(t *testing.T) {
		first, total, err := svc.AdminListOrders(ctx, user.ID, OrderListParams{PaymentType: "usdt", Page: 1, PageSize: 2})
		require.NoError(t, err)
		second, secondTotal, err := svc.AdminListOrders(ctx, user.ID, OrderListParams{PaymentType: "usdt", Page: 2, PageSize: 2})
		require.NoError(t, err)
		require.Equal(t, len(methods), total)
		require.Equal(t, total, secondTotal)
		require.Len(t, first, 2)
		require.Len(t, second, 2)
		require.Greater(t, first[1].ID, second[0].ID)
	})

	t.Run("combines status keyword order type and user", func(t *testing.T) {
		want := add("usdt_ethereum", OrderStatusPending, payment.OrderTypeSubscription, user)
		add("usdt_ethereum", OrderStatusPending, payment.OrderTypeSubscription, other)
		add("usdt_ethereum", OrderStatusPending, payment.OrderTypeSubscription, user)
		add("usdt_bsc", OrderStatusPending, payment.OrderTypeBalance, user)
		rows, total, err := svc.AdminListOrders(ctx, user.ID, OrderListParams{PaymentType: "usdt", Status: OrderStatusPending, OrderType: payment.OrderTypeSubscription, Keyword: want.OutTradeNo})
		require.NoError(t, err)
		require.Equal(t, 1, total)
		require.Equal(t, want.ID, rows[0].ID)
	})
}
