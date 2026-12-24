//go:build unit

package service

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const (
	toolLimitProgress = "event: response.in_progress\ndata: " + `{"type":"response.in_progress",` + "\ndata: " + `"response":{"usage":{"input_tokens":700,"output_tokens":300}}}` + "\n\n"
	toolLimitFinal    = "event: response.failed\ndata: " + `{"type":"response.failed","response":{"status":"failed","error":{"code":"server_error"},"usage":{"input_tokens":8100,"output_tokens":3500}}}`
)

type toolLimitTruncatedReader struct{ io.Reader }

func (r toolLimitTruncatedReader) Read(dst []byte) (int, error) {
	n, err := r.Reader.Read(dst)
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// Every read boundary is also a possible TCP chunk boundary, including
// between CR and LF. A parseable last line alone cannot authorize billing.
func TestSourcesToolLimitSSEConfirmedBilling(t *testing.T) {
	progress := strings.ReplaceAll(toolLimitFinal, "response.failed", "response.in_progress")
	progress = strings.Replace(progress, `"status":"failed","error":{"code":"server_error"},`, "", 1)
	for _, pass := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			for _, tc := range []struct {
				name, wire    string
				input, output int
			}{
				{"partial_only", toolLimitFinal, 0, 0},
				{"unconfirmed_progress", progress, 0, 0},
				{"unconfirmed_snapshot", toolLimitProgress + progress + "\n", 700, 300},
				{"confirmed_snapshot", toolLimitProgress + progress + "\n\n", 8100, 3500},
				{"malformed_snapshot", toolLimitProgress + strings.TrimSuffix(progress, "}") + "\n\n", 700, 300},
				{"one_line_end", toolLimitFinal + "\n", 0, 0},
				{"partial_after_usage", toolLimitProgress + toolLimitFinal + "\n", 700, 300},
				{"partial_crlf", strings.ReplaceAll(toolLimitProgress+toolLimitFinal+"\n", "\n", "\r\n") + "\r", 700, 300},
				{"mixed_boundaries", strings.ReplaceAll(toolLimitProgress, "\n\n", "\n\r\n") + toolLimitFinal, 700, 300},
				{"terminal", toolLimitProgress + toolLimitFinal + "\n\n", 8100, 3500},
				{"terminal_crlf", strings.ReplaceAll(toolLimitProgress+toolLimitFinal+"\n\n", "\n", "\r\n"), 8100, 3500},
			} {
				t.Run(fmt.Sprintf("%s/pass=%t/stream=%t", tc.name, pass, stream), func(t *testing.T) {
					body := []byte(fmt.Sprintf(`{"model":"gpt-5.1","stream":%t,"input":"test","max_tool_calls":1,"tools":[{"type":"web_search"}]}`, stream))
					response := newOpenAIRejectedFieldTestResponse(http.StatusOK, "")
					response.Header.Set("Content-Type", "text/event-stream")
					response.Header.Set("X-Request-ID", "fixture_meter")
					response.ContentLength = int64(len(tc.wire) + 1)
					response.Body = io.NopCloser(toolLimitTruncatedReader{iotest.OneByteReader(strings.NewReader(tc.wire))})
					up := &httpUpstreamRecorder{responses: []*http.Response{
						newOpenAIRejectedFieldTestResponse(http.StatusBadRequest, toolLimitRejectedJSON), response, toolLimitResponse(stream),
					}}
					account := newOpenAIRejectedFieldTestAccount()
					account.Extra["openai_passthrough"] = pass
					c := newOpenAIRejectedFieldTestContext(body)
					res, err := newOpenAIRejectedFieldTestService(up).Forward(t.Context(), c, account, body)
					requireToolLimitStopped(t, err)
					require.Len(t, up.bodies, 2)
					require.True(t, gjson.GetBytes(up.bodies[0], "max_tool_calls").Exists())
					require.False(t, gjson.GetBytes(up.bodies[1], "max_tool_calls").Exists())
					logs := &openAIRecordUsageLogRepoStub{inserted: true}
					bills := &openAIRecordUsageBillingRepoStub{}
					users := &openAIRecordUsageUserRepoStub{}
					recorder := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, bills, users, &openAIRecordUsageSubRepoStub{}, nil)
					if res != nil {
						require.False(t, res.SucceededForScheduling())
						require.NoError(t, recorder.RecordUsage(t.Context(), &OpenAIRecordUsageInput{
							Result: res, APIKey: &APIKey{ID: 1}, User: &User{ID: 1}, Account: account,
						}))
					}
					require.Zero(t, users.deductCalls)
					if tc.input == 0 {
						require.Nil(t, res)
						require.Zero(t, bills.calls)
						require.Zero(t, logs.calls)
						return
					}
					require.NotNil(t, res)
					require.Equal(t, 1, bills.calls)
					require.Equal(t, 1, logs.calls)
					require.Equal(t, tc.input, bills.lastCmd.InputTokens)
					require.Equal(t, tc.output, bills.lastCmd.OutputTokens)
					require.Equal(t, account.ID, bills.lastCmd.AccountID)
					expected := expectedOpenAICost(t, recorder, res.Model, OpenAIUsage{InputTokens: tc.input, OutputTokens: tc.output}, recorder.cfg.Default.RateMultiplier)
					require.Positive(t, expected.ActualCost)
					require.InDelta(t, expected.ActualCost, bills.lastCmd.BalanceCost, 1e-9)
				})
			}
		}
	}
}

func TestSourcesToolLimitSSEBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		cfg        config.GatewayConfig
		want       error
	}{
		{"clean_eof_in_event", toolLimitFinal + "\n", config.GatewayConfig{}, io.ErrUnexpectedEOF},
		{"missing_lf", toolLimitFinal + "\r\n\r", config.GatewayConfig{}, io.ErrUnexpectedEOF},
		{"too_many_lines", strings.Repeat("data: {}\n", 4) + "\n", config.GatewayConfig{SSEEventMaxLines: 3}, errSSETransportLimit},
		{"too_many_bytes", toolLimitProgress, config.GatewayConfig{SSEEventMaxBytes: 56}, errSSETransportLimit},
		{"line_limit", toolLimitProgress, config.GatewayConfig{MaxLineSize: 16}, errSSETransportLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newToolLimitSSEBody(io.NopCloser(strings.NewReader(tc.body)), &config.Config{Gateway: tc.cfg})
			b, err := io.ReadAll(r)
			require.ErrorIs(t, err, tc.want)
			require.Empty(t, b)
		})
	}
	const document = " \r\n" + `{"status":"completed","output":[],"usage":{"input_tokens":1}}`
	r := newToolLimitSSEBody(io.NopCloser(strings.NewReader(document)), nil)
	out, err := io.ReadAll(r)
	require.NoError(t, err)
	require.Equal(t, document, string(out))
}

// A complete event must reach its consumer without waiting for the next
// event, an upstream close or the end of the whole response.
func TestSourcesToolLimitSSEDispatchBeforeEOF(t *testing.T) {
	reader, writer := io.Pipe()
	defer func() { _ = reader.Close(); _ = writer.Close() }()
	r := newToolLimitSSEBody(reader, nil)
	const delta = "event: response.output_text.delta\ndata: " + `{"type":"response.output_text.delta","delta":"hello"}` + "\n\n"
	read := make(chan string, 1)
	go func() {
		b := make([]byte, len(delta))
		n, _ := io.ReadFull(r, b)
		read <- string(b[:n])
	}()
	_, err := io.WriteString(writer, delta)
	require.NoError(t, err)
	select {
	case got := <-read:
		require.Equal(t, delta, got)
	case <-time.After(2 * time.Second):
		t.Fatal("complete event blocked until next read")
	}
}

func TestSourcesToolLimitSSETerminalConsistency(t *testing.T) {
	for _, tc := range []struct{ event, data string }{
		{"response.completed", `{"type":"response.failed","response":{"status":"failed","error":{"code":"server_error"}}}`},
		{"response.failed", `{"type":"response.completed","response":{"status":"completed","error":{"code":"server_error"}}}`},
		{"response.done", `{"response":{"status":"completed","error":{"code":"server_error"}}}`},
	} {
		t.Run(tc.event, func(t *testing.T) {
			r := newToolLimitSSEBody(io.NopCloser(strings.NewReader("event: "+tc.event+"\ndata: "+tc.data+"\n\n")), nil)
			b, err := io.ReadAll(r)
			require.NoError(t, err)
			raw, ok := strings.CutPrefix(string(b), "event: response.failed\ndata: ")
			require.True(t, ok, string(b))
			require.Equal(t, "response.failed", gjson.Get(raw, "type").Str)
			require.Equal(t, "failed", gjson.Get(raw, "response.status").Str)
			require.Equal(t, "server_error", gjson.Get(raw, "response.error.code").Str)
		})
	}
	r := newToolLimitSSEBody(io.NopCloser(strings.NewReader("event: response.completed\ndata: [DONE]\n\n")), nil)
	b, err := io.ReadAll(r)
	require.NoError(t, err)
	require.Equal(t, "data: [DONE]\n\n", string(b))
}
