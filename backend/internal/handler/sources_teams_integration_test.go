//go:build integration

package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"golang.org/x/crypto/bcrypt"
)

type trialBilling struct{}

func (trialBilling) AcquireTeamDepositFence(context.Context, int64) (func(), error) {
	return func() {}, nil
}
func (trialBilling) InvalidateUserBalance(context.Context, int64) error { return nil }

// Authentication is supplied by the local fixture. No existing database is used.
type teamTrial struct {
	db                                        *sql.DB
	h                                         *SourcesTeamsHandler
	password                                  string
	owner, member, manager, other, root, team int64
}
type trialBody = map[string]any
type trialResponse struct {
	code  int
	value gjson.Result
}

func trial(t *testing.T) *teamTrial {
	t.Helper()
	return trialWithDatabase(t, teamTestDatabase(t))
}

func trialWithDatabase(t *testing.T, db *sql.DB) *teamTrial {
	t.Helper()
	f := &teamTrial{db: db, h: &SourcesTeamsHandler{VerifyHold: repository.ProvideTeamHoldCost(), DB: db, Billing: trialBilling{}}, password: uuid.NewString()}
	hash, err := bcrypt.GenerateFromPassword([]byte(f.password), bcrypt.MinCost)
	require.NoError(t, err)
	for i, id := range []*int64{&f.owner, &f.member, &f.manager, &f.other, &f.root} {
		role := "user"
		if id == &f.root {
			role = "admin"
		}
		require.NoError(t, db.QueryRow(`INSERT INTO users(email,password_hash,role,balance)
 VALUES ($1,$2,$3,10) RETURNING id`, fmt.Sprintf("test-%d@fixture.invalid", i), string(hash), role).Scan(id))
	}
	f.want(t, f.owner, "create", 0, trialBody{"name": "disabled"}, 403)
	f.want(t, f.root, "configure", 0, trialBody{"enabled": true, "max_owned_teams": 3, "default_max_members": 5, "default_max_api_keys": 5}, 200)
	f.team = f.want(t, f.owner, "create", 0, trialBody{"name": "trial", "daily_limit_usd": 3, "monthly_limit_usd": 5}, 200).Get("id").Int()
	require.Positive(t, f.team)
	return f
}

func (f *teamTrial) request(actor int64, op string, target int64, v trialBody) trialResponse {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	data, _ := json.Marshal(v)
	method := http.MethodPost
	switch op {
	case "mine", "detail", "members", "ledger", "search", "inbox", "settings", "invitations":
		method = http.MethodGet
	}
	c.Request = httptest.NewRequest(method, "/", bytes.NewReader(data))
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: actor})
	switch op {
	case "create", "settings", "configure", "search", "mine", "preview", "accept", "decline", "inbox":
	default:
		c.Params = append(c.Params, gin.Param{Key: "id", Value: strconv.FormatInt(f.team, 10)})
	}
	if target > 0 {
		param := "user_id"
		if op == "accept" || op == "decline" || op == "revoke" {
			param = "invite_id"
		}
		c.Params = append(c.Params, gin.Param{Key: param, Value: strconv.FormatInt(target, 10)})
	}
	f.h.Endpoint(actor == f.root, op)(c)
	return trialResponse{w.Code, gjson.ParseBytes(w.Body.Bytes())}
}
func (f *teamTrial) want(t *testing.T, actor int64, op string, target int64, v trialBody, code int) gjson.Result {
	t.Helper()
	r := f.request(actor, op, target, v)
	require.Equal(t, code, r.code, "%s %s", op, r.value.Get("reason").String())
	return r.value.Get("data")
}
func (f *teamTrial) join(t *testing.T, actor int64, role string) {
	t.Helper()
	invite := f.want(t, f.owner, "invite", 0, trialBody{"invite_type": "link", "role": role}, 200)
	f.want(t, actor, "accept", 0, trialBody{"token": invite.Get("token").String()}, 200)
}
func (f *teamTrial) amount(v any) trialBody {
	return trialBody{"amount": v, "ref_id": uuid.NewString(), "password": f.password}
}
func (f *teamTrial) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	_, err := f.db.Exec(q, args...)
	require.NoError(t, err)
}
func parallelTrials(n int, run func(int) trialResponse) []trialResponse {
	results := make([]trialResponse, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Go(func() { <-start; results[i] = run(i) })
	}
	close(start)
	wg.Wait()
	return results
}

func TestSourcesTeamInvitationsAndRoles(t *testing.T) {
	f := trial(t)
	direct := trialBody{"invite_type": "direct", "invitee_email": "test-1@fixture.invalid"}
	inv := f.want(t, f.owner, "invite", 0, direct, 200)
	id := inv.Get("invitation.id").Int()
	f.want(t, f.other, "accept", id, nil, 409)
	f.want(t, f.other, "preview", 0, trialBody{"token": inv.Get("token").String()}, 409)
	require.Equal(t, id, f.want(t, f.member, "inbox", 0, nil, 200).Get("0.id").Int())
	f.want(t, f.member, "decline", id, nil, 200)
	f.want(t, f.member, "accept", id, nil, 409)
	revoked := f.want(t, f.owner, "invite", 0, direct, 200)
	f.want(t, f.owner, "revoke", revoked.Get("invitation.id").Int(), nil, 200)
	f.want(t, f.member, "accept", revoked.Get("invitation.id").Int(), nil, 409)
	f.join(t, f.manager, "admin")
	f.want(t, f.manager, "invite", 0, trialBody{"invite_type": "link", "role": "admin"}, 403)
	f.want(t, f.manager, "edit", f.owner, trialBody{"status": "suspended"}, 403)
	f.want(t, f.manager, "update", 0, trialBody{"name": "unauthorized"}, 403)
	link := f.want(t, f.manager, "invite", 0, trialBody{"invite_type": "link"}, 200)
	f.want(t, f.member, "accept", link.Get("invitation.id").Int(), nil, 409)
	token := trialBody{"token": link.Get("token").String()}
	f.want(t, f.member, "preview", 0, token, 200)
	actors := []int64{f.member, f.other}
	results := parallelTrials(2, func(i int) trialResponse { return f.request(actors[i], "accept", 0, token) })
	require.ElementsMatch(t, []int{200, 409}, []int{results[0].code, results[1].code})
	if results[1].code == 200 {
		f.member, f.other = f.other, f.member
	}
	f.want(t, f.other, "detail", 0, nil, 403)
	require.False(t, f.want(t, f.member, "detail", 0, nil, 200).Get("balance").Exists())
	require.False(t, f.want(t, f.member, "members", 0, nil, 200).Get("0.email").Exists())
	f.want(t, f.member, "ledger", 0, nil, 403)
	f.want(t, f.manager, "edit", f.member, trialBody{"role": "admin"}, 403)
	f.want(t, f.manager, "edit", f.member, trialBody{"quota_limit": 2, "quota_period": "weekly"}, 200)
	require.Equal(t, "weekly", f.want(t, f.member, "mine", 0, nil, 200).Get("teams.0.my_quota_period").String())
	stale := f.want(t, f.manager, "invite", 0, trialBody{"invite_type": "link", "max_uses": 2}, 200)
	f.want(t, f.owner, "edit", f.manager, trialBody{"role": "member"}, 200)
	f.want(t, f.other, "accept", 0, trialBody{"token": stale.Get("token").String()}, 409)
	link = f.want(t, f.owner, "invite", 0, trialBody{"invite_type": "link", "max_uses": 2}, 200)
	f.want(t, f.owner, "edit", f.member, trialBody{"status": "suspended"}, 200)
	f.want(t, f.member, "detail", 0, nil, 403)
	require.Len(t, f.want(t, f.manager, "members", 0, nil, 200).Array(), 2)
	require.Len(t, f.want(t, f.owner, "members", 0, nil, 200).Array(), 3)
	f.want(t, f.member, "accept", 0, trialBody{"token": link.Get("token").String()}, 409)
	f.want(t, f.root, "remove", f.member, nil, 200)
	f.want(t, f.member, "accept", 0, trialBody{"token": link.Get("token").String()}, 409)
	f.join(t, f.member, "member")
	f.want(t, f.owner, "leave", 0, nil, 403)
	f.want(t, f.member, "leave", 0, nil, 200)
	f.want(t, f.member, "detail", 0, nil, 403)
	f.want(t, f.root, "update", 0, trialBody{"status": "disabled"}, 200)
	f.want(t, f.owner, "detail", 0, nil, 403)
	f.want(t, f.root, "update", 0, trialBody{"status": "active"}, 200)
	require.Equal(t, int64(1), f.want(t, f.root, "search", 0, nil, 200).Get("total").Int())
	f.want(t, f.owner, "edit", f.manager, trialBody{"quota_limit": 1, "quota_period": "weekly"}, 200)
	f.want(t, f.owner, "transfer", 0, trialBody{"target_user_id": f.manager, "password": f.password}, 200)
	detail := f.want(t, f.manager, "detail", 0, nil, 200)
	require.Zero(t, detail.Get("my_quota_limit").Float())
	require.Equal(t, "none", detail.Get("my_quota_period").String())
	f.want(t, f.owner, "dissolve", 0, trialBody{"password": f.password}, 403)
	f.want(t, f.manager, "dissolve", 0, trialBody{"password": f.password}, 200)
	f.want(t, f.manager, "detail", 0, nil, 403)
}

func TestSourcesTeamWalletPostgres(t *testing.T) {
	f := trial(t)
	f.join(t, f.member, "member")
	f.join(t, f.manager, "admin")
	f.want(t, f.member, "deposit", 0, f.amount(1), 403)
	f.want(t, f.owner, "deposit", 0, f.amount("0.000000001"), 400)
	f.want(t, f.owner, "withdraw", 0, f.amount(-2), 400)
	bad := f.amount(1)
	bad["password"] = "bad"
	f.want(t, f.owner, "deposit", 0, bad, 403)
	f.exec(t, "UPDATE users SET frozen_balance=1 WHERE id=$1", f.owner)
	f.want(t, f.owner, "deposit", 0, f.amount(1), 409)
	f.exec(t, "UPDATE users SET frozen_balance=0 WHERE id=$1", f.owner)
	req := f.amount("4.00000001")
	results := parallelTrials(5, func(i int) trialResponse { return f.request(f.owner, "deposit", 0, req) })
	commits := 0
	for _, r := range results {
		require.Equal(t, 200, r.code)
		if !r.value.Get("data.idempotent_replay").Bool() {
			commits++
		}
	}
	require.Equal(t, 1, commits)
	req["amount"] = 3
	f.want(t, f.owner, "deposit", 0, req, 409)
	f.want(t, f.owner, "transfer", 0, trialBody{"target_user_id": f.manager, "password": f.password}, 409)
	f.want(t, f.manager, "deposit", 0, f.amount(1), 200)
	f.want(t, f.manager, "withdraw", 0, f.amount(1), 403)
	f.want(t, f.owner, "withdraw", 0, f.amount(5), 409)
	// The non-owner portion is returned to its depositor on dissolution.
	results = parallelTrials(4, func(i int) trialResponse { return f.request(f.owner, "withdraw", 0, f.amount(3)) })
	codes := make([]int, 0, len(results))
	for _, r := range results {
		codes = append(codes, r.code)
	}
	require.ElementsMatch(t, []int{200, 409, 409, 409}, codes)
	require.Equal(t, int64(3), f.want(t, f.owner, "ledger", 0, nil, 200).Get("total").Int())
	var wallet, key int64
	require.NoError(t, f.db.QueryRow("SELECT wallet_user_id FROM sources_teams WHERE id=$1", f.team).Scan(&wallet))
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, f.db)))
	users := repository.NewUserRepository(client, f.db)
	_, err := users.GetByID(t.Context(), wallet)
	require.Error(t, err)
	require.Error(t, users.Delete(t.Context(), f.owner))
	_, err = users.AdjustBalance(t.Context(), wallet, 1)
	require.Error(t, err)
	_, err = users.SetBalance(t.Context(), wallet, 1)
	require.Error(t, err)
	require.NoError(t, f.db.QueryRow(`INSERT INTO api_keys(user_id,key,name) VALUES($1,$2,'fixture') RETURNING id`, wallet, uuid.NewString()).Scan(&key))
	f.exec(t, "INSERT INTO sources_team_keys VALUES($1,$2,$3)", key, f.team, f.member)
	f.want(t, f.owner, "edit", f.member, trialBody{"quota_period": "daily", "quota_limit": 1}, 200)
	scope, err := sourcesteams.CheckKey(t.Context(), f.db, key, false)
	require.NoError(t, err)
	require.Equal(t, 1.0, scope.Available)
	f.exec(t, "INSERT INTO sources_team_holds(id,team_id,user_id,api_key_id,amount,request_id) VALUES ('test',$1,$2,$3,1,'request')", f.team, f.member, key)
	f.exec(t, "UPDATE users SET balance=balance-1,frozen_balance=1 WHERE id=$1", wallet)
	scope, err = sourcesteams.CheckKey(t.Context(), f.db, key, false)
	require.NoError(t, err)
	require.Zero(t, scope.Available)
	f.want(t, f.owner, "dissolve", 0, trialBody{"password": f.password}, 409)
	f.want(t, f.owner, "reset", f.member, nil, 409)
	f.want(t, f.owner, "withdraw", 0, f.amount(1), 409)
	f.want(t, f.owner, "edit", f.member, trialBody{"status": "suspended"}, 200)
	_, err = sourcesteams.CheckKey(t.Context(), f.db, key, false)
	require.ErrorIs(t, err, sourcesteams.ErrForbidden)
	settle := func(cost float64) error {
		tx, err := f.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.Exec("UPDATE sources_team_holds SET state='settled' WHERE id='test'"); err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE users SET balance=balance+1,frozen_balance=0 WHERE id=$1", wallet); err != nil {
			return err
		}
		if _, err = sourcesteams.Charge(t.Context(), tx, key, wallet, "request", cost); err != nil {
			return err
		}
		return tx.Commit()
	}
	require.ErrorIs(t, settle(1.01), sourcesteams.ErrFunds)
	require.NoError(t, settle(1))
	require.Error(t, settle(1))
	detail := f.want(t, f.owner, "detail", 0, nil, 200)
	require.Equal(t, 1.00000001, detail.Get("balance").Float())
	require.Equal(t, 1.00000001, detail.Get("withdrawable_balance").Float())
	require.Equal(t, 1.0, detail.Get("daily_usage_usd").Float())
	f.want(t, f.owner, "reset", f.member, nil, 200)
	f.want(t, f.owner, "dissolve", 0, trialBody{"password": f.password}, 200)
	var total string
	require.NoError(t, f.db.QueryRow("SELECT sum(balance)::text FROM users").Scan(&total))
	require.Equal(t, "49.00000000", total)
}

func TestSourcesTeamWindowsAndInvitationLimits(t *testing.T) {
	f := trial(t)
	f.want(t, f.root, "update", 0, trialBody{"max_members": 2, "max_api_keys": 1}, 200)
	multi := f.want(t, f.owner, "invite", 0, trialBody{"invite_type": "link", "max_uses": 2}, 200)
	code := trialBody{"token": multi.Get("token").String()}
	f.want(t, f.member, "accept", 0, code, 200)
	f.want(t, f.other, "accept", 0, code, 409)
	f.want(t, f.owner, "remove", f.member, nil, 200)
	f.want(t, f.member, "accept", 0, code, 409)
	f.want(t, f.other, "accept", 0, code, 200)
	expired := f.want(t, f.owner, "invite", 0, trialBody{"invite_type": "link"}, 200)
	f.exec(t, "UPDATE sources_team_invitations SET expires_at=now()-interval '1 second' WHERE id=$1", expired.Get("invitation.id").Int())
	f.want(t, f.member, "accept", 0, trialBody{"token": expired.Get("token").String()}, 409)
	f.want(t, f.owner, "deposit", 0, f.amount(5), 200)
	var wallet, key int64
	require.NoError(t, f.db.QueryRow("SELECT wallet_user_id FROM sources_teams WHERE id=$1", f.team).Scan(&wallet))
	require.NoError(t, f.db.QueryRow("INSERT INTO api_keys(user_id,key,name) VALUES($1,$2,'fixture') RETURNING id", wallet, uuid.NewString()).Scan(&key))
	f.exec(t, "INSERT INTO sources_team_keys VALUES($1,$2,$3)", key, f.team, f.other)
	f.exec(t, "UPDATE sources_team_members SET quota_reset_at=now()-interval '2 years' WHERE team_id=$1", f.team)
	f.exec(t, `INSERT INTO sources_team_ledger(team_id,actor_user_id,action,amount,team_balance_after,ref_id,api_key_id,created_at)
 VALUES ($1,$2,'usage',-1,4,'previous',$3,now()-interval '1 year'),($1,$2,'usage',-1,3,'present',$3,now())`, f.team, f.other, key)
	f.exec(t, "UPDATE users SET balance=3 WHERE id=$1", wallet)
	for _, period := range []string{"daily", "weekly", "monthly", "none"} {
		f.want(t, f.owner, "edit", f.other, trialBody{"quota_period": period, "quota_limit": 2}, 200)
		used := f.want(t, f.other, "detail", 0, nil, 200).Get("my_quota_used").Float()
		scope, err := sourcesteams.CheckKey(t.Context(), f.db, key, false)
		require.NoError(t, err)
		expected := 1.0
		if period == "none" {
			expected = 2
		}
		require.Equal(t, expected, used)
		require.Equal(t, 2-expected, scope.Available)
	}
	f.want(t, f.owner, "reset", f.other, nil, 200)
	require.Zero(t, f.want(t, f.other, "detail", 0, nil, 200).Get("my_quota_used").Float())
	f.want(t, f.owner, "update", 0, trialBody{"monthly_limit_usd": 1}, 200)
	scope, err := sourcesteams.CheckKey(t.Context(), f.db, key, false)
	require.NoError(t, err)
	require.Zero(t, scope.Available)
	f.want(t, f.root, "configure", 0, trialBody{"enabled": false, "max_owned_teams": 1, "default_max_members": 2, "default_max_api_keys": 1}, 200)
	f.want(t, f.owner, "detail", 0, nil, 403)
	require.False(t, f.want(t, f.owner, "mine", 0, nil, 200).Get("enabled").Bool())
	f.want(t, f.root, "detail", 0, nil, 200)
}
