//go:build integration

package sourcesnotifications

import (
	"database/sql"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/sourcesforecast"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func seedAdminInbox(t *testing.T, db *sql.DB) {
	t.Helper()
	execSQL(t, db, `INSERT INTO accounts(id,name,platform,type) VALUES(1,'channel','fixture','apikey');
 UPDATE sources_wallet_management SET value=jsonb_build_object('members',jsonb_build_object('1',jsonb_build_object('wallet_id','fixture')),'profiles',
 jsonb_build_object('fixture',jsonb_build_object('runway_inbox',true,'runway',
 jsonb_build_object('account_id',1,'tier',20,'seen',now(),'sent',floor(extract(epoch from now()))))))`)
}

// Create both the real PostgreSQL balance trajectory and matching
// expiring Redis charge events. No production service or schema is used.
func seedCoverage(t *testing.T, db *sql.DB, e *sourcesforecast.Engine, id int64, now time.Time, active int, rate, balance string) {
	t.Helper()
	for i := 60; i >= 0; i-- {
		at := now.Add(-time.Duration(i) * time.Minute)
		_, err := db.Exec("UPDATE users SET balance=$1::numeric + $2::numeric*$3::int WHERE id=$4", balance, rate, min(i, active), id)
		require.NoError(t, err)
		if i < active {
			cost, err := strconv.ParseFloat(rate, 64)
			require.NoError(t, err)
			require.NoError(t, e.Record(t.Context(), id, strconv.Itoa(i), cost, at))
		}
		_, err = e.Status(t.Context(), id, at)
		require.NoError(t, err)
	}
}

func TestBalanceForecastInboxPostgres(t *testing.T) {
	db := notificationDB(t)
	execSQL(t, db, `UPDATE users SET balance=4,total_recharged=40`)
	mock := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: mock.Addr(), MaxRetries: -1})
	defer func() { _ = cache.Close() }()
	engine := sourcesforecast.New(db, cache)
	h := New(db).WithForecast(engine)
	first := routes(h, 1, "user", "jwt")
	second := routes(h, 2, "user", "jwt")
	endpoint := userPath + "/balance-forecast"
	require.Equal(t, 403, request(routes(h, 1, "admin", "api_key"), "GET", endpoint, "").Code)
	require.Equal(t, 401, request(routes(h, 0, "user", ""), "GET", endpoint, "").Code)
	for _, body := range []string{
		`{"threshold_type":"fixed","threshold":-1,"enabled":true}`, `{"threshold_type":"percentage","threshold":101,"enabled":true}`,
		`{"threshold_type":"fixed","threshold":1,"enabled":true,"user_id":2}`, `{"threshold_type":"fixed","threshold":1,"enabled":true,"enabled":false}`,
		`{"threshold_type":"percentage","threshold":100.0000000000000001,"enabled":true}`, `{"threshold_type":"fixed","threshold":1e999,"enabled":true}`, `{"threshold_type":"fixed","threshold":1,"enabled":true}{}`,
	} {
		require.Equal(t, 400, request(first, "PUT", endpoint, body).Code)
	}
	save := func(enabled string) {
		w := request(first, "PUT", endpoint, `{"threshold_type":"percentage","threshold":10,"enabled":`+enabled+`}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	}
	save("true")
	ctx := t.Context()
	now := time.Now().UTC()
	h.now = func() time.Time { return now }
	seedCoverage(t, db, engine, 1, now, 60, "1", "4")
	seedCoverage(t, db, engine, 2, now, 0, "0", "4")
	require.NoError(t, engine.Tick(ctx, now))
	read := func(r http.Handler) sourcesforecast.Forecast {
		w := request(r, "GET", endpoint+"?user_id=1", "")
		require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
		return call[sourcesforecast.Forecast](t, r, "GET", endpoint, "")
	}
	f := read(first)
	require.Equal(t, 5, f.Tier)
	require.Equal(t, 4.0, *f.Effective)
	require.Equal(t, "idle", read(second).Status)
	require.False(t, read(second).Enabled)
	feed := func() gjson.Result { return gjson.Get(request(first, "GET", userPath, "").Body.String(), "data") }
	require.Equal(t, int64(1), feed().Get("total").Int())
	require.Equal(t, int64(5), feed().Get("items.0.tier").Int())
	id := feed().Get("items.0.id").Str
	require.Equal(t, 200, request(second, "POST", userPath+"/read", selectIDs(t, id)).Code)
	require.Equal(t, int64(1), feed().Get("unread").Int())
	checkFeed(t, second, userPath, 0, 0)
	require.Equal(t, 200, request(first, "POST", userPath+"/read", selectIDs(t, id)).Code)
	require.Zero(t, feed().Get("unread").Int())
	execSQL(t, db, `UPDATE users SET balance=3 WHERE id=1`)
	require.NoError(t, engine.Record(ctx, 1, "another", 1, now))
	require.NoError(t, engine.Tick(ctx, now))
	require.Equal(t, int64(1), feed().Get("total").Int())
	execSQL(t, db, `UPDATE users SET total_recharged=80,balance=42 WHERE id=1`)
	require.NoError(t, engine.Record(ctx, 1, "after", 1, now))
	require.NoError(t, engine.Tick(ctx, now.Add(time.Minute)))
	require.Equal(t, int64(0), feed().Get("total").Int())
	save("false")
	require.NoError(t, engine.Record(ctx, 1, "disabled", 1, now))
	require.NoError(t, engine.Tick(ctx, now.Add(31*time.Minute)))
	require.Equal(t, int64(0), feed().Get("total").Int())
	seedAdminInbox(t, db)
	staff := routes(h, 3, "admin", "jwt")
	inbox := gjson.Get(request(staff, "GET", adminPath, "").Body.String(), "data.items.0")
	require.Equal(t, "wallet_eta", inbox.Get("kind").Str)
	require.Equal(t, int64(20), inbox.Get("tier").Int())
	require.Equal(t, 200, request(staff, "POST", adminPath+"/read", selectIDs(t, inbox.Get("id").Str)).Code)
	require.Zero(t, gjson.Get(request(staff, "GET", adminPath, "").Body.String(), "data.unread").Int())
	checkFeed(t, staff, userPath, 0, 0)
	require.Equal(t, 403, request(first, "GET", adminPath, "").Code)
	checkFeed(t, second, userPath, 0, 0)
	mock.Close()
	require.Equal(t, "unavailable", read(first).Status)
}
