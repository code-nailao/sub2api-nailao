//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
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
		{"image status only", `{"status":"completed","output":[{"type":"image_generation_call","status":"completed"}]}`, timing.Completed, nil, false},
		{"image", `{"status":"completed","output":[{"type":"image_generation_call","status":"completed","result":"sample"}]}`, timing.Completed, new(false), true},
		{"reasoning only", `{"status":"completed","output":[{"type":"reasoning","encrypted_content":"opaque"}],"usage":{"output_tokens":4}}`, timing.Completed, new(false), false},
		{"compact", `{"output":[{"type":"compaction","encrypted_content":"synthetic"}],"usage":{"output_tokens":0}}`, timing.Completed, new(false), true},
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
			observeBufferedResponses(ctx, nil, &upstreamResponseModelObserver{}, nil, data)
			usage, _ := extractOpenAIUsageFromJSONBytes(data)
			ObserveResponsesForward(ctx, r, &OpenAIForwardResult{Usage: usage}, nil)
			r.Finish(ctx, timing.Final{StatusCode: http.StatusOK})
			require.Equal(t, tc.state, snap.Outcome)
			require.Equal(t, tc.zero, snap.ZeroOutput)
			require.Equal(t, tc.visible, snap.FirstVisibleMs != nil)
			require.Nil(t, snap.FirstTokenMs)
			require.Nil(t, snap.SemanticMs)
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
		{"pending tool", tool + empty, nil, false},
		{"tool input", strings.Replace(tool, `"name":"lookup"`, `"name":"lookup","input":"sample"`, 1) + empty, new(false), true},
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
			require.Equal(t, tc.name != "large terminal", snap.SemanticMs != nil)
			require.Equal(t, timing.Completed, snap.Outcome)
			// Buffered SSE -> JSON sees the same original evidence.
			ctx, r = timing.Start(context.Background())
			r.BeginForward(account.ID, time.Now(), nil)
			observeBufferedResponses(ctx, nil, &upstreamResponseModelObserver{}, nil, []byte(tc.stream))
			ObserveResponsesForward(ctx, r, result, err)
			r.Finish(ctx, timing.Final{StatusCode: http.StatusOK})
			require.Equal(t, tc.zero, snap.ZeroOutput)
			require.Equal(t, tc.visible, snap.FirstVisibleMs != nil)
			require.Equal(t, tc.name != "large terminal", snap.SemanticMs != nil)
		})
	}
}

type timingHTTPUpstream struct {
	HTTPUpstream
	client *http.Client
	target *url.URL
}

func (u timingHTTPUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	out := req.Clone(req.Context())
	out.URL = u.target
	out.Host = ""
	return u.client.Do(out)
}

func TestSourcesResponsesTimingHTTPStream(t *testing.T) {
	const delay = 35 * time.Millisecond
	for _, passthrough := range []bool{false, true} {
		path := "native"
		if passthrough {
			path = "passthrough"
		}
		for _, mode := range []string{OpenAITTFTModeSemantic, OpenAITTFTModeVisible} {
			t.Run(path+"/"+mode, func(t *testing.T) {
				previous, _ := gatewayForwardingCache.Load().(*cachedGatewayForwardingSettings)
				gatewayForwardingCache.Store(&cachedGatewayForwardingSettings{openAITTFTMode: mode})
				t.Cleanup(func() { gatewayForwardingCache.Store(previous) })

				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					flush := w.(http.Flusher).Flush
					if req.URL.Path == "/hold" {
						flush()
						<-req.Context().Done()
						return
					}
					time.Sleep(delay)
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, ": heartbeat\n\ndata: {\"type\":\"response.created\"}\n\n")
					flush()
					time.Sleep(delay)
					_, _ = io.WriteString(w, "data: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"reasoning\",\"summary\":[]}}\n\n")
					flush()
					time.Sleep(2 * delay)
					_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"sample\"}\n\n"+
						"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_sample\",\"status\":\"completed\",\"usage\":{\"input_tokens\":3,\"output_tokens\":1}}}\n\n")
				}))
				defer server.Close()
				upstreamClient := &http.Client{Transport: &http.Transport{MaxConnsPerHost: 1}, Timeout: 5 * time.Second}
				defer upstreamClient.CloseIdleConnections()
				hold, err := upstreamClient.Get(server.URL + "/hold")
				require.NoError(t, err)
				defer hold.Body.Close()

				// Release the sole connection only after the Responses request begins waiting for it.
				var release sync.Once
				parent := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{GetConn: func(string) {
					release.Do(func() { time.AfterFunc(delay, func() { _ = hold.Body.Close() }) })
				}})
				var snap timing.Snapshot
				defer timing.Register(func(s timing.Snapshot) { snap = s })()
				ctx, r := timing.Start(parent)
				target, err := url.Parse(server.URL)
				require.NoError(t, err)
				c, rec, body, svc := newOpenAIResetRetryForward(t, timingHTTPUpstream{client: upstreamClient, target: target}, ctx)
				account := newOpenAIResetRetryAccount()
				account.Extra = map[string]any{"openai_passthrough": passthrough}
				r.BeginForward(account.ID, time.Now(), nil)
				result, err := svc.Forward(ctx, c, account, body)
				require.NoError(t, err)
				require.Contains(t, rec.Body.String(), "response.completed")
				ObserveResponsesForward(ctx, r, result, err)
				r.Finish(ctx, timing.Final{StatusCode: rec.Code, Stream: true})

				require.Equal(t, timing.Completed, snap.Outcome)
				require.Len(t, snap.Attempts, 1)
				a := snap.Attempts[0]
				require.Equal(t, a.ForwardStartMs, a.StartMs)
				for _, ms := range []*int64{a.DispatchMs, a.ConnectStartMs, a.ConnectMs, a.FirstByteAtMs, a.FirstByteMs, a.UpstreamMs, a.SemanticMs, a.FirstVisibleMs, a.FirstTokenMs} {
					require.NotNil(t, ms)
				}
				require.GreaterOrEqual(t, *a.ConnectStartMs, *a.DispatchMs)
				require.GreaterOrEqual(t, *a.ConnectMs, delay.Milliseconds()-2)
				require.GreaterOrEqual(t, *a.FirstByteAtMs-*a.ConnectStartMs-*a.ConnectMs, delay.Milliseconds()-2)
				require.GreaterOrEqual(t, *a.UpstreamMs, *a.FirstByteMs)
				require.GreaterOrEqual(t, *a.ForwardStartMs+*a.SemanticMs, *a.FirstByteAtMs)
				require.Greater(t, *a.FirstVisibleMs, *a.SemanticMs)
				require.Equal(t, a.SemanticMs, snap.SemanticMs)
				require.NotNil(t, result.FirstTokenMs)
				require.Equal(t, int64(*result.FirstTokenMs), *a.FirstTokenMs)
				if mode == OpenAITTFTModeVisible {
					require.Greater(t, *a.FirstTokenMs, *a.SemanticMs)
				} else {
					require.Less(t, *a.FirstTokenMs, *a.FirstVisibleMs)
				}
			})
		}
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
			first := snap.Attempts[0]
			require.Equal(t, timing.Failed, first.Outcome)
			require.Nil(t, first.SemanticMs)
			require.Nil(t, first.FirstByteAtMs)
			require.NotNil(t, first.ConnectStartMs)
			require.Equal(t, sent, first.ConnectMs != nil)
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
			second := snap.Attempts[1]
			require.Equal(t, first.ForwardStartMs, second.ForwardStartMs)
			require.GreaterOrEqual(t, *second.StartMs, *first.DispatchMs)
			require.GreaterOrEqual(t, *second.DispatchMs, *second.StartMs)
			require.Equal(t, second.SemanticMs, snap.SemanticMs)
			require.NotNil(t, snap.SemanticMs)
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
	observeUnclassifiedResponsesEvent(r, nil, "response.output_item.done", make([]byte, maxTimingFrameBytes+1), false)
	observeResponsesTerminal(r, nil, "json", []byte(`{"status":"completed","output":[],"usage":{"output_tokens":0}}`), false, time.Now())
	ObserveResponsesForward(ctx, r, &OpenAIForwardResult{}, nil)
	r.Finish(ctx, timing.Final{StatusCode: 200})
	require.Nil(t, snap.ZeroOutput)
	ctx, r = timing.Start(context.Background())
	r.BeginForward(1, time.Now(), nil)
	r.MissingOutputEvidence()
	ObserveResponsesForward(ctx, r, nil, errors.New("first attempt failed"))
	r.BeginForward(2, time.Now(), nil)
	observeResponsesTerminal(r, nil, "json", []byte(`{"status":"completed","output":[],"usage":{"output_tokens":0}}`), false, time.Now())
	ObserveResponsesForward(ctx, r, &OpenAIForwardResult{}, nil)
	r.Finish(ctx, timing.Final{StatusCode: 200})
	require.Equal(t, new(true), snap.ZeroOutput)
}

func TestSourcesResponsesTimingSemanticEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, event, payload, outcome string
		semantic, visible             bool
	}{
		{"heartbeat", "ping", `{}`, timing.Unknown, false, false},
		{"created", "response.created", `{"type":"response.created"}`, timing.Unknown, false, false},
		{"marker", "response.output_text.delta", `[DONE]`, timing.Unknown, false, false},
		{"malformed", "response.output_text.delta", `{"delta":"sample"`, timing.Unknown, false, false},
		{"malformed item", "response.output_item.added", `{"item":{"type":"function_call"}`, timing.Unknown, false, false},
		{"image in progress", "response.output_item.added", `{"item":{"type":"image_generation_call","status":"in_progress"}}`, timing.Unknown, true, false},
		{"image output", "response.output_item.done", `{"item":{"type":"image_generation_call","result":"sample"}}`, timing.Unknown, true, true},
		{"tool in progress", "response.output_item.added", `{"item":{"type":"function_call","name":"test","status":"in_progress"}}`, timing.Unknown, true, false},
		{"output skeleton", "response.output_item.added", `{"item":{"type":"message","content":[]}}`, timing.Unknown, true, false},
		{"failed response", "response.failed", `{"type":"response.failed"}`, timing.Failed, false, false},
		{"failed error", "error", `{"error":{"code":"invalid_request_error"}}`, timing.Failed, false, false},
		{"incomplete", "response.incomplete", `{"type":"response.incomplete"}`, timing.Incomplete, false, false},
		{"canceled", "response.canceled", `{"type":"response.canceled"}`, timing.Canceled, false, false},
		{"failed completion with output", "response.completed", `{"response":{"status":"failed","output":[{"content":[{"text":"sample"}]}]}}`, timing.Failed, false, true},
		{"completed with output", "response.completed", `{"response":{"status":"completed","output":[{"content":[{"text":"sample"}]}]}}`, timing.Completed, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var snap timing.Snapshot
			defer timing.Register(func(s timing.Snapshot) { snap = s })()
			ctx, r := timing.Start(context.Background())
			r.BeginForward(1, time.Now(), nil)

			visible := openAIStreamDataStartsVisibleOutput(tc.payload, tc.event)
			observeResponsesEvent(r, nil, tc.event, []byte(tc.payload), visible, false)
			r.Finish(ctx, timing.Final{StatusCode: http.StatusOK, Stream: true})

			require.Equal(t, tc.outcome, snap.Outcome)
			require.Equal(t, tc.semantic, snap.SemanticMs != nil)
			require.Equal(t, tc.visible, snap.FirstVisibleMs != nil)
			if tc.semantic && tc.visible {
				require.Equal(t, snap.SemanticMs, snap.FirstVisibleMs)
			}
		})
	}
}

func TestSourcesResponsesTimingStreamFailure(t *testing.T) {
	var snap timing.Snapshot
	defer timing.Register(func(s timing.Snapshot) { snap = s })()
	ctx, r := timing.Start(context.Background())
	r.BeginForward(1, time.Now(), nil)
	observeResponsesEvent(r, nil, "response.output_text.delta", []byte(`{"delta":"sample"}`), true, false)
	ObserveResponsesForward(ctx, r, nil, errors.New("synthetic interruption"))
	r.Finish(ctx, timing.Final{StatusCode: 200, Stream: true})
	require.Equal(t, timing.Incomplete, snap.Outcome)
	require.Equal(t, new(false), snap.ZeroOutput)
	require.NotNil(t, snap.SemanticMs)
	require.Equal(t, snap.SemanticMs, snap.FirstVisibleMs)
	ctx, r = timing.Start(context.Background())
	r.BeginForward(1, time.Now(), nil)
	observeResponsesEvent(r, nil, "response.failed", nil, false, false)
	ObserveResponsesForward(ctx, r, nil, errors.New("stream failed"))
	r.Finish(ctx, timing.Final{StatusCode: 200, Stream: true})
	require.Equal(t, timing.Failed, snap.Outcome)
	require.Nil(t, snap.ZeroOutput)
}

func TestSourcesResponsesTimingNonStreamingParity(t *testing.T) {
	const reply = `{"id":"resp_test","created_at":1,"model":"gpt-5.5","status":"completed","output":[{"type":"function_call","name":"lookup","arguments":"{}"}],"usage":{"input_tokens":3,"output_tokens":0}}`
	const compactReply = `{"id":"resp_test","object":"response.compaction","output":[{"type":"compaction","encrypted_content":"synthetic"}],"usage":{"input_tokens":3,"output_tokens":0}}`
	for _, tc := range []struct {
		name                 string
		passthrough, compact bool
	}{
		{"native", false, false},
		{"passthrough", true, false},
		{"compact/native", false, true},
		{"compact/passthrough", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload, itemType := reply, "function_call"
			if tc.compact {
				payload, itemType = compactReply, "compaction"
			}
			var snap timing.Snapshot
			run := func(enabled bool) (string, http.Header, OpenAIUsage) {
				if enabled {
					defer timing.Register(func(s timing.Snapshot) { snap = s })()
				}
				ctx, r := timing.Start(context.Background())
				response := &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"application/json"}, "X-Request-Id": {"upstream-sample"}, "Authorization": {"private"}},
					Body:       io.NopCloser(strings.NewReader(payload)),
				}
				upstream := &openAIResetRetryUpstream{responses: []*http.Response{response}}
				c, rec, _, svc := newOpenAIResetRetryForward(t, upstream, ctx)
				if tc.compact {
					c.Request.URL.Path += "/compact"
				}
				account := newOpenAIResetRetryAccount()
				account.Extra = map[string]any{"openai_passthrough": tc.passthrough, AccountExtraUpstreamRequestIDHeader: "Authorization"}
				r.BeginForward(account.ID, time.Now(), nil)
				result, err := svc.Forward(ctx, c, account, []byte(`{"model":"gpt-5.5","stream":false,"input":"synthetic"}`))
				require.NoError(t, err)
				require.Len(t, upstream.requests, 1)
				require.Equal(t, http.StatusOK, rec.Code)
				require.Contains(t, rec.Body.String(), itemType)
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
			require.Nil(t, snap.SemanticMs)
			require.Equal(t, timing.Completed, snap.Outcome)
			require.Len(t, snap.Attempts, 1)
			require.NotNil(t, snap.Attempts[0].DispatchMs)
		})
	}
}
