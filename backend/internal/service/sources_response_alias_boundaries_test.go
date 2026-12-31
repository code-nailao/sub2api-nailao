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
