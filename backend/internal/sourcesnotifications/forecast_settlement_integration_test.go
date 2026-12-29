//go:build integration

package sourcesnotifications

import (
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesforecast"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/alicebob/miniredis/v2"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

// Keep the original settlement snapshot and timestamp separate from when
// the observer gets the callback. Replaying the callback never mutates funds.
func (c *forecastChecks) settle(id int64, key string, amount int, at time.Time) func(*sourcesforecast.Engine) {
	c.t.Helper()
	var settled, total decimal.Decimal
	require.NoError(c.t, c.db.QueryRow(`UPDATE users SET balance=balance-$1 WHERE id=$2
 RETURNING balance+COALESCE(frozen_balance,0),total_recharged`, amount, id).Scan(&settled, &total))
	return func(e *sourcesforecast.Engine) {
		c.t.Helper()
		require.NoError(c.t, e.RecordCommitted(c.t.Context(), id, key, float64(amount), settled, total, at))
	}
}

func TestForecastLateSettlementReconciliation(t *testing.T) {
	c := newForecastChecks(t)
	c.now = c.now.Add(38 * time.Second)
	a, b := c.engine(), c.engine()
	c.both(c.now, a, b)
	at := c.now.Add(time.Second)
	first := c.settle(1, "before", 9, at)
	deadline := c.settle(2, "before", 9, at)
	late := c.settle(3, "before", 9, at)
	for id := int64(1); id <= 4; id++ {
		c.credit(id, 1)
	}
	after := c.settle(4, "after", 9, at)
	execSQL(t, c.db, "UPDATE users SET balance=balance-1,frozen_balance=1 WHERE id IN (2,3)")
	first(a)
	c.both(c.now.Add(15*time.Second), a, b)
	for id := int64(1); id <= 4; id++ {
		c.expect(id, 0, "")
	}
	deadline(b)
	c.both(c.now.Add(30*time.Second), a, b)
	c.expect(1, 0, "")
	c.expect(2, 0, "")
	c.expect(3, 1, "balance_low")
	c.expect(4, 1, "balance_low")
	user := routes(New(c.db), 3, "user", "jwt")
	original := checkFeed(t, user, userPath, 1, 1)[0]
	call[struct{}](t, user, "POST", userPath+"/read", selectIDs(t, original.ID))
	checkFeed(t, user, userPath, 1, 0)

	late(b)
	late(a)
	after(a)
	c.both(c.now.Add(45*time.Second), c.engine(), c.engine())
	c.expect(3, 1, "")
	c.expect(4, 1, "balance_low")
	execSQL(t, c.db, "UPDATE users SET balance=balance+frozen_balance,frozen_balance=0")
	c.cache.FlushAll()
	for _, sec := range []int{60, 1829, 1830, 1845} {
		c.both(c.now.Add(time.Duration(sec)*time.Second), c.engine(), c.engine())
		c.expect(1, 0, "")
		c.expect(2, 0, "")
		c.expect(3, 1, "")
		if sec < 1830 {
			c.expect(4, 1, "balance_low")
		} else {
			c.expect(4, 2, "balance_low")
		}
	}
	var preserved bool
	require.NoError(t, c.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sources_notification_reads r
 JOIN sources_balance_alerts a ON a.user_id=r.user_id AND a.id=$1
 WHERE r.notification_id=$2 AND r.user_id=3 AND a.tier=0 AND a.created_at=$3)`,
		original.Target, original.ID, c.now.Add(30*time.Second)).Scan(&preserved))
	require.True(t, preserved)
	// A subsequent actual debit, even without a receipt, re-arms the amount.
	execSQL(t, c.db, "UPDATE users SET balance=balance-1 WHERE id=3")
	c.both(c.now.Add(1860*time.Second), a, b)
	c.expect(3, 2, "balance_low")
	require.NotEqual(t, original.ID, checkFeed(t, user, userPath, 1, 1)[0].ID)
}

func TestForecastCacheRecoveryKeepsInterval(t *testing.T) {
	c := newForecastChecks(t)
	c.now = c.now.Add(20 * time.Second)
	a, b := c.engine(), c.engine()
	for _, id := range []int64{1, 2} {
		seedCoverage(t, c.db, a, id, c.now, 60, "0.10", "10")
	}
	c.both(c.now, a, b)
	at := c.now.Add(time.Second)
	c.settle(1, "reverse", 9, at)(a)
	c.credit(1, 1)
	c.credit(2, 1)
	c.settle(2, "forward", 9, at)(a)
	c.credit(3, 1)
	execSQL(t, c.db, "UPDATE users SET balance=0 WHERE id=3")
	// A receipt exactly on the prior boundary cannot prove order in this
	// interval, even if an adjustment left the same net position.
	c.settle(4, "old", 9, c.now)(a)
	c.credit(4, 1)
	c.cache.SetError("ERR simulated read outage")
	c.both(c.now.Add(15*time.Second), a)
	c.expect(3, 1, "balance_exhausted")
	c.both(c.now.Add(30*time.Second), b)
	for _, id := range []int64{1, 2, 4} {
		c.expect(id, 1, "balance_low")
	}
	c.cache.SetError("")
	recovered := c.now.Add(45 * time.Second)
	c.both(recovered, c.engine(), c.engine())
	for _, id := range []int64{1, 2} {
		f, err := a.Status(t.Context(), id, recovered)
		require.NoError(t, err)
		require.Equal(t, 60, f.Coverage)
		require.Equal(t, "ready", f.Status)
		require.Equal(t, 10, f.Tier)
	}
	c.expect(1, 1, "")
	c.expect(2, 2, "balance_eta")
	c.expect(3, 1, "balance_exhausted")
	c.expect(4, 1, "balance_low")
	// Recovery of a prior reverse receipt must not disable a new charge,
	// even within the low amount cooldown.
	c.settle(1, "next", 1, recovered.Add(time.Second))(b)
	c.both(c.now.Add(time.Minute), a, b)
	c.expect(1, 2, "balance_eta")
	c.expect(2, 2, "balance_eta")
	c.both(c.now.Add(1830*time.Second), a, b)
	c.expect(3, 1, "balance_exhausted")
	c.expect(4, 2, "balance_low")
}

// Use the real single and grouped UPDATEs against the isolated fixture.
// All four users end at the same settled balance and cumulative recharge.
func TestForecastCommittedOrdering(t *testing.T) {
	c := newForecastChecks(t)
	for _, name := range []string{"071_add_usage_billing_dedup.sql", "073_add_usage_billing_dedup_archive.sql", "318_sources_usage_evidence.sql"} {
		b, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		execSQL(t, c.db, string(b))
	}
	a, b := c.engine(), c.engine()
	c.both(c.now, a, b)
	ctx := t.Context()
	repo := repository.NewUsageBillingRepository(nil, c.db)
	command := func(id int64, cost float64) *service.UsageBillingCommand {
		return &service.UsageBillingCommand{UserID: id, APIKeyID: id, RequestID: fmt.Sprintf("charge-%d-%v", id, cost), BalanceCost: cost,
			Evidence: &service.UsageEvidence{Version: 1, Kind: "usage", ActualCost: cost}}
	}
	record := func(e *sourcesforecast.Engine, id int64, key string, s *service.UsageBalanceSettlement, sec int) {
		t.Helper()
		require.NotNil(t, s)
		require.NoError(t, e.RecordCommitted(ctx, id, key, s.Amount, s.Balance.Add(s.Frozen), s.TotalRecharged, c.now.Add(time.Duration(sec)*time.Second)))
	}
	// A hold already exists at settlement and changes again before the
	// callback. Only the original transaction can provide the correct values.
	execSQL(t, c.db, "UPDATE users SET balance=balance-1,frozen_balance=1 WHERE id<=2")
	c.credit(1, 1)
	for _, id := range []int64{1, 2} {
		res, err := repo.Apply(ctx, command(id, 9))
		require.NoError(t, err)
		require.True(t, res.Applied)
		require.NotNil(t, res.Settlement)
		require.Equal(t, "1", res.Settlement.Frozen.String())
		require.Equal(t, 9.0, res.Settlement.Amount)
		if id == 2 {
			c.credit(id, 1)
		}
		_, err = c.db.Exec("UPDATE users SET balance=balance+1,frozen_balance=0 WHERE id=$1", id)
		require.NoError(t, err)
		record(a, id, "single", res.Settlement, 2)
		record(b, id, "single", res.Settlement, 4)
	}
	c.credit(3, 1)
	pair := func(id int64, first float64) []*service.UsageBalanceSettlement {
		t.Helper()
		out, err := repo.ApplyBatch(ctx, []*service.UsageBillingCommand{command(id, first), command(id, 9-first)})
		require.NoError(t, err)
		require.Len(t, out, 2)
		require.True(t, out[0].Result.Applied && out[1].Result.Applied)
		return []*service.UsageBalanceSettlement{out[0].Result.Settlement, out[1].Result.Settlement}
	}
	forward := pair(3, 4)
	reverse := pair(4, 8)
	// Both claim paths must keep the original pricing evidence alongside
	// their settlement snapshots. Duplicates must not produce a new sample.
	duplicate := command(1, 9)
	duplicate.Evidence.SentModel = "ignored"
	replayed, err := repo.Apply(ctx, duplicate)
	require.NoError(t, err)
	require.False(t, replayed.Applied)
	require.Nil(t, replayed.Settlement)
	var matched int
	require.NoError(t, c.db.QueryRowContext(ctx, `SELECT count(*) FROM usage_billing_dedup d
 JOIN sources_usage_evidence e ON e.event_id=sha256(convert_to(d.api_key_id::text || ':' || d.request_id, 'UTF8'))
 WHERE (e.basis->>'actual_cost')::numeric=split_part(d.request_id,'-',3)::numeric
 AND NOT (e.basis ? 'sent_model')`).Scan(&matched))
	require.Equal(t, 6, matched)
	c.credit(4, 1)
	require.Equal(t, "7", forward[0].Balance.String())
	require.Equal(t, "2", forward[1].Balance.String())
	require.Equal(t, "2", reverse[0].Balance.String()) // intermediate value collides with final amount
	require.Equal(t, "1", reverse[1].Balance.String())
	// The first charge has a later callback time. A different process
	// delivers the final reverse-order receipt only after the first scan.
	record(a, 3, "first", forward[0], 5)
	record(b, 3, "last", forward[1], 1)
	record(a, 4, "first", reverse[0], 5)
	execSQL(t, c.db, "UPDATE users SET balance=balance-1,frozen_balance=1 WHERE id>=3")
	c.both(c.now.Add(15*time.Second), a, b)
	c.expect(1, 1, "balance_low")
	c.expect(2, 0, "")
	c.expect(3, 1, "balance_low")
	c.expect(4, 0, "")
	record(b, 4, "last", reverse[1], 5)
	record(a, 4, "last", reverse[1], 6)
	c.both(c.now.Add(30*time.Second), a, b)
	for id := int64(1); id <= 4; id++ {
		n, err := c.cache.Get(fmt.Sprintf("sources:forecast:%d:%d", id, c.now.Unix()/60))
		require.NoError(t, err)
		require.Equal(t, "900000000", n)
	}
	c.expect(2, 0, "")
	c.expect(4, 0, "")
	c.cache.FastForward(65 * time.Minute)
	execSQL(t, c.db, "UPDATE users SET balance=balance+frozen_balance,frozen_balance=0")
	c.both(c.now.Add(65*time.Minute), c.engine(), c.engine())
	// Amount cooldown has elapsed only for the two armed episodes.
	c.expect(1, 2, "balance_low")
	c.expect(2, 0, "")
	c.expect(3, 2, "balance_low")
	c.expect(4, 0, "")
}

func TestForecastIncompleteOrderDeadlineAndExistingAlerts(t *testing.T) {
	c := newForecastChecks(t)
	a, b := c.engine(), c.engine()
	execSQL(t, c.db, "UPDATE users SET balance=2 WHERE id IN (2,3)")
	c.both(c.now, a, b)
	c.expect(2, 1, "balance_low")
	c.expect(3, 1, "balance_low")
	c.credit(1, 1)
	c.debit(a, 1, "first", 4, c.now.Add(time.Second))
	execSQL(t, c.db, "UPDATE users SET balance=balance-5 WHERE id=1")
	// A previously delivered amount stays subject to its cooldown. Only a
	// new debit after the credit may re-arm the amount reminder.
	c.credit(2, 2)
	c.debit(a, 2, "partial", 1, c.now.Add(time.Second))
	execSQL(t, c.db, "UPDATE users SET balance=balance-1 WHERE id=2")
	c.debit(a, 3, "before", 1, c.now.Add(time.Second))
	c.credit(3, 1)
	c.credit(4, 1)
	c.debit(a, 4, "one", 4, c.now.Add(2*time.Second))
	c.debit(b, 4, "two", 5, c.now.Add(2*time.Second))
	execSQL(t, c.db, "UPDATE users SET balance=balance-1,frozen_balance=1")
	c.both(c.now.Add(15*time.Second), a, b)
	c.expect(1, 0, "")
	c.expect(2, 1, "")
	c.expect(3, 1, "")
	c.expect(4, 1, "balance_low")
	c.cache.FlushAll()
	execSQL(t, c.db, "UPDATE users SET balance=balance+1,frozen_balance=0")
	c.both(c.now.Add(30*time.Second-time.Microsecond), c.engine())
	c.expect(1, 0, "")
	c.both(c.now.Add(30*time.Second), c.engine(), c.engine())
	c.both(c.now.Add(45*time.Second), a, b)
	c.expect(1, 1, "balance_low")
	c.expect(2, 1, "")
	c.expect(3, 1, "")
	c.expect(4, 1, "balance_low")
	f, err := a.Status(t.Context(), 1, c.now.Add(45*time.Second))
	require.NoError(t, err)
	require.Nil(t, f.Minutes)
	require.Zero(t, f.Short)
	require.Zero(t, f.Long)
	c.both(c.now.Add(30*time.Minute), a, b)
	c.expect(1, 1, "balance_low")
	c.expect(2, 2, "balance_low")
	c.expect(3, 1, "")
	c.expect(4, 1, "balance_low")
}

func TestForecastReapplyPreservesExistingState(t *testing.T) {
	db := notificationDB(t)
	execSQL(t, db, `UPDATE users SET balance=CASE WHEN id IN (1,4) THEN 1 ELSE 0 END,total_recharged=50;
 INSERT INTO sources_balance_forecast(user_id,enabled,threshold,notice_balance,observed_total,await_debit,visible_from,last_tier,last_eta,last_low)
 SELECT id,true,2,balance,total_recharged,id<3,now()-interval '1 minute',CASE WHEN id=3 THEN 1 ELSE 0 END,
 CASE WHEN id=3 THEN now()-interval '30 seconds' END,CASE WHEN id=4 THEN now()-interval '30 seconds' END FROM users;
 INSERT INTO sources_balance_alerts(user_id,tier,created_at)
 SELECT user_id,last_tier,COALESCE(last_eta,last_low) FROM sources_balance_forecast WHERE user_id>=3;
 UPDATE sources_balance_forecast SET visible_from=NULL WHERE user_id IN (1,3);
 INSERT INTO sources_notification_reads(user_id,notification_id)
 SELECT user_id,'balance_exhausted:'||id||':1' FROM sources_balance_alerts WHERE user_id=3;
 INSERT INTO sources_health_retests(ticket,account_id,operator_id) VALUES ('pending',1,3)`)
	script, err := migrations.FS.ReadFile("319_sources_balance_forecast.sql")
	require.NoError(t, err)
	execSQL(t, db, string(script))
	execSQL(t, db, string(script))
	c := &forecastChecks{t: t, db: db, cache: miniredis.RunT(t), now: time.Now().UTC()}
	c.both(c.now, c.engine(), c.engine())
	c.expect(1, 0, "")
	c.expect(2, 1, "balance_exhausted")
	c.expect(3, 1, "balance_exhausted")
	c.expect(4, 1, "balance_low")
	c.both(c.now.Add(15*time.Second), c.engine(), c.engine())
	c.both(c.now.Add(time.Minute), c.engine())
	c.expect(1, 1, "balance_low")
	c.expect(2, 1, "balance_exhausted")
	c.expect(3, 1, "balance_exhausted")
	c.expect(4, 1, "balance_low")
	checkFeed(t, routes(New(db), 3, "user", "jwt"), userPath, 1, 0)
	var pending int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_health_retests WHERE uncertain").Scan(&pending))
	require.Equal(t, 1, pending)
	c.credit(3, 1)
	c.credit(4, 1)
	c.both(c.now.Add(2*time.Minute), c.engine())
	c.expect(3, 1, "")
	c.expect(4, 1, "")
}
