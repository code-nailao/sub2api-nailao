//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type timingKeys struct{ *wsGroupPricingAPIKeyRepoStub }

func (*timingKeys) UpdateLastUsed(context.Context, int64, time.Time) error { return nil }

type timingUpstream struct {
	*openAIPassthroughKeepaliveUpstream
}

func (u timingUpstream) Do(req *http.Request, proxy string, accountID int64, limit int) (*http.Response, error) {
	if trace := httptrace.ContextClientTrace(req.Context()); trace != nil {
		trace.GetConn("")
		trace.GotConn(httptrace.GotConnInfo{Reused: true})
		trace.GotFirstResponseByte()
	}
	return u.openAIPassthroughKeepaliveUpstream.Do(req, proxy, accountID, limit)
}

type delayedTimingBody struct {
	io.Reader
	delayed bool
}

func (b *delayedTimingBody) Read(p []byte) (int, error) {
	if !b.delayed {
		b.delayed = true
		time.Sleep(8 * time.Millisecond)
	}
	return b.Reader.Read(p)
}

// Exercise the real middleware order. RejectConflictingRequestFields consumes
// the network body. Responses itself only sees the cached PrereadBody.
func TestSourcesResponsesTimingGateway(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, pass := range []bool{false, true} {
		name := "native"
		if pass {
			name = "passthrough"
		}
		t.Run(name, func(t *testing.T) {
			var snapshots []timing.Snapshot
			defer timing.Register(func(s timing.Snapshot) { snapshots = append(snapshots, s) })()
			upstream := timingUpstream{&openAIPassthroughKeepaliveUpstream{responses: []*http.Response{
				{StatusCode: 529, Header: http.Header{"X-Request-Id": {"attempt-a"}}, Body: io.NopCloser(strings.NewReader("synthetic-error"))},
				{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}, "X-Request-Id": {"attempt-b"}, "Set-Cookie": {"synthetic-private-header"}}, Body: io.NopCloser(strings.NewReader(openAIPassthroughKeepaliveSuccessSSE))},
			}}}
			var h *OpenAIGatewayHandler
			if pass {
				h = newOpenAIPassthroughKeepaliveHandler(t, upstream)
			} else {
				h = newOpenAIResponsesFailoverTestHandler(t, upstream)
			}
			repo := &timingKeys{newWSGroupPricingAPIKeyRepoStub(1)}
			repo.apiKey.User.Concurrency = 0
			cfg := &config.Config{RunMode: config.RunModeSimple}
			keys := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)
			router := gin.New()
			router.Use(middleware.RequestLogger(), middleware.RequestBodyLimit(4096), middleware.ClientRequestID(), OpsErrorLoggerMiddleware(nil), InboundEndpointMiddleware(),
				gin.HandlerFunc(middleware.NewAPIKeyAuthMiddleware(keys, nil, cfg)), middleware.GroupModelAllowlist(), middleware.RejectConflictingRequestFields())
			router.POST(EndpointResponses, h.Responses)
			body := &delayedTimingBody{Reader: strings.NewReader(`{"model":"gpt-5.1","input":"synthetic-private-input","stream":true}`)}
			req := httptest.NewRequest(http.MethodPost, EndpointResponses, body)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Request-ID", "request-local")
			req.Header.Set("X-API-Key", repo.apiKey.Key)
			resp := httptest.NewRecorder()
			router.ServeHTTP(resp, req)
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			require.Contains(t, resp.Body.String(), "response.completed")
			require.Len(t, snapshots, 1)
			s := snapshots[0]
			require.Equal(t, timing.Completed, s.Outcome)
			require.Equal(t, "request-local", s.RequestID)
			require.NotEmpty(t, s.ClientRequestID)
			require.Equal(t, "client:"+s.ClientRequestID, s.UsageRequestID)
			require.Equal(t, "attempt-b", s.UpstreamRequestID)
			require.Equal(t, repo.apiKey.ID, s.APIKeyID)
			require.Equal(t, repo.apiKey.User.ID, s.UserID)
			require.True(t, s.Stream)
			require.Equal(t, http.StatusOK, s.StatusCode)
			require.Equal(t, new(false), s.ZeroOutput)
			require.Equal(t, 2, s.AttemptCount)
			require.Len(t, s.Attempts, 2)
			require.Equal(t, []int64{s.Attempts[0].AccountID, s.Attempts[1].AccountID}, upstream.callIDs())
			require.Equal(t, "attempt-a", s.Attempts[0].UpstreamRequestID)
			require.Equal(t, 529, s.Attempts[0].StatusCode)
			require.Equal(t, timing.Failed, s.Attempts[0].Outcome)
			a, b := s.Attempts[0], s.Attempts[1]
			require.Nil(t, a.SemanticMs)
			require.Nil(t, a.FirstVisibleMs)
			require.Equal(t, s.AccountID, b.AccountID)
			require.Equal(t, b.SemanticMs, s.SemanticMs)
			require.GreaterOrEqual(t, *b.ForwardStartMs, *a.FirstByteAtMs)
			for _, attempt := range s.Attempts {
				require.Equal(t, attempt.ForwardStartMs, attempt.StartMs)
				require.GreaterOrEqual(t, *attempt.DispatchMs, *attempt.StartMs)
				require.GreaterOrEqual(t, *attempt.ConnectStartMs, *attempt.DispatchMs)
				require.GreaterOrEqual(t, *attempt.FirstByteAtMs, *attempt.ConnectStartMs)
			}
			require.NotNil(t, s.ReadBodyMs)
			require.GreaterOrEqual(t, *s.ReadBodyMs, int64(8))
			for label, ms := range map[string]*int64{"auth": s.AuthMs, "routing": s.RoutingMs, "connect": s.ConnectMs, "first_byte": s.FirstByteMs, "upstream": s.UpstreamMs, "first_token": s.FirstTokenMs, "semantic": s.SemanticMs, "visible": s.FirstVisibleMs, "forward": s.ForwardMs, "response": s.ResponseMs, "total": s.TotalMs} {
				require.NotNil(t, ms, label)
				require.GreaterOrEqual(t, *ms, int64(0), label)
			}
			encoded, err := json.Marshal(s)
			require.NoError(t, err)
			for _, private := range []string{repo.apiKey.Key, "synthetic-private-header", "synthetic-private-input", "synthetic-error", "resp_passthrough_ok"} {
				require.NotContains(t, string(encoded), private)
			}
		})
	}
}

func TestSourcesResponsesTimingAdmission(t *testing.T) {
	var snapshots []timing.Snapshot
	defer timing.Register(func(s timing.Snapshot) { snapshots = append(snapshots, s) })()
	repo := &timingKeys{newWSGroupPricingAPIKeyRepoStub(1)}
	cfg := &config.Config{RunMode: config.RunModeSimple}
	keys := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)
	router := gin.New()
	router.Use(middleware.ClientRequestID(), InboundEndpointMiddleware(), gin.HandlerFunc(middleware.NewAPIKeyAuthMiddleware(keys, nil, cfg)), middleware.RejectConflictingRequestFields())
	for _, path := range []string{"/responses", "/backend-api/codex/responses", "/v1/responses/compact", EndpointResponsesInputTokens, EndpointChatCompletions} {
		router.POST(path, func(c *gin.Context) { t.Error("conflicting request reached handler") })
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"a","model":"b"}`))
		req.Header.Set("X-API-Key", repo.apiKey.Key)
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		require.Equal(t, http.StatusBadRequest, resp.Code)
	}
	require.Len(t, snapshots, 3)
	for _, s := range snapshots {
		require.NotNil(t, s.AuthMs)
		require.NotNil(t, s.ReadBodyMs)
		require.Nil(t, s.RoutingMs)
		require.Zero(t, s.AttemptCount)
		require.Nil(t, s.SemanticMs)
		require.Nil(t, s.ZeroOutput)
		require.Equal(t, timing.Failed, s.Outcome)
	}
}

// The sink deliberately keeps no samples. Use the normal auth middleware,
// failover selection and usage task instead of constructing a usage row.
func TestSourcesUsageMessageGateway(t *testing.T) {
	gin.SetMode(gin.TestMode)
	opaque := strings.Repeat("a9Q", 10)
	for _, tc := range []struct {
		name, id               string
		pass, registered, want bool
	}{
		{"native", "msg_final", false, true, true},
		{"passthrough", "msg_final", true, true, true},
		{"client credential echo", "msg_pre_" + opaque + "_post", false, true, false},
		{"account credential echo", "msg_test-token", true, true, false},
		{"collector detached", "msg_final", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.registered {
				defer timing.Register(func(timing.Snapshot) {})()
			}
			data := strings.Replace(openAIPassthroughKeepaliveSuccessSSE, `"role":"assistant"`, `"role":"assistant","id":"`+tc.id+`"`, 1)
			upstream := &openAIPassthroughKeepaliveUpstream{responses: []*http.Response{
				{StatusCode: 529, Header: http.Header{"X-Request-Id": {"attempt-a"}}, Body: io.NopCloser(strings.NewReader("synthetic-error"))},
				{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}, "X-Request-Id": {"attempt-b"}}, Body: io.NopCloser(strings.NewReader(data))},
			}}
			h, logs := newOpenAIKeepaliveTestHandler(t, upstream, tc.pass)
			repo := &timingKeys{newWSGroupPricingAPIKeyRepoStub(1)}
			repo.apiKey.User.Concurrency = 0
			repo.apiKey.Key = opaque
			cfg := &config.Config{RunMode: config.RunModeSimple}
			keys := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)
			router := gin.New()
			router.Use(middleware.ClientRequestID(), InboundEndpointMiddleware(), gin.HandlerFunc(middleware.NewAPIKeyAuthMiddleware(keys, nil, cfg)), middleware.RejectConflictingRequestFields())
			router.POST(EndpointResponses, h.Responses)
			req := httptest.NewRequest(http.MethodPost, EndpointResponses, strings.NewReader(`{"model":"gpt-5.1","input":"fixture","stream":true}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-API-Key", repo.apiKey.Key)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			rows := logs.snapshot()
			require.Len(t, rows, 1)
			calls := upstream.callIDs()
			require.Len(t, calls, 2)
			require.NotEqual(t, calls[0], calls[1])
			row := rows[0]
			require.Equal(t, calls[1], row.AccountID)
			require.Equal(t, repo.apiKey.ID, row.APIKeyID)
			require.Equal(t, "client:"+rec.Header().Get("X-Client-Request-ID"), row.RequestID)
			require.Equal(t, 1, row.OutputTokens)
			if tc.want {
				require.Equal(t, new(timing.MessageIDDigest(tc.id)), row.MessageIDDigest())
			} else {
				require.Nil(t, row.MessageIDDigest())
			}
			raw, err := json.Marshal(row)
			require.NoError(t, err)
			require.NotContains(t, string(raw), tc.id)
			require.NotContains(t, string(raw), "m1$")
		})
	}
}
