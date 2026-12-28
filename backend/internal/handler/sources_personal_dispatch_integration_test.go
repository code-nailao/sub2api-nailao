//go:build integration

package handler

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Rebuild every outgoing request without upstream credentials. The private
// server receives the actual synthetic JSON through the native transport.
type personalTestTransport struct {
	local service.HTTPUpstream
	url   string
}

func (u personalTestTransport) Do(req *http.Request, _ string, account int64, concurrency int) (*http.Response, error) {
	data, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	local, err := http.NewRequestWithContext(req.Context(), http.MethodPost, u.url, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	local.Header.Set("Content-Type", "application/json")
	return u.local.Do(local, "", account, concurrency)
}
func (u personalTestTransport) DoWithTLS(req *http.Request, p string, id int64, n int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, p, id, n)
}

func TestPersonalDispatchHTTPPostgres(t *testing.T) {
	db, restart := restartableTeamDatabase(t)
	f := teamKeyFixtureOn(t, db)
	f.exec(t, "UPDATE sources_team_settings SET enabled=false")
	funds := fundsForTrial(t, trialWithDatabase(t, db))
	funds.want(t, funds.owner, "deposit", 0, funds.amount(1), 200)
	plan := funds.plan(t, true)
	f.exec(t, "UPDATE groups SET platform=$1 WHERE id=$2", service.PlatformOpenAI, f.group)
	f.cfg.Gateway.MaxAccountSwitches = 2
	var sends, first atomic.Int32
	var failureBody atomic.Value
	failureBody.Store(`{"error":{"message":"fixture"}}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Contains(b, []byte("fixture")) || !bytes.Contains(b, []byte(`"input"`)) || !bytes.Contains(b, []byte("gpt-5.4")) || r.Header.Get("Authorization") != "" {
			t.Error("unexpected loopback request")
		}
		if sends.Add(1) == 1 && first.Load() != 200 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(int(first.Load()))
			_, _ = io.WriteString(w, failureBody.Load().(string))
			return
		}
		const completed = `{"id":"resp_fixture","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"fixture"}]}],"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}`
		if bytes.Contains(b, []byte(`"stream":true`)) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "event: response.completed\ndata: "+`{"type":"response.completed","response":`+completed+"}\n\n")
		} else {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, completed)
		}
	}))
	defer server.Close()
	var secondID int64
	require.NoError(t, db.QueryRow("INSERT INTO accounts(name,platform,type) VALUES('alternate',$1,$2) RETURNING id", service.PlatformOpenAI, service.AccountTypeAPIKey).Scan(&secondID))
	transport := personalTestTransport{repository.NewHTTPUpstream(f.cfg), server.URL}
	repo := service.NewUsageBillingLaneCombiner(repository.NewUsageBillingRepository(nil, db))
	defer repo.Stop()
	slots := &concurrencyCacheMock{
		acquireUserSlotFn:    func(context.Context, int64, int, string) (bool, error) { return true, nil },
		acquireAccountSlotFn: func(context.Context, int64, int, string) (bool, error) { return true, nil },
	}
	for _, funded := range []bool{true, false} {
		user := f.owner
		if funded {
			user = funds.owner
		}
		for _, enabled := range []bool{false, true} {
			f.exec(t, "UPDATE sources_team_settings SET enabled=$1", enabled)
			for _, passthrough := range []bool{false, true} {
				for _, route := range []string{"/v1/responses", "/v1/chat/completions"} {
					for _, stream := range []bool{false, true} {
						for _, tc := range []struct {
							candidates, status int
							pool               bool
							signal             string
						}{
							{1, 200, false, ""}, {2, 429, false, ""}, {1, 504, true, ""}, {2, 504, false, ""}, {2, 504, true, ""},
							{2, 429, true, "meter"}, {2, 429, false, "visible"}, {2, 429, false, "truncated"}, {2, 400, false, "meter"},
						} {
							name := route + tc.signal + fmt.Sprintf("funded=%t/enabled=%t/pass=%t/stream=%t/n=%d/status=%d/pool=%t", funded, enabled, passthrough, stream, tc.candidates, tc.status, tc.pool)
							t.Run(name, func(t *testing.T) {
								token := uuid.NewString()
								var key int64
								require.NoError(t, db.QueryRow("INSERT INTO api_keys(user_id,key,name,group_id) VALUES($1,$2,'dispatch',$3) RETURNING id", user, token, f.group).Scan(&key))
								accounts := &openAIWSFailoverHandlerAccountRepoStub{}
								for i, id := range []int64{f.account, secondID}[:tc.candidates] {
									accounts.accounts = append(accounts.accounts, service.Account{ID: id, Name: "fixture", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
										Status: service.StatusActive, Schedulable: true, Priority: i + 1, Concurrency: 2,
										Credentials: map[string]any{"api_key": uuid.NewString(), "pool_mode": tc.pool, "pool_mode_retry_count": float64(2), "pool_mode_retry_status_codes": []any{float64(429), float64(504)}},
										Extra:       map[string]any{"openai_passthrough": passthrough}, AccountGroups: []service.AccountGroup{{AccountID: id, GroupID: f.group}}})
								}
								gateway := service.NewOpenAIGatewayService(accounts, repository.NewUsageLogRepository(funds.client, db), repo, nil, nil, nil, nil, f.cfg, nil, nil,
									service.NewBillingService(f.cfg, nil), nil, funds.billing, transport, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
								h := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(slots), funds.billing, f.h.Keys, nil, nil, nil, nil, f.cfg)
								engine := gin.New()
								engine.Use(middleware.ClientRequestID(), gin.HandlerFunc(middleware.NewAPIKeyAuthMiddleware(f.h.Keys, nil, f.cfg)), middleware.RejectConflictingRequestFields())
								engine.POST("/v1/responses", h.Responses)
								engine.POST("/v1/chat/completions", h.ChatCompletions)
								body := fmt.Sprintf(`{"model":"gpt-5.4","input":"fixture","stream":%t,"max_output_tokens":32}`, stream)
								if route == "/v1/chat/completions" {
									body = fmt.Sprintf(`{"model":"gpt-5.4","messages":[{"role":"user","content":"fixture"}],"stream":%t,"max_completion_tokens":32}`, stream)
								}
								sends.Store(0)
								first.Store(int32(tc.status))
								failure := `{"error":{"message":"fixture"}}`
								switch tc.signal {
								case "meter":
									failure = `{"error":{"message":"fixture"},"usage":{"input_tokens":10,"output_tokens":5}}`
								case "visible":
									failure = `{"error":{"message":"fixture"},"output":[{"text":"fixture"}]}`
								case "truncated":
									failure = `{"error":{"message":"fixture"},"usage":`
								}
								failureBody.Store(failure)
								before := funds.money(t, user)
								w := httptest.NewRecorder()
								req := httptest.NewRequest("POST", route, strings.NewReader(body))
								req.Header.Set("Content-Type", "application/json")
								req.Header.Set("Authorization", "Bearer "+token)
								engine.ServeHTTP(w, req)
								count := func(q string) int { return spendCount(t, db, q, key) }
								if tc.status == 504 || tc.signal != "" {
									require.GreaterOrEqual(t, w.Code, 400)
									require.Equal(t, int32(1), sends.Load())
									require.Equal(t, 1, count("SELECT count(*) FROM sources_personal_spends WHERE api_key_id=$1 AND phase='unknown'"))
									require.Zero(t, count("SELECT count(*) FROM sources_personal_spend_receipts WHERE api_key_id=$1"))
									require.Zero(t, count("SELECT count(*) FROM usage_billing_dedup WHERE api_key_id=$1"))
									require.Zero(t, count("SELECT count(*) FROM usage_logs WHERE api_key_id=$1"))
									require.Equal(t, before, funds.money(t, user))
								} else {
									require.Equal(t, 200, w.Code)
									expected := int32(1)
									if tc.status == 429 {
										expected = 2
									}
									require.Equal(t, expected, sends.Load())
									require.Zero(t, count("SELECT count(*) FROM sources_personal_spends WHERE api_key_id=$1"))
									require.Equal(t, 1, count("SELECT count(*) FROM sources_personal_spend_receipts WHERE api_key_id=$1 AND outcome='charged'"))
									require.Equal(t, 1, count("SELECT count(*) FROM usage_billing_dedup WHERE api_key_id=$1"))
									require.Less(t, funds.money(t, user), before)
								}
							})
						}
					}
				}
			}
		}
	}
	f.exec(t, "UPDATE sources_team_settings SET enabled=true")
	funds.want(t, funds.owner, "deposit", 0, funds.amount(1), 409)
	_, err := funds.pay.ExecuteRefund(t.Context(), plan)
	require.ErrorIs(t, err, sourcesteams.ErrBusy)
	funds.db = restart()
	funds.h.DB = funds.db
	funds = fundsForTrial(t, funds.teamTrial)
	require.True(t, recoverPersonal(t, funds.db, funds.owner))
	require.True(t, recoverPersonal(t, funds.db, f.owner))
	funds.want(t, funds.owner, "deposit", 0, funds.amount(1), 409)
	_, err = funds.pay.ExecuteRefund(t.Context(), plan)
	require.ErrorIs(t, err, sourcesteams.ErrBusy)
}

func TestPersonalDispatchIsolationPostgres(t *testing.T) {
	f := fundsFixture(t)
	f.exec(t, "UPDATE sources_team_settings SET enabled=false")
	db := f.db
	ctx := t.Context()
	keys := spendKeys(db)
	a, b := personalKey(t, db, f.owner), personalKey(t, db, f.member)
	req, done, err := keys.BeginPersonalSpend(ctx, f.owner, a)
	require.NoError(t, err)
	defer done()
	tx, err := db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.Exec("SELECT id FROM users WHERE id=$1 FOR UPDATE", f.member)
	require.NoError(t, err)
	_, release, err := keys.BeginPersonalSpend(ctx, f.member, b)
	require.ErrorIs(t, err, service.ErrBillingServiceUnavailable)
	release()
	require.NoError(t, tx.Rollback())
	require.Equal(t, 1, spendCount(t, db, "SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND granted"))
	require.Zero(t, spendCount(t, db, "SELECT count(*) FROM sources_personal_spends WHERE user_id=$1", f.member))
	require.NoError(t, service.BeginPersonalDispatch(req))
	service.ObservePersonalDispatch(req, 429)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(done)
	}
	wg.Wait()
	require.Zero(t, spendCount(t, db, "SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND granted"))
	require.Zero(t, spendCount(t, db, "SELECT count(*) FROM sources_personal_spends"))
}

// Lose the next reply only after PostgreSQL has durably committed the
// registration. All marker, receipt and owner operations use the real pool.
type spendCommitConnector struct {
	driver.Connector
	loseReply atomic.Bool
}

type spendCommitConn struct {
	driver.Conn
	loseReply *atomic.Bool
}

type spendCommitTx struct {
	driver.Tx
	loseReply *atomic.Bool
}

func (c *spendCommitConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &spendCommitConn{conn, &c.loseReply}, nil
}

func (c *spendCommitConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &spendCommitTx{tx, c.loseReply}, nil
}

func (tx *spendCommitTx) Commit() error {
	if err := tx.Tx.Commit(); err != nil {
		return err
	}
	if tx.loseReply.Swap(false) {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func TestPersonalDispatchUnreturnedRegistrationPostgres(t *testing.T) {
	f := fundsFixture(t)
	db, ctx := f.db, t.Context()
	var dir string
	require.NoError(t, db.QueryRow("SHOW unix_socket_directories").Scan(&dir))
	base, err := pq.NewConnector(fmt.Sprintf("host='%s' dbname=postgres user=fixture sslmode=disable", dir))
	require.NoError(t, err)
	connector := &spendCommitConnector{Connector: base}
	pool := sql.OpenDB(connector)
	defer pool.Close()
	keys := spendKeys(pool)
	a, b := personalKey(t, db, f.owner), personalKey(t, db, f.member)
	c, done, err := keys.BeginPersonalSpend(ctx, f.owner, a)
	require.NoError(t, err)
	defer done()
	connector.loseReply.Store(true)
	_, release, err := keys.BeginPersonalSpend(ctx, f.member, b)
	release()
	require.ErrorIs(t, err, service.ErrBillingServiceUnavailable)
	require.Equal(t, 1, spendCount(t, db, "SELECT count(*) FROM sources_personal_spend_receipts WHERE user_id=$1 AND outcome='unsent'", f.member))
	require.Zero(t, spendCount(t, db, "SELECT count(*) FROM sources_personal_spends WHERE user_id=$1", f.member))
	require.Equal(t, 1, spendCount(t, db, "SELECT count(*) FROM sources_personal_spends WHERE user_id=$1", f.owner))
	require.NoError(t, service.BeginPersonalDispatch(c))
	service.ObservePersonalDispatch(c, 429)
	done()
	require.Zero(t, spendCount(t, db, "SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND granted"))
	// The same lost result with no peer must reclaim its final owner reference.
	connector.loseReply.Store(true)
	_, release, err = keys.BeginPersonalSpend(ctx, f.member, b)
	release()
	require.ErrorIs(t, err, service.ErrBillingServiceUnavailable)
	require.Zero(t, spendCount(t, db, "SELECT count(*) FROM sources_personal_spends"))
	require.Zero(t, spendCount(t, db, "SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND granted"))
	require.Equal(t, 2, spendCount(t, db, "SELECT count(*) FROM sources_personal_spend_receipts WHERE user_id=$1 AND outcome='unsent'", f.member))
}

func TestPersonalDispatchUncertainPostgres(t *testing.T) {
	f := fundsFixture(t)
	ctx := t.Context()
	key := personalKey(t, f.db, f.owner)
	keys := spendKeys(f.db)
	req, done, err := keys.BeginPersonalSpend(ctx, f.owner, key)
	require.NoError(t, err)
	defer done()
	var wg sync.WaitGroup
	var allowed atomic.Int32
	for range 6 {
		wg.Go(func() {
			if service.BeginPersonalDispatch(req) == nil {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()
	require.Equal(t, int32(1), allowed.Load())
	service.ObservePersonalDispatch(req, 504)
	service.ObservePersonalDispatch(req, 200)
	require.ErrorIs(t, service.BeginPersonalDispatch(req), service.ErrPersonalDispatchBlocked)
	cmd := &service.UsageBillingCommand{UserID: f.owner, APIKeyID: key, RequestID: uuid.NewString(), BalanceCost: 1}
	_, err = repository.NewUsageBillingRepository(nil, f.db).Apply(req, cmd)
	require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)
	done()
	require.Equal(t, 10., f.money(t, f.owner))
	require.Zero(t, spendCount(t, f.db, "SELECT count(*) FROM usage_billing_dedup"))
	require.True(t, recoverPersonal(t, f.db, f.owner))
	require.Equal(t, 1, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_dispatches WHERE outcome='unknown'"))
}

func TestPersonalDispatchLockLossPostgres(t *testing.T) {
	f := fundsFixture(t)
	db, ctx := f.db, t.Context()
	keys := spendKeys(db)
	key := personalKey(t, db, f.owner)
	req, done, err := keys.BeginPersonalSpend(ctx, f.owner, key)
	require.NoError(t, err)
	defer done()
	var killed bool
	require.NoError(t, db.QueryRow(`SELECT pg_terminate_backend(pid,2000) FROM pg_locks WHERE locktype='advisory' AND granted AND pid<>pg_backend_pid()`).Scan(&killed))
	require.True(t, killed)
	_, release, err := keys.BeginPersonalSpend(ctx, f.owner, key)
	require.ErrorIs(t, err, service.ErrBillingServiceUnavailable)
	release()
	require.Equal(t, 1, spendCount(t, db, "SELECT count(*) FROM sources_personal_spends"))
	var sends atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { sends.Add(1) }))
	defer server.Close()
	out, err := http.NewRequestWithContext(req, http.MethodPost, server.URL, strings.NewReader("fixture"))
	require.NoError(t, err)
	_, err = repository.NewHTTPUpstream(f.cfg).Do(out, "", f.owner, 1)
	require.Error(t, err)
	require.Zero(t, sends.Load())
	done()
	require.False(t, recoverPersonal(t, db, f.owner))
	_, finish, err := keys.BeginPersonalSpend(ctx, f.owner, key)
	require.NoError(t, err)
	finish()
	require.Zero(t, spendCount(t, db, "SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND granted"))
}

// A database restart invalidates the dedicated owner and every stale handle.
// A fresh pool can admit a new request after the old unsent marker recovers.
func TestPersonalDispatchDatabaseRestartPostgres(t *testing.T) {
	db, restart := restartableTeamDatabase(t)
	f := fundsForTrial(t, trialWithDatabase(t, db))
	key := personalKey(t, db, f.owner)
	req, done, err := spendKeys(db).BeginPersonalSpend(t.Context(), f.owner, key)
	require.NoError(t, err)
	defer done()
	db = restart()
	require.Error(t, service.BeginPersonalDispatch(req))
	require.Zero(t, spendCount(t, db, "SELECT count(*) FROM sources_personal_dispatches"))
	done()
	require.False(t, recoverPersonal(t, db, f.owner))
	require.Equal(t, 1, spendCount(t, db, "SELECT count(*) FROM sources_personal_spend_receipts WHERE outcome='unsent'"))
	_, finish, err := spendKeys(db).BeginPersonalSpend(t.Context(), f.owner, key)
	require.NoError(t, err)
	finish()
	require.Zero(t, spendCount(t, db, "SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND granted"))
}

// An earlier completed protocol turn may settle after a later turn becomes
// unknown. Its valid bill must not erase the later submission protection.
func TestPersonalDispatchLateEarlierBillPostgres(t *testing.T) {
	f := fundsFixture(t)
	db, ctx := f.db, t.Context()
	key := personalKey(t, db, f.owner)
	req, done, err := spendKeys(db).BeginPersonalSpend(ctx, f.owner, key)
	require.NoError(t, err)
	defer done()
	require.NoError(t, service.BeginPersonalDispatch(req))
	service.ObservePersonalDispatch(req, 200)
	marker := service.PersonalSpendID(req, f.owner)
	// Reconstruct the durable state of a verified first turn and unknown second.
	f.exec(t, "UPDATE sources_personal_dispatches SET outcome='next' WHERE request_id=$1", marker)
	f.exec(t, "INSERT INTO sources_personal_dispatches(user_id,request_id,seq,outcome) VALUES($1,$2,2,'unknown')", f.owner, marker)
	f.exec(t, "UPDATE sources_personal_spends SET dispatch_seq=2,phase='unknown' WHERE request_id=$1", marker)
	cmd := &service.UsageBillingCommand{UserID: f.owner, APIKeyID: key, RequestID: uuid.NewString(), BalanceCost: 1, InputTokens: 1}
	_, err = repository.NewUsageBillingRepository(nil, db).Apply(req, cmd)
	require.NoError(t, err)
	done()
	require.Equal(t, 9., f.money(t, f.owner))
	require.Equal(t, 1, spendCount(t, db, "SELECT count(*) FROM usage_billing_dedup WHERE api_key_id=$1", key))
	require.Equal(t, 1, spendCount(t, db, "SELECT count(*) FROM sources_personal_spends WHERE request_id=$1 AND phase='unknown' AND dispatch_seq=2", marker))
	require.True(t, recoverPersonal(t, db, f.owner))
	f.want(t, f.owner, "deposit", 0, f.amount(1), 409)
}
