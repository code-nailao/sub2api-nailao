//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const (
	toolLimitDiagnostic   = `"error":{"type":"invalid_request_error","message":"Unsupported parameter: max_tool_calls","param":"max_tool_calls"}`
	toolLimitRejectedJSON = `{` + toolLimitDiagnostic + `}`
	toolLimitCompleted    = `{"id":"resp_test","status":"completed","output":[],"usage":{"input_tokens":2,"output_tokens":1}}`
)

func toolLimitResponse(stream bool) *http.Response {
	if !stream {
		return newOpenAIRejectedFieldTestResponse(200, toolLimitCompleted)
	}
	r := newOpenAIRejectedFieldTestResponse(200, "data: "+`{"type":"response.completed","response":`+toolLimitCompleted+`}`+"\n\n")
	r.Header.Set("Content-Type", "text/event-stream")
	return r
}

func requireToolLimitStopped(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	var failure *UpstreamFailoverError
	if errors.As(err, &failure) {
		require.Equal(t, NextAccountStop, failure.NextAccountAction)
		require.False(t, failure.RetryableOnSameAccount)
	}
}

// Exercise the real outbound loop. A second successful response is queued
// deliberately so an unintended re-submission cannot pass as a harmless error.
func TestSourcesToolLimitNoReplay(t *testing.T) {
	for _, pass := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			for _, tc := range []struct {
				name     string
				status   int
				response string
			}{
				{"metered", 400, `{` + toolLimitDiagnostic + `,"usage":{"input_tokens":7,"output_tokens":3,"total_tokens":10}}`},
				{"search_finished", 400, `{"type":"response.failed","error":{"message":"Unsupported parameter: max_tool_calls"},"response":{"id":"resp_test","status":"failed","output":[{"type":"web_search_call","status":"completed"}],"usage":{"input_tokens":7,"output_tokens":3}}}`},
				{"nested", 400, `{"error":{"message":"Unsupported parameter: 'max_tool_calls.foo'."}}`},
				{"conflict", 400, `{"error":{"message":"Unsupported parameter: max_tool_calls","param":"tools[0].max_tool_calls"}}`},
				{"timeout", 408, toolLimitRejectedJSON},
				{"gateway_timeout", 504, toolLimitRejectedJSON},
				{"output_no_usage", 400, `{` + toolLimitDiagnostic + `,"output":[{"type":"web_search_call","status":"completed"}]}`},
				{"other_repair", 400, `{"error":{"message":"Unsupported parameter: truncation"},"usage":{"input_tokens":7}}`},
				{"encrypted_recovery", 400, `{"error":{"message":"Unsupported parameter: max_tool_calls","code":"invalid_encrypted_content"},"usage":{"output_tokens":3}}`},
				{"account_switch", 400, `{"error":{"message":"Unsupported parameter: max_tool_calls","code":"server_is_overloaded"},"response":{"id":"resp_test"}}`},
				{"mixed_detail", 400, `{"detail":"Unsupported parameter: max_tool_calls","cost":1}`},
				{"duplicate", 400, `{` + toolLimitDiagnostic + `,"error":{"message":"other"}}`},
				{"duplicate_param", 400, `{"error":{"code":"unknown_parameter","param":"max_tool_calls","p\u0061ram":"other"}}`},
				{"index", 400, `{"error":{"message":"Unknown parameter: max_tool_calls[0]"}}`},
				{"hyphen", 400, `{"error":{"message":"Unsupported parameter: max_tool_calls-extra"}}`},
				{"conflicting_message", 400, `{"error":{"code":"unsupported_parameter","param":"max_tool_calls","message":"tool already executed"}}`},
				{"mixed_message", 400, `{"detail":"Unsupported parameter: max_tool_calls. Tool already completed."}`},
				{"conflicting_code", 400, `{"error":{"code":"model_not_found","message":"Unsupported parameter: max_tool_calls"}}`},
				{"retry_veto", 400, toolLimitRejectedJSON},
				{"bad_length", 400, toolLimitRejectedJSON},
				{"malformed", 400, toolLimitRejectedJSON + " trailing"},
				{"nonmatching_case", 400, `{"error":{"message":"Unsupported parameter: MAX_TOOL_CALLS"}}`},
				{"ambiguous_detail", 400, `{"detail":"Unsupported parameter: max_tool_calls","detail":"Unknown parameter: truncation"}`},
				{"sse", 400, toolLimitRejectedJSON},
			} {
				t.Run(fmt.Sprintf("pass=%t/stream=%t/%s", pass, stream, tc.name), func(t *testing.T) {
					body := []byte(fmt.Sprintf(`{"model":"gpt-5.5","stream":%t,"max_tool_calls":1,"truncation":"auto","tools":[{"type":"web_search"}],"input":"keep"}`, stream))
					if tc.name == "encrypted_recovery" {
						body = []byte(fmt.Sprintf(`{"model":"gpt-5.5","stream":%t,"max_tool_calls":1,"input":[{"type":"reasoning","encrypted_content":"fixture"},{"role":"user","content":"keep"}]}`, stream))
					}
					first := newOpenAIRejectedFieldTestResponse(tc.status, tc.response)
					switch tc.name {
					case "retry_veto":
						first.Header.Set("X-Should-Retry", "false")
					case "bad_length":
						first.ContentLength = int64(len(tc.response) + 3)
					case "sse":
						first.Header.Set("Content-Type", "text/event-stream")
					}
					up := &httpUpstreamRecorder{responses: []*http.Response{first, toolLimitResponse(stream)}}
					a := newOpenAIRejectedFieldTestAccount()
					a.Extra["openai_passthrough"] = pass
					c := newOpenAIRejectedFieldTestContext(body)
					result, err := newOpenAIRejectedFieldTestService(up).Forward(t.Context(), c, a, body)
					require.Len(t, up.bodies, 1)
					require.EqualValues(t, 1, gjson.GetBytes(up.lastBody, "max_tool_calls").Int())
					requireToolLimitStopped(t, err)
					if tc.status == 400 {
						require.Nil(t, result)
						require.Equal(t, "false", c.Writer.Header().Get("X-Should-Retry"))
					}
				})
			}
		}
	}
}

func TestSourcesToolLimitExplicitRejection(t *testing.T) {
	for _, pass := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			for _, rejection := range []string{toolLimitRejectedJSON, `{"detail":"Unknown parameter: 'max_tool_calls'."}`, `{"error":{"param":"max_tool_calls","code":"unsupported_parameter"}}`} {
				body := []byte(fmt.Sprintf(`{"model":"gpt-5.5","stream":%t,"max_tool_calls":1,"tools":[{"type":"web_search"}],"input":"keep"}`, stream))
				up := &httpUpstreamRecorder{responses: []*http.Response{newOpenAIRejectedFieldTestResponse(400, rejection), toolLimitResponse(stream)}}
				a := newOpenAIRejectedFieldTestAccount()
				a.Extra["openai_passthrough"] = pass
				result, err := newOpenAIRejectedFieldTestService(up).Forward(t.Context(), newOpenAIRejectedFieldTestContext(body), a, body)
				require.NoError(t, err)
				require.Len(t, up.bodies, 2)
				require.True(t, gjson.GetBytes(up.bodies[0], "max_tool_calls").Exists())
				require.False(t, gjson.GetBytes(up.lastBody, "max_tool_calls").Exists())
				require.Equal(t, "web_search", gjson.GetBytes(up.lastBody, "tools.0.type").Str)
				require.Equal(t, 2, result.Usage.InputTokens)
				require.Equal(t, 1, result.Usage.OutputTokens)
			}
		}
	}
}

func TestSourcesToolLimitRetryBound(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","input":"keep","max_tool_calls":1,"truncation":"auto"}`)
	for _, pass := range []bool{false, true} {
		for _, second := range []string{toolLimitRejectedJSON, `{"error":{"message":"Unsupported parameter: truncation"},"usage":{"input_tokens":2}}`} {
			up := &httpUpstreamRecorder{responses: []*http.Response{newOpenAIRejectedFieldTestResponse(400, toolLimitRejectedJSON), newOpenAIRejectedFieldTestResponse(400, second), toolLimitResponse(false)}}
			a := newOpenAIRejectedFieldTestAccount()
			a.Extra["openai_passthrough"] = pass
			_, err := newOpenAIRejectedFieldTestService(up).Forward(t.Context(), newOpenAIRejectedFieldTestContext(body), a, body)
			requireToolLimitStopped(t, err)
			require.Len(t, up.bodies, 2)
			require.False(t, gjson.GetBytes(up.lastBody, "max_tool_calls").Exists())
		}
		c := newOpenAIRejectedFieldTestContext(body)
		for i := 0; i < maxOpenAIResponsesRejectedFieldRetries; i++ {
			require.True(t, openAIResponsesRejectedFieldRetryStateForRequest(c, body).Allow([]byte(`{"input":"keep"}`)))
		}
		up := &httpUpstreamRecorder{responses: []*http.Response{newOpenAIRejectedFieldTestResponse(400, toolLimitRejectedJSON), toolLimitResponse(false)}}
		a := newOpenAIRejectedFieldTestAccount()
		a.Extra["openai_passthrough"] = pass
		a.Credentials["pool_mode"] = true
		a.Credentials["pool_mode_retry_status_codes"] = []any{400}
		_, err := newOpenAIRejectedFieldTestService(up).Forward(t.Context(), c, a, body)
		requireToolLimitStopped(t, err)
		require.Len(t, up.bodies, 1)
		require.Equal(t, "false", c.Writer.Header().Get("X-Should-Retry"))
	}
}

func TestSourcesToolLimitHTTPBridge(t *testing.T) {
	body := []byte(`{"type":"response.create","model":"gpt-5.5","input":"keep","max_tool_calls":1}`)
	for _, tc := range []struct {
		name, response string
		attempts       int
	}{
		{"clean", toolLimitRejectedJSON, 2},
		{"metered", `{` + toolLimitDiagnostic + `,"usage":{"total_tokens":2}}`, 1},
		{"mixed", `{"error":{"code":"server_is_overloaded","message":"Unsupported parameter: max_tool_calls"}}`, 1},
		{"truncated", toolLimitRejectedJSON, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := newOpenAIRejectedFieldTestResponse(400, tc.response)
			if tc.name == "truncated" {
				first.ContentLength = int64(len(tc.response) + 1)
			}
			up := &httpUpstreamRecorder{responses: []*http.Response{first, toolLimitResponse(true)}}
			c := newOpenAIRejectedFieldTestContext(body)
			var writes []string
			_, err := newOpenAIRejectedFieldTestService(up).proxyOpenAIWSHTTPBridgeTurn(t.Context(), c, newOpenAIRejectedFieldTestAccount(), "test", body, len(body), "gpt-5.5", "", "", "", "", 1, nil, func(p []byte) error {
				writes = append(writes, gjson.GetBytes(p, "type").Str)
				return nil
			})
			require.Len(t, up.bodies, tc.attempts)
			if tc.attempts == 1 {
				requireToolLimitStopped(t, err)
				require.Equal(t, []string{"error"}, writes)
			} else {
				require.NoError(t, err)
				require.Equal(t, []string{"response.completed"}, writes)
				require.False(t, gjson.GetBytes(up.lastBody, "max_tool_calls").Exists())
			}
		})
	}
}

func TestSourcesToolLimitConvertedProtocols(t *testing.T) {
	for _, route := range []string{"/v1/messages", "/v1/chat/completions"} {
		for _, stream := range []bool{false, true} {
			body := []byte(fmt.Sprintf(`{"model":"gpt-5.5","max_tokens":16,"max_tool_calls":1,"stream":%t,"messages":[{"role":"user","content":"test"}]}`, stream))
			c := newOpenAIRejectedFieldTestContext(body)
			c.Request.URL.Path = route
			up := &httpUpstreamRecorder{responses: []*http.Response{
				newOpenAIRejectedFieldTestResponse(400, `{"error":{"message":"Unsupported parameter: max_tool_calls","code":"server_is_overloaded"},"output":[{"type":"web_search_call"}]}`),
				toolLimitResponse(true),
			}}
			svc := newOpenAIRejectedFieldTestService(up)
			a := newOpenAIRejectedFieldTestAccount()
			var err error
			if strings.HasSuffix(route, "messages") {
				_, err = svc.ForwardAsAnthropic(t.Context(), c, a, body, "", "")
			} else {
				_, err = svc.ForwardAsChatCompletions(t.Context(), c, a, body, "", "")
			}
			requireToolLimitStopped(t, err)
			require.Len(t, up.bodies, 1)
		}
	}
}

func TestSourcesToolLimitWSIngress(t *testing.T) {
	const request = `{"type":"response.create","model":"gpt-5.5","input":"keep","max_tool_calls":1}`
	const reject = `{"type":"error","status":400,` + toolLimitDiagnostic + `}`
	for _, tc := range []struct {
		name, frame string
		attempts    int
	}{
		{"validation", reject, 2},
		{"usage", `{"type":"error","status":400,` + toolLimitDiagnostic + `,"usage":{"total_tokens":1}}`, 1},
		{"recovery", `{"type":"error","status":400,"error":{"code":"rate_limit_exceeded","message":"Unsupported parameter: max_tool_calls"}}`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			capture := &openAIWSCaptureConn{events: [][]byte{[]byte(tc.frame), []byte(`{"type":"response.completed","response":` + toolLimitCompleted + `}`)}}
			svc, account := sourcesIDPoolService(capture)
			defer svc.openaiWSPool.Close()
			server, done := startPassthroughLifecycleServer(t, ctx, svc, account)
			defer server.Close()
			client := dialPassthroughLifecycleClientWithPayload(t, server, request)
			defer func() { _ = client.CloseNow() }()
			frame, err := readPassthroughLifecycleFrame(t, client, 4*time.Second)
			require.NoError(t, err)
			if tc.attempts == 2 {
				require.Equal(t, "response.completed", gjson.GetBytes(frame, "type").Str)
			} else {
				require.Equal(t, "error", gjson.GetBytes(frame, "type").Str)
			}
			_ = client.CloseNow()
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal("websocket relay blocked")
			}
			capture.mu.Lock()
			defer capture.mu.Unlock()
			require.Len(t, capture.writes, tc.attempts)
			require.Contains(t, capture.writes[0], "max_tool_calls")
			if tc.attempts == 2 {
				require.NotContains(t, capture.writes[1], "max_tool_calls")
			}
		})
	}
}

func TestSourcesToolLimitWSUpstreamNoReconnect(t *testing.T) {
	for _, stream := range []bool{false, true} {
		events := [][]byte{
			[]byte(`{"type":"error","status":400,"error":{"code":"server_error","message":"Unsupported parameter: max_tool_calls"},"usage":{"output_tokens":1}}`),
			[]byte(`{"type":"response.completed","response":` + toolLimitCompleted + `}`),
		}
		capture := &openAIWSCaptureConn{events: events}
		svc, account := sourcesIDPoolService(capture)
		defer svc.openaiWSPool.Close()
		c, _ := newOpenAIImageGenerationControlTestContext(true, "codex_cli_rs/0.166.0")
		body := []byte(fmt.Sprintf(`{"model":"gpt-5.5","input":"keep","stream":%t,"max_tool_calls":1}`, stream))
		_, err := svc.Forward(t.Context(), c, account, body)
		requireToolLimitStopped(t, err)
		require.Len(t, capture.writes, 1)
		require.Contains(t, capture.writes[0], "max_tool_calls")
		require.Equal(t, "false", c.Writer.Header().Get("X-Should-Retry"))
	}
}

func TestSourcesToolLimitNormalization(t *testing.T) {
	const body = `{"max_tool_calls":null,"input":"keep","tools":[{"type":"web_search"}]}`
	for _, tc := range []struct {
		request, diagnostic string
		allowed             bool
	}{
		{body, toolLimitRejectedJSON, true},
		{body, `{"error":{"type":"invalid_request_error","code":null,"param":null,"message":"Unsupported parameter: 'max_tool_calls'."}}`, true},
		{body, `{"error":{"param":"max_tool_calls","message":"Unknown parameter: 'max_tool_calls.foo'."}}`, false},
		{body, `{"error":{"message":"Unknown parameter: max_tool_calls"},"usage":null}`, false},
		{body, `{"error":{"message":"Unknown parameter: max_tool_calls","usage":{"total_tokens":0}}}`, false},
		{body, `{"detail":"Unsupported parameter: max_tool_calls","request_id":"fixture"}`, false},
		{`{"max_tool_calls":2,"max_tool_calls":1}`, toolLimitRejectedJSON, false},
		{`{"tools":[{"type":"function","parameters":{"max_tool_calls":1}}]}`, toolLimitRejectedJSON, false},
	} {
		out, _, changed, err := normalizeOpenAIResponsesRejectedFieldRetryBody(http.StatusBadRequest, []byte(tc.request), []byte(tc.diagnostic))
		require.NoError(t, err)
		require.Equal(t, tc.allowed, changed, tc.diagnostic)
		if changed {
			require.JSONEq(t, `{"input":"keep","tools":[{"type":"web_search"}]}`, string(out))
		} else {
			require.Nil(t, out)
		}
	}
}

// Unlike the handler's simple-mode usage log, this checks the normal billing
// command for an interrupted tool-limited turn. Repeated upstream snapshots
// and supplier-reported costs must never become extra balance deductions.
func TestSourcesToolLimitPartialUsageBilling(t *testing.T) {
	const progress = "data: " + `{"type":"response.in_progress","response":{"usage":{"input_tokens":700,"output_tokens":300}}}` + "\n\n"
	const failure = "data: " + `{"type":"response.failed","response":{"status":"failed","cost":100,"error":{"code":"server_error","message":"Unavailable"},"usage":{"input_tokens":700,"output_tokens":300}}}` + "\n\n"
	for _, pass := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("pass=%t/stream=%t", pass, stream), func(t *testing.T) {
				body := []byte(fmt.Sprintf(`{"model":"gpt-5.1","stream":%t,"input":"test","max_tool_calls":1,"tools":[{"type":"web_search"}]}`, stream))
				failed := newOpenAIRejectedFieldTestResponse(200, progress+failure)
				failed.Header.Set("Content-Type", "text/event-stream")
				failed.Header.Set("X-Request-ID", "fixture_bill")
				up := &httpUpstreamRecorder{responses: []*http.Response{newOpenAIRejectedFieldTestResponse(400, toolLimitRejectedJSON), failed}}
				account := newOpenAIRejectedFieldTestAccount()
				account.Extra["openai_passthrough"] = pass
				c := newOpenAIRejectedFieldTestContext(body)
				result, err := newOpenAIRejectedFieldTestService(up).Forward(t.Context(), c, account, body)
				requireToolLimitStopped(t, err)
				require.Len(t, up.bodies, 2)
				require.NotNil(t, result)
				require.Equal(t, "response.failed", result.UpstreamTerminalEvent)
				require.False(t, result.SucceededForScheduling())
				require.Equal(t, "fixture_bill", result.RequestID)
				require.Equal(t, 700, result.Usage.InputTokens)
				require.Equal(t, 300, result.Usage.OutputTokens)
				logs := &openAIRecordUsageLogRepoStub{inserted: true}
				bills := &openAIRecordUsageBillingRepoStub{}
				users := &openAIRecordUsageUserRepoStub{}
				recorder := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, bills, users, &openAIRecordUsageSubRepoStub{}, nil)
				require.NoError(t, recorder.RecordUsage(t.Context(), &OpenAIRecordUsageInput{
					Result: result, APIKey: &APIKey{ID: 1}, User: &User{ID: 1}, Account: account,
				}))
				require.Equal(t, 1, logs.calls)
				require.Equal(t, 1, bills.calls)
				require.Zero(t, users.deductCalls)
				require.Equal(t, account.ID, bills.lastCmd.AccountID)
				require.Equal(t, 700, bills.lastCmd.InputTokens)
				require.Equal(t, 300, bills.lastCmd.OutputTokens)
				want := expectedOpenAICost(t, recorder, result.Model, result.Usage, recorder.cfg.Default.RateMultiplier)
				require.Positive(t, want.ActualCost)
				require.InDelta(t, want.ActualCost, bills.lastCmd.BalanceCost, 1e-9)
			})
		}
	}
}

func TestSourcesToolLimitBudgetAcrossAttempts(t *testing.T) {
	body := []byte(`{"max_tool_calls":1}`)
	c := newOpenAIRejectedFieldTestContext(body)
	a := openAIResponsesRejectedFieldRetryStateForRequest(c, body)
	require.False(t, a.stopToolLimitReplay(400, body, []byte(toolLimitRejectedJSON), true))
	b := openAIResponsesRejectedFieldRetryStateForRequest(c, body)
	require.True(t, b.stopToolLimitReplay(400, body, []byte(toolLimitRejectedJSON), true))
	require.True(t, b.stopToolLimitReplay(429, body, []byte(`{"error":{"code":"rate_limit_exceeded"}}`), true))
	require.True(t, b.stopToolLimitReplay(502, []byte("{}"), []byte(`{"error":{"message":"Unavailable"}}`), true))
}

func TestSourcesToolLimitBridgeFailureAfterCorrection(t *testing.T) {
	body := []byte(`{"type":"response.create","model":"gpt-5.5","input":"keep","max_tool_calls":1}`)
	failed := newOpenAIRejectedFieldTestResponse(200, "data: "+`{"type":"response.failed","response":{"status":"failed","error":{"code":"server_error","message":"Unavailable"},"usage":{"input_tokens":7,"output_tokens":3}}}`+"\n\n")
	failed.Header.Set("Content-Type", "text/event-stream")
	up := &httpUpstreamRecorder{responses: []*http.Response{newOpenAIRejectedFieldTestResponse(400, toolLimitRejectedJSON), failed}}
	var frames []string
	result, err := newOpenAIRejectedFieldTestService(up).proxyOpenAIWSHTTPBridgeTurn(t.Context(), newOpenAIRejectedFieldTestContext(body), newOpenAIRejectedFieldTestAccount(), "fixture", body, len(body), "gpt-5.5", "", "", "", "", 1, nil, func(b []byte) error {
		frames = append(frames, gjson.GetBytes(b, "type").Str)
		return nil
	})
	var fo *UpstreamFailoverError
	require.False(t, errors.As(err, &fo))
	require.Len(t, up.bodies, 2)
	require.Equal(t, []string{"response.failed"}, frames)
	require.NotNil(t, result)
	require.False(t, result.SucceededForScheduling())
	require.Equal(t, 7, result.Usage.InputTokens)
	require.Equal(t, 3, result.Usage.OutputTokens)
}
