//go:build integration

package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type fundsTrial struct {
	*teamTrial
	client  *dbent.Client
	users   service.UserRepository
	billing *service.BillingCacheService
	cache   service.BillingCache
	redis   *miniredis.Miniredis
	cfg     *config.Config
	pay     *service.PaymentService
}

func fundsFixture(t *testing.T) *fundsTrial {
	return fundsForTrial(t, trial(t))
}

func fundsForTrial(t *testing.T, team *teamTrial) *fundsTrial {
	t.Helper()
	f := &fundsTrial{teamTrial: team, cfg: &config.Config{}, redis: miniredis.RunT(t)}
	f.cfg.Billing.InflightReservation.Enabled = true
	f.client = dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, f.db)))
	rdb := redis.NewClient(&redis.Options{Addr: f.redis.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = rdb.Close() })
	f.cache = repository.NewBillingCache(rdb)
	f.users = repository.NewUserRepository(f.client, f.db)
	f.billing = service.NewBillingCacheService(f.cache, f.users, nil, nil, nil, nil, f.cfg, nil)
	t.Cleanup(f.billing.Stop)
	f.h.Billing = f.billing
	f.pay = service.NewPaymentService(f.client, nil, nil, nil, nil, nil, f.users, nil, nil)
	return f
}

func (f *fundsTrial) plan(t *testing.T, force bool) *service.RefundPlan {
	t.Helper()
	ctx := t.Context()
	u, err := f.users.GetByID(ctx, f.owner)
	require.NoError(t, err)
	inst, err := f.client.PaymentProviderInstance.Create().SetProviderKey("fixture").SetName(uuid.NewString()).SetConfig("{}").SetSupportedTypes("fixture").SetEnabled(false).SetRefundEnabled(true).Save(ctx)
	require.NoError(t, err)
	// A synthetic no-trade order finishes locally. No provider is configured.
	order, err := f.client.PaymentOrder.Create().SetUserID(u.ID).SetUserEmail(u.Email).SetUserName("fixture").SetAmount(10).SetPayAmount(10).SetFeeRate(0).SetRechargeCode(uuid.NewString()).SetOutTradeNo(uuid.NewString()).SetPaymentType("fixture").SetProviderInstanceID(strconv.FormatInt(inst.ID, 10)).SetPaymentTradeNo("").SetOrderType(payment.OrderTypeBalance).SetStatus(service.OrderStatusCompleted).SetExpiresAt(time.Now().Add(time.Hour)).SetPaidAt(time.Now()).SetClientIP("127.0.0.1").SetSrcHost("fixture.invalid").Save(ctx)
	require.NoError(t, err)
	plan, warn, err := f.pay.PrepareRefund(ctx, order.ID, 10, "fixture", force, true)
	require.NoError(t, err)
	require.Nil(t, warn)
	require.NotNil(t, plan)
	return plan
}

func (f *fundsTrial) money(t *testing.T, id int64) float64 {
	t.Helper()
	var v float64
	require.NoError(t, f.db.QueryRow("SELECT balance FROM users WHERE id=$1", id).Scan(&v))
	return v
}

func TestSourcesTeamRefundConservation(t *testing.T) {
	f := fundsFixture(t)
	ctx := t.Context()
	p := f.plan(t, false)
	f.want(t, f.owner, "deposit", 0, f.amount(10), 200)
	result, err := f.pay.ExecuteRefund(ctx, p)
	require.ErrorIs(t, err, service.ErrRefundShortfall)
	require.Nil(t, result)
	order, err := f.client.PaymentOrder.Get(ctx, p.OrderID)
	require.NoError(t, err)
	require.Equal(t, service.OrderStatusCompleted, order.Status)
	require.Zero(t, order.RefundAmount)
	var events int
	require.NoError(t, f.db.QueryRow("SELECT count(*) FROM payment_audit_logs WHERE order_id=$1", fmt.Sprint(p.OrderID)).Scan(&events))
	require.Zero(t, events)
	f.want(t, f.owner, "withdraw", 0, f.amount(4), 200)
	_, err = f.pay.ExecuteRefund(ctx, p)
	require.ErrorIs(t, err, service.ErrRefundShortfall)
	require.Equal(t, 4., f.money(t, f.owner))
	p, early, err := f.pay.PrepareRefund(ctx, p.OrderID, 10, "forced", true, true)
	require.NoError(t, err)
	require.Nil(t, early)
	result, err = f.pay.ExecuteRefund(ctx, p)
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, 4., result.BalanceDeducted)
	require.Zero(t, f.money(t, f.owner))
	require.Equal(t, 6., f.want(t, f.owner, "detail", 0, nil, 200).Get("balance").Float())
	_, err = f.pay.ExecuteRefund(ctx, p)
	require.Error(t, err)
}

func TestSourcesTeamRefundRace(t *testing.T) {
	f := fundsFixture(t)
	ctx := t.Context()
	p := f.plan(t, false)
	other := *p
	var wg sync.WaitGroup
	gate := make(chan struct{})
	var transfer trialResponse
	wg.Go(func() { <-gate; transfer = f.request(f.owner, "deposit", 0, f.amount(10)) })
	results := make([]*service.RefundResult, 2)
	for i, v := range []*service.RefundPlan{p, &other} {
		wg.Go(func() { <-gate; results[i], _ = f.pay.ExecuteRefund(ctx, v) })
	}
	close(gate)
	wg.Wait()
	success := 0
	for _, r := range results {
		if r != nil && r.Success {
			success++
			require.Equal(t, 10., r.BalanceDeducted)
		}
	}
	team := f.want(t, f.owner, "detail", 0, nil, 200).Get("balance").Float()
	require.Zero(t, f.money(t, f.owner))
	require.Equal(t, 10., team+float64(success)*10)
	require.Equal(t, success == 0, transfer.code == 200)
}

func TestSourcesTeamPersonalAdmissionAndReceipt(t *testing.T) {
	f := fundsFixture(t)
	ctx := t.Context()
	p := f.plan(t, false)
	u, err := f.users.GetByID(ctx, f.owner)
	require.NoError(t, err)
	req := f.amount(2)
	req["note"] = "fixture"
	f.want(t, f.owner, "deposit", 0, req, 200)
	tooMuch, err := f.billing.ReserveInflight(ctx, u, nil, nil, 9)
	require.ErrorIs(t, err, service.ErrInsufficientBalance)
	require.Nil(t, tooMuch)
	first, err := f.billing.ReserveInflight(ctx, u, nil, nil, 6)
	require.NoError(t, err)
	f.redis.FastForward(time.Hour)
	second, err := f.billing.ReserveInflight(ctx, u, nil, nil, 3)
	require.ErrorIs(t, err, service.ErrInsufficientBalance)
	require.Nil(t, second)
	first.HandlerDone()
	in := trialBody{"action": "deposit", "ref_id": req["ref_id"], "amount": 2}
	for _, mode := range []string{"priced", "disabled", "unpriced", "cache outage"} {
		f.cfg.Billing.InflightReservation.Enabled = mode != "disabled"
		estimate := 1.
		if mode == "unpriced" {
			estimate = 0
		}
		if mode == "cache outage" {
			f.redis.SetError("temporary")
		}
		r, err := f.billing.ReserveInflight(ctx, u, nil, nil, estimate)
		require.NoError(t, err)
		require.NotNil(t, r)
		done := r.Acquire()
		r.HandlerDone()
		f.redis.FastForward(time.Hour)
		f.want(t, f.owner, "deposit", 0, f.amount(1), 409)
		_, err = f.pay.ExecuteRefund(ctx, p)
		require.ErrorIs(t, err, sourcesteams.ErrBusy)
		require.True(t, f.want(t, f.owner, "deposit", 0, req, 200).Get("idempotent_replay").Bool())
		require.True(t, f.want(t, f.owner, "receipt", 0, in, 200).Get("idempotent_replay").Bool())
		done()
		done()
		f.redis.SetError("")
	}
	f.want(t, f.other, "receipt", 0, in, 403)
	in["note"] = "different"
	f.want(t, f.owner, "receipt", 0, in, 409)
	delete(in, "note")
	in["ref_id"] = uuid.NewString()
	f.want(t, f.owner, "receipt", 0, in, 404)
	f.want(t, f.owner, "withdraw", 0, f.amount(2), 200)
	require.NoError(t, f.cache.SetUserBalance(ctx, f.owner, 10))
	key := &service.APIKey{UserID: u.ID, User: u}
	require.NoError(t, f.billing.CheckBillingEligibility(ctx, u, key, nil, nil, ""))
	f.want(t, f.owner, "deposit", 0, f.amount(10), 200)
	require.NoError(t, f.cache.SetUserBalance(ctx, f.owner, 10)) // stale cache
	r, err := f.billing.ReserveInflight(ctx, u, nil, nil, 1)
	require.ErrorIs(t, err, service.ErrInsufficientBalance)
	require.Nil(t, r)
	require.Zero(t, f.money(t, f.owner))
}

func TestSourcesTeamPersonalMarkerRace(t *testing.T) {
	f := fundsFixture(t)
	ctx := context.Background()
	keys := service.NewAPIKeyService(nil, f.users, nil, nil, nil, nil, f.cfg)
	for range 5 {
		var wg sync.WaitGroup
		gate := make(chan struct{})
		var deposit trialResponse
		var finish func()
		var err error
		wg.Go(func() { <-gate; deposit = f.request(f.owner, "deposit", 0, f.amount(10)) })
		wg.Go(func() { <-gate; _, finish, err = keys.BeginPersonalSpend(ctx, f.owner) })
		close(gate)
		wg.Wait()
		require.NotNil(t, finish)
		finish()
		if deposit.code == 200 {
			require.ErrorIs(t, err, service.ErrInsufficientBalance)
			f.want(t, f.owner, "withdraw", 0, f.amount(10), 200)
		} else {
			require.NoError(t, err)
			require.Equal(t, 409, deposit.code)
		}
		require.Equal(t, 10., f.money(t, f.owner))
	}
}

func TestSourcesTeamDissolveContributors(t *testing.T) {
	f := fundsFixture(t)
	f.join(t, f.manager, "admin")
	f.join(t, f.other, "admin")
	f.want(t, f.owner, "deposit", 0, f.amount(1), 200)
	f.want(t, f.manager, "deposit", 0, f.amount(3), 200)
	f.want(t, f.other, "deposit", 0, f.amount(2), 200)
	f.want(t, f.owner, "withdraw", 0, f.amount(2), 409)
	f.want(t, f.manager, "leave", 0, nil, 200)
	require.Error(t, f.users.Delete(t.Context(), f.manager))
	// Model a confirmed spend charged against the oldest contributor.
	f.exec(t, "UPDATE sources_teams SET non_owner_balance=non_owner_balance-2 WHERE id=$1", f.team)
	f.exec(t, "UPDATE users SET balance=balance-2 WHERE id=(SELECT wallet_user_id FROM sources_teams WHERE id=$1)", f.team)
	f.want(t, f.root, "update", 0, trialBody{"status": "disabled"}, 200)
	f.exec(t, "UPDATE users SET deleted_at=now() WHERE id=$1", f.other)
	f.want(t, f.root, "dissolve", 0, nil, 409)
	require.Equal(t, 9., f.money(t, f.owner))
	require.Equal(t, 7., f.money(t, f.manager))
	f.exec(t, "UPDATE users SET deleted_at=NULL WHERE id=$1", f.other)
	results := parallelTrials(2, func(i int) trialResponse { return f.request(f.root, "dissolve", 0, nil) })
	require.ElementsMatch(t, []int{200, 403}, []int{results[0].code, results[1].code})
	require.Equal(t, 10., f.money(t, f.owner))
	require.Equal(t, 8., f.money(t, f.manager))
	require.Equal(t, 10., f.money(t, f.other))
}

type trialRefundConfig struct {
	payment.LoadBalancer
	endpoint string
}

func (c trialRefundConfig) GetInstanceConfig(context.Context, int64) (map[string]string, error) {
	return map[string]string{"apiBase": c.endpoint, "pid": "101", "pkey": uuid.NewString(), "notifyUrl": c.endpoint + "/notify", "returnUrl": c.endpoint + "/return"}, nil
}

// The transport fixture locks the same order and user from an independent
// connection. A network-spanning database transaction would fail NOWAIT.
func TestSourcesTeamRefundTransportAndRollback(t *testing.T) {
	f := fundsFixture(t)
	ctx := t.Context()
	var calls atomic.Int32
	var malformed atomic.Bool
	var checked atomic.Bool
	p := f.plan(t, false)
	target := p.OrderID
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		tx, err := f.db.Begin()
		if err != nil {
			t.Error(err)
			return
		}
		defer tx.Rollback()
		var current string
		err = tx.QueryRow("SELECT status FROM payment_orders WHERE id=$1 FOR UPDATE NOWAIT", target).Scan(&current)
		if err != nil || current != service.OrderStatusRefunding {
			t.Errorf("order unavailable at dispatch: %v", err)
			return
		}
		var balance float64
		err = tx.QueryRow("SELECT balance FROM users WHERE id=$1 FOR UPDATE NOWAIT", f.owner).Scan(&balance)
		if err != nil || balance != 0 {
			t.Errorf("debit unavailable at dispatch: %v", err)
			return
		}
		checked.Store(true)
		if malformed.Load() {
			_, _ = w.Write([]byte("invalid receipt"))
			return
		}
		_, _ = w.Write([]byte(`{"code":-1}`))
	}))
	defer server.Close()
	id, err := strconv.ParseInt(*p.Order.ProviderInstanceID, 10, 64)
	require.NoError(t, err)
	require.NoError(t, f.client.PaymentProviderInstance.UpdateOneID(id).SetProviderKey(payment.TypeEasyPay).SetSupportedTypes(payment.TypeWxpay).Exec(ctx))
	require.NoError(t, f.client.PaymentOrder.UpdateOneID(target).SetPaymentType(payment.TypeWxpay).SetPaymentTradeNo(uuid.NewString()).Exec(ctx))
	svc := service.NewPaymentService(f.client, nil, trialRefundConfig{endpoint: server.URL}, nil, nil, nil, f.users, nil, nil)
	prepare := func() *service.RefundPlan {
		p, early, err := svc.PrepareRefund(ctx, target, 10, "fixture", false, true)
		require.NoError(t, err)
		require.Nil(t, early)
		return p
	}
	p = prepare()
	f.want(t, f.owner, "deposit", 0, f.amount(1), 200)
	_, err = svc.ExecuteRefund(ctx, p)
	require.ErrorIs(t, err, service.ErrRefundShortfall)
	require.Zero(t, calls.Load())
	f.want(t, f.owner, "withdraw", 0, f.amount(1), 200)
	result, err := svc.ExecuteRefund(ctx, p)
	require.NoError(t, err)
	require.False(t, result.Success)
	require.True(t, checked.Load())
	require.Equal(t, int32(1), calls.Load())
	require.Equal(t, 10., f.money(t, f.owner))
	user, err := f.client.User.Get(ctx, f.owner)
	require.NoError(t, err)
	require.Zero(t, user.TotalRecharged)
	malformed.Store(true)
	p = prepare()
	result, err = svc.ExecuteRefund(ctx, p)
	require.NoError(t, err)
	require.False(t, result.Success)
	require.Zero(t, f.money(t, f.owner))
	order, err := f.client.PaymentOrder.Get(ctx, target)
	require.NoError(t, err)
	require.Equal(t, service.OrderStatusRefundPending, order.Status)
	_, err = svc.ExecuteRefund(ctx, p)
	require.Error(t, err)
	_, err = svc.QueryAndFinalizeRefund(ctx, target)
	require.Error(t, err)
	require.Equal(t, int32(2), calls.Load())
	require.Zero(t, f.money(t, f.owner))
}

func TestSourcesTeamInterruptedRefundAndSimpleMode(t *testing.T) {
	f := fundsFixture(t)
	ctx := t.Context()
	f.h.Keys = service.NewAPIKeyService(nil, f.users, nil, nil, nil, nil, f.cfg)
	f.cfg.RunMode = config.RunModeSimple
	require.False(t, f.want(t, f.owner, "mine", 0, nil, 200).Get("enabled").Bool())
	f.want(t, f.owner, "deposit", 0, f.amount(1), 403)
	f.want(t, f.owner, "create", 0, trialBody{"name": "invalid"}, 403)
	f.want(t, f.root, "configure", 0, trialBody{"enabled": true, "max_owned_teams": 2, "default_max_members": 2, "default_max_api_keys": 2}, 403)
	f.want(t, f.root, "update", 0, trialBody{"status": "active"}, 403)
	f.want(t, f.root, "detail", 0, nil, 200)
	f.cfg.RunMode = config.RunModeStandard
	p := f.plan(t, false)
	// A committed dispatch and local success write failure must not enable
	// another refund, even when its provider has no query implementation.
	f.exec(t, `CREATE FUNCTION reject_finalization() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test'; END $$;
 CREATE TRIGGER fail_finalization BEFORE INSERT ON payment_audit_logs FOR EACH ROW WHEN(NEW.action='REFUND_SUCCESS') EXECUTE FUNCTION reject_finalization()`)
	_, err := f.pay.ExecuteRefund(ctx, p)
	require.Error(t, err)
	require.Zero(t, f.money(t, f.owner))
	order, err := f.client.PaymentOrder.Get(ctx, p.OrderID)
	require.NoError(t, err)
	require.Equal(t, service.OrderStatusRefunding, order.Status)
	_, err = f.pay.ExecuteRefund(ctx, p)
	require.Error(t, err)
	_, err = f.pay.QueryAndFinalizeRefund(ctx, p.OrderID)
	require.Error(t, err)
	f.exec(t, "UPDATE payment_orders SET updated_at=now()-interval '1 hour' WHERE id=$1", p.OrderID)
	// A configuration read on the stub is local. There is no remote refund.
	svc := service.NewPaymentService(f.client, nil, trialRefundConfig{endpoint: ""}, nil, nil, nil, f.users, nil, nil)
	_, err = svc.QueryAndFinalizeRefund(ctx, p.OrderID)
	require.Error(t, err)
	order, err = f.client.PaymentOrder.Get(ctx, p.OrderID)
	require.NoError(t, err)
	require.Equal(t, service.OrderStatusRefundPending, order.Status)
	require.Equal(t, 10., order.RefundAmount)
	_, _, err = f.pay.PrepareRefund(ctx, p.OrderID, 10, "new", true, true)
	require.Error(t, err)
	require.Zero(t, f.money(t, f.owner))
}
