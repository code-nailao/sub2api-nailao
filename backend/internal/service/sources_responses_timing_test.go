//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/stretchr/testify/require"
)

func TestSourcesResponsesTimingOutputEvidence(t *testing.T) {
	const empty = `{"status":"completed","output":[],"usage":{"input_tokens":5,"output_tokens":0}}`
	for _, tc := range []struct {
		name, payload, state string
		zero                 *bool
		visible              bool
	}{
		{"empty", empty, timing.Completed, new(true), false},
		{"no usage", `{"status":"completed","output":[]}`, timing.Completed, nil, false},
		{"no output counter", `{"status":"completed","output":[],"usage":{"input_tokens":2}}`, timing.Completed, nil, false},
		{"null counter", `{"status":"completed","output":[],"usage":{"output_tokens":null}}`, timing.Completed, nil, false},
		{"absent output", `{"status":"completed","usage":{"output_tokens":0}}`, timing.Completed, nil, false},
		{"malformed counter", `{"status":"completed","output":[],"usage":{"output_tokens":"0"}}`, timing.Completed, nil, false},
		{"failure", `{"status":"failed","output":[],"usage":{"output_tokens":0}}`, timing.Failed, nil, false},
		{"incomplete", `{"status":"incomplete","output":[],"usage":{"output_tokens":0}}`, timing.Incomplete, nil, false},
		{"canceled", `{"status":"cancelled","output":[],"usage":{"output_tokens":0}}`, timing.Canceled, nil, false},
		{"prewarm", empty, timing.Completed, nil, false},
		{"usage", `{"status":"completed","output":[],"usage":{"output_tokens":2}}`, timing.Completed, new(false), false},
		{"tool", `{"status":"completed","output":[{"type":"function_call","name":"lookup"}],"usage":{"output_tokens":0}}`, timing.Completed, new(false), true},
		{"refusal", `{"status":"completed","output":[{"type":"message","content":[{"type":"refusal","refusal":"sample"}]}]}`, timing.Completed, new(false), true},
		{"image", `{"status":"completed","output":[{"type":"image_generation_call","status":"completed"}]}`, timing.Completed, new(false), true},
		{"reasoning only", `{"status":"completed","output":[{"type":"reasoning","encrypted_content":"opaque"}],"usage":{"output_tokens":4}}`, timing.Completed, new(false), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var snap timing.Snapshot
			defer timing.Register(func(s timing.Snapshot) { snap = s })()
			ctx, r := timing.Start(context.WithValue(context.Background(), ctxkey.RequestID, "local-id"))
			if tc.name == "prewarm" {
				ctx = context.WithValue(ctx, openAICachePrewarmKey{}, true)
			}
			r.BeginForward(1, time.Now(), nil)
			data := []byte(tc.payload)
			observeBufferedResponses(ctx, &upstreamResponseModelObserver{}, data)
			usage, _ := extractOpenAIUsageFromJSONBytes(data)
			ObserveResponsesForward(ctx, r, &OpenAIForwardResult{Usage: usage}, nil)
			r.Finish(ctx, timing.Final{StatusCode: http.StatusOK})
			require.Equal(t, tc.state, snap.Outcome)
			require.Equal(t, tc.zero, snap.ZeroOutput)
			require.Equal(t, tc.visible, snap.FirstVisibleMs != nil)
			require.Nil(t, snap.FirstTokenMs)
			require.Equal(t, "local:local-id", snap.UsageRequestID)
		})
	}
}

func TestSourcesResponsesTimingSSE(t *testing.T) {
	const empty = "data: " + `{"type":"response.completed","response":{"status":"completed","output":[],"usage":{"input_tokens":5,"output_tokens":0}}}` + "\n\n"
	const missing = "data: " + `{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":5,"output_tokens":0}}}` + "\n\n"
	const tool = "data: " + `{"type":"response.output_item.added","item":{"type":"custom_tool_call","name":"lookup"}}` + "\n\n"
	const delta = "data: " + `{"type":"response.output_text.delta","delta":"sample","output_index":0}` + "\n\n"
	const progress = ": keepalive\n\ndata: " + `{"type":"response.created","response":{"status":"in_progress","output":[]}}` + "\n\n"
	for _, tc := range []struct {
		name, stream string
		zero         *bool
		visible      bool
	}{
		{"empty", progress + empty, new(true), false},
		{"missing", progress + missing, nil, false},
		{"large terminal", strings.Replace(empty, `"status"`, `"padding":"`+strings.Repeat("a", maxTimingFrameBytes)+`","status"`, 1), nil, false},
		{"tool", tool + empty, new(false), true},
		{"delta", progress + delta + empty, new(false), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var snap timing.Snapshot
			defer timing.Register(func(s timing.Snapshot) { snap = s })()
			ctx, r := timing.Start(context.Background())
			resp := openAIResetRetryStreamResponse("fallback-id", io.NopCloser(strings.NewReader(tc.stream)))
			resp.Header.Set("X-Trace-Id", "custom-id")
			upstream := &openAIResetRetryUpstream{responses: []*http.Response{resp}}
			c, rec, body, svc := newOpenAIResetRetryForward(t, upstream, ctx)
			account := newOpenAIResetRetryAccount()
			account.Extra = map[string]any{AccountExtraUpstreamRequestIDHeader: "X-Trace-Id"}
			r.BeginForward(account.ID, time.Now(), nil)
			result, err := svc.Forward(ctx, c, account, body)
			require.NoError(t, err)
			require.Len(t, upstream.requests, 1)
			require.Contains(t, rec.Body.String(), "response.completed")
			require.Equal(t, 5, result.Usage.InputTokens)
			require.Zero(t, result.Usage.OutputTokens)
			ObserveResponsesForward(ctx, r, result, err)
			r.Finish(ctx, timing.Final{StatusCode: c.Writer.Status(), Stream: true})
			require.Equal(t, tc.zero, snap.ZeroOutput)
			require.Equal(t, tc.visible, snap.FirstVisibleMs != nil)
			require.Equal(t, "custom-id", snap.UpstreamRequestID)
			require.Equal(t, "fallback-id", snap.UsageRequestID)
			require.Nil(t, snap.ConnectMs)
			require.Nil(t, snap.FirstByteMs)
			require.Equal(t, timing.Completed, snap.Outcome)
			// Buffered SSE -> JSON sees the same original evidence.
			ctx, r = timing.Start(context.Background())
			r.BeginForward(account.ID, time.Now(), nil)
			observeBufferedResponses(ctx, &upstreamResponseModelObserver{}, []byte(tc.stream))
			ObserveResponsesForward(ctx, r, result, err)
			r.Finish(ctx, timing.Final{StatusCode: http.StatusOK})
			require.Equal(t, tc.zero, snap.ZeroOutput)
			require.Equal(t, tc.visible, snap.FirstVisibleMs != nil)
		})
	}
}

func TestSourcesResponsesTimingDeliveryTrace(t *testing.T) {
	for _, sent := range []bool{true, false} {
		name := "proven-unsent"
		if sent {
			name = "possibly-sent"
		}
		t.Run(name, func(t *testing.T) {
			var snap timing.Snapshot
			defer timing.Register(func(s timing.Snapshot) { snap = s })()
			ctx, r := timing.Start(context.Background())
			upstream := &openAIResetRetryUpstream{
				traceUnsent: !sent, tracePossiblySent: sent,
				errors:    []error{syscall.ECONNRESET, nil},
				responses: []*http.Response{nil, openAIResetRetryStreamResponse("after-reset", io.NopCloser(strings.NewReader(openAIResetRetryCompletedStream)))},
			}
			c, rec, body, svc := newOpenAIResetRetryForward(t, upstream, ctx)
			account := newOpenAIResetRetryAccount()
			r.BeginForward(account.ID, time.Now(), nil)
			result, err := svc.Forward(ctx, c, account, body)
			ObserveResponsesForward(ctx, r, result, err)
			r.Finish(ctx, timing.Final{StatusCode: c.Writer.Status()})
			require.Equal(t, len(upstream.requests), snap.AttemptCount)
			require.Nil(t, upstream.requests[0].GetBody)
			require.Equal(t, timing.Failed, snap.Attempts[0].Outcome)
			if sent {
				require.Error(t, err)
				require.Nil(t, result)
				require.Equal(t, 1, snap.AttemptCount)
				require.Equal(t, "false", rec.Header().Get("x-should-retry"))
				require.Nil(t, snap.ZeroOutput)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 2, snap.AttemptCount)
			require.Equal(t, upstream.bodies[0], upstream.bodies[1])
			require.Equal(t, timing.Completed, snap.Outcome)
			require.Equal(t, "after-reset", snap.UpstreamRequestID)
			require.NotNil(t, snap.FirstVisibleMs)
			require.Equal(t, 2, result.Usage.OutputTokens)
		})
	}
}

func TestSourcesResponsesTimingOversizeAndRetry(t *testing.T) {
	var snap timing.Snapshot
	defer timing.Register(func(s timing.Snapshot) { snap = s })()
	ctx, r := timing.Start(context.Background())
	r.BeginForward(1, time.Now(), nil)
	observeUnclassifiedResponsesEvent(r, "response.output_item.done", make([]byte, maxTimingFrameBytes+1), false)
	observeResponsesTerminal(r, "json", []byte(`{"status":"completed","output":[],"usage":{"output_tokens":0}}`), false)
	ObserveResponsesForward(ctx, r, &OpenAIForwardResult{}, nil)
	r.Finish(ctx, timing.Final{StatusCode: 200})
	require.Nil(t, snap.ZeroOutput)
	ctx, r = timing.Start(context.Background())
	r.BeginForward(1, time.Now(), nil)
	r.MissingOutputEvidence()
	ObserveResponsesForward(ctx, r, nil, errors.New("first attempt failed"))
	r.BeginForward(2, time.Now(), nil)
	observeResponsesTerminal(r, "json", []byte(`{"status":"completed","output":[],"usage":{"output_tokens":0}}`), false)
	ObserveResponsesForward(ctx, r, &OpenAIForwardResult{}, nil)
	r.Finish(ctx, timing.Final{StatusCode: 200})
	require.Equal(t, new(true), snap.ZeroOutput)
}

func TestSourcesResponsesTimingStreamFailure(t *testing.T) {
	var snap timing.Snapshot
	defer timing.Register(func(s timing.Snapshot) { snap = s })()
	ctx, r := timing.Start(context.Background())
	r.BeginForward(1, time.Now(), nil)
	r.Visible()
	ObserveResponsesForward(ctx, r, nil, errors.New("synthetic interruption"))
	r.Finish(ctx, timing.Final{StatusCode: 200, Stream: true})
	require.Equal(t, timing.Incomplete, snap.Outcome)
	require.Equal(t, new(false), snap.ZeroOutput)
	ctx, r = timing.Start(context.Background())
	r.BeginForward(1, time.Now(), nil)
	observeResponsesEvent(r, "response.failed", nil, false, false)
	ObserveResponsesForward(ctx, r, nil, errors.New("stream failed"))
	r.Finish(ctx, timing.Final{StatusCode: 200, Stream: true})
	require.Equal(t, timing.Failed, snap.Outcome)
	require.Nil(t, snap.ZeroOutput)
}

func TestSourcesResponsesTimingNonStreamingParity(t *testing.T) {
	const reply = `{"id":"resp_test","created_at":1,"model":"gpt-5.5","status":"completed","output":[{"type":"function_call","name":"lookup","arguments":"{}"}],"usage":{"input_tokens":3,"output_tokens":0}}`
	for _, pass := range []bool{false, true} {
		name := "native"
		if pass {
			name = "passthrough"
		}
		t.Run(name, func(t *testing.T) {
			var snap timing.Snapshot
			run := func(enabled bool) (string, http.Header, OpenAIUsage) {
				if enabled {
					defer timing.Register(func(s timing.Snapshot) { snap = s })()
				}
				ctx, r := timing.Start(context.Background())
				response := &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"application/json"}, "X-Request-Id": {"upstream-sample"}, "Authorization": {"private"}},
					Body:       io.NopCloser(strings.NewReader(reply)),
				}
				upstream := &openAIResetRetryUpstream{responses: []*http.Response{response}}
				c, rec, _, svc := newOpenAIResetRetryForward(t, upstream, ctx)
				account := newOpenAIResetRetryAccount()
				account.Extra = map[string]any{"openai_passthrough": pass, AccountExtraUpstreamRequestIDHeader: "Authorization"}
				r.BeginForward(account.ID, time.Now(), nil)
				result, err := svc.Forward(ctx, c, account, []byte(`{"model":"gpt-5.5","stream":false,"input":"synthetic"}`))
				require.NoError(t, err)
				require.Len(t, upstream.requests, 1)
				require.Equal(t, http.StatusOK, rec.Code)
				require.Contains(t, rec.Body.String(), "function_call")
				if enabled {
					ObserveResponsesForward(ctx, r, result, err)
					r.Finish(ctx, timing.Final{StatusCode: rec.Code})
				}
				return rec.Body.String(), rec.Header(), result.Usage
			}
			body, headers, usage := run(false)
			observedBody, observedHeaders, observedUsage := run(true)
			require.Equal(t, body, observedBody)
			require.Equal(t, headers, observedHeaders)
			require.Equal(t, usage, observedUsage)
			require.Equal(t, 3, observedUsage.InputTokens)
			require.Zero(t, observedUsage.OutputTokens)
			require.Equal(t, "upstream-sample", snap.UpstreamRequestID)
			require.Equal(t, new(false), snap.ZeroOutput)
			require.NotNil(t, snap.FirstVisibleMs)
			require.Nil(t, snap.FirstTokenMs)
		})
	}
}
