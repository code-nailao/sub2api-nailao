//go:build unit

package service

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSourcesResponsesWriterDiscardsUncommittedContent(t *testing.T) {
	t.Parallel()
	var abandoned, next bytes.Buffer
	caller := bufio.NewWriterSize(&abandoned, 8192)
	w := takeResponsesWriter(caller)
	require.NotSame(t, caller, w)
	_, err := w.WriteString("uncommitted")
	require.NoError(t, err)
	releaseResponsesWriter(w)
	require.Zero(t, caller.Buffered())
	require.Empty(t, abandoned.Bytes())

	_, closed := io.Pipe()
	require.NoError(t, closed.Close())
	short := takeResponsesWriter(closed)
	_, err = short.WriteString("partial")
	require.NoError(t, err)
	require.Error(t, short.Flush())
	releaseResponsesWriter(short)

	fresh := takeResponsesWriter(&next)
	defer releaseResponsesWriter(fresh)
	require.Zero(t, fresh.Buffered())
	require.Equal(t, make([]byte, fresh.Size()), fresh.AvailableBuffer()[:fresh.Available()])
	_, err = fresh.WriteString("complete")
	require.NoError(t, err)
	require.NoError(t, fresh.Flush())
	require.Equal(t, "complete", next.String())
	require.Empty(t, abandoned.Bytes())
}

func TestSourcesResponsesStreamFrameClassification(t *testing.T) {
	const kind = "response.output_text.delta"
	for _, tc := range []struct {
		name, header, data string
		plain              bool
	}{
		{"text", kind, `{"delta":"示例","type":"response.output_text.delta","response_id":"resp_a","content_index":0,"output_index":1,"sequence_number":3,"logprobs":[],"obfuscation":"x"}`, true},
		{"empty", "", `{"type":"response.output_text.delta","delta":""}`, true},
		{"escaped", "", `{"type":"response.output_text.delta","delta":"a\n\"b\"\\c"}`, true},
		{"reasoning", "", `{"type":"response.reasoning_summary_text.delta","delta":"x","summary_index":1}`, true},
		{"nested text", kind, `{"type":"response.output_text.delta","delta":"}{\"usage\":1}"}`, true},
		{"header only", kind, `{"delta":"x"}`, false},
		{"conflicting header", "response.failed", `{"type":"response.output_text.delta","delta":"x"}`, false},
		{"duplicate", "", `{"type":"response.output_text.delta","delta":"x","delta":"y"}`, false},
		{"identity", "", `{"type":"response.output_text.delta","delta":"x","response_id":"resp_a","response_id":"resp_b"}`, false},
		{"escaped key", "", `{"type":"response.output_text.delta","delta":"x","u\u0073age":{}}`, false},
		{"surrogate", "", `{"type":"response.output_text.delta","delta":"\udfff"}`, false},
		{"type mismatch", "", `{"type":"response.output_text.delta","delta":null}`, false},
		{"index overflow", "", `{"type":"response.output_text.delta","delta":"x","output_index":9223372036854775808}`, false},
		{"tool", "", `{"type":"response.function_call_arguments.delta","delta":"x"}`, false},
		{"truncated", "", `{"type":"response.output_text.delta","delta":"x"`, false},
		{"concatenated", "", `{"type":"response.output_text.delta","delta":"x"}{"type":"response.failed"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event, delta, plain := responsesStreamData(tc.data, tc.header, &streamDeltaIDs{})
			require.Equal(t, tc.plain, plain)
			require.Equal(t, effectiveOpenAISSEEventType([]byte(tc.data), tc.header), event)
			if plain {
				var decoded apicompat.ResponsesStreamEvent
				require.NoError(t, json.Unmarshal([]byte(tc.data), &decoded))
				require.Equal(t, decoded.Delta, delta)
				require.Equal(t, delta != "", openAIStreamDataStartsClientOutput(tc.data, event))
				require.Equal(t, delta != "", openAIStreamDataStartsVisibleOutput(tc.data, event))
			}
		})
	}
	for _, name := range []string{"data", "error", "usage", "response", "status", "model", "service_tier", "tool_calls", "unknown"} {
		_, _, plain := responsesStreamData(`{"type":"response.output_text.delta","delta":"a","`+name+`":{}}`, "", &streamDeltaIDs{})
		require.False(t, plain, name)
	}
}

func TestSourcesResponsesStreamFrameObservers(t *testing.T) {
	const data = `{"type":"response.output_text.delta","delta":"x"}`
	event, _, plain := responsesStreamData(data, "", &streamDeltaIDs{})
	observer := &upstreamResponseModelObserver{team: &teamRequest{}}
	observer.observeResponsesStream(data, event, plain)
	require.True(t, observer.team.visibleOutput)
	observer.team = nil
	observer.observeResponsesStream(`{"type":"response.created","response":{"mo\u0064el":"first"}}`, "response.created", false)
	require.Equal(t, "first", observer.Model())

	// A key that survives a frame must not retain mutable transport bytes.
	payload := []byte(`{"type":"response.output_item.done","item":{"type":"web_search_call","id":"item_a"}}`)
	count, keys := countGrokNativeSearchCallsInSSEDataWithKeys(payload)
	require.Equal(t, 1, count)
	clear(payload)
	require.Equal(t, []string{"item_a"}, keys)
	require.True(t, responsesStreamMayHaveImage(`{"data":[{"b64_js\u006fn":"YQ=="}]}`))
}

func TestSourcesResponsesStreamFrameRebuild(t *testing.T) {
	const terminal = `{"type":"response.completed","response":{"output":[]}}`
	const completed = `{"type":"response.completed","response":{"output":[{"type":"message","content":[]}]}}`
	const tool = "response.function_call_arguments.delta"
	for _, size := range []int{0, 1, responsesTextPrefixLimit - 1, responsesTextPrefixLimit, responsesTextPrefixLimit + 1} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			buffered, original := apicompat.NewBufferedResponseAccumulator(), apicompat.NewBufferedResponseAccumulator()
			items := newResponsesStreamOutputItems()
			defer items.releaseText()
			const text = "response.output_text.delta"
			events := []apicompat.ResponsesStreamEvent{
				{Type: text, Delta: strings.Repeat("a", size)},
				{Type: "response.reasoning_summary_text.delta", Delta: "summary"},
				{Type: "response.output_item.added", OutputIndex: 1, Item: &apicompat.ResponsesOutput{Type: "function_call", Name: "sample", CallID: "call_a"}},
				{Type: tool, OutputIndex: 1, Delta: "{}"},
				{Type: text, Delta: "b"},
				{Type: text, Delta: "结尾\n"},
			}
			for i := range events {
				original.ProcessEvent(&events[i])
				items.accumulate(buffered, &events[i])
				if i == 0 {
					wire, changed := normalizeResponsesStreamingTerminalOutput([]byte(completed), buffered, items, nil)
					require.False(t, changed)
					require.Equal(t, completed, string(wire))
				}
			}
			for i := 0; i < 2; i++ {
				got, changed := normalizeResponsesStreamingTerminalOutput([]byte(terminal), buffered, items, nil)
				expected, wantChanged := normalizeResponsesStreamingTerminalOutput([]byte(terminal), original, nil, nil)
				require.Equal(t, wantChanged, changed)
				require.Equal(t, expected, got)
			}
			require.Nil(t, items.text)
		})
	}
}

func TestSourcesResponsesStreamFrameDoneItemOwnership(t *testing.T) {
	const envelope = `{"type":"response.output_item.done","item":`
	for _, padding := range []int{0, 16384} {
		item := `{"type":"message","extra":"` + strings.Repeat("x", 8192) + `"}`
		wire := envelope + item + `,"padding":"` + strings.Repeat("z", padding) + `"}`
		items := newResponsesStreamOutputItems()
		items.observeLine(wire)
		got, ok := items.BuildOutput()
		require.True(t, ok)
		require.Equal(t, "["+item+"]", string(got))

		// The byte-slice entry point still accepts a reusable caller buffer.
		scratch := []byte(wire)
		items.Observe(scratch)
		clear(scratch)
		got, ok = items.BuildOutput()
		require.True(t, ok)
		require.Equal(t, "["+item+"]", string(got))
	}
}

type responsesFrameSink struct {
	*httptest.ResponseRecorder
	start time.Time
	first time.Duration
	cut   int
}

func (w *responsesFrameSink) Flush() {
	w.ResponseRecorder.Flush()
	if w.cut == 0 && bytes.Contains(w.Body.Bytes(), []byte(`"delta":"first"`)) && bytes.HasSuffix(w.Body.Bytes(), []byte("\n\n")) {
		w.first = time.Since(w.start)
		w.cut = w.Body.Len()
	}
}

func responsesFrameFixture(n int, tool bool) string {
	var wire, text strings.Builder
	wire.WriteString("event: response.output_text.delta\n" + `data: {"type":"response.output_text.delta","delta":"first"}` + "\n\n")
	text.WriteString("first")
	for i := 0; i < n; i++ {
		piece := fmt.Sprintf("片段-%d ", i)
		fmt.Fprintf(&wire, "event: response.output_text.delta\n"+`data: {"type":"response.output_text.delta","item_id":"msg_a","output_index":0,"content_index":0,"delta":"%s","sequence_number":%d}`+"\n\n", piece, i+1)
		text.WriteString(piece)
	}
	output := `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"` + text.String() + `"}]}`
	if tool {
		const call = `{"type":"function_call","name":"sample","call_id":"call_a","arguments":"{}","status":"completed"}`
		wire.WriteString(`data: {"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","name":"sample","call_id":"call_a"}}` + "\n\n")
		wire.WriteString(`data: {"type":"response.function_call_arguments.delta","output_index":1,"delta":"{}"}` + "\n\n")
		wire.WriteString(`data: {"type":"response.output_item.done","output_index":1,"item":` + call + "}\n\n")
		output += "," + call
	}
	wire.WriteString(`data: {"type":"response.completed","response":{"id":"resp_a","created_at":1,"status":"completed","output":[` + output + `],"usage":{"input_tokens":7,"output_tokens":5}}}` + "\n\n")
	return wire.String()
}

// Exercise the same service boundary with and without the reader goroutine.
// A long stream crosses both scanner and short-line storage boundaries.
func runResponsesFrameFixture(tb testing.TB, mode, wire string) (time.Duration, time.Duration) {
	tb.Helper()
	svc := newOpenAIImageGenerationControlTestService(nil)
	if mode == "async" {
		svc.cfg.Gateway.StreamDataIntervalTimeout = 30
	}
	account := newOpenAIImageGenerationControlTestAccount()
	w := &responsesFrameSink{ResponseRecorder: httptest.NewRecorder()}
	w.Body.Grow(len(wire))
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	resp := &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: io.NopCloser(strings.NewReader(wire)),
	}
	var usage *OpenAIUsage
	var first *int
	var id string
	ctx := tb.Context()
	w.start = time.Now()
	if mode == "pass" {
		r, err := svc.handleStreamingResponsePassthrough(ctx, resp, c, account, w.start, "model", "model")
		if err != nil || r == nil {
			tb.Fatal("unexpected passthrough error")
		}
		usage, first, id = r.usage, r.firstTokenMs, r.responseID
	} else {
		r, err := svc.handleStreamingResponse(ctx, resp, c, account, w.start, "model", "model")
		if err != nil || r == nil {
			tb.Fatal("unexpected streaming error")
		}
		usage, first, id = r.usage, r.firstTokenMs, r.responseID
	}
	elapsed := time.Since(w.start)
	if usage == nil || usage.InputTokens != 7 || usage.OutputTokens != 5 || id != "resp_a" ||
		first == nil || w.cut != strings.Index(wire, "\n\n")+2 || w.first > elapsed ||
		w.Code != http.StatusOK || string(w.Body.Bytes()) != wire {
		tb.Fatal("stream output, first flush, identity or token mismatch")
	}
	return w.first, elapsed
}

func TestSourcesResponsesStreamFrameDelivery(t *testing.T) {
	for _, mode := range []string{"sync", "async", "pass"} {
		t.Run(mode, func(t *testing.T) {
			runResponsesFrameFixture(t, mode, responsesFrameFixture(1024, true))
		})
	}
}

func TestSourcesResponsesStreamFrameExtensions(t *testing.T) {
	const start = `data: {"type":"response.output_text.delta","delta":"mapped"}` + "\n\n"
	const usage = `data: {"type":"response.output_text.delta","model":"mapped","delta":"x","data":[{"b64_json":"YQ=="}],"usage":{"input_tokens":7,"output_tokens":2}}` + "\n\n"
	const item = `{"type":"web_search_call","id":"item_a","status":"completed"}`
	const tool = `data: {"type":"response.output_item.done","item":` + item + "}\n\n"
	const success = `data: {"type":"response.completed","response":{"id":"resp_a","created_at":1,"model":"other","status":"completed","output":[` + item + `],"usage":{"input_tokens":0,"output_tokens":0}}}` + "\n\n"
	const failure = `data: {"type":"response.failed","response":{"status":"failed","error":{"code":"upstream_error","message":"synthetic failure"}}}` + "\n\n"
	for _, mode := range []string{"sync", "async", "pass"} {
		for _, tc := range []struct {
			name, terminal string
		}{{"success", success}, {"failed", failure}, {"truncated", `data: {"type":"response.compl`}} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				svc := newOpenAIImageGenerationControlTestService(nil)
				if mode == "async" {
					svc.cfg.Gateway.StreamDataIntervalTimeout = 30
				}
				c, w := newOpenAIImageGenerationControlTestContext(true, "synthetic")
				account := newOpenAIImageGenerationControlTestAccount()
				resp := &http.Response{
					StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
					Body: io.NopCloser(strings.NewReader(start + usage + tool + tc.terminal)),
				}
				var err error
				var observed *OpenAIUsage
				var images int
				if mode == "pass" {
					var r *openaiStreamingResultPassthrough
					r, err = svc.handleStreamingResponsePassthrough(t.Context(), resp, c, account, time.Now(), "client", "mapped")
					require.NotNil(t, r)
					observed, images = r.usage, r.imageCount
				} else {
					var r *openaiStreamingResult
					r, err = svc.handleStreamingResponse(t.Context(), resp, c, account, time.Now(), "client", "mapped")
					require.NotNil(t, r)
					require.Equal(t, 1, r.searchCount)
					observed, images = r.usage, r.imageCount
				}
				if tc.name == "success" {
					require.NoError(t, err)
					require.True(t, observedUpstreamResponseModelConflict(c))
					require.Equal(t, "other", observedUpstreamResponseModel(c))
				} else {
					require.Error(t, err)
					var retry *UpstreamFailoverError
					require.NotErrorAs(t, err, &retry)
				}
				require.Equal(t, 7, observed.InputTokens)
				require.Equal(t, 2, observed.OutputTokens)
				require.Equal(t, 1, images)
				require.Contains(t, w.Body.String(), `"model":"client"`)
				require.Contains(t, w.Body.String(), `"delta":"mapped"`)
			})
		}
	}
}

// Standard ns/op and allocations include the HTTP fixture and verification.
// first-ns/op and service-ns/op measure only the gateway invocation.
func BenchmarkSourcesResponsesStreamFrame(b *testing.B) {
	previous := gin.Mode()
	gin.SetMode(gin.TestMode)
	b.Cleanup(func() { gin.SetMode(previous) })
	for _, mode := range []string{"sync", "async", "pass"} {
		for _, tc := range []struct {
			name string
			n    int
			tool bool
		}{{"short", 8, false}, {"long", 256, false}, {"tool", 64, true}} {
			b.Run(mode+"/"+tc.name, func(b *testing.B) {
				wire := responsesFrameFixture(tc.n, tc.tool)
				var first, elapsed time.Duration
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					visible, total := runResponsesFrameFixture(b, mode, wire)
					first += visible
					elapsed += total
				}
				b.StopTimer()
				b.ReportMetric(float64(first.Nanoseconds())/float64(b.N), "first-ns/op")
				b.ReportMetric(float64(elapsed.Nanoseconds())/float64(b.N), "service-ns/op")
				b.ReportMetric(float64(b.N)/elapsed.Seconds(), "responses/s")
			})
		}
	}
}

func TestSourcesResponsesStreamFrameCompact(t *testing.T) {
	const kind = "response.output_text.delta"
	// A compact delta can contain commas, braces, keys, and non-ASCII text.
	// A different ordering of the fields must not affect its classification.
	for _, wire := range []string{
		`{"type":"response.output_text.delta","delta":"你好, {data}: "}`,
		`{"content_index":0,"delta":"first","item_id":"msg_one","response_id":"resp_one","type":"response.output_text.delta","sequence_number":123}`,
		`{"type":"response.reasoning_summary_text.delta","summary_index":2,"delta":"a:b,c","obfuscation":".."}`,
	} {
		var payload struct {
			Type  string
			Delta string
		}
		require.NoError(t, json.Unmarshal([]byte(wire), &payload))
		name, text, ok := compactStreamText(wire, &streamDeltaIDs{})
		require.True(t, ok)
		require.Equal(t, payload.Type, name)
		require.Equal(t, payload.Delta, text)
		ev, value, plain := responsesStreamData(wire, name, &streamDeltaIDs{})
		require.True(t, plain)
		require.Equal(t, name, ev)
		require.Equal(t, text, value)
		_, _, plain = responsesStreamData(wire, "response.failed", &streamDeltaIDs{})
		require.False(t, plain)
	}
	for _, wire := range []string{
		`{"type":"response.output_text.delta","delta":"x","usage":{}}`,
		`{"delta":"x","type":"response.output_text.delta","delta":"y"}`,
		`{"delta":"x","type":"response.output_text.delta","output_index":"1"}`,
		`{"delta":true,"type":"response.output_text.delta"}`,
		`{"delta":"x","type":"response.output_text.delta","nested":{"delta":"other"}}`,
		`{"delta":"x","type":"response.output_text.delta","item_id":"a","item_id":"b"}`,
		`{"delta":"x","type":"response.output_text.delta","output_index":0.2}`,
		`{"delta":"x","type":"response.output_text.delta","response_id":null}`,
	} {
		_, _, ok := compactStreamText(wire, &streamDeltaIDs{})
		require.False(t, ok)
		_, _, ok = responsesStreamData(wire, kind, &streamDeltaIDs{})
		require.False(t, ok)
	}
	for _, n := range []int{1, 7, 8, 9, 17, 96} {
		runResponsesFrameFixture(t, "async", responsesFrameFixture(n, n%2 == 1))
	}
}

func TestSourcesResponsesStreamFrameAliasEquivalence(t *testing.T) {
	const valid = `{"type":"response.output_text.delta","item_id":"msg_one","response_id":"resp_one","delta":"a"}`
	const terminal = `{"type":"response.completed","response":{"status":"completed","id":"resp_one","output":[{"type":"message","role":"assistant","id":"msg_one","status":"completed"}]}}`
	// 0 rejects both, 1 preserves the response only, 2 preserves both.
	for _, tc := range []struct {
		name, header, wire string
		plain              bool
		want               int
	}{
		{"repeat", "", valid, true, 2},
		{"reordered", "", `{"item_id":"msg_one","delta":"a","response_id":"resp_one","type":"response.output_text.delta"}`, true, 2},
		{"spaced", "", `{"type":"response.output_text.delta", "delta":"a", "item_id":"msg_one", "response_id":"resp_one","logprobs":[]}`, true, 2},
		{"no IDs", "", `{"type":"response.output_text.delta","delta":"x"}`, true, 2},
		{"empty IDs", "", `{"type":"response.output_text.delta","delta":"","item_id":"","response_id":""}`, true, 2},
		{"new response", "", strings.Replace(valid, "resp_one", "resp_two", 1), true, 0},
		{"new message", "", strings.Replace(valid, "msg_one", "msg_two", 1), true, 1},
		{"wrong namespace", "", strings.Replace(valid, "msg_one", "resp_one", 1), true, 1},
		{"unsafe", "", strings.Replace(valid, "resp_one", "resp_token_invalid", 1), true, 0},
		{"oversized", "", strings.Replace(valid, "resp_one", "resp_"+strings.Repeat("a", 124), 1), true, 0},
		{"reasoning item", "", `{"type":"response.reasoning_summary_text.delta","delta":"a","item_id":"msg_other","response_id":"resp_one"}`, true, 2},
		{"reasoning response", "", `{"type":"response.reasoning_summary_text.delta","delta":"a","response_id":"resp_other"}`, true, 0},
		{"client tool", "", `{"type":"response.function_call_arguments.delta","delta":"x","item_id":"msg_other","response_id":"resp_one"}`, false, 2},
		{"tool conflict", "", `{"type":"response.function_call_arguments.delta","delta":"x","response_id":"resp_other"}`, false, 0},
		{"extension", "", strings.Replace(valid, `"delta"`, `"usage":{"output_tokens":1},"delta"`, 1), false, 2},
		{"nested response", "", strings.Replace(valid, `"delta"`, `"response":{"id":"resp_other"},"delta"`, 1), false, 0},
		{"duplicate same", "", strings.Replace(valid, `"delta"`, `"response_id":"resp_one","delta"`, 1), false, 0},
		{"duplicate different", "", strings.Replace(valid, `"delta"`, `"item_id":"msg_other","delta"`, 1), false, 0},
		{"escaped duplicate", "", strings.Replace(valid, `"delta"`, `"item_\u0069d":"msg_one","delta"`, 1), false, 0},
		{"escaped conflict", "", strings.Replace(valid, `"msg_one"`, `"msg_\u0074wo"`, 1), false, 1},
		{"invalid ID type", "", strings.Replace(valid, `"resp_one"`, `true`, 1), false, 0},
		{"invalid JSON", "", valid[:len(valid)-1], false, 0},
		{"header conflict", "response.failed", valid, false, 0},
		{"over timing limit", "", strings.Replace(valid, `"a"`, `"`+strings.Repeat("b", maxTimingFrameBytes)+`"`, 1), true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observe := func(fast bool) int {
				var snapshot timing.Snapshot
				defer timing.Register(func(s timing.Snapshot) { snapshot = s })()
				ctx, r := timing.Start(t.Context())
				account := &Account{ID: 3}
				r.BeginForward(account.ID, time.Now(), nil)
				r.BeginHTTP(httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil), time.Now())
				r.EndHTTP(http.StatusOK, "trace", 1)
				r.BindResponseOwner(1, 2, account.ID)
				a := r.ResultAliases()
				scope := newResponseAliasScope(a, nil, account, nil)
				if !fast {
					scope.attempt = nil
				} // no reuse in the full parser
				var ids streamDeltaIDs
				for i, wire := range []string{valid, valid, tc.wire, valid} {
					header := ""
					if i == 2 {
						header = tc.header
					}
					event, _, plain := responsesStreamData(wire, header, &ids)
					if i == 2 {
						require.Equal(t, tc.plain, plain)
					}
					if fast {
						observeStreamAliases(a, scope, event, header, []byte(wire), plain, ids)
					} else {
						observeAliasEvent(a, scope, event, header, []byte(wire))
					}
					a.Dispatch()
				}
				observeAliasEvent(a, scope, "response.completed", "", []byte(terminal))
				root := parseRawJSONView([]byte(terminal))
				observeTerminalAliases(a, scope, "response.completed", root, root.Get("response"))
				a.Dispatch()
				r.Terminal(timing.Completed, false)
				a.Confirm()
				r.EndForward("client:fixture", true, false, false)
				r.Finish(ctx, timing.Final{UserID: 1, APIKeyID: 2, AccountID: account.ID, StatusCode: http.StatusOK, Stream: true})
				require.Len(t, snapshot.Attempts, 1)
				got := snapshot.Attempts[0]
				if got.ResponseIDDigest == "" {
					require.Empty(t, got.MessageIDDigest)
					return 0
				}
				require.Equal(t, timing.ResultIDDigest("resp_one"), got.ResponseIDDigest)
				if got.MessageIDDigest == "" {
					return 1
				}
				require.Equal(t, timing.ResultIDDigest("msg_one"), got.MessageIDDigest)
				return 2
			}
			require.Equal(t, tc.want, observe(false))
			require.Equal(t, tc.want, observe(true))
		})
	}
}

func TestSourcesResponsesStreamFrameAliasScope(t *testing.T) {
	defer timing.Register(func(timing.Snapshot) {})()
	ctx, r := timing.Start(t.Context())
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil)
	account := &Account{ID: 3, Credentials: map[string]any{}}
	r.BeginForward(account.ID, time.Now(), nil)
	begin := func() *timing.ResultAliases {
		r.BeginHTTP(req, time.Now())
		r.EndHTTP(http.StatusOK, "trace", 1)
		r.BindResponseOwner(1, 2, account.ID)
		return r.ResultAliases()
	}
	a := begin()
	scope := newResponseAliasScope(a, nil, account, nil)
	for _, message := range []bool{true, false} {
		id := "resp_fixture"
		if message {
			id = "msg_fixture"
		}
		want := timing.ResultIDDigest(id)
		require.NotEmpty(t, want)
		require.Equal(t, want, scope.streamDigest(a, id, message))
		require.Equal(t, want, scope.streamDigest(a, id, message))
		for _, field := range []string{"api_key", "access_token", "refresh_token", "id_token", "client_secret"} {
			account.Credentials[field] = " fixture "
			require.Empty(t, scope.streamDigest(a, id, message))
			delete(account.Credentials, field)
		}
		scope.clientKey = "fixture"
		require.Empty(t, scope.streamDigest(a, id, message))
		scope.clientKey, scope.bearer = "", "fixture"
		require.Empty(t, scope.streamDigest(a, id, message))
		scope.bearer = ""
		require.Equal(t, want, scope.streamDigest(a, id, message))
	}
	// The transport can retry even when account identity stays the same.
	for _, id := range []int64{3, 4} {
		if id != account.ID {
			r.EndForward("", false, true, false)
			account = &Account{ID: id, Credentials: map[string]any{}}
			r.BeginForward(account.ID, time.Now(), nil)
		}
		next := begin()
		require.NotNil(t, next)
		require.NotSame(t, a, next)
		require.Empty(t, scope.streamDigest(next, "resp_fixture", false))
		fresh := newResponseAliasScope(next, nil, account, nil)
		require.NotNil(t, fresh)
		require.Empty(t, fresh.response)
		require.Empty(t, fresh.message)
		require.Equal(t, timing.ResultIDDigest("resp_new"), fresh.streamDigest(next, "resp_new", false))
		require.Empty(t, fresh.streamDigest(next, "msg_bad.id", true))
		require.Empty(t, fresh.message)
		a, scope = next, fresh
	}
}
