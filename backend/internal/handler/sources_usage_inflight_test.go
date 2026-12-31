//go:build unit

package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight/inflighttest"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func inflightTestRouter(t *testing.T) (*gin.Engine, *sourcesinflight.Store) {
	t.Helper()
	s, _ := inflighttest.New(t)
	h := &Handlers{Inflight: s}
	r := gin.New()
	r.Use(middleware.ClientRequestID(), OpsErrorLoggerMiddleware(nil), h.ObserveInflight(InboundEndpointMiddleware()), inflightIdentity)
	return r, s
}

func writeInflightChunk(t *testing.T, c *gin.Context, chunk string) {
	t.Helper()
	_, err := c.Writer.WriteString(chunk)
	require.NoError(t, err)
}

func inflightIdentity(c *gin.Context) {
	group := &service.Group{ID: 1, Name: "fixture", Platform: service.PlatformOpenAI, Status: service.StatusActive}
	user := &service.User{ID: 7, Role: service.RoleUser, Status: service.StatusActive}
	key := &service.APIKey{ID: 11, UserID: user.ID, User: user, Group: group, GroupID: &group.ID, Status: service.StatusActive}
	c.Set(string(middleware.ContextKeyAPIKey), key)
	c.Set(string(middleware.ContextKeyUserRole), user.Role)
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: user.ID, Concurrency: 1})
}

func inflightTestAccounts(pass bool) []service.Account {
	accounts := toolLimitAccounts(pass)
	for i := range accounts {
		// Keep authentication independent of all synthetic request and event text.
		accounts[i].Credentials["api_key"] = fmt.Sprintf("only-auth-%d-opaque", i)
	}
	return accounts
}

func inflightSlots() *ConcurrencyHelper {
	acquire := func(context.Context, int64, int, string) (bool, error) { return true, nil }
	cache := &concurrencyCacheMock{acquireUserSlotFn: acquire, acquireAccountSlotFn: acquire}
	return NewConcurrencyHelper(service.NewConcurrencyService(cache), SSEPingFormatNone, time.Second)
}

func inflightWait(t *testing.T, s *sourcesinflight.Store, n int, stage string, account int64) []sourcesinflight.Record {
	t.Helper()
	filter, ok := sourcesinflight.Parse("", 7, true)
	require.True(t, ok)
	var out sourcesinflight.Snapshot
	require.Eventually(t, func() bool {
		out = s.List(t.Context(), filter)
		return out.Available && len(out.Items) == n && (n == 0 ||
			out.Items[0].Stage == stage && out.Items[0].AccountID == account)
	}, 3*time.Second, 10*time.Millisecond)
	return out.Items
}

const inflightDelta = `{"type":"response.output_text.delta","delta":"fixture"}`
const inflightCompleted = `{"type":"response.completed","response":{"id":"resp_fixture","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"fixture"}]}],"usage":{"input_tokens":7,"output_tokens":3}}}`

func TestInflightResponsesSSEFailover(t *testing.T) {
	for _, pass := range []bool{false, true} {
		t.Run(map[bool]string{true: "passthrough", false: "standard"}[pass], func(t *testing.T) {
			r, s := inflightTestRouter(t)
			first, deny := io.Pipe()
			second, stream := io.Pipe()
			defer func() { require.NoError(t, deny.Close()) }()
			defer func() { require.NoError(t, stream.Close()) }()
			accounts := inflightTestAccounts(pass)
			accounts[0].Credentials["pool_mode"] = false
			accounts[0].Name, accounts[1].Name = "prior-slot", "next-slot"
			up := &openAIPassthroughKeepaliveUpstream{responses: []*http.Response{
				{StatusCode: 429, Header: http.Header{"Content-Type": {"application/json"}}, Body: first},
				{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: second},
			}}
			h, usage := newResponsesPoolHandler(t, up, accounts)
			h.concurrencyHelper = inflightSlots()
			r.POST("/v1/responses", h.Responses)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-5.1","stream":true,"input":"fixture"}`))
			req.Header.Set("Content-Type", "application/json")
			done := make(chan struct{})
			go func() { defer close(done); r.ServeHTTP(rec, req) }()
			before := inflightWait(t, s, 1, "waiting", 1)[0]
			require.True(t, strings.HasPrefix(before.RequestID, "client:"))
			require.Equal(t, "prior-slot", before.AccountName)
			_, err := io.WriteString(deny, `{"error":{"code":"rate_limit_exceeded","message":"Rate limit exceeded"}}`)
			require.NoError(t, err)
			require.NoError(t, deny.Close())
			retry := inflightWait(t, s, 1, "waiting", 2)[0]
			require.Equal(t, before.LiveID, retry.LiveID)
			require.Equal(t, "next-slot", retry.AccountName)
			require.Equal(t, 2, retry.AttemptCount)
			_, err = io.WriteString(stream, "data: "+`{"type":"response.created","response":{"id":"resp_fixture"}}`+"\n\n: keepalive\n\n")
			require.NoError(t, err)
			f, ok := sourcesinflight.Parse("", 7, true)
			require.True(t, ok)
			require.Never(t, func() bool {
				out := s.List(t.Context(), f)
				return len(out.Items) != 1 || out.Items[0].Stage != "waiting" || out.Items[0].FirstTokenMS != nil
			}, 80*time.Millisecond, 10*time.Millisecond)
			_, err = io.WriteString(stream, "data: "+inflightDelta+"\n\n")
			require.NoError(t, err)
			active := inflightWait(t, s, 1, "streaming", 2)[0]
			require.Equal(t, before.LiveID, active.LiveID)
			require.Equal(t, "gpt-5.1", active.Model)
			require.NotNil(t, active.FirstTokenMS)
			_, err = io.WriteString(stream, "data: "+inflightCompleted+"\n\n")
			require.NoError(t, err)
			require.NoError(t, stream.Close())
			select {
			case <-done:
			case <-time.After(4 * time.Second):
				t.Fatal("response did not finish")
			}
			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, []int64{1, 2}, up.callIDs())
			records := usage.snapshot()
			require.Len(t, records, 1)
			require.Equal(t, before.RequestID, records[0].RequestID)
			require.Equal(t, 3, records[0].OutputTokens)
			inflightWait(t, s, 0, "", 0)
		})
	}
}

func TestInflightHTTPExitAndSettlement(t *testing.T) {
	for _, mode := range []string{"cancel", "panic", "return", "abandon", "worker", "worker-panic"} {
		t.Run(mode, func(t *testing.T) {
			r, s := inflightTestRouter(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var task service.UsageRecordTask
			var abandon func()
			r.POST("/v1/messages", func(c *gin.Context) {
				setOpsRequestContext(c, "model-a", mode == "cancel")
				setUsageAccount(c, &service.Account{ID: 29, Name: "fixture-slot"})
				parent := c.Request.Context()
				first := inflightWait(t, s, 1, "waiting", 29)[0]
				require.Equal(t, mode == "cancel", first.Stream)
				switch mode {
				case "cancel":
					writeInflightChunk(t, c, "data: "+inflightDelta+"\n\n")
					inflightWait(t, s, 1, "streaming", 29)
					cancel()
					// The upstream is still draining and will hand off metering
					// after the client context has already been canceled.
					sourcesinflight.From(parent).FirstToken(95)
					inflightWait(t, s, 1, "streaming", 29)
					task, abandon = wrapUsageRecordTaskContext(parent, func(taskCtx context.Context) {
						sourcesinflight.ObserveBillingID(taskCtx, 7, 11, 29, "confirmed-after-disconnect")
						filter, ok := sourcesinflight.Parse("request_id=confirmed-after-disconnect", 7, false)
						require.True(t, ok)
						require.Eventually(t, func() bool {
							items := s.List(t.Context(), filter).Items
							return len(items) == 1 && items[0].LiveID == first.LiveID && items[0].Stage == "settling"
						}, time.Second, 10*time.Millisecond)
					})
				case "panic":
					panic("fixture")
				case "return":
					return
				default:
					task, abandon = wrapUsageRecordTaskContext(parent, func(taskCtx context.Context) {
						require.Nil(t, sourcesinflight.From(taskCtx))
						require.Equal(t, parent.Value(ctxkey.ClientRequestID), taskCtx.Value(ctxkey.ClientRequestID))
						if mode == "worker-panic" {
							panic("fixture")
						}
					})
				}
			})
			run := func() {
				r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/messages", nil))
			}
			if mode == "panic" {
				require.Panics(t, run)
			} else {
				run()
			}
			if task != nil {
				inflightWait(t, s, 1, "settling", 29)
				switch mode {
				case "abandon":
					abandon()
				case "worker-panic":
					require.Panics(t, func() { task(t.Context()) })
				default:
					task(t.Context())
				}
			}
			inflightWait(t, s, 0, "", 0)
		})
	}
}

func TestInflightNoOwnerFallbackOrHeartbeatProgress(t *testing.T) {
	r, s := inflightTestRouter(t)
	r.POST("/v1/messages", func(c *gin.Context) {
		k, _ := middleware.GetAPIKeyFromContext(c)
		k.User.Role = "team_wallet"
		setOpsRequestContext(c, "model-a", true)
		require.Nil(t, sourcesinflight.From(c.Request.Context()))
		k.User.Role = service.RoleUser
		c.Set(string(middleware.ContextKeyUserRole), "team_wallet")
		setOpsRequestContext(c, "model-a", true)
		require.Nil(t, sourcesinflight.From(c.Request.Context()))
		c.Set(string(middleware.ContextKeyUserRole), service.RoleUser)
		k.UserID++
		setOpsRequestContext(c, "model-a", true)
		require.Nil(t, sourcesinflight.From(c.Request.Context()))
		k.UserID--
		c.Request = c.Request.WithContext(service.WithCompositeRouteDecision(c.Request.Context(),
			service.CompositeRouteDecision{Matched: true, PublicModel: "public-alias", UpstreamModel: "model-a"}))
		setOpsRequestContext(c, "model-a", true)
		writeInflightChunk(t, c, ": keepalive\n\n")
		writeInflightChunk(t, c, string(SSEPingFormatClaude))
		inflightWait(t, s, 1, "waiting", 0)
		for _, frame := range []string{`{"type":"response.created","response":{"id":"resp_fixture"}}`, `{"type":"response.queued"}`, `{"type":"keepalive"}`, `{"choices":[{"delta":{"role":"assistant"}}]}`, `{"type":"response.output_text.delta","delta":""}`} {
			writeInflightChunk(t, c, "data: "+frame+"\n\n")
		}
		require.Nil(t, inflightWait(t, s, 1, "waiting", 0)[0].FirstTokenMS)
		writeInflightChunk(t, c, "event: content_block_delta\ndata: "+`{"type":"content_block_delta","delta":{"text":"fixture"}}`+"\n\n")
		first := inflightWait(t, s, 1, "streaming", 0)[0]
		require.Nil(t, first.FirstTokenMS)
		require.Equal(t, "public-alias", first.Model)
		for range 1000 {
			writeInflightChunk(t, c, "data: {}\n\n")
		}
		require.Equal(t, first.UpdatedAt, inflightWait(t, s, 1, "streaming", 0)[0].UpdatedAt)
	})
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/messages", nil))
	inflightWait(t, s, 0, "", 0)
}

func TestInflightSocketRetryAndLateCallbacks(t *testing.T) {
	r, s := inflightTestRouter(t)
	r.GET("/v1/responses", func(c *gin.Context) {
		ctx := c.Request.Context()
		socket := beginInflightSocket(c, "model-a", time.Now())
		defer socket.finish()
		hooks := service.OpenAIWSIngressHooks{BeforeRequest: func(turn int, _ []byte, _ string) error {
			if turn == 4 {
				return errors.New("rejected")
			}
			return nil
		}}
		firstHooks := hooks
		oldCtx, old := socket.attempt(ctx, 41, "prior-slot", &firstHooks)
		first := inflightWait(t, s, 1, "waiting", 41)[0]
		require.Equal(t, 1, first.Turn)
		require.Empty(t, first.RequestID)
		require.NoError(t, firstHooks.BeforeRequest(2, nil, "model-b"))
		two := inflightWait(t, s, 2, "waiting", 41)[0]
		require.Equal(t, "model-b", two.Model)
		require.NotEqual(t, first.LiveID, two.LiveID)
		sourcesinflight.TurnResponseID(oldCtx, 2, "resp_prior_attempt")
		usageCtx, end := old.after(ctx, 1, nil)
		duplicate, done := old.after(ctx, 1, nil)
		require.Nil(t, sourcesinflight.From(duplicate))
		done()
		observeInflightResult(usageCtx, &service.OpenAIForwardResult{OpenAIWSMode: true, RequestID: "resp_fixture"})
		finish := sourcesinflight.From(usageCtx).Settle()
		end()
		fail := &service.UpstreamFailoverError{StatusCode: 429}
		_, release := old.after(ctx, 2, fail)
		release()
		old.finish(fail)
		nextCtx, next := socket.attempt(ctx, 42, "next-slot", &hooks)
		finish()
		sourcesinflight.TurnResponseID(oldCtx, 2, "resp_wrong_attempt")
		sourcesinflight.FirstToken(oldCtx, 2, 100)
		_, stale := old.after(ctx, 1, nil)
		stale()
		require.NoError(t, firstHooks.BeforeRequest(3, nil, "old-model"))
		retry := inflightWait(t, s, 1, "waiting", 42)[0]
		require.Equal(t, two.LiveID, retry.LiveID)
		require.Equal(t, 2, retry.Turn)
		require.Equal(t, "next-slot", retry.AccountName)
		require.Equal(t, 2, retry.AttemptCount)
		require.Empty(t, retry.RequestID)
		require.Nil(t, retry.FirstTokenMS)
		sourcesinflight.FirstToken(nextCtx, 1, 5)
		require.Equal(t, 5, *inflightWait(t, s, 1, "streaming", 42)[0].FirstTokenMS)
		_, end = next.after(ctx, 1, nil)
		end()
		inflightWait(t, s, 0, "", 0)
		require.NoError(t, hooks.BeforeRequest(2, nil, "model-c"))
		require.Equal(t, 3, inflightWait(t, s, 1, "waiting", 42)[0].Turn)
		require.Error(t, hooks.BeforeRequest(4, nil, "rejected"))
		next.finish(io.EOF)
	})
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v1/responses", nil))
	inflightWait(t, s, 0, "", 0)
}

// Hold the transport past the first deadline. A second independent caller
// still has its own budget even when both requests resolve to the same user.
func TestInflightAdminReadBudget(t *testing.T) {
	type login struct {
		method    string
		principal *adminaccess.Principal
	}
	key := func(id string, creator int64) login {
		return login{service.AuditAuthMethodAdminAPIKey, &adminaccess.Principal{
			KeyID: id, CreatorID: creator, Policy: adminaccess.Policy{FullAccess: true},
		}}
	}
	jwt := login{method: "jwt"}
	legacy := login{method: service.AuditAuthMethodAdminAPIKey}
	full := key("fixture", 7)
	for _, tc := range []struct {
		name          string
		first, second login
		share         bool
	}{
		{"session_then_legacy", jwt, legacy, false},
		{"legacy_then_session", legacy, jwt, false},
		{"legacy_twice", legacy, legacy, false},
		{"missing_identity", key("", 7), key("", 7), false},
		{"blank_identity", key(" ", 7), key(" ", 7), false},
		{"missing_creator", key("fixture", 0), key("fixture", 0), false},
		{"different_keys", full, key("other", 7), false},
		{"different_creators", full, key("fixture", 8), false},
		{"key_and_session", full, jwt, false},
		{"same_session", jwt, jwt, true},
		{"same_key", full, key("fixture", 7), true},
	} {
		for _, model := range []string{"first", "other"} {
			t.Run(tc.name+"/"+model, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					release := make(chan struct{})
					var calls atomic.Int32
					base := redis.NewClient(&redis.Options{
						Addr: new(net.TCPAddr).String(), // Avoid hostname resolution in virtual time.
						Dialer: func(context.Context, string, string) (net.Conn, error) {
							calls.Add(1)
							<-release
							return nil, errors.New("fixture offline")
						},
					})
					defer base.Close()
					reader := sourcesinflight.NewReader(base)
					defer reader.Close()
					defer close(release)
					h := &Handlers{Inflight: reader}
					start := func(id login, model string) <-chan *httptest.ResponseRecorder {
						ctx := t.Context()
						if id.principal != nil {
							ctx = adminaccess.WithPrincipal(ctx, id.principal)
						}
						w := httptest.NewRecorder()
						c, _ := gin.CreateTestContext(w)
						c.Request = httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/admin/usage/inflight?model="+model, nil)
						c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})
						c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
						c.Set("auth_method", id.method)
						done := make(chan *httptest.ResponseRecorder, 1)
						go func() { h.AdminInflight(c); done <- w }()
						synctest.Wait()
						return done
					}
					first := start(tc.first, "first")
					time.Sleep(70 * time.Millisecond)
					second := start(tc.second, model)
					time.Sleep(15 * time.Millisecond)
					synctest.Wait()
					require.Len(t, first, 1)
					if tc.share {
						require.Len(t, second, 1)
						require.EqualValues(t, 1, calls.Load())
					} else {
						require.Empty(t, second)
						require.EqualValues(t, 2, calls.Load())
					}
					for _, done := range []<-chan *httptest.ResponseRecorder{first, second} {
						w := <-done
						require.Equal(t, http.StatusOK, w.Code)
						require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
						require.Equal(t, "false", gjson.GetBytes(w.Body.Bytes(), "data.available").Raw)
					}
				})
			})
		}
	}
}
