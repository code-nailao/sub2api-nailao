//go:build integration

package handler

import (
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"

	"compress/gzip"
	"fmt"

	"context"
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
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPersonalTurnEvidenceRecoveryPostgres(t *testing.T) {
	for _, pattern := range []string{"response", "pass", "buffered"} {
		for _, signal := range []string{"sse-usage", "sse-previous", "sse-nested", "sse-data-response", "sse-text", "sse-input", "sse-created", "sse-plain", "sse-previous-pool", "sse-previous-noalt"} {
			mode := 429
			if signal == "http400" {
				mode = 400
			}
			if signal == "http504" {
				mode = 504
			}
			sse := strings.HasPrefix(signal, "sse-")
			if sse {
				mode = 200
			}
			t.Run(pattern+"-"+signal, func(t *testing.T) {
				db, restart := restartableTeamDatabase(t)
				f := teamKeyFixtureOn(t, db)
				f.exec(t, "UPDATE sources_team_settings SET enabled=false")
				funds := fundsForTrial(t, trialWithDatabase(t, f.db))
				f.owner = funds.owner
				f.h.Billing = funds.billing
				f.exec(t, "UPDATE users SET balance=15 WHERE id=$1", f.owner)
				plan := funds.plan(t, false)
				funds.want(t, funds.owner, "deposit", 0, funds.amount(1), 200)
				f.exec(t, "UPDATE groups SET platform=$1 WHERE id=$2", service.PlatformOpenAI, f.group)
				secret := uuid.NewString()
				var id int64
				require.NoError(t, f.db.QueryRow("insert into api_keys(user_id,key,name,group_id) values($1,$2,'personal',$3) returning id", f.owner, secret, f.group).Scan(&id))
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

						if sse {
							w.Header().Set("Content-Type", "text/event-stream")
							const meter = `"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}`
							contents, top, prior := "", "", ""
							status := "failed"
							switch signal {
							case "sse-status":
								status = "completed"
							case "sse-usage":
								contents = "," + meter
							case "sse-choices":
								contents = `,"choices":[{"message":{"content":"fixture"}}]`
							case "sse-visible":
								contents = `,"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"fixture"}]}]`
							case "sse-text":
								contents = `,"output_text":"fixture"`
							case "sse-nested":
								top = `,"data":{` + meter + `}`
							case "sse-data-response":
								top = `,"data":{"response":{` + meter + `}}`
							case "sse-input":
								prior = "event: response.in_progress\ndata: " + `{"type":"response.in_progress","response":{"id":"resp_first","status":"in_progress","usage":{"input_tokens":10,"output_tokens":0,"total_tokens":10}}}` + "\n\n"
							case "sse-created":
								prior = "event: response.created\ndata: " + `{"type":"response.created","response":{"id":"resp_first","status":"in_progress","usage":{"input_tokens":10,"output_tokens":0,"total_tokens":10}}}` + "\n\n"
							case "sse-previous", "sse-previous-pool", "sse-previous-noalt":
								prior = "event: response.in_progress\ndata: " + `{"type":"response.in_progress","response":{"id":"resp_first","status":"in_progress",` + meter + `}}` + "\n\n"
							case "sse-prior-output":
								prior = "event: response.output_text.delta\ndata: " + `{"type":"response.output_text.delta","delta":"fixture"}` + "\n\n"
							}
							frame := fmt.Sprintf(`{"type":"response.failed","response":{"id":"resp_first","status":"%s","error":{"code":"rate_limit_exceeded","message":"Rate limit reached for gpt-5.4"}%s}%s}`, status, contents, top)
							if signal == "sse-bad-json" {
								frame = frame[:len(frame)-1]
							}
							_, _ = io.WriteString(w, prior+"event: response.failed\ndata: "+frame+"\n\n")
							return
						}
						w.Header().Set("Content-Type", "application/json")
						payload := `{"error":{"message":"throttled","code":"rate_limit_exceeded"}}`
						switch signal {
						case "empty":
							payload = ""
						case "short-valid":
							w.Header().Set("Content-Length", "5000")
						case "truncated":
							payload = `{"error":{"message":"fixture"},"usage":`
						case "missing":
							payload = `{"error":{"message":null}}`
						case "blank":
							payload = `{"error":{"message":"  "}}`
						case "false":
							payload = `{"error":{"message":false}}`
						case "code200":
							payload = `{"error":{"code":200,"message":"success"}}`
						case "status200":
							payload = `{"error":{"status":200,"message":"success"}}`
						case "extension":
							payload = `{"error":{"message":"fixture"},"trace":"fixture"}`
						case "duplicate":
							payload = `{"error":{"message":"a"},"error":{"message":"b"}}`
						case "http400", "http504", "gzip-usage":
							payload = `{"error":{"message":"fixture"},"usage":{"input_tokens":10,"output_tokens":5},"output":[{"text":"fixture"}]}`
						}
						if strings.HasPrefix(signal, "gzip") {
							w.Header().Set("Content-Encoding", "gzip")
						}
						w.WriteHeader(mode)
						if strings.HasPrefix(signal, "gzip") {
							z := gzip.NewWriter(w)
							_, _ = io.WriteString(z, payload)
							if signal == "gzip-broken" {
								_ = z.Flush()
							} else {
								_ = z.Close()
							}
							return
						}
						_, _ = io.WriteString(w, payload)
						return
					}
					usage := `,"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}`
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = w.Write([]byte("event: response.created\n" + `data: {"type":"response.created","response":{"id":"resp_second","status":"in_progress","output":[]}}` +
						"\n\nevent: response.output_text.delta\n" + `data: {"type":"response.output_text.delta","delta":"fixture"}` +
						"\n\nevent: response.completed\n" + `data: {"type":"response.completed","response":{"id":"resp_second","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"fixture"}]}]` + usage + "}}\n\n"))
				}))
				defer server.Close()
				k, e := f.h.Keys.GetByKey(t.Context(), secret)
				require.NoError(t, e)
				group := k.Group
				account := service.Account{
					ID: f.account, Name: "fixture", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
					Status: service.StatusActive, Schedulable: true, Concurrency: 2,
					Credentials:   map[string]any{"api_key": uuid.NewString(), "pool_mode": signal == "sse-previous-pool", "pool_mode_retry_count": float64(1), "pool_mode_retry_status_codes": []any{float64(429)}},
					Extra:         map[string]any{"openai_passthrough": pattern == "pass"},
					AccountGroups: []service.AccountGroup{{AccountID: f.account, GroupID: group.ID}},
				}
				second := account
				require.NoError(t, f.db.QueryRow("INSERT INTO accounts(name,platform,type) VALUES('second','openai','apikey') RETURNING id").Scan(&second.ID))
				second.AccountGroups = []service.AccountGroup{{AccountID: second.ID, GroupID: group.ID}}
				accounts := &openAIWSFailoverHandlerAccountRepoStub{accounts: []service.Account{account, second}}
				if signal == "sse-previous-noalt" {
					accounts.accounts = accounts.accounts[:1]
				}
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
				route := "/v1/responses"
				body := fmt.Sprintf(`{"model":"gpt-5.4","input":"fixture","stream":%t}`, pattern != "buffered")
				if pattern == "chat" {
					route = "/v1/chat/completions"
					body = `{"model":"gpt-5.4","messages":[{"role":"user","content":"fixture"}],"stream":true}`
				}
				req := httptest.NewRequest("POST", route, strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer "+secret)
				req.Header.Set("Content-Type", "application/json")
				engine.ServeHTTP(w, req)
				repo.Stop()
				outstanding := spendCount(t, f.db, "select count(*) from sources_personal_spends")
				charged := spendCount(t, f.db, "select count(*) from sources_personal_spend_receipts where outcome='charged'")
				debit := spendCount(t, f.db, "select count(*) from usage_billing_dedup")
				stored := f.number(t, "select balance from users where id=$1", f.owner)
				t.Logf("loopback first=%d HTTP=%d sends=%d charged=%d outstanding=%d dedup=%d balance=%.8f", mode, w.Code, sends.Load(), charged, outstanding, debit, stored)
				var outcomes string
				require.NoError(t, f.db.QueryRow("select coalesce(string_agg(outcome, ',' order by seq),'') from sources_personal_dispatches").Scan(&outcomes))
				funds.db = restart()
				funds.h.DB = funds.db
				f.db = funds.db
				funds = fundsForTrial(t, funds.teamTrial)
				busy := recoverPersonal(t, f.db, f.owner)
				move := funds.request(funds.owner, "deposit", 0, funds.amount(1))
				result, err := funds.pay.ExecuteRefund(t.Context(), plan)
				t.Logf("pattern=%s signal=%s after-restart busy=%v deposit=%d nonforce-refund-busy=%v nonforce-refund-result=%v", pattern, signal, busy, move.code, errors.Is(err, sourcesteams.ErrBusy), result != nil)
				assert.True(t, busy)
				assert.ErrorIs(t, err, sourcesteams.ErrBusy)
				assert.Nil(t, result)
				mu.Lock()
				same := len(received) == 2 && received[0] == received[1]
				mu.Unlock()
				captured.mu.Lock()
				switched := len(captured.accounts) == 2 && captured.accounts[0] != captured.accounts[1]
				captured.mu.Unlock()
				var billed int
				require.NoError(t, f.db.QueryRow("select count(*) from sources_personal_dispatches where seq=1 and billing_request_id is not null").Scan(&billed))

				t.Logf("personal=%s firstHTTP=%d client=%d sends=%d outcomes=%s transfer=%d same=%v switched=%v first_billed=%d charged=%d outstanding=%d dedup=%d balance=%.8f", signal, mode, w.Code, sends.Load(), outcomes, move.code, same, switched, billed, charged, outstanding, debit, stored)
				if signal == "complete" || signal == "gzip" {
					assert.EqualValues(t, 2, sends.Load())
					assert.Equal(t, 200, w.Code)
					assert.Equal(t, 1, debit)
					assert.Equal(t, 1, charged)
					assert.Zero(t, billed)
					assert.True(t, same)
					assert.True(t, switched)
					assert.Equal(t, 200, move.code)
				} else {
					assert.EqualValues(t, 1, sends.Load())
					assert.Equal(t, 409, move.code)
					assert.Zero(t, debit)
					assert.Zero(t, charged)
					assert.Equal(t, 1, outstanding)
				}
			})
		}
	}
}
