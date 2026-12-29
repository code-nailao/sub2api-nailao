//go:build integration

package sourcesnotifications

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/sourcesforecast"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestForecastCoverageAndExactAlerts(t *testing.T) {
	db := notificationDB(t)
	ctx := t.Context()
	mock := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: mock.Addr(), MaxRetries: -1})
	defer func() { _ = cache.Close() }()
	e := sourcesforecast.New(db, cache)
	other := sourcesforecast.New(db, cache)
	now := time.Now().UTC().Truncate(time.Minute).Add(time.Second)
	execSQL(t, db, `UPDATE users SET balance=1.23,total_recharged=4.10; UPDATE users SET balance=0 WHERE id=4`)
	for id := int64(1); id <= 4; id++ {
		pref := sourcesforecast.Preferences{Enabled: true, Type: "fixed"}
		if id == 1 {
			pref.Type = "percentage"
			pref.Threshold = 30
		}
		if id == 3 {
			pref.Threshold = 5
		}
		require.NoError(t, e.Save(ctx, id, pref))
	}
	read := func(id int64) sourcesforecast.Forecast {
		f, err := other.Status(ctx, id, now)
		require.NoError(t, err)
		return f
	}
	require.Equal(t, "incomplete", read(1).Status)
	seedCoverage(t, db, e, 2, now, 60, "0.03", "1.80")
	seedCoverage(t, db, e, 3, now, 60, "1", "5")
	full := read(3)
	require.Equal(t, 60, full.Coverage)
	require.Equal(t, 5, full.Tier)
	require.Equal(t, 5.0, *full.Minutes)
	for i := 3; i < 60; i++ {
		mock.Del(fmt.Sprintf("sources:forecast:3:%d", now.Unix()/60-int64(i)))
	}
	partial := read(3)
	require.Equal(t, "incomplete", partial.Status)
	require.Nil(t, partial.Minutes)
	require.Zero(t, partial.Tier)
	for i := 0; i < 3; i++ {
		mock.Del(fmt.Sprintf("sources:forecast:3:%d", now.Unix()/60-int64(i)))
	}
	require.Equal(t, "incomplete", read(3).Status)
	exact := read(2)
	require.Equal(t, 60, exact.Tier)
	require.Equal(t, 60.0, *exact.Minutes)
	require.Equal(t, 1.23, *read(1).Effective)
	var wg sync.WaitGroup
	errors := make(chan error, 2)
	for _, engine := range []*sourcesforecast.Engine{e, other} {
		wg.Go(func() { errors <- engine.Tick(ctx, now) })
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		require.NoError(t, err)
	}
	count := func(id int64, tier int) int {
		var n int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_balance_alerts WHERE user_id=$1 AND tier=$2", id, tier).Scan(&n))
		return n
	}
	require.Equal(t, 1, count(1, 0))
	require.Equal(t, 1, count(2, 60))
	require.Equal(t, 1, count(3, 0))
	require.Equal(t, 1, count(4, 1))
	// Resetting preferences cannot create another low alert during cooldown.
	require.NoError(t, e.Save(ctx, 1, sourcesforecast.Preferences{Enabled: true, Type: "fixed", Threshold: 2}))
	require.NoError(t, e.Tick(ctx, now.Add(2*time.Second)))
	require.Equal(t, 1, count(1, 0))
	// More urgent within 15 seconds, without another charge or a timer retry.
	execSQL(t, db, "UPDATE users SET balance=0.10 WHERE id=2")
	require.NoError(t, e.Record(ctx, 2, "last", 1.70, now.Add(15*time.Second)))
	require.NoError(t, e.Tick(ctx, now.Add(15*time.Second)))
	require.Equal(t, 1, count(2, 5))
	require.NoError(t, e.Tick(ctx, now.Add(75*time.Second)))
	require.Equal(t, 1, count(2, 5))
	user := routes(New(db), 2, "user", "jwt")
	unread := func() int64 { return gjson.Get(request(user, "GET", userPath, "").Body.String(), "data.unread").Int() }
	require.Equal(t, int64(1), unread())
	execSQL(t, db, "UPDATE users SET total_recharged=total_recharged+1,balance=balance+1 WHERE id=2")
	require.Zero(t, unread())
	require.NoError(t, e.Tick(ctx, now.Add(90*time.Second)))
	require.Zero(t, unread())
	// A new debit after the refill re-arms the ladder; the old receipt stays hidden.
	execSQL(t, db, "UPDATE users SET balance=0.10 WHERE id=2")
	require.NoError(t, e.Record(ctx, 2, "new-debit", 1, now.Add(100*time.Second)))
	require.NoError(t, e.Tick(ctx, now.Add(100*time.Second)))
	require.Equal(t, 2, count(2, 5))
	require.Equal(t, int64(1), unread())
	mock.FlushAll()
	require.Equal(t, "incomplete", read(2).Status)
	mock.Close()
	require.NoError(t, e.Save(ctx, 3, sourcesforecast.Preferences{Enabled: true, Type: "fixed", Threshold: 6}))
	require.NoError(t, e.Tick(ctx, now.Add(33*time.Minute)))
	require.Equal(t, 2, count(3, 0))
	require.Equal(t, "unavailable", read(3).Status)
}

func TestForecastMissedSettlementInPopulatedBucket(t *testing.T) {
	db := notificationDB(t)
	cache := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	defer func() { _ = cache.Close() }()
	e := sourcesforecast.New(db, cache)
	now := time.Now().UTC()
	seedCoverage(t, db, e, 1, now, 60, "1", "5")
	execSQL(t, db, "UPDATE users SET balance=balance-1 WHERE id=1")
	f, err := e.Status(t.Context(), 1, now)
	require.NoError(t, err)
	require.Nil(t, f.Minutes)
	require.Equal(t, "incomplete", f.Status)
	require.NoError(t, e.Record(t.Context(), 1, "delayed", 1, now))
	require.NoError(t, e.Record(t.Context(), 1, "delayed", 1, now))
	f, err = e.Status(t.Context(), 1, now)
	require.NoError(t, err)
	require.Equal(t, 5, f.Tier)
	f, err = e.Status(t.Context(), 1, now.Add(2*time.Hour))
	require.NoError(t, err)
	require.Equal(t, "incomplete", f.Status)
}
