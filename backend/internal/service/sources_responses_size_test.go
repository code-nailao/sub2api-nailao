//go:build unit

package service

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSourcesResponsesStreamLineLimit(t *testing.T) {
	require.Equal(t, 128<<20, openAIHTTPStreamLineLimit(0))
	require.Equal(t, 128<<20, openAIHTTPStreamLineLimit(defaultMaxLineSize))
	require.Equal(t, 128<<20, openAIHTTPStreamLineLimit(128<<20))
	require.Equal(t, 32<<20, openAIHTTPStreamLineLimit(32<<20))
}

func TestSourcesResponsesPostOutputEventCap(t *testing.T) {
	// Reuse the same line to exercise the cumulative limit without allocating
	// an entire event. An explicit larger event budget must not bypass it.
	cfg := &config.Config{Gateway: config.GatewayConfig{SSEEventMaxBytes: 256 << 20}}
	var guard atomic.Bool
	split := openAIHTTPStreamSplit(cfg, openAIHTTPStreamLineLimit(defaultMaxLineSize), &guard)
	line := append(bytes.Repeat([]byte("x"), (64<<10)-1), '\n')
	for total := 0; total < 128<<20; total += len(line) {
		_, _, err := split(line, false)
		require.NoError(t, err)
	}
	_, _, err := split(line, false)
	require.ErrorIs(t, err, errSSETransportLimit)
}

func TestSourcesResponsesLargePreambleCompletes(t *testing.T) {
	// A full 15 MiB line must leave room for SSE delimiters and a first delta.
	const prefix = `data: {"type":"response.in_progress","response":{"id":"resp_large","created_at":1700000000,"padding":"`
	const suffix = `"}}`
	const finish = "\n\n" + `data: {"type":"response.output_text.delta","delta":"ready"}` + "\n\n" +
		`data: {"type":"response.completed","response":{"id":"resp_large","usage":{"input_tokens":3,"output_tokens":2}}}` + "\n\n"
	padding := strings.Repeat("x", (15<<20)-len(prefix)-len(suffix))
	up := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: io.NopCloser(io.MultiReader(strings.NewReader(prefix), strings.NewReader(padding), strings.NewReader(suffix+finish))),
	}}
	svc := newOpenAIImageGenerationControlTestService(up)
	svc.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 30
	c, w := newOpenAIImageGenerationControlTestContext(true, "OpenAI/Python")
	result, err := svc.Forward(t.Context(), c, newOpenAIImageGenerationControlTestAccount(), []byte(`{"model":"gpt-5.4","stream":true,"input":"test"}`))

	require.NoError(t, err)
	require.Len(t, up.requests, 1)
	require.NotNil(t, result)
	require.Equal(t, "resp_large", result.ResponseID)
	require.Equal(t, 3, result.Usage.InputTokens)
	require.Equal(t, 2, result.Usage.OutputTokens)
	require.True(t, bytes.Contains(w.Body.Bytes(), []byte(padding)))
	require.True(t, bytes.Contains(w.Body.Bytes(), []byte(`"delta":"ready"`)))
	require.True(t, bytes.Contains(w.Body.Bytes(), []byte(`"type":"response.completed"`)))
}

func TestSourcesResponsesSizeLimitPreservesUsageWithoutReplay(t *testing.T) {
	const preamble = "event: response.in_progress\n" +
		`data: {"type":"response.in_progress","response":{"id":"resp_sized","usage":{"input_tokens":7}}}` + "\n\n"
	const delta = "event: response.output_text.delta\n" +
		`data: {"type":"response.output_text.delta","delta":"ready","usage":{"output_tokens":2}}` + "\n\n"
	const finish = `data: {"type":"response.completed","response":{"id":"resp_sized","usage":{"input_tokens":99}}}` + "\n\n"
	// Keep the event cap higher than the small configured line cap so the
	// scanner must honor the latter even with a larger pooled scratch buffer.
	// An unfinished event already larger than bufio.Writer's buffer must
	// leave no partial data or event header when the final field is rejected.
	large := "event: response.output_text.delta\n" +
		strings.Repeat(": private-"+strings.Repeat("x", 900)+"\n", 5) +
		`data: {"type":"response.output_text.delta","delta":"private-` + strings.Repeat("x", 4096) + `"}` + "\n\n"
	for _, tc := range []struct {
		name       string
		start      string
		eventLimit int64
		reason     string
	}{
		{"no_usage", "", 8192, "first_output_line"},
		{"before", preamble, 8192, "first_output_line"},
		{"after", preamble + delta, 8192, "stream_line"},
		{"event_after", preamble + delta, 512, "sse_event"},
	} {
		for _, mode := range []string{"sync", "async"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				up := &httpUpstreamRecorder{resp: &http.Response{
					StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
					Body: io.NopCloser(strings.NewReader(tc.start + large + finish)),
				}}
				svc := newOpenAIImageGenerationControlTestService(up)
				svc.cfg.Gateway.MaxLineSize = 1024
				svc.cfg.Gateway.SSEEventMaxBytes = tc.eventLimit
				if mode == "async" {
					svc.cfg.Gateway.StreamDataIntervalTimeout = 30
				}
				c, w := newOpenAIImageGenerationControlTestContext(true, "OpenAI/Python")
				acct := newOpenAIImageGenerationControlTestAccount()
				acct.Credentials["pool_mode"] = true
				acct.Credentials["pool_mode_retry_status_codes"] = []any{float64(http.StatusBadGateway)}
				result, err := svc.Forward(t.Context(), c, acct, []byte(`{"model":"gpt-5.4","stream":true,"input":"test"}`))

				requireResponseSizeStop(t, err, tc.reason)
				require.Len(t, up.requests, 1)
				if tc.start == "" || tc.start == preamble {
					require.Empty(t, w.Body.String())
					require.Equal(t, "false", w.Header().Get("X-Should-Retry"))
				}
				if tc.start == "" {
					require.Nil(t, result, "no confirmed usage or output")
					return
				}
				require.NotNil(t, result)
				require.Empty(t, result.ResponseID)
				groupID := getOpenAIGroupIDFromContext(c)
				require.False(t, svc.HasPreviousResponseBinding(t.Context(), &groupID, "resp_sized"))
				require.Equal(t, 7, result.Usage.InputTokens)
				if tc.start == preamble {
					require.Zero(t, result.Usage.OutputTokens)
					return
				}
				require.Equal(t, 2, result.Usage.OutputTokens)
				require.True(t, IsResponseCommitted(c))
				recorded := GetOpsStreamErrors(c)
				require.Len(t, recorded, 1)
				require.Equal(t, "response_too_large", recorded[0].Code)
				require.NotContains(t, w.Body.String(), "private-")
				events := parseCompactBridgeSSE(t, w.Body.String())
				require.Len(t, events, 3)
				require.Equal(t, "ready", gjson.Get(events[1][1], "delta").String())
				require.Equal(t, "response.failed", events[2][0])
				payload := events[2][1]
				require.True(t, gjson.Valid(payload))
				require.Equal(t, "response.failed", gjson.Get(payload, "type").String())
				require.Equal(t, "failed", gjson.Get(payload, "response.status").String())
				require.Equal(t, "resp_sized", gjson.Get(payload, "response.id").String())
				require.Equal(t, "response_too_large", gjson.Get(payload, "response.error.code").String())
				require.NotEmpty(t, gjson.Get(payload, "response.error.message").String())
			})
		}
	}
}

func TestSourcesResponsesClientToolStreamLimitStops(t *testing.T) {
	const prefix = "data: " + `{"type":"response.output_text.delta","delta":"ready"}` + "\n\n"
	up := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: io.NopCloser(strings.NewReader(prefix + "data: " + strings.Repeat("x", 128<<10) + "\n\n")),
	}}
	svc := newOpenAIImageGenerationControlTestService(up)
	svc.cfg.Gateway.MaxLineSize = 96 << 10
	c, w := newOpenAIImageGenerationControlTestContext(true, "OpenAI/Python")
	result, err := svc.Forward(t.Context(), c, newOpenAIImageGenerationControlTestAccount(), openAIClientToolsRequest(true))
	requireResponseSizeStop(t, err, "stream_line")
	require.Nil(t, result)
	require.Len(t, up.requests, 1)
	require.Contains(t, w.Body.String(), "ready")
	require.Equal(t, 1, strings.Count(w.Body.String(), "event: response.failed"))
	require.Contains(t, w.Body.String(), OpenAIResponseTooLargeCode)
}
