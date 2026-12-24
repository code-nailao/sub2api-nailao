//go:build integration

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// All egress is rebuilt against the loopback fixture. Preserve only the
// request context so the real last-mile permission check runs.
type teamLoopback struct {
	local service.HTTPUpstream
	url   string
}

func (u teamLoopback) Do(req *http.Request, _ string, id int64, n int) (*http.Response, error) {
	local, err := http.NewRequestWithContext(req.Context(), http.MethodPost, u.url, nil)
	if err != nil {
		return nil, err
	}
	return u.local.Do(local, "", id, n)
}
func (u teamLoopback) DoWithTLS(req *http.Request, _ string, id int64, n int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, "", id, n)
}

func TestTeamGatewayStreamPostgres(t *testing.T) {
	f := newTeamKeyFixture(t)
	f.exec(t, "UPDATE groups SET platform=$1 WHERE id=$2", service.PlatformOpenAI, f.group)
	secret := f.create(t, f.member).Get("key").String()
	var sends atomic.Int32
	var scenario atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sends.Add(1)
		w.Header().Set("X-Request-ID", "fixture-reference")
		if scenario.Load() >= 6 && scenario.Load() <= 8 {
			w.Header().Set("Content-Type", "application/json")
			usage := `"usage":{}`
			if scenario.Load() == 7 {
				usage = `"usage":{"input_tokens":0,"output_tokens":0,"total_tokens":0}`
			}
			if scenario.Load() == 8 {
				usage = `"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}`
			}
			_, _ = w.Write([]byte(`{"id":"resp_fixture","object":"response","status":"completed","output":[],` + usage + "}"))
			return
		}
		usage := `,"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}`
		switch scenario.Load() {
		case 1:
			usage = ""
		case 2, 5:
			usage = `,"usage":{"input_tokens":0,"output_tokens":0,"total_tokens":0}`
		case 3:
			usage = `,"usage":{"input_tokens":1}`
		case 4:
			usage = `,"usage":{"input_tokens":0,"output_tokens":0,"total_tokens":3}`
		case 9:
			usage = `,"usage":{"input_tokens":10,"output_tokens":0,"total_tokens":15}`
		case 10:
			usage = `,"usage":{"input_tokens":10,"output_tokens":0,"total_tokens":10}`
		case 11:
			usage = `,"usage":{"input_tokens":10,"output_tokens":4,"total_tokens":15}`
		case 12:
			usage = `,"usage":{"input_tokens":10,"output_tokens":5,"output_tokens_details":{"reasoning_tokens":2},"total_tokens":15}`
		case 13:
			usage = `,"usage":{"input_tokens":10,"output_tokens":5}`
		case 14:
			usage = `,"usage":{"input_tokens":10,"output_tokens":5,"output_tokens_details":{"reasoning_tokens":2},"total_tokens":17}`
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if scenario.Load() == 2 {
			_, _ = w.Write([]byte("event: response.completed\n" + `data: {"type":"response.completed","response":{"id":"resp_fixture","object":"response","status":"completed","output":[]` + usage + "}}\n\n"))
			return
		}
		_, _ = w.Write([]byte("event: response.created\n" + `data: {"type":"response.created","response":{"id":"resp_fixture","status":"in_progress","output":[]}}` +
			"\n\nevent: response.output_text.delta\n" + `data: {"type":"response.output_text.delta","delta":"fixture"}` +
			"\n\nevent: response.completed\n" + `data: {"type":"response.completed","response":{"id":"resp_fixture","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"fixture"}]}]` + usage + "}}\n\n"))
	}))
	defer server.Close()
	group := f.authenticate(t, secret).Group
	account := service.Account{
		ID: f.account, Name: "fixture", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true, Concurrency: 2,
		Credentials:   map[string]any{"api_key": uuid.NewString()},
		AccountGroups: []service.AccountGroup{{AccountID: f.account, GroupID: group.ID}},
	}
	accounts := &openAIWSFailoverHandlerAccountRepoStub{accounts: []service.Account{account}}
	cache := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, f.cfg, nil)
	t.Cleanup(cache.Stop)
	upstream := teamLoopback{repository.NewHTTPUpstream(f.cfg), server.URL}
	repo := service.NewUsageBillingLaneCombiner(repository.NewUsageBillingRepository(nil, f.db))
	gateway := service.NewOpenAIGatewayService(accounts, nil, repo, nil, nil, nil, nil, f.cfg, nil, nil,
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
	for _, mode := range []int32{0, 1, 2, 3, 4, 5, 9, 10, 11, 12, 13, 14} {
		scenario.Store(mode)
		for i, endpoint := range []string{"/v1/responses", "/v1/chat/completions"} {
			body := `{"model":"gpt-5.4","input":"fixture","stream":true}`
			if i > 0 {
				body = `{"model":"gpt-5.4","messages":[{"role":"user","content":"fixture"}],"stream":true}`
			}
			idem := uuid.NewString()
			submit := func() *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				req := httptest.NewRequest("POST", endpoint, strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer "+secret)
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Idempotency-Key", idem)
				engine.ServeHTTP(w, req)
				return w
			}
			sentBefore := sends.Load()
			ledgerBefore := f.number(t, "SELECT count(*) FROM sources_team_ledger")
			res := submit()
			require.Equal(t, sentBefore+1, sends.Load())
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			before := sends.Load()
			var state, phase, ref string
			require.NoError(t, f.db.QueryRow("SELECT state,phase,upstream_ref FROM sources_team_holds ORDER BY created_at DESC LIMIT 1").Scan(&state, &phase, &ref))
			require.Equal(t, "fixture-reference", ref)
			if mode == 0 || mode == 2 || mode == 12 || mode == 13 || mode == 14 {
				require.Equal(t, "settled", state, "mode=%d path=%s", mode, endpoint)
				require.Equal(t, ledgerBefore+1, f.number(t, "SELECT count(*) FROM sources_team_ledger"))
				if mode == 14 {
					require.Equal(t, 7., f.number(t, "SELECT output_tokens FROM usage_logs ORDER BY id DESC LIMIT 1"))
				}
			} else {
				require.Equal(t, "held", state)
				require.Equal(t, "unknown", phase)
				require.Equal(t, ledgerBefore, f.number(t, "SELECT count(*) FROM sources_team_ledger"))
			}
			if mode == 0 {
				require.Equal(t, float64(i+1), f.number(t, "SELECT count(*) FROM usage_logs WHERE user_id=$1 AND actual_cost>0", f.wallet))
				require.Equal(t, 0.0, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
			}
			require.Equal(t, 10.0, f.number(t, "SELECT balance FROM users WHERE id=$1", f.member))
			require.Equal(t, http.StatusConflict, submit().Code)
			require.Equal(t, before, sends.Load())
		}
	}
	require.Equal(t, 2., f.number(t, "SELECT count(*) FROM usage_logs WHERE actual_cost=0"))
	require.Equal(t, 14., f.number(t, "SELECT count(*) FROM sources_team_holds WHERE state='held' AND reason='missing_usage'"))
	require.Zero(t, f.number(t, "SELECT count(*) FROM usage_logs WHERE actual_cost>0 AND output_tokens=0"))
	for mode, want := range map[int32]string{6: "unknown", 7: "settled", 8: "settled"} {
		scenario.Store(mode)
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"gpt-5.4","input":"fixture","stream":false}`))
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		var phase string
		require.NoError(t, f.db.QueryRow("SELECT phase FROM sources_team_holds ORDER BY created_at DESC LIMIT 1").Scan(&phase))
		require.Equal(t, want, phase)
	}
}
