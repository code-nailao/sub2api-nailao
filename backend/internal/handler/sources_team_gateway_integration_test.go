//go:build integration

package handler

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// No DSN argument or existing instance is accepted. PostgreSQL listens only on
// a fresh private Unix socket. The auth cache and upstream are local fixtures.
func teamTestDatabase(t *testing.T) *sql.DB {
	db, _ := restartableTeamDatabase(t)
	return db
}

func restartableTeamDatabase(t *testing.T) (*sql.DB, func() *sql.DB) {
	t.Helper()
	for _, name := range []string{"initdb", "pg_ctl"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("local PostgreSQL integration requires %s", name)
		}
	}
	base, err := os.MkdirTemp("", "team-pg-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(base)) })
	data := filepath.Join(base, "db")
	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Env = []string{"LC_ALL=C", "PATH=" + os.Getenv("PATH")}
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
	}
	run("initdb", "-U", "fixture", "--no-locale", "-E", "UTF8", "--auth-local=trust", "--auth-host=reject", "-D", data)
	run("pg_ctl", "-D", data, "-l", filepath.Join(base, "pg.log"), "-o", "-F -h '' -k '"+base+"'", "-w", "start")
	t.Cleanup(func() { run("pg_ctl", "-D", data, "-m", "fast", "-w", "stop") })
	open := func() *sql.DB {
		db, err := sql.Open("postgres", fmt.Sprintf("host='%s' user=fixture dbname=postgres sslmode=disable", base))
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, db.Close()) })
		db.SetMaxOpenConns(6)
		return db
	}
	db := open()
	require.NoError(t, repository.ApplyMigrations(t.Context(), db))
	return db, func() *sql.DB {
		require.NoError(t, db.Close())
		run("pg_ctl", "-D", data, "-m", "fast", "-l", filepath.Join(base, "pg.log"), "-w", "restart")
		db = open()
		return db
	}
}

type teamKeyFixture struct {
	db                                                        *sql.DB
	h                                                         *SourcesTeamsHandler
	cfg                                                       *config.Config
	owner, member, other, admin, team, wallet, group, account int64
}

func newTeamKeyFixture(t *testing.T) *teamKeyFixture {
	return teamKeyFixtureOn(t, teamTestDatabase(t))
}

func (f *teamKeyFixture) connect(t *testing.T, db *sql.DB) {
	f.db = db
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { require.NoError(t, rdb.Close()) })
	keys := service.NewAPIKeyService(repository.NewAPIKeyRepository(client, db), repository.NewUserRepository(client, db), nil, nil, nil, repository.NewAPIKeyCache(rdb), f.cfg)
	f.h = &SourcesTeamsHandler{VerifyHold: repository.ProvideTeamHoldCost(), DB: db, Keys: keys}
}

func teamKeyFixtureOn(t *testing.T, db *sql.DB) *teamKeyFixture {
	f := &teamKeyFixture{cfg: &config.Config{APIKeyAuth: config.APIKeyAuthCacheConfig{L1Size: 100, L1TTLSeconds: 60, L2TTLSeconds: 60}}}
	f.connect(t, db)
	for _, u := range []struct {
		id           *int64
		role, status string
	}{
		{&f.owner, "user", "active"}, {&f.member, "user", "active"}, {&f.other, "user", "active"}, {&f.admin, "admin", "active"}, {&f.wallet, "team_wallet", "disabled"},
	} {
		require.NoError(t, db.QueryRow(`INSERT INTO users(email,username,password_hash,role,status,balance)
 VALUES($1,$2,'!',$3,$4,10) RETURNING id`, uuid.NewString()+"@fixture.invalid", uuid.NewString(), u.role, u.status).Scan(u.id))
	}
	require.NoError(t, db.QueryRow(`INSERT INTO groups(name,platform,rate_multiplier) VALUES('fixture',$1,2) RETURNING id`, service.PlatformAnthropic).Scan(&f.group))
	require.NoError(t, db.QueryRow(`INSERT INTO accounts(name,platform,type) VALUES('fixture',$1,$2) RETURNING id`, service.PlatformAnthropic, service.AccountTypeAPIKey).Scan(&f.account))
	require.NoError(t, db.QueryRow(`INSERT INTO sources_teams(name,owner_user_id,wallet_user_id,max_members,max_api_keys,allow_member_key_creation)
 VALUES('fixture',$1,$2,5,5,true) RETURNING id`, f.owner, f.wallet).Scan(&f.team))
	f.exec(t, "UPDATE sources_team_settings SET enabled=true")
	f.exec(t, `INSERT INTO sources_team_members(team_id,user_id,role) VALUES($1,$2,'owner'),($1,$3,'member')`, f.team, f.owner, f.member)
	return f
}

func (f *teamKeyFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	_, err := f.db.Exec(query, args...)
	require.NoError(t, err)
}

func (f *teamKeyFixture) number(t *testing.T, query string, args ...any) float64 {
	t.Helper()
	var v float64
	require.NoError(t, f.db.QueryRow(query, args...).Scan(&v))
	return v
}

func (f *teamKeyFixture) call(t *testing.T, fn gin.HandlerFunc, actor, key int64, body, query string, status int, versions ...string) gjson.Result {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/?"+query, strings.NewReader(body))
	for _, version := range versions {
		c.Request.Header.Add("X-Team-Group-Version", version)
	}
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(f.team)}, {Key: "key_id", Value: fmt.Sprint(key)}}
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: actor})
	if actor == f.admin {
		c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
	}
	fn(c)
	require.Equal(t, status, w.Code)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	return gjson.GetBytes(w.Body.Bytes(), "data")
}
func (f *teamKeyFixture) groupVersion(t *testing.T, actor, group int64) string {
	t.Helper()
	groups := f.call(t, f.h.AvailableGroups, actor, 0, "", "", 200)
	version := groups.Get(fmt.Sprintf("#(id==%d).group_version", group)).String()
	require.NotEmpty(t, version)
	return version
}

func (f *teamKeyFixture) create(t *testing.T, actor int64) gjson.Result {
	t.Helper()
	return f.call(t, f.h.CreateKey, actor, 0, fmt.Sprintf(`{"name":"fixture","group_id":%d}`, f.group), "", 200, f.groupVersion(t, actor, f.group))
}

func (f *teamKeyFixture) authenticate(t *testing.T, token string) *service.APIKey {
	t.Helper()
	k, err := f.h.Keys.GetByKey(t.Context(), token)
	require.NoError(t, err)
	require.True(t, k.IsTeamKey())
	require.Equal(t, f.wallet, k.UserID)
	return k
}

func (f *teamKeyFixture) gatewayStatus(method, path, body, token string) int {
	engine := gin.New()
	auth := gin.HandlerFunc(middleware.NewAPIKeyAuthMiddleware(f.h.Keys, nil, f.cfg))
	if strings.HasPrefix(path, "/v1beta/") {
		auth = middleware.APIKeyAuthGoogle(f.h.Keys, f.cfg)
	}
	engine.Use(middleware.ClientRequestID(), auth, middleware.RejectConflictingRequestFields())
	engine.Handle(method, "/*path", func(c *gin.Context) { c.Status(204) })
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	engine.ServeHTTP(w, req)
	return w.Code
}

func TestTeamGatewayPostgres(t *testing.T) {
	f := newTeamKeyFixture(t)
	ctx := t.Context()
	item := f.create(t, f.member)
	secret := item.Get("key").String()
	id := item.Get("id").Int()
	otherKey := f.create(t, f.owner)
	ownerID := otherKey.Get("id").Int()
	require.NotEmpty(t, secret)
	f.authenticate(t, secret)
	var digest string
	require.NoError(t, f.db.QueryRow("SELECT key FROM api_keys WHERE id=$1", id).Scan(&digest))
	require.False(t, digest == secret)
	_, err := f.h.Keys.GetByKey(ctx, digest)
	require.Error(t, err)
	require.ErrorIs(t, f.h.Keys.Delete(ctx, id, f.member), service.ErrInsufficientPerms)
	personal := uuid.NewString()
	f.exec(t, "INSERT INTO api_keys(user_id,name,key,group_id) VALUES($1,'personal',$2,$3)", f.member, personal, f.group)
	p, err := f.h.Keys.GetByKey(ctx, personal)
	require.NoError(t, err)
	require.False(t, p.IsTeamKey())
	require.Equal(t, f.member, p.UserID)
	t.Run("scope and revocation", func(t *testing.T) {
		list := f.call(t, f.h.ListKeys, f.member, 0, "", "", 200)
		require.Equal(t, int64(1), list.Get("total").Int())
		require.False(t, list.Get("items.0.key").Exists())
		require.False(t, strings.Contains(list.Raw, digest))
		require.Equal(t, int64(2), f.call(t, f.h.ListKeys, f.owner, 0, "", "", 200).Get("total").Int())
		f.call(t, f.h.ListKeys, f.other, 0, "", "", 403)
		f.exec(t, "INSERT INTO sources_team_members(team_id,user_id,role) VALUES($1,$2,'admin')", f.team, f.admin)
		f.call(t, f.h.UpdateKey, f.admin, ownerID, `{"status":"inactive"}`, "", 403)
		f.call(t, f.h.DeleteKey, f.admin, ownerID, "", "", 403)
		f.call(t, f.h.UpdateKey, f.admin, id, `{"name":"member-key"}`, "", 200)
		f.call(t, f.h.UpdateKey, f.member, ownerID, `{"status":"inactive"}`, "", 403)
		f.call(t, f.h.UpdateKey, f.owner, id, `{"status":"inactive"}`, "", 200)
		f.call(t, f.h.UpdateKey, f.member, id, `{"status":"active"}`, "", 403)
		require.False(t, f.call(t, f.h.ListKeys, f.member, 0, "", "", 200).Get("items.0.can_edit").Bool())
		_, err := f.h.Keys.GetByKey(ctx, secret)
		require.Error(t, err)
		f.call(t, f.h.UpdateKey, f.owner, id, `{"status":"active"}`, "", 200)
		f.exec(t, "UPDATE api_keys SET status='disabled' WHERE id=$1", id)
		f.call(t, f.h.UpdateKey, f.owner, id, `{"status":"active"}`, "", 403)
		f.exec(t, "UPDATE api_keys SET status='active' WHERE id=$1", id)
		f.exec(t, "UPDATE sources_teams SET allow_member_key_creation=false")
		f.call(t, f.h.UpdateKey, f.member, id, `{"status":"inactive"}`, "", 403)
		f.call(t, f.h.CreateKey, f.member, 0, fmt.Sprintf(`{"name":"extra","group_id":%d}`, f.group), "", 403)
		f.exec(t, "UPDATE sources_teams SET allow_member_key_creation=true,max_api_keys=2")
		f.call(t, f.h.CreateKey, f.owner, 0, fmt.Sprintf(`{"name":"extra","group_id":%d}`, f.group), "", 409, f.groupVersion(t, f.owner, f.group))
		f.exec(t, "UPDATE users SET restrict_public_groups=true WHERE id=$1", f.member)
		_, err = f.h.Keys.GetByKey(ctx, secret)
		require.Error(t, err)
		f.exec(t, "UPDATE users SET restrict_public_groups=false WHERE id=$1", f.member)
		f.exec(t, "UPDATE users SET restrict_public_groups=true WHERE id=$1", f.owner)
		require.Empty(t, f.call(t, f.h.AvailableGroups, f.member, 0, "", "", 200).Array())
		f.call(t, f.h.CreateKey, f.member, 0, fmt.Sprintf(`{"name":"unauthorized","group_id":%d}`, f.group), "", 403)
		f.exec(t, "INSERT INTO user_allowed_groups(user_id,group_id) VALUES($1,$2)", f.owner, f.group)
		require.Equal(t, f.group, f.call(t, f.h.AvailableGroups, f.member, 0, "", "", 200).Get("0.id").Int())
		f.cfg.RunMode = config.RunModeSimple
		f.call(t, f.h.AvailableGroups, f.member, 0, "", "", 403)
		f.call(t, f.h.CreateKey, f.member, 0, fmt.Sprintf(`{"name":"simple","group_id":%d}`, f.group), "", 403)
		f.call(t, f.h.Usage, f.member, 0, "", "", 403)
		f.cfg.RunMode = config.RunModeStandard
		f.exec(t, "UPDATE sources_team_settings SET enabled=false")
		_, err = f.h.Keys.GetByKey(ctx, secret)
		require.Error(t, err)
		_, err = f.h.Keys.GetByKey(ctx, personal)
		require.NoError(t, err)
		f.exec(t, "UPDATE sources_team_settings SET enabled=true")
		f.exec(t, "UPDATE groups SET is_exclusive=true WHERE id=$1", f.group)
		_, err = f.h.Keys.GetByKey(ctx, secret)
		require.Error(t, err)
		f.exec(t, "UPDATE groups SET is_exclusive=false WHERE id=$1", f.group)
	})
	t.Run("rotation also revokes queued requests", func(t *testing.T) {
		f.call(t, f.h.RotateKey, f.owner, id, "", "", 403)
		queued := f.authenticate(t, secret)
		notReserved := f.authenticate(t, secret)
		held, done, err := queued.ReserveTeamRequest(queued.WithTeamRequest(ctx, "rotating"), 0.25)
		require.NoError(t, err)
		fresh := f.call(t, f.h.RotateKey, f.member, id, "", "", 200)
		_, err = f.h.Keys.GetByKey(ctx, secret)
		require.Error(t, err)
		require.Error(t, service.BeginTeamUpstream(held))
		done()
		_, _, err = notReserved.ReserveTeamRequest(notReserved.WithTeamRequest(ctx, "stale"), 0.25)
		require.Error(t, err)
		secret = fresh.Get("key").String()
		require.Equal(t, id, f.authenticate(t, secret).ID)
		require.Equal(t, 0.0, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
	})
	t.Run("protocol gates", func(t *testing.T) {
		for _, path := range []string{"/v1/messages", "/v1/responses", "/v1/chat/completions", "/v1/embeddings", "/v1beta/models/m:generateContent", "/v1beta/models/m:streamGenerateContent"} {
			require.Equal(t, 204, f.gatewayStatus("POST", path, `{"model":"fixture","stream":true}`, secret), path)
		}
		for _, path := range []string{"/v1/images/generations/async", "/v1/images/batches", "/v1/tools/search", "/v1beta/cachedContents", "/v1/videos", "/v1/live"} {
			require.Equal(t, 403, f.gatewayStatus("POST", path, "{}", secret), path)
		}
		require.Equal(t, 403, f.gatewayStatus("GET", "/v1/usage", "", secret))
		require.Equal(t, 403, f.gatewayStatus("GET", "/v1/responses", "", secret))
		require.Equal(t, 403, f.gatewayStatus("POST", "/v1/responses", `{"background":true}`, secret))
		require.Equal(t, 204, f.gatewayStatus("GET", "/v1/usage", "", personal))
	})
	t.Run("concurrent sharing and quota edges", func(t *testing.T) {
		f.exec(t, "UPDATE sources_teams SET daily_limit_usd=1,monthly_limit_usd=2")
		first := f.authenticate(t, secret)
		second := f.authenticate(t, otherKey.Get("key").String())
		var wg sync.WaitGroup
		var accepted atomic.Int32
		gate := make(chan struct{})
		cleanups := make(chan func(), 10)
		for i := range 10 {
			key := first
			if i%2 == 0 {
				key = second
			}
			// Each request gets its own independent auth result.
			key = f.authenticate(t, key.Key)
			ctx := key.WithTeamRequest(ctx, uuid.NewString())
			wg.Go(func() {
				<-gate
				_, done, err := key.ReserveTeamRequest(ctx, 0.25)
				if err == nil {
					accepted.Add(1)
					cleanups <- done
				}
			})
		}
		close(gate)
		wg.Wait()
		close(cleanups)
		require.Equal(t, int32(4), accepted.Load())
		require.Equal(t, 1.0, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
		for done := range cleanups {
			done()
			done()
		}
		require.Equal(t, 0.0, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
		f.exec(t, "UPDATE sources_team_members SET quota_limit=0.25 WHERE user_id=$1", f.member)
		one := f.authenticate(t, secret)
		_, done, err := one.ReserveTeamRequest(one.WithTeamRequest(ctx, "edge"), 0.25)
		require.NoError(t, err)
		two := f.authenticate(t, secret)
		_, _, err = two.ReserveTeamRequest(two.WithTeamRequest(ctx, "over"), 0.00000001)
		require.ErrorIs(t, err, service.ErrInsufficientBalance)
		done()
		f.exec(t, "UPDATE sources_team_members SET quota_limit=0 WHERE user_id=$1", f.member)
		f.call(t, f.h.UpdateKey, f.owner, id, `{"quota":0.25}`, "", 200)
		f.call(t, f.h.UpdateKey, f.member, id, `{"quota":0}`, "", 403)
		k := f.authenticate(t, secret)
		_, _, err = k.ReserveTeamRequest(k.WithTeamRequest(ctx, "key-limit"), 0.25000001)
		require.ErrorIs(t, err, service.ErrInsufficientBalance)
		f.call(t, f.h.UpdateKey, f.owner, id, `{"quota":0}`, "", 200)
		f.exec(t, "UPDATE sources_teams SET daily_limit_usd=0,monthly_limit_usd=1")
		k = f.authenticate(t, secret)
		_, _, err = k.ReserveTeamRequest(k.WithTeamRequest(ctx, "month-limit"), 1.00000001)
		require.ErrorIs(t, err, service.ErrInsufficientBalance)
	})
	t.Run("recheck after queue and rollback", func(t *testing.T) {
		k := f.authenticate(t, secret)
		held, done, err := k.ReserveTeamRequest(k.WithTeamRequest(ctx, "queued"), 0.2)
		require.NoError(t, err)
		f.exec(t, "UPDATE sources_team_members SET status='suspended' WHERE user_id=$1", f.member)
		require.Error(t, service.BeginTeamUpstream(held))
		done()
		f.call(t, f.h.Usage, f.member, 0, "", "", 403)
		require.Equal(t, 401, f.gatewayStatus("POST", "/v1/messages", "{}", secret))
		f.exec(t, "UPDATE sources_team_members SET status='active' WHERE user_id=$1", f.member)
		k = f.authenticate(t, secret)
		held, done, err = k.ReserveTeamRequest(k.WithTeamRequest(ctx, "rejected"), 0.25)
		require.NoError(t, err)
		require.NoError(t, service.BeginTeamUpstream(held))
		service.ObserveTeamResponse(held, http.StatusBadRequest)
		done()
		require.Equal(t, 0.0, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
		require.Equal(t, 0.0, f.number(t, "SELECT count(*) FROM sources_team_ledger"))
		require.Equal(t, 10.0, f.number(t, "SELECT balance FROM users WHERE id=$1", f.wallet))
	})
	t.Run("detached late settlement and usage isolation", func(t *testing.T) {
		k := f.authenticate(t, secret)
		held, done, err := k.ReserveTeamRequest(k.WithTeamRequest(ctx, "late"), 0.25)
		require.NoError(t, err)
		retry := f.authenticate(t, secret)
		_, _, err = retry.ReserveTeamRequest(retry.WithTeamRequest(ctx, "late"), 0.25)
		require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)
		var sends atomic.Int32
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { sends.Add(1); w.WriteHeader(200) }))
		defer upstream.Close()
		transport := repository.NewHTTPUpstream(f.cfg)
		send := func() error {
			req, err := http.NewRequestWithContext(held, "POST", upstream.URL, nil)
			require.NoError(t, err)
			res, err := transport.Do(req, "", f.account, 1)
			if err == nil {
				_, _ = io.Copy(io.Discard, res.Body)
				res.Body.Close()
			}
			return err
		}
		require.NoError(t, send())
		require.Error(t, send())
		require.Equal(t, int32(1), sends.Load())
		var billErr error
		task, _ := wrapUsageRecordTaskContext(held, func(context.Context) { billErr = f.bill(k, 10) })
		done()
		require.Equal(t, 0.25, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
		f.call(t, f.h.DeleteKey, f.owner, id, "", "", 200)
		f.exec(t, "UPDATE sources_team_members SET status='removed' WHERE user_id=$1", f.member)
		task(ctx)
		require.NoError(t, billErr)
		require.NoError(t, f.bill(k, 10))
		require.ErrorIs(t, f.bill(k, 11), service.ErrUsageBillingRequestConflict)
		require.Equal(t, 1.0, f.number(t, "SELECT count(*) FROM sources_team_ledger"))
		require.Equal(t, 1.0, f.number(t, "SELECT count(*) FROM usage_logs"))
		require.Equal(t, 0.00006, f.number(t, "SELECT actual_cost FROM usage_logs WHERE api_key_id=$1", id))
		require.Equal(t, 9.99994, f.number(t, "SELECT balance FROM users WHERE id=$1", f.wallet))
		require.Equal(t, 0.0, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
		require.Equal(t, 10.0, f.number(t, "SELECT balance FROM users WHERE id=$1", f.member))
		require.Equal(t, 0.0, f.number(t, "SELECT count(*) FROM usage_logs WHERE user_id=$1", f.member))
		f.exec(t, "UPDATE sources_team_members SET status='active' WHERE user_id=$1", f.member)
		f.exec(t, `INSERT INTO usage_logs(user_id,api_key_id,account_id,model) VALUES($1,$2,$3,'other-member'),($4,$2,$3,'wrong-wallet')`, f.wallet, ownerID, f.account, f.other)
		member := f.call(t, f.h.Usage, f.member, 0, "", "", 200)
		require.Equal(t, int64(1), member.Get("total").Int())
		require.Equal(t, id, member.Get("items.0.api_key_id").Int())
		require.False(t, member.Get("items.0.ip_address").Exists())
		f.call(t, f.h.Usage, f.member, 0, "", fmt.Sprintf("user_id=%d", f.owner), 403)
		f.call(t, f.h.AdminUsage, f.owner, 0, "", "", 403)
		f.call(t, f.h.Usage, f.other, 0, "", "", 403)
		f.call(t, f.h.Usage, f.member, 0, "", "start_date=bad", 400)
		require.Equal(t, int64(1), f.call(t, f.h.UsageSummary, f.member, 0, "", "", 200).Get("requests").Int())
		require.Equal(t, int64(2), f.call(t, f.h.AdminUsageSummary, f.admin, 0, "", "", 200).Get("requests").Int())
		require.Equal(t, int64(2), f.call(t, f.h.Usage, f.owner, 0, "", "page=2&page_size=1", 200).Get("total").Int())
		require.Equal(t, int64(0), f.call(t, f.h.Usage, f.member, 0, "", fmt.Sprintf("api_key_id=%d", ownerID), 200).Get("total").Int())
	})
	t.Run("two teams with the same member", func(t *testing.T) {
		second := *f
		require.NoError(t, f.db.QueryRow("INSERT INTO users(email,username,password_hash,role,status,balance) VALUES($1,'fixture','!','team_wallet','disabled',1) RETURNING id", uuid.NewString()+"@fixture.invalid").Scan(&second.wallet))
		require.NoError(t, f.db.QueryRow("INSERT INTO sources_teams(name,owner_user_id,wallet_user_id,max_members,max_api_keys) VALUES('other',$1,$2,5,5) RETURNING id", f.member, second.wallet).Scan(&second.team))
		f.exec(t, "INSERT INTO sources_team_members(team_id,user_id,role) VALUES($1,$2,'owner')", second.team, f.member)
		key := second.create(t, f.member)
		f.call(t, f.h.DeleteKey, f.owner, key.Get("id").Int(), "", "", 403)
		second.call(t, f.h.UpdateKey, f.member, ownerID, `{"status":"inactive"}`, "", 403)
		f.exec(t, "INSERT INTO usage_logs(user_id,api_key_id,account_id,model) VALUES($1,$2,$3,'other-team')", second.wallet, key.Get("id").Int(), f.account)
		require.Equal(t, int64(0), f.call(t, f.h.UsageSummary, f.owner, 0, "", "model=other-team", 200).Get("requests").Int())
		require.Equal(t, int64(1), second.call(t, f.h.UsageSummary, f.member, 0, "", "model=other-team", 200).Get("requests").Int())
		k := second.authenticate(t, key.Get("key").String())
		held, done, err := k.ReserveTeamRequest(k.WithTeamRequest(ctx, "unknown"), 1)
		require.NoError(t, err)
		require.NoError(t, service.BeginTeamUpstream(held))
		service.ObserveTeamResponse(held, http.StatusRequestTimeout)
		require.Error(t, service.BeginTeamUpstream(held))
		done()
		require.Equal(t, 1.0, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", second.wallet))
		require.Equal(t, 0.0, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
	})
	t.Run("usage insert failure preserves hold after paid upstream", func(t *testing.T) {
		k := f.authenticate(t, otherKey.Get("key").String())
		held, done, err := k.ReserveTeamRequest(k.WithTeamRequest(ctx, "database-rollback"), 0.25)
		require.NoError(t, err)
		require.NoError(t, service.BeginTeamUpstream(held))
		service.ObserveTeamResponse(held, http.StatusOK)
		done()
		broken := *f
		broken.account = -1 // foreign key rejection after ledger and balance mutations
		require.Error(t, broken.bill(k, 10))
		require.Equal(t, 0.25, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
		require.Equal(t, 0.0, f.number(t, "SELECT count(*) FROM sources_team_ledger WHERE api_key_id=$1", ownerID))
		require.Equal(t, 0.0, f.number(t, "SELECT quota_used FROM api_keys WHERE id=$1", ownerID))
		require.Equal(t, 0.0, f.number(t, "SELECT count(*) FROM usage_billing_dedup WHERE api_key_id=$1", ownerID))
	})
	t.Run("over budget bill preserves hold", func(t *testing.T) {
		k := f.authenticate(t, otherKey.Get("key").String())
		held, done, err := k.ReserveTeamRequest(k.WithTeamRequest(ctx, "too-expensive"), 0.25)
		require.NoError(t, err)
		require.NoError(t, service.BeginTeamUpstream(held))
		done()
		require.Error(t, f.bill(k, 1000000))
		require.Equal(t, 0.5, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
		require.Equal(t, 9.49994, f.number(t, "SELECT balance FROM users WHERE id=$1", f.wallet))
	})
}

func (f *teamKeyFixture) bill(k *service.APIKey, input int) error {
	repo := service.NewUsageBillingLaneCombiner(repository.NewUsageBillingRepository(nil, f.db))
	gateway := service.NewGatewayService(nil, nil, nil, repo, nil, nil, nil, nil, f.cfg, nil, nil, service.NewBillingService(f.cfg, nil), nil, &service.BillingCacheService{}, nil, nil, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	return gateway.RecordUsage(context.Background(), &service.RecordUsageInput{
		Result: &service.ForwardResult{Model: "claude-sonnet-4", RequestID: "fixture", Usage: service.ClaudeUsage{InputTokens: input}},
		APIKey: k, User: k.User, Account: &service.Account{ID: f.account, Type: service.AccountTypeAPIKey, Platform: service.PlatformAnthropic}, APIKeyService: f.h.Keys, RequestPayloadHash: "fixture",
	})
}
