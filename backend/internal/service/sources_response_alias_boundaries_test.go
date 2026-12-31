//go:build unit

package service

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSourcesDiagnosticAliasGatewayBoundaries(t *testing.T) {
	const data = `data: {"type":"response.completed","response":{"id":"resp_boundary","object":"response","status":"completed","model":"fixture","output":[{"type":"message","id":"msg_boundary","role":"assistant","status":"completed","content":[{"type":"output_text","text":"fixture"}]}],"usage":{"input_tokens":3,"output_tokens":2}}}`
	const name = "event: response.completed\n"
	const valid = name + data + "\n\n"
	const before = "event: response.created\n" + `data: {"type":"response.created","response":{"id":"resp_boundary","status":"in_progress"}}` + "\n\n"
	for _, pass := range []bool{false, true} {
		path := "native"
		if pass {
			path = "passthrough"
		}
		for _, tc := range []struct {
			name, body           string
			stream, tool, accept bool
		}{
			{name: "valid_stream", body: valid, stream: true, accept: true},
			{name: "missing_terminal_data_stream", body: "event: response.completed\n\n" + valid, stream: true},
			{name: "missing_terminal_data_buffered", body: "event: response.completed\n\n" + valid},
			{name: "valid_buffered", body: valid, accept: true},
			{name: "separate_crlf_stream", body: strings.ReplaceAll(before+valid, "\n", "\r\n"), stream: true, accept: true},
			{name: "separate_crlf_buffered", body: strings.ReplaceAll(before+valid, "\n", "\r\n"), accept: true},
			{name: "tool_buffered_open", body: strings.TrimSuffix(valid, "\n"), tool: true},
			{name: "tool_buffered_eof", body: strings.TrimSuffix(valid, "\n\n"), tool: true},
			{name: "duplicate_stream", body: "event: response.failed\n" + valid, stream: true},
			{name: "duplicate_buffered", body: "event: response.failed\n" + valid},
			{name: "same_name_stream", body: name + ": comment\n" + valid, stream: true},
			{name: "same_name_buffered", body: name + ": comment\n" + valid},
			{name: "empty_name_stream", body: "event:\n" + valid, stream: true},
			{name: "empty_name_buffered", body: "event:\n" + valid},
			{name: "late_name_stream", body: data + "\nevent: response.failed\n\n", stream: true},
			{name: "late_name_buffered", body: data + "\nevent: response.failed\n\n"},
			{name: "bare_cr_stream", body: name + data + "\n\r", stream: true},
			{name: "bare_cr_buffered", body: name + data + "\n\r"},
		} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				var snapshot timing.Snapshot
				defer timing.Register(func(s timing.Snapshot) { snapshot = s })()
				ctx, r := timing.Start(context.WithValue(t.Context(), ctxkey.ClientRequestID, "fixture"))
				response := openAIResetRetryStreamResponse("trace-fixture", io.NopCloser(strings.NewReader(tc.body)))
				upstream := &openAIResetRetryUpstream{responses: []*http.Response{response}}
				c, w, _, svc := newOpenAIResetRetryForward(t, upstream, ctx)
				account := &Account{ID: 3, Name: "fixture", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1, Status: StatusActive, Schedulable: true,
					Credentials: map[string]any{"api_key": strings.Repeat("q8", 12)}, Extra: map[string]any{"openai_passthrough": pass}}
				tools := ""
				if tc.tool {
					tools = `,"tools":[{"type":"custom","name":"fixture_tool"}]`
					if !pass {
						account.Platform = PlatformDeepseek
						account.Credentials["api_protocol"] = APIProtocolResponses
					}
				}
				payload := []byte(fmt.Sprintf(`{"model":"fixture","input":"fixture","stream":%t%s}`, tc.stream, tools))
				c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", bytes.NewReader(payload))
				c.Request.Header.Set("Content-Type", "application/json")
				SetOpenAIHTTPResponseOwner(c, 1, 2)
				r.BeginForward(account.ID, time.Now(), nil)
				result, err := svc.Forward(ctx, c, account, payload)
				require.NoError(t, err)
				require.Len(t, upstream.requests, 1)
				if tc.tool {
					require.Equal(t, "function", gjson.GetBytes(upstream.bodies[0], "tools.0.type").Str)
					_, ok := openAIResponsesClientToolMapping(c)
					require.True(t, ok)
				}
				require.NotNil(t, result)
				require.Equal(t, "resp_boundary", result.ResponseID)
				require.Equal(t, http.StatusOK, w.Code)
				require.Contains(t, w.Body.String(), "resp_boundary")
				require.Equal(t, 3, result.Usage.InputTokens)
				require.Equal(t, 2, result.Usage.OutputTokens)
				ObserveResponsesForward(ctx, r, result, err)
				r.Finish(ctx, timing.Final{UserID: 1, APIKeyID: 2, AccountID: 3, StatusCode: w.Code, Stream: tc.stream})
				require.Len(t, snapshot.Attempts, 1)
				require.Equal(t, "client:fixture", snapshot.UsageRequestID)
				a := snapshot.Attempts[0]
				if tc.accept {
					require.Equal(t, timing.ResultIDDigest("resp_boundary"), a.ResponseIDDigest)
					require.Equal(t, timing.ResultIDDigest("msg_boundary"), a.MessageIDDigest)
				} else {
					require.Empty(t, a.ResponseIDDigest)
					require.Empty(t, a.MessageIDDigest)
				}
			})
		}
	}
}

// Buffered conversion delivers the first completed response object while
// its timing walk continues. A later frame with the same response ID must
// never certify an assistant message that was not delivered.
func TestSourcesUsageMessageBufferedTerminals(t *testing.T) {
	terminal := func(status, id string) string {
		return "event: response.completed\n" + fmt.Sprintf(`data: {"type":"response.completed","response":{"id":"resp_shared","object":"response","status":%q,"model":"fixture","output":[{"type":"message","role":"assistant","id":%q,"content":[{"type":"output_text","text":"fixture"}]}],"usage":{"input_tokens":3,"output_tokens":2}}}`, status, id) + "\n\n"
	}
	first := terminal("completed", "msg_first")
	second := terminal("completed", "msg_second")
	for _, pass := range []bool{false, true} {
		for _, tc := range []struct {
			name, body           string
			firstDelivered, team bool
		}{
			{"failed", terminal("failed", "msg_first") + second, true, false},
			{"incomplete", terminal("incomplete", "msg_first") + second, true, false},
			{"cancelled", terminal("cancelled", "msg_first") + second, true, false},
			{"canceled", terminal("canceled", "msg_first") + second, true, false},
			{"in_progress", terminal("in_progress", "msg_first") + second, true, false},
			{"error", strings.Replace(first, `"object":`, `"error":{"type":"fixture"},"object":`, 1) + second, true, false},
			{"envelope_error", strings.Replace(first, `"response":`, `"error":"fixture","response":`, 1) + second, true, false},
			{"duplicate", first + second, true, false},
			{"invalid_json", "event: response.completed\ndata: {\n\n" + second, false, false},
			{"empty_terminal", "event: response.completed\ndata:\n\n" + second, false, false},
			{"invalid_done", "event: response.completed\ndata: [DONE]\n\n" + second, false, false},
			{"missing_data", second + "event: response.completed\n\n", false, false},
			{"oversize", strings.Replace(first, `"model":`, `"padding":"`+strings.Repeat("x", maxTimingFrameBytes)+`","model":`, 1) + second, true, false},
			{"team", first, true, true},
		} {
			t.Run(fmt.Sprintf("pass-%t/%s", pass, tc.name), func(t *testing.T) {
				var snap timing.Snapshot
				defer timing.Register(func(s timing.Snapshot) { snap = s })()
				ctx, r := timing.Start(context.WithValue(t.Context(), ctxkey.ClientRequestID, "fixture"))
				upstream := &openAIResetRetryUpstream{responses: []*http.Response{openAIResetRetryStreamResponse("fixture", io.NopCloser(strings.NewReader(tc.body)))}}
				c, w, _, svc := newOpenAIResetRetryForward(t, upstream, ctx)
				account := &Account{ID: 3, Name: "fixture", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1, Status: StatusActive, Schedulable: true,
					Credentials: map[string]any{"api_key": strings.Repeat("N5", 15)}, Extra: map[string]any{"openai_passthrough": pass}}
				key := &APIKey{ID: 2, UserID: 1, User: &User{ID: 1}, Key: strings.Repeat("Z6", 16)}
				if tc.team {
					key.team = &teamRequest{}
					key.User.Role = "team_wallet"
				}
				c.Set("api_key", key)
				payload := []byte(`{"model":"fixture","input":"fixture","stream":false}`)
				c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", bytes.NewReader(payload))
				c.Request.Header.Set("Content-Type", "application/json")
				SetOpenAIHTTPResponseOwner(c, 1, 2)
				r.BeginForward(account.ID, time.Now(), nil)
				forward, err := svc.Forward(ctx, c, account, payload)
				require.NoError(t, err)
				require.Len(t, upstream.requests, 1)
				require.Equal(t, 200, w.Code)
				require.Equal(t, "resp_shared", forward.ResponseID)
				require.Equal(t, 2, forward.Usage.OutputTokens)
				if tc.firstDelivered {
					require.Equal(t, "msg_first", gjson.Get(w.Body.String(), "output.0.id").Str)
				}
				ObserveResponsesForward(ctx, r, forward, err)
				end := timing.Final{UserID: 1, APIKeyID: 2, AccountID: 3, StatusCode: w.Code}
				proof := r.UsageMessage(ctx, end)
				r.Finish(ctx, end)
				require.Nil(t, proof)
				require.Len(t, snap.Attempts, 1)
				require.Empty(t, snap.Attempts[0].ResponseIDDigest)
				require.Empty(t, snap.Attempts[0].MessageIDDigest)
			})
		}
	}
}
