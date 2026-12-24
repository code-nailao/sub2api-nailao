//go:build integration

package handler

import (
	"bytes"
	"context"
	"fmt"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"io"

	"sync"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func TestTeamRejectionEvidencePostgres(t *testing.T) {
	for _, passthrough := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			for _, signal := range []string{"plain", "meter", "visible", "truncated", "bad_request"} {
				mode := 429
				if signal == "bad_request" {
					mode = 400
				}
				t.Run(fmt.Sprintf("pass=%t/stream=%t/%s", passthrough, stream, signal), func(t *testing.T) {
					f := newTeamKeyFixture(t)
					f.exec(t, "UPDATE groups SET platform=$1 WHERE id=$2", service.PlatformOpenAI, f.group)
					pass := uuid.NewString()
					hash, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.MinCost)
					require.NoError(t, err)
					f.exec(t, "update users set password_hash=$1 where id=$2", string(hash), f.owner)
					funds := &teamTrial{db: f.db, h: f.h, owner: f.owner, team: f.team, root: f.admin, password: pass}
					item := f.create(t, f.member)
					secret := item.Get("key").String()
					f.cfg.Gateway.MaxAccountSwitches = 2
					var sends atomic.Int32
					var captured rejectionTestTransport
					var received []string
					var mu sync.Mutex
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						b, err := io.ReadAll(r.Body)
						if err != nil {
							t.Error(err)
							return
						}
						mu.Lock()
						received = append(received, string(b))
						mu.Unlock()
						if sends.Add(1) == 1 {
							w.Header().Set("Content-Type", "application/json")
							if signal == "truncated" {
								w.Header().Set("Content-Length", "5000")
							}
							w.WriteHeader(mode)
							const failure = `{"error":{"message":"throttled","code":"rate_limit_exceeded"}`
							extra := ""
							switch signal {
							case "meter", "bad_request":
								extra = `,"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}`
							case "visible":
								extra = `,"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"fixture"}]}]`
							case "truncated":
								_, _ = io.WriteString(w, failure+`,"usage":{"input_tokens":10,`)
								return
							}
							_, _ = io.WriteString(w, failure+extra+"}")
							return
						}
						usage := `,"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}`
						w.Header().Set("Content-Type", "text/event-stream")
						_, _ = w.Write([]byte("event: response.created\n" + `data: {"type":"response.created","response":{"id":"resp_fixture","status":"in_progress","output":[]}}` +
							"\n\nevent: response.output_text.delta\n" + `data: {"type":"response.output_text.delta","delta":"fixture"}` +
							"\n\nevent: response.completed\n" + `data: {"type":"response.completed","response":{"id":"resp_fixture","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"fixture"}]}]` + usage + "}}\n\n"))
					}))
					defer server.Close()
					k, e := f.h.Keys.GetByKey(t.Context(), secret)
					require.NoError(t, e)
					group := k.Group
					account := service.Account{
						ID: f.account, Name: "fixture", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
						Status: service.StatusActive, Schedulable: true, Concurrency: 2,
						Extra:         map[string]any{"openai_passthrough": passthrough},
						Credentials:   map[string]any{"api_key": uuid.NewString()},
						AccountGroups: []service.AccountGroup{{AccountID: f.account, GroupID: group.ID}},
					}
					second := account
					require.NoError(t, f.db.QueryRow("INSERT INTO accounts(name,platform,type) VALUES('second','openai','apikey') RETURNING id").Scan(&second.ID))
					second.AccountGroups = []service.AccountGroup{{AccountID: second.ID, GroupID: group.ID}}
					accounts := &openAIWSFailoverHandlerAccountRepoStub{accounts: []service.Account{account, second}}
					client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, f.db)))
					rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
					defer rdb.Close()
					cache := service.NewBillingCacheService(repository.NewBillingCache(rdb), repository.NewUserRepository(client, f.db), nil, nil, nil, nil, f.cfg, nil)
					t.Cleanup(cache.Stop)
					captured.local = repository.NewHTTPUpstream(f.cfg)
					captured.url = server.URL
					upstream := &captured
					repo := service.NewUsageBillingLaneCombiner(repository.NewUsageBillingRepository(nil, f.db))
					gateway := service.NewOpenAIGatewayService(accounts, repository.NewUsageLogRepository(client, f.db), repo, nil, nil, nil, nil, f.cfg, nil, nil,
						service.NewBillingService(f.cfg, nil), nil, cache, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
					slots := &concurrencyCacheMock{
						acquireUserSlotFn:    func(context.Context, int64, int, string) (bool, error) { return true, nil },
						acquireAccountSlotFn: func(context.Context, int64, int, string) (bool, error) { return true, nil },
					}
					h := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(slots), cache, f.h.Keys, nil, nil, nil, nil, f.cfg)
					engine := gin.New()
					engine.Use(middleware.ClientRequestID(), gin.HandlerFunc(middleware.NewAPIKeyAuthMiddleware(f.h.Keys, nil, f.cfg)), middleware.RejectConflictingRequestFields())
					engine.POST("/v1/responses", h.Responses)
					engine.POST("/v1/chat/completions", h.ChatCompletions)
					w := httptest.NewRecorder()
					req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(fmt.Sprintf(`{"model":"gpt-5.4","input":"fixture","stream":%t}`, stream)))
					req.Header.Set("Authorization", "Bearer "+secret)
					req.Header.Set("Content-Type", "application/json")
					walletBefore := f.number(t, "SELECT balance+frozen_balance FROM users WHERE id=$1", f.wallet)
					engine.ServeHTTP(w, req)
					repo.Stop()
					var st, phase string
					require.NoError(t, f.db.QueryRow("select state,phase from sources_team_holds limit 1").Scan(&st, &phase))
					charges := spendCount(t, f.db, "select count(*) from sources_team_ledger where action='usage'")
					captured.mu.Lock()
					switched := len(captured.accounts) == 2 && captured.accounts[0] != captured.accounts[1]
					captured.mu.Unlock()
					mu.Lock()
					same := len(received) == 2 && received[0] == received[1]
					mu.Unlock()
					withdraw := funds.request(f.owner, "withdraw", 0, funds.amount(1))
					t.Logf("team response 429 signal=%s sends=%d switched=%v identical=%v state=%s phase=%s usage=%d withdraw=%d", signal, sends.Load(), switched, same, st, phase, charges, withdraw.code)
					if signal == "plain" {
						require.Equal(t, 200, w.Code)
						require.EqualValues(t, 2, sends.Load())
						require.Equal(t, 1, charges)
						require.Equal(t, "settled", st)
						require.Equal(t, 200, withdraw.code)
						return
					}
					assert.EqualValues(t, 1, sends.Load())
					assert.Equal(t, "held", st)
					assert.Equal(t, 409, withdraw.code)
					require.Zero(t, charges)
					require.InDelta(t, walletBefore, f.number(t, "SELECT balance+frozen_balance FROM users WHERE id=$1", f.wallet), 1e-8)
					require.Greater(t, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet), 0.)
					require.Zero(t, spendCount(t, f.db, "SELECT count(*) FROM usage_billing_dedup"))
				})
			}
		}

	}
}

type rejectionTestTransport struct {
	local    service.HTTPUpstream
	url      string
	accounts []int64
	mu       sync.Mutex
}

func (u *rejectionTestTransport) Do(req *http.Request, _ string, id int64, n int) (*http.Response, error) {
	b, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	q, err := http.NewRequestWithContext(req.Context(), "POST", u.url, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	q.Header.Set("Content-Type", "application/json")
	u.mu.Lock()
	u.accounts = append(u.accounts, id)
	u.mu.Unlock()
	return u.local.Do(q, "", id, n)
}
func (u *rejectionTestTransport) DoWithTLS(req *http.Request, p string, id int64, n int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, p, id, n)
}

func TestPersonalRejectionRestartPostgres(t *testing.T) {
	db, restart := restartableTeamDatabase(t)
	f := fundsForTrial(t, trialWithDatabase(t, db))
	plan := f.plan(t, false)
	key := personalKey(t, db, f.owner)
	ctx, done, err := spendKeys(db).BeginPersonalSpend(t.Context(), f.owner, key)
	require.NoError(t, err)
	defer done()
	var sends atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sends.Add(1)
		w.WriteHeader(429)
		_, _ = io.WriteString(w, `{"error":{"message":"fixture"},"usage":{"input_tokens":10,"output_tokens":5}}`)
	}))
	defer server.Close()
	up := repository.NewHTTPUpstream(f.cfg)
	send := func() error {
		req, err := http.NewRequestWithContext(ctx, "POST", server.URL, strings.NewReader("fixture"))
		require.NoError(t, err)
		resp, err := up.Do(req, "", f.owner, 1)
		if resp != nil {
			resp.Body.Close()
		}
		return err
	}
	require.NoError(t, send())
	require.Error(t, send())
	require.EqualValues(t, 1, sends.Load())
	done()
	f.db = restart()
	f.h.DB = f.db
	f = fundsForTrial(t, f.teamTrial)
	require.True(t, recoverPersonal(t, f.db, f.owner))
	require.Equal(t, 10., f.money(t, f.owner))
	require.Zero(t, spendCount(t, f.db, "SELECT count(*) FROM usage_billing_dedup"))
	require.Equal(t, 1, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spends WHERE phase='unknown'"))
	f.want(t, f.owner, "deposit", 0, f.amount(1), 409)
	_, err = f.pay.ExecuteRefund(t.Context(), plan)
	require.ErrorIs(t, err, sourcesteams.ErrBusy)
}

func TestTeamRejectionRestartPostgres(t *testing.T) {
	db, restart := restartableTeamDatabase(t)
	f := teamKeyFixtureOn(t, db)
	password := uuid.NewString()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require.NoError(t, err)
	f.exec(t, "UPDATE users SET password_hash=$1 WHERE id=$2", string(hash), f.owner)
	secret := f.create(t, f.member).Get("key").String()
	k := f.authenticate(t, secret)
	ctx, done, err := k.ReserveTeamRequest(k.WithTeamRequest(t.Context(), "contradictory"), .25)
	require.NoError(t, err)
	var sends atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sends.Add(1)
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"error":{"message":"fixture"},"output":[{"text":"fixture"}]}`)
	}))
	defer server.Close()
	req, err := http.NewRequestWithContext(ctx, "POST", server.URL, strings.NewReader("fixture"))
	require.NoError(t, err)
	resp, err := repository.NewHTTPUpstream(f.cfg).Do(req, "", f.account, 1)
	require.NoError(t, err)
	resp.Body.Close()
	require.Error(t, service.BeginTeamUpstream(ctx))
	done()
	f.connect(t, restart())
	trial := &teamTrial{db: f.db, h: f.h, owner: f.owner, team: f.team, root: f.admin, password: password}
	require.Equal(t, 409, trial.request(f.owner, "withdraw", 0, trial.amount(1)).code)
	require.EqualValues(t, 1, sends.Load())
	require.Equal(t, .25, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
	require.Equal(t, 1, spendCount(t, f.db, "SELECT count(*) FROM sources_team_holds WHERE state='held' AND phase='unknown'"))
	require.Zero(t, spendCount(t, f.db, "SELECT count(*) FROM sources_team_ledger WHERE action='usage'"))
	k = f.authenticate(t, secret)
	_, _, err = k.ReserveTeamRequest(k.WithTeamRequest(t.Context(), "contradictory"), .25)
	require.Error(t, err)
}
