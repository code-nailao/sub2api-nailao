//go:build integration

package sourcesdiagnostics

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Run the normal gateway parser against a scripted transport. No network,
// application database or billing worker is involved.
type resultAliasUpstream struct {
	service.HTTPUpstream
	reply      string
	sse        bool
	rejectOnce bool
	calls      int
}

func (u *resultAliasUpstream) Do(_ *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.calls++
	if u.rejectOnce {
		u.rejectOnce = false
		// Exercise the gateway's own pre-execution parameter repair, without
		// retrying a response whose outcome is unknown.
		return &http.Response{StatusCode: http.StatusBadRequest, Header: http.Header{
			"Content-Type": {"application/json"}, "X-Request-Id": {"earlier-trace"},
		}, Body: io.NopCloser(strings.NewReader(`{"id":"resp_rejected","error":{"code":"unsupported_parameter","message":"Unsupported parameter: 'truncation'.","param":"truncation"}}`))}, nil
	}
	contentType := "application/json"
	if u.sse {
		contentType = "text/event-stream"
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{
		"Content-Type": {contentType}, "X-Request-Id": {"trace-fixture"}, "X-Response-Id": {"resp_header_only"},
		"X-Message-Id": {"msg_header_only"}, "X-Private": {"private-header-value"},
	}, Body: io.NopCloser(strings.NewReader(u.reply))}, nil
}

func TestResponseAliasesGatewayToUsage(t *testing.T) {
	db := temporaryDB(t)
	h := &Handler{db: db, queries: make(chan struct{}, 1), queue: make(chan sample, 16)}
	// Use the existing focus lane in the disposable database. The complete
	// scenario matrix exceeds a normal sampler's short burst allowance.
	_, err := db.Exec(`UPDATE sources_timing_policy SET focus_account_id=1, focus_until=now()+interval '5 minutes' WHERE singleton`)
	require.NoError(t, err)
	_, err = h.loadPolicy(t.Context())
	require.NoError(t, err)
	defer timing.Register(h.enqueue)()
	upstream := &resultAliasUpstream{}
	gateway := service.NewOpenAIGatewayService(nil, nil, nil, nil, nil, nil, nil, &config.Config{}, nil, nil, nil, nil, nil, upstream, nil, nil, nil, nil, nil, nil, nil, nil)
	defer gateway.CloseOpenAIWSPool()
	const result = `{"id":"resp_CASE","object":"response","status":"completed","model":"fixture","output":[{"type":"message","role":"assistant","status":"completed","id":"msg_CASE","content":[{"type":"output_text","text":"private-output-value"}]}],"usage":{"input_tokens":3,"output_tokens":2}}`
	const created = `data: {"type":"response.created","response":{"id":"resp_CASE","status":"in_progress"}}` + "\n\n"
	const terminal = `event: response.completed` + "\n" + `data: {"type":"response.completed","id":"resp_envelope_only","response":` + result + "}\n\n"
	const joined = `data: {"type":"response.created","response":{"id":"resp_CASE"}}{"type":"response.completed","response":` + result + "}\n"
	for _, tc := range []struct {
		name, body                 string
		stream, passthrough, retry bool
		response, message          bool
	}{
		{name: "json", body: result, response: true, message: true},
		{name: "passthrough", body: result, passthrough: true, response: true, message: true},
		{name: "stream", body: created + terminal, stream: true, response: true, message: true},
		{name: "stream_pass", body: created + terminal, stream: true, passthrough: true, response: true, message: true},
		{name: "buffered", body: created + terminal, response: true, message: true},
		{name: "retry", body: created + terminal, stream: true, retry: true, response: true, message: true},
		{name: "conflict", body: strings.Replace(created, "resp_CASE", "resp_disagrees", 1) + terminal, stream: true},
		{name: "ambiguous", body: strings.Replace(result, `"output":[`, `"output":[{"type":"message","role":"assistant","status":"completed","id":"msg_extra"},`, 1), response: true},
		{name: "partial", body: strings.Replace(result, `"status":"completed"`, `"status":"incomplete"`, 1)},
		{name: "open_frame", body: created + strings.TrimSuffix(terminal, "\n"), stream: true},
		{name: "open_pass", body: created + strings.TrimSuffix(terminal, "\n"), stream: true, passthrough: true},
		{name: "open_buffered", body: created + strings.TrimSuffix(terminal, "\n")},
		{name: "repaired", body: joined, stream: true},
		{name: "repaired_pass", body: joined, stream: true, passthrough: true},
		{name: "duplicate", body: strings.Replace(result, `"id":"resp_CASE"`, `"id":"resp_CASE","id":"resp_other"`, 1)},
		{name: "message_conflict", body: created + `data: {"type":"response.output_item.done","item":{"type":"message","id":"msg_extra","role":"assistant"}}` + "\n\n" + terminal, stream: true, response: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.WithValue(t.Context(), ctxkey.ClientRequestID, "fixture-"+tc.name)
			ctx, r := timing.Start(ctx)
			require.NotNil(t, r)
			payload := []byte(fmt.Sprintf(`{"model":"fixture","stream":%t,"input":[{"type":"message","role":"assistant","id":"msg_client_only","content":"private-input-value"},{"type":"message","role":"user","content":"fixture"}],"metadata":{"response_id":"resp_client_only"}}`, tc.stream))
			wantCalls := 1
			if tc.retry {
				upstream.rejectOnce = true
				wantCalls = 2
				payload = bytes.Replace(payload, []byte(`"model":`), []byte(`"truncation":"auto","model":`), 1)
			}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", bytes.NewReader(payload))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Request.Header.Set("X-Response-Id", "resp_client_header")
			service.SetOpenAIHTTPResponseOwner(c, 1, 1)
			account := &service.Account{ID: 1, Name: "fixture", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
				Concurrency: 1, Status: service.StatusActive, Schedulable: true,
				Credentials: map[string]any{"api_key": "fixture"}, Extra: map[string]any{"openai_passthrough": tc.passthrough}}
			r.BeginForward(account.ID, time.Now(), nil)
			upstream.sse = strings.HasPrefix(tc.body, "data:")
			upstream.reply = strings.ReplaceAll(tc.body, "CASE", tc.name)
			before := upstream.calls
			forward, err := gateway.Forward(ctx, c, account, payload)
			require.Equal(t, before+wantCalls, upstream.calls)
			if tc.response {
				require.NoError(t, err)
				require.NotNil(t, forward)
				require.Equal(t, 3, forward.Usage.InputTokens)
				require.Equal(t, 2, forward.Usage.OutputTokens)
			}
			service.ObserveResponsesForward(ctx, r, forward, err)
			r.Finish(ctx, timing.Final{UserID: 1, APIKeyID: 1, AccountID: 1, StatusCode: c.Writer.Status(), Stream: tc.stream})
			require.Len(t, h.queue, 1)
			saved := <-h.queue
			billingID := "client:fixture-" + tc.name
			if tc.response {
				require.Equal(t, billingID, saved.UsageRequestID)
			}
			var row int64
			require.NoError(t, db.QueryRow(`INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,model)
 VALUES (1,1,1,$1,'fixture') RETURNING id`, billingID).Scan(&row))
			require.NoError(t, h.insert(ctx, []sample{saved}))
			var stored string
			require.NoError(t, db.QueryRow("SELECT attempts::text FROM sources_timing_samples WHERE client_request_id=$1", "fixture-"+tc.name).Scan(&stored))
			for _, blocked := range []string{"private-", "msg_client_only", "resp_client_only", "resp_client_header", "resp_envelope_only", "msg_header_only", "resp_header_only", "msg_extra", "resp_disagrees", "resp_rejected"} {
				require.NotContains(t, stored, blocked)
			}
			var attempts []timing.Attempt
			require.NoError(t, json.Unmarshal([]byte(stored), &attempts))
			require.Len(t, attempts, saved.AttemptCount)
			if tc.retry {
				require.Len(t, attempts, 2)
				require.Empty(t, attempts[0].ResponseID)
				require.Empty(t, attempts[0].MessageID)
				require.Equal(t, "earlier-trace", attempts[0].UpstreamRequestID)
				got, err := h.ResolveUsageLogID(ctx, usagestats.UsageLogFilters{RequestLookup: "earlier-trace"})
				require.NoError(t, err)
				require.Equal(t, usagestats.RequestAliases{row: "attempt"}, got)
			}
			for _, expected := range []struct {
				id, kind string
				present  bool
			}{
				{"resp_" + tc.name, "response", tc.response}, {"msg_" + tc.name, "message", tc.message},
			} {
				for _, f := range []usagestats.UsageLogFilters{{RequestLookup: expected.id}, {PersonalRequestID: expected.id, UserID: 1}, {PersonalRequestID: expected.id, UserID: 2}} {
					matches, err := h.ResolveUsageLogID(ctx, f)
					require.NoError(t, err)
					if expected.present && f.UserID != 2 {
						require.Equal(t, usagestats.RequestAliases{row: expected.kind}, matches)
					} else {
						require.Empty(t, matches)
					}
				}
				if !expected.present {
					require.NotContains(t, stored, expected.id)
				}
			}
		})
	}
}
