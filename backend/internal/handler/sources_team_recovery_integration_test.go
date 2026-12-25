//go:build integration

package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func (f *teamKeyFixture) receipt(fn gin.HandlerFunc, actor, team int64, id, body string) (int, gjson.Result) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(team)}, {Key: "hold_id", Value: id}}
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: actor})
	// Even a forged elevated session role still requires an active database admin.
	c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
	fn(c)
	return w.Code, gjson.GetBytes(w.Body.Bytes(), "data")
}

func TestTeamGatewayRecoveryPostgres(t *testing.T) {
	db, restart := restartableTeamDatabase(t)
	f := teamKeyFixtureOn(t, db)
	secret := f.create(t, f.member).Get("key").String()
	ctx := t.Context()
	stages := []string{"reserved", "sent", "unknown", "rejected", "failed"}
	ids := make(map[string]string)
	for _, stage := range stages {
		k := f.authenticate(t, secret)
		req, finish, err := k.ReserveTeamRequest(k.WithTeamRequest(ctx, stage), 0.25)
		require.NoError(t, err)
		if stage != "reserved" {
			require.NoError(t, service.BeginTeamUpstream(req))
		}
		switch stage {
		case "unknown":
			service.ObserveTeamResponse(req, 504, "fixture-unconfirmed")
		case "rejected":
			service.ObserveTeamResponse(req, 429)
			f.exec(t, `CREATE FUNCTION fixture_release_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic'; END $$;
 CREATE TRIGGER fixture_release BEFORE UPDATE ON sources_team_holds FOR EACH ROW WHEN (NEW.state='released') EXECUTE FUNCTION fixture_release_failure()`)
			finish()
			f.exec(t, "DROP TRIGGER fixture_release ON sources_team_holds")
		case "failed":
			service.ObserveTeamResponse(req, 200, "fixture-charged")
			f.exec(t, `CREATE FUNCTION fixture_usage_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic'; END $$;
 CREATE TRIGGER fixture_failure BEFORE INSERT ON usage_logs FOR EACH ROW EXECUTE FUNCTION fixture_usage_failure()`)
			require.Error(t, f.bill(k, 10))
		}
		var id string
		require.NoError(t, db.QueryRow("SELECT id FROM sources_team_holds WHERE phase=$1", stage).Scan(&id))
		ids[stage] = id
	}
	// No request cleanup. Discard every service and connection, restart the
	// private cluster, then reacquire only the durable receipts with fresh Redis.
	f.connect(t, restart())
	require.Equal(t, 1.25, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
	for _, stage := range stages {
		k := f.authenticate(t, secret)
		_, _, err := k.ReserveTeamRequest(k.WithTeamRequest(ctx, stage), 0.1)
		require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)
	}
	call := func(fn gin.HandlerFunc, actor int64, id, body string, want int) gjson.Result {
		t.Helper()
		status, d := f.receipt(fn, actor, f.team, id, body)
		require.Equal(t, want, status)
		return d
	}
	list := call(f.h.AdminHolds, f.admin, "", "", 200)
	require.Equal(t, int64(5), list.Get("total").Int())
	require.NotContains(t, list.Raw, "evidence")
	require.NotContains(t, list.Raw, "CredentialDigest")
	call(f.h.AdminHold, f.member, ids["sent"], "", 403)
	call(f.h.ReconcileHold, f.owner, ids["reserved"], "", 403)
	call(f.h.ReconcileHold, f.admin, ids["reserved"], `{"amount":1}`, 400)
	status, _ := f.receipt(f.h.ReconcileHold, f.admin, f.team+1, ids["reserved"], "{}")
	require.Equal(t, 403, status)
	for _, stage := range []string{"reserved", "rejected"} {
		var original string
		for range 2 {
			d := call(f.h.ReconcileHold, f.admin, ids[stage], "{}", 200)
			require.Equal(t, "released", d.Get("state").String())
			require.Equal(t, f.admin, d.Get("events.@reverse.0.actor_user_id").Int())
			original = d.Get("request_id").String()
		}
		k := f.authenticate(t, secret)
		_, done, err := k.ReserveTeamRequest(k.WithTeamRequest(ctx, stage), 0.25)
		require.NoError(t, err)
		prior := call(f.h.ReconcileHold, f.admin, ids[stage], "{}", 200)
		require.Equal(t, original, prior.Get("request_id").String())
		require.Equal(t, "released", prior.Get("state").String())
		done()
	}
	for _, stage := range []string{"sent", "unknown"} {
		call(f.h.ReconcileHold, f.admin, ids[stage], "{}", 409)
		d := call(f.h.AdminHold, f.admin, ids[stage], "", 200)
		require.Equal(t, "held", d.Get("state").String())
		require.Equal(t, "reconciliation_denied", d.Get("events.@reverse.0.reason").String())
	}
	d := call(f.h.AdminHold, f.admin, ids["failed"], "", 200)
	require.Equal(t, "fixture-charged", d.Get("upstream_ref").String())
	require.True(t, d.Get("can_reconcile").Bool())
	call(f.h.ReconcileHold, f.admin, ids["failed"], "", 409)
	require.Equal(t, 0., f.number(t, "SELECT count(*) FROM sources_team_ledger"))
	require.Equal(t, 0., f.number(t, "SELECT count(*) FROM usage_billing_dedup"))
	require.Equal(t, 0.75, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
	f.exec(t, "DROP TRIGGER fixture_failure ON usage_logs")
	// New pricing, revocation and missing original Redis cannot alter this bill.
	f.exec(t, "UPDATE groups SET rate_multiplier=99 WHERE id=$1", f.group)
	f.exec(t, "UPDATE sources_team_members SET status='removed' WHERE user_id=$1", f.member)
	var wg sync.WaitGroup
	results := make([]int, 6)
	for i := range results {
		wg.Go(func() { results[i], _ = f.receipt(f.h.ReconcileHold, f.admin, f.team, ids["failed"], "{}") })
	}
	wg.Wait()
	for _, status := range results {
		require.Equal(t, 200, status)
	}
	d = call(f.h.AdminHold, f.admin, ids["failed"], "", 200)
	require.Equal(t, "settled", d.Get("state").String())
	require.Equal(t, f.admin, d.Get("events.@reverse.0.actor_user_id").Int())
	require.Equal(t, 1., f.number(t, "SELECT count(*) FROM sources_team_ledger WHERE action='usage'"))
	require.Equal(t, 1., f.number(t, "SELECT count(*) FROM usage_billing_dedup"))
	require.Equal(t, 1., f.number(t, "SELECT count(*) FROM usage_logs"))
	require.Equal(t, 0.00006, f.number(t, "SELECT actual_cost FROM usage_logs"))
	require.Equal(t, 9.49994, f.number(t, "SELECT balance FROM users WHERE id=$1", f.wallet))
	require.Equal(t, 0.5, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
	require.Equal(t, 10., f.number(t, "SELECT balance FROM users WHERE id=$1", f.member))
}

func TestTeamGatewayDispatchRacePostgres(t *testing.T) {
	f := newTeamKeyFixture(t)
	token := f.create(t, f.member).Get("key").String()
	ctx := t.Context()
	for range 8 {
		k := f.authenticate(t, token)
		req, done, err := k.ReserveTeamRequest(k.WithTeamRequest(ctx, uuid.NewString()), 0.1)
		require.NoError(t, err)
		var id string
		require.NoError(t, f.db.QueryRow("SELECT id FROM sources_team_holds WHERE phase='reserved'").Scan(&id))
		var wg sync.WaitGroup
		var sent error
		var status int
		start := make(chan struct{})
		wg.Go(func() { <-start; sent = service.BeginTeamUpstream(req) })
		wg.Go(func() { <-start; status, _ = f.receipt(f.h.ReconcileHold, f.admin, f.team, id, "{}") })
		close(start)
		wg.Wait()
		if sent == nil {
			require.Equal(t, 409, status)
			service.ObserveTeamResponse(req, 429)
		} else {
			require.Equal(t, 200, status)
		}
		done()
		require.Equal(t, 0., f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
		require.Equal(t, 10., f.number(t, "SELECT balance FROM users WHERE id=$1", f.wallet))
	}
}

func TestTeamGatewayPersonalHandoffPostgres(t *testing.T) {
	f := trial(t)
	ctx := t.Context()
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, f.db)))
	users := repository.NewUserRepository(client, f.db)
	redisServer := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: redisServer.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = rdb.Close() })
	cfg := &config.Config{RunMode: config.RunModeStandard}
	cache := repository.NewBillingCache(rdb)
	bills := service.NewBillingCacheService(cache, users, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(bills.Stop)
	f.h.Billing = bills
	keys := service.NewAPIKeyService(repository.NewAPIKeyRepository(client, f.db), users, nil, nil, nil, nil, cfg)
	credential := uuid.NewString()
	var key int64
	require.NoError(t, f.db.QueryRow("INSERT INTO api_keys(user_id,key,name) VALUES($1,$2,'personal') RETURNING id", f.owner, credential).Scan(&key))
	markerCount := func() int {
		var n int
		require.NoError(t, f.db.QueryRow("SELECT count(*) FROM sources_personal_spends WHERE user_id=$1", f.owner).Scan(&n))
		return n
	}
	for _, google := range []bool{false, true} {
		auth := gin.HandlerFunc(middleware.NewAPIKeyAuthMiddleware(keys, nil, cfg))
		path := "/v1/messages"
		if google {
			auth = middleware.APIKeyAuthGoogle(keys, cfg)
			path = "/v1beta/models/m:generateContent"
		}
		engine := gin.New()
		var task service.UsageRecordTask
		engine.POST(path, auth, func(c *gin.Context) {
			require.Equal(t, 1, markerCount())
			require.NotEmpty(t, service.PersonalSpendID(c.Request.Context(), f.owner))
			require.NoError(t, service.BeginPersonalDispatch(c.Request.Context()))
			service.ObservePersonalDispatch(c.Request.Context(), 200)
			task, _ = wrapUsageRecordTaskContext(c.Request.Context(), func(workerCtx context.Context) {
				require.Equal(t, 1, markerCount())
				f.want(t, f.owner, "deposit", 0, f.amount(1), 409)
				repo := repository.NewUsageBillingRepository(nil, f.db)
				id := uuid.NewString()
				for _, applied := range []bool{true, false} {
					res, err := repo.Apply(workerCtx, &service.UsageBillingCommand{RequestID: id, APIKeyID: key, UserID: f.owner, BalanceCost: 1})
					require.NoError(t, err)
					require.Equal(t, applied, res.Applied)
				}
			})
			c.Status(204)
		})
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+credential)
		engine.ServeHTTP(w, req)
		require.Equal(t, 204, w.Code)
		require.Equal(t, 1, markerCount())
		task(ctx)
		require.Zero(t, markerCount())
	}
	var charged int
	require.NoError(t, f.db.QueryRow("SELECT count(*) FROM sources_personal_spend_receipts WHERE user_id=$1 AND api_key_id=$2 AND outcome='charged'", f.owner, key).Scan(&charged))
	require.Equal(t, 2, charged)
	user, err := users.GetByID(ctx, f.owner)
	require.NoError(t, err)
	require.Equal(t, 8., user.Balance)
	require.NoError(t, cache.SetUserBalance(ctx, f.owner, user.Balance))
	require.NoError(t, bills.CheckBillingEligibility(ctx, user, &service.APIKey{User: user, UserID: f.owner, ID: key}, nil, nil, ""))
	f.want(t, f.owner, "deposit", 0, f.amount(8), 200)
	require.NoError(t, cache.SetUserBalance(ctx, f.owner, 8))
	_, _, err = keys.BeginPersonalSpend(ctx, f.owner)
	require.ErrorIs(t, err, service.ErrInsufficientBalance)
	hold, err := bills.ReserveInflight(ctx, user, nil, nil, 1)
	require.ErrorIs(t, err, service.ErrInsufficientBalance)
	require.Nil(t, hold)
	require.Zero(t, markerCount())
	user, err = users.GetByID(ctx, f.owner)
	require.NoError(t, err)
	require.Zero(t, user.Balance)

	// The preflight snapshot can be stale even with a healthy personal Redis
	// cache. Reserve the remaining balance concurrently after a partial return.
	f.want(t, f.owner, "withdraw", 0, f.amount(1), 200)
	require.NoError(t, cache.SetUserBalance(ctx, f.owner, 8))
	partial, releasePartial, err := keys.BeginPersonalSpend(ctx, f.owner)
	require.NoError(t, err)
	require.True(t, service.PersonalEstimateRequired(partial))
	estimate := &countingEstimator{cost: 1.1, priced: true}
	_, _, err = reserveInflightBalanceCtx(partial, bills, estimate, &service.APIKey{ID: key, UserID: f.owner, User: user}, nil, service.InflightEstimateRequest{})
	require.ErrorIs(t, err, service.ErrInsufficientBalance)
	require.Equal(t, 1, estimate.calls)
	releasePartial()
	var wg sync.WaitGroup
	holds := make([]*service.InflightReservation, 6)
	errs := make([]error, len(holds))
	start := make(chan struct{})
	for i := range holds {
		wg.Go(func() {
			<-start
			holds[i], errs[i] = bills.ReserveInflight(ctx, user, nil, nil, 0.5)
		})
	}
	close(start)
	wg.Wait()
	accepted := 0
	for i, hold := range holds {
		if hold == nil {
			require.ErrorIs(t, errs[i], service.ErrInsufficientBalance)
		} else {
			require.NoError(t, errs[i])
			accepted++
		}
	}
	require.Equal(t, 2, accepted)
	f.want(t, f.owner, "deposit", 0, f.amount(1), 409)
	for _, hold := range holds {
		hold.HandlerDone()
	}
	require.Zero(t, markerCount())

	// Exercise policy billing which is scheduled outside the usage pool.
	personal, release, err := keys.BeginPersonalSpend(ctx, f.owner)
	require.NoError(t, err)
	policyDone := acquirePolicyBilling(personal, true)
	release()
	require.Equal(t, 1, markerCount())
	f.want(t, f.owner, "deposit", 0, f.amount(1), 409)
	policyDone()
	require.Zero(t, markerCount())
	f.want(t, f.owner, "deposit", 0, f.amount(1), 200)
}
