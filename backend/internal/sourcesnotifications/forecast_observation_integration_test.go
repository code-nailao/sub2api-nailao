//go:build integration

package sourcesnotifications

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/sourcesforecast"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type forecastChecks struct {
	t     *testing.T
	db    *sql.DB
	cache *miniredis.Miniredis
	now   time.Time
}

func newForecastChecks(t *testing.T) *forecastChecks {
	t.Helper()
	db := notificationDB(t)
	execSQL(t, db, `UPDATE users SET balance=10,total_recharged=40;
 INSERT INTO sources_balance_forecast(user_id,enabled,threshold) SELECT id,true,2 FROM users`)
	return &forecastChecks{t: t, db: db, cache: miniredis.RunT(t), now: time.Now().UTC().Truncate(time.Minute).Add(time.Second)}
}
func (c *forecastChecks) engine() *sourcesforecast.Engine {
	cache := redis.NewClient(&redis.Options{Addr: c.cache.Addr(), MaxRetries: -1})
	c.t.Cleanup(func() { _ = cache.Close() })
	return sourcesforecast.New(c.db, cache)
}
func (c *forecastChecks) expect(id int64, count int, kind string) {
	c.t.Helper()
	var n int
	require.NoError(c.t, c.db.QueryRow("SELECT count(*) FROM sources_balance_alerts WHERE user_id=$1", id).Scan(&n))
	require.Equal(c.t, count, n)
	resp := request(routes(New(c.db), id, "user", "jwt"), http.MethodGet, userPath, "")
	require.Equal(c.t, 200, resp.Code)
	require.Equal(c.t, kind, gjson.Get(resp.Body.String(), "data.items.0.kind").Str)
	require.LessOrEqual(c.t, gjson.Get(resp.Body.String(), "data.total").Int(), int64(1))
	if kind != "" {
		var waiting bool
		require.NoError(c.t, c.db.QueryRow("SELECT await_debit FROM sources_balance_forecast WHERE user_id=$1", id).Scan(&waiting))
		require.False(c.t, waiting)
	}
}
func (c *forecastChecks) debit(e *sourcesforecast.Engine, id int64, key string, cost int, at time.Time) {
	c.t.Helper()
	var after float64
	require.NoError(c.t, c.db.QueryRow("UPDATE users SET balance=balance-$1 WHERE id=$2 RETURNING balance+COALESCE(frozen_balance,0)", cost, id).Scan(&after))
	require.NoError(c.t, e.RecordSettled(c.t.Context(), id, key, float64(cost), after, at))
}
func (c *forecastChecks) credit(id int64, n int) {
	c.t.Helper()
	_, err := c.db.Exec("UPDATE users SET balance=balance+$1,total_recharged=total_recharged+$1 WHERE id=$2", n, id)
	require.NoError(c.t, err)
}
func (c *forecastChecks) both(at time.Time, engines ...*sourcesforecast.Engine) {
	c.t.Helper()
	var wg sync.WaitGroup
	failures := make(chan error, len(engines))
	for _, engine := range engines {
		wg.Go(func() { failures <- engine.Tick(c.t.Context(), at) })
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		require.NoError(c.t, err)
	}
}

func TestForecastOrderedReceiptsAndReplay(t *testing.T) {
	c := newForecastChecks(t)
	a, b := c.engine(), c.engine()
	c.both(c.now, a, b)
	at := c.now.Add(time.Second)
	// The same final balance and recharge total can come from opposite orders.
	// Reverse order even when the pre-credit debit is delivered later.
	c.credit(1, 1)
	c.debit(a, 1, "once", 10, at)
	execSQL(t, c.db, "UPDATE users SET balance=balance-10 WHERE id=2")
	c.credit(2, 1)
	require.NoError(t, b.RecordSettled(t.Context(), 2, "before", 10, 0, at))
	c.credit(3, 10)
	c.debit(b, 3, "overdraft", 21, at)
	c.credit(4, 10)
	c.both(c.now.Add(15*time.Second), a, b)
	c.expect(1, 1, "balance_low")
	c.expect(2, 0, "")
	c.expect(3, 1, "balance_exhausted")
	c.expect(4, 0, "")
	// Replayed callbacks, even from a new service, never count twice.
	restarted := c.engine()
	require.NoError(t, restarted.RecordSettled(t.Context(), 1, "once", 10, 1, at.Add(20*time.Second)))
	require.NoError(t, restarted.RecordSettled(t.Context(), 3, "overdraft", 21, -1, at.Add(20*time.Second)))
	c.both(c.now.Add(30*time.Second), restarted)
	c.expect(1, 1, "balance_low")
	c.expect(2, 0, "")
	c.expect(3, 1, "balance_exhausted")
	c.expect(4, 0, "")
	c.credit(3, 1)
	c.both(c.now.Add(35*time.Second), restarted)
	c.expect(3, 1, "")
	// Unrelated hold and release do not simulate a post-credit debit.
	execSQL(t, c.db, "UPDATE users SET frozen_balance=balance,balance=0 WHERE id=4")
	c.both(c.now.Add(45*time.Second), restarted)
	f, err := a.Status(t.Context(), 4, c.now.Add(45*time.Second))
	require.NoError(t, err)
	require.Equal(t, "reserved", f.Status)
	require.Nil(t, f.Minutes)
	c.expect(4, 0, "")
	execSQL(t, c.db, "UPDATE users SET balance=frozen_balance,frozen_balance=0 WHERE id=4")
	c.both(c.now.Add(time.Minute), restarted)
	c.expect(4, 0, "")
	c.debit(a, 4, "new", 20, c.now.Add(62*time.Second))
	c.both(c.now.Add(75*time.Second), a, b)
	c.expect(4, 1, "balance_exhausted")
}

func TestForecastHoldReleaseAndReceiptSequence(t *testing.T) {
	c := newForecastChecks(t)
	a := c.engine()
	c.both(c.now, a)
	execSQL(t, c.db, "UPDATE users SET balance=0,frozen_balance=10 WHERE id=1")
	c.both(c.now.Add(15*time.Second), a)
	c.expect(1, 0, "")
	execSQL(t, c.db, "UPDATE users SET balance=10,frozen_balance=0 WHERE id=1")
	c.both(c.now.Add(30*time.Second), a)
	c.expect(1, 0, "")
	c.debit(a, 1, "direct", 9, c.now.Add(31*time.Second))
	c.both(c.now.Add(45*time.Second), a)
	c.expect(1, 1, "balance_low")
	// A pure credit cannot turn a duplicate delivery of an old charge
	// into a matching receipt for the new episode.
	c.credit(1, 1)
	require.NoError(t, a.RecordSettled(t.Context(), 1, "direct", 9, 2, c.now.Add(50*time.Second)))
	c.both(c.now.Add(time.Minute), a)
	c.expect(1, 1, "")
	c.both(c.now.Add(31*time.Minute), c.engine())
	c.expect(1, 1, "")
}

func TestForecastDelayedReceiptAfterRefillAndColdCache(t *testing.T) {
	c := newForecastChecks(t)
	a := c.engine()
	c.both(c.now, a)
	c.credit(1, 1)
	c.credit(2, 1)
	execSQL(t, c.db, "UPDATE users SET balance=1 WHERE id=1;UPDATE users SET balance=0 WHERE id=2")
	c.both(c.now.Add(15*time.Second), a)
	c.expect(1, 0, "")
	c.expect(2, 1, "balance_exhausted")
	b := c.engine()
	require.NoError(t, b.RecordSettled(t.Context(), 1, "late", 10, 1, c.now.Add(time.Second)))
	c.both(c.now.Add(30*time.Second), a, b)
	c.expect(1, 1, "balance_low")
	c.cache.FlushAll()
	c.both(c.now.Add(45*time.Second), c.engine())
	c.expect(1, 1, "balance_low")
	c.expect(2, 1, "balance_exhausted")
}

func TestForecastIndependentLowDuringCacheLoss(t *testing.T) {
	c := newForecastChecks(t)
	a := c.engine()
	c.both(c.now, a)
	// Mixed interval without a surviving receipt, and a pure credit which
	// leaves the balance under a newly configured threshold.
	require.NoError(t, a.Save(t.Context(), 2, sourcesforecast.Preferences{Enabled: true, Type: "fixed", Threshold: 20}))
	c.credit(1, 1)
	c.credit(2, 1)
	execSQL(t, c.db, "UPDATE users SET balance=1 WHERE id=1")
	c.cache.Close()
	c.both(c.now.Add(15*time.Second), a)
	c.expect(1, 0, "")
	c.both(c.now.Add(30*time.Second), a)
	c.expect(1, 1, "balance_low")
	c.expect(2, 0, "")
	c.both(c.now.Add(45*time.Second), a)
	c.expect(1, 1, "balance_low")
	c.expect(2, 0, "")
}

func TestForecastRecoveryAndVisibility(t *testing.T) {
	c := newForecastChecks(t)
	a, b := c.engine(), c.engine()
	for id := int64(1); id <= 3; id++ {
		seedCoverage(t, c.db, a, id, c.now, 60, "1", "5")
	}
	c.both(c.now, a, b)
	for id := int64(1); id <= 3; id++ {
		c.expect(id, 1, "balance_eta")
	}
	require.NoError(t, a.Save(t.Context(), 1, sourcesforecast.Preferences{Enabled: true, Type: "fixed", Threshold: 3}))
	c.both(c.now.Add(25*time.Second), b)
	c.expect(1, 1, "balance_eta")
	c.cache.FastForward(time.Minute)
	at := c.now.Add(time.Minute)
	execSQL(t, c.db, "UPDATE users SET balance=4 WHERE id IN (1,2)")
	require.NoError(t, a.RecordSettled(t.Context(), 2, "control", 1, 4, at))
	c.both(at, a, b)
	key := fmt.Sprintf("sources:forecast:proof:1:%d", at.Unix()/60)
	require.False(t, c.cache.Exists(key))
	c.expect(1, 1, "")
	c.expect(2, 1, "balance_eta")
	require.NoError(t, b.RecordSettled(t.Context(), 1, "late", 1, 4, at))
	c.both(at.Add(15*time.Second), b)
	require.True(t, c.cache.Exists(key))
	for id := int64(1); id <= 2; id++ {
		f, err := a.Status(t.Context(), id, at.Add(15*time.Second))
		require.NoError(t, err)
		require.Equal(t, "ready", f.Status)
		require.Equal(t, 60, f.Coverage)
		require.Equal(t, 5, f.Tier)
	}
	c.expect(1, 1, "")
	c.cache.Del(fmt.Sprintf("sources:forecast:2:%d", at.Unix()/60-4))
	c.both(at.Add(30*time.Second), a)
	c.expect(2, 1, "")
	for minute := 2; minute <= 61; minute++ {
		c.cache.FastForward(time.Minute)
		c.both(c.now.Add(time.Duration(minute)*time.Minute), a)
	}
	f, err := b.Status(t.Context(), 3, c.now.Add(61*time.Minute))
	require.NoError(t, err)
	require.Equal(t, "idle", f.Status)
	require.Nil(t, f.Minutes)
	c.expect(3, 1, "")
}

func TestForecastPostgresTimePrecision(t *testing.T) {
	c := newForecastChecks(t)
	e := c.engine()
	execSQL(t, c.db, "UPDATE users SET balance=0 WHERE id=1;UPDATE users SET balance=1 WHERE id=2")
	at := c.now.Add(999 * time.Nanosecond)
	c.both(at, e)
	var delta float64
	require.NoError(t, c.db.QueryRow("SELECT extract(epoch FROM (p.last_eta-a.created_at))*1000000 FROM sources_balance_forecast p JOIN sources_balance_alerts a USING(user_id) WHERE p.user_id=1").Scan(&delta))
	require.Zero(t, delta)
	c.expect(1, 1, "balance_exhausted")
	c.expect(2, 1, "balance_low")
}

func TestForecastExpiryWithoutWorker(t *testing.T) {
	c := newForecastChecks(t)
	a := c.engine()
	seedCoverage(t, c.db, a, 1, c.now, 60, "1", "5")
	c.both(c.now, a)
	c.expect(1, 1, "balance_eta")
	execSQL(t, c.db, "UPDATE sources_balance_forecast SET eta_valid_until=now()-interval '1 second' WHERE user_id=1")
	c.expect(1, 1, "")
	// The scheduler timestamp can predate the SQL check after a delayed
	// scan. The database expiry must still win over a stale tick.
	c.both(c.now.Add(time.Second), c.engine())
	c.expect(1, 1, "")
}

func TestForecastExactPageWrap(t *testing.T) {
	c := newForecastChecks(t)
	execSQL(t, c.db, `UPDATE sources_balance_forecast SET enabled=false;
 INSERT INTO users(id,email,password_hash,role,balance) SELECT n,'synthetic-'||n,'','user',1 FROM generate_series(5,4100) n;
 INSERT INTO sources_balance_forecast(user_id,enabled,threshold) SELECT id,true,1 FROM users WHERE id>4`)
	e := c.engine()
	start := c.now.Add(45 * time.Second)
	for i := range 5 {
		if i > 0 {
			c.cache.FastForward(15 * time.Second)
		}
		c.both(start.Add(time.Duration(i)*15*time.Second), e)
		var n int
		require.NoError(t, c.db.QueryRow("SELECT count(*) FROM sources_balance_alerts").Scan(&n))
		require.Equal(t, min(i+1, 4)*1024, n)
	}
	for _, id := range []int64{5, 1028} {
		require.True(t, c.cache.Exists(fmt.Sprintf("sources:forecast:proof:%d:%d", id, start.Unix()/60+1)))
	}
}

// A final changed account witnesses each real scheduler visit. The final
// visit checks that a deferred amount notification is not delivered twice.
func TestForecastWallClockCycles(t *testing.T) {
	if testing.Short() {
		t.Skip("requires four real scheduler periods")
	}
	c := newForecastChecks(t)
	execSQL(t, c.db, `INSERT INTO users(id,email,password_hash,role,balance,total_recharged)
 SELECT n,'tick-'||n,'','user',10,40 FROM generate_series(5,9) n;
 INSERT INTO sources_balance_forecast(user_id,enabled,threshold) SELECT id,true,2 FROM users WHERE id>=5`)
	a := c.engine()
	start := time.Now()
	a.Start()
	defer a.Stop()
	wait := func(query string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 24*time.Second)
		defer cancel()
		require.Eventually(t, func() bool {
			var ready bool
			return c.db.QueryRowContext(ctx, query).Scan(&ready) == nil && ready
		}, 23*time.Second, 100*time.Millisecond)
		t.Logf("elapsed %s", time.Since(start).Round(time.Millisecond))
	}
	wait("SELECT count(*)=9 FROM sources_balance_forecast WHERE notice_balance=10")
	c.credit(1, 10)
	c.debit(a, 1, "charge", 20, time.Now().UTC())
	c.debit(a, 2, "direct", 10, time.Now().UTC())
	c.credit(3, 10)
	c.debit(a, 3, "low", 19, time.Now().UTC())
	c.credit(4, 10)
	c.credit(5, 1)
	c.debit(a, 5, "first", 4, time.Now().UTC())
	execSQL(t, c.db, "UPDATE users SET balance=balance-5 WHERE id=5")
	c.credit(6, 1)
	c.debit(a, 6, "after", 9, time.Now().UTC())
	c.debit(a, 7, "before", 9, time.Now().UTC())
	c.credit(7, 1)
	execSQL(t, c.db, "UPDATE users SET balance=balance-1,frozen_balance=1 WHERE id IN (6,7)")
	lateReverse := c.settle(8, "reverse", 9, time.Now().UTC())
	c.credit(8, 1)
	c.credit(9, 1)
	wait("SELECT notice_balance=11 FROM sources_balance_forecast WHERE user_id=9")
	c.expect(8, 0, "")
	c.expect(5, 0, "")
	c.expect(6, 1, "balance_low")
	c.expect(7, 0, "")
	c.expect(1, 1, "balance_exhausted")
	c.expect(2, 1, "balance_exhausted")
	c.expect(3, 1, "balance_low")
	c.expect(4, 0, "")
	require.NoError(t, c.engine().RecordSettled(t.Context(), 1, "charge", 20, 0, time.Now().UTC()))
	c.credit(4, 1)
	execSQL(t, c.db, "UPDATE users SET balance=balance+1,frozen_balance=0 WHERE id IN (6,7)")
	c.credit(9, 1)
	wait("SELECT notice_balance=12 FROM sources_balance_forecast WHERE user_id=9")
	// An actual ticker timestamp can be just shy of the full 15 seconds
	// after truncation. Only allow an extra visit if the deadline proves it.
	var early bool
	require.NoError(t, c.db.QueryRow(`SELECT COALESCE(p.recheck_low_at>w.observed_at,false)
 FROM sources_balance_forecast p JOIN sources_balance_forecast w ON w.user_id=9 WHERE p.user_id=8`).Scan(&early))
	if early {
		c.expect(5, 0, "")
		c.expect(8, 0, "")
		wait("SELECT count(*)=2 FROM sources_balance_alerts WHERE user_id IN (5,8) AND tier=0")
	}
	c.expect(8, 1, "balance_low")
	lateReverse(c.engine())
	c.expect(5, 1, "balance_low")
	c.expect(6, 1, "balance_low")
	c.expect(7, 0, "")
	c.expect(1, 1, "balance_exhausted")
	c.expect(2, 1, "balance_exhausted")
	c.expect(3, 1, "balance_low")
	c.expect(4, 0, "")
	require.NoError(t, c.engine().RecordSettled(t.Context(), 5, "first", 4, 7, time.Now().UTC()))
	c.credit(9, 1)
	wait("SELECT notice_balance=13 FROM sources_balance_forecast WHERE user_id=9")
	c.expect(5, 1, "balance_low")
	c.expect(6, 1, "balance_low")
	c.expect(7, 0, "")
	c.expect(8, 1, "")
	c.expect(9, 0, "")
}
