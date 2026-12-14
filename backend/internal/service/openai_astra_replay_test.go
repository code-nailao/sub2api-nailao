//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAstraNativeReplayRequiresMatchingCall(t *testing.T) {
	for _, typ := range []string{"video_metadata_call", "video_read_call", "clock_call"} {
		t.Run(typ, func(t *testing.T) {
			const payload = `{"type":"response.create","previous_response_id":"resp_parent"}`
			call := json.RawMessage(`{"type":"` + typ + `","id":"opaque-item","call_id":"call_native"}`)
			output := json.RawMessage(`{"type":"` + typ + `_output","id":"opaque-result","call_id":"call_native","output":"fixture"}`)
			for _, wrong := range []json.RawMessage{
				json.RawMessage(`{"type":"function_call","call_id":"call_native"}`),
				json.RawMessage(`{"type":"` + typ + `","id":"call_native","call_id":"some-other-call"}`),
				json.RawMessage(`{"type":"item_reference","id":"call_native"}`),
			} {
				_, safe, err := buildOpenAIWSCurrentTurnRetryPayload([]byte(payload), []json.RawMessage{wrong, output}, true, "gpt-6.3-astra")
				require.NoError(t, err)
				require.False(t, safe, string(wrong))
			}
			retry, safe, err := buildOpenAIWSCurrentTurnRetryPayload([]byte(payload), []json.RawMessage{call, output}, true, "gpt-6.3-astra")
			require.NoError(t, err)
			require.True(t, safe)
			require.False(t, gjson.GetBytes(retry, "previous_response_id").Exists())
			require.JSONEq(t, `[`+string(call)+`,`+string(output)+`]`, gjson.GetBytes(retry, "input").Raw)
		})
	}
}

func TestAstraNativeReplayOpaqueIDsAndOrphans(t *testing.T) {
	for _, typ := range []string{"video_metadata_call", "video_read_call", "clock_call"} {
		t.Run(typ, func(t *testing.T) {
			const identifier = " call_native_A:/ "
			call := map[string]any{"type": typ, "id": "call_native_item", "call_id": identifier}
			output := map[string]any{"type": typ + "_output", "id": "native-result", "call_id": identifier}
			withoutCallID := map[string]any{"type": typ, "id": "item-only"}
			ref := map[string]any{"type": "item_reference", "id": identifier}
			direct := []any{call, output, withoutCallID}
			require.Equal(t, direct, filterCodexInput(direct, false))
			require.Equal(t, append(direct, ref), filterCodexInput(append(direct, ref), true))
			referenceOnly := []any{map[string]any{"type": "item_reference", "id": identifier}, output}
			require.Equal(t, referenceOnly, filterCodexInput(referenceOnly, true))

			orphan := map[string]any{"type": "function_call_output", "call_id": identifier, "output": "unrelated"}
			input := []any{call, output, ref, orphan}
			body := map[string]any{"input": input}
			require.True(t, sanitizeOpenAIResponsesOrphanToolOutputs(body, input, false))
			require.Equal(t, []any{call, output, ref}, body["input"])
			onlyResult, err := json.Marshal(map[string]any{"input": []any{output}})
			require.NoError(t, err)
			require.False(t, openAIResponsesInputMayNeedOrphanCleanup(onlyResult))
		})
	}
}

func TestAstraNativeReplayCollectorKeepsBothSidesAndTerminalOrder(t *testing.T) {
	// The event copies have no item IDs and the terminal enriches just the
	// call. The output shares its call_id but must remain a separate item.
	const call = `{"type":"clock_call","call_id":"call_opaque"}`
	const terminalCall = `{"type":"clock_call","id":"cc_fixture","call_id":"call_opaque"}`
	const output = `{"type":"clock_call_output","call_id":"call_opaque","output":"2026-01-01T00:01:00Z"}`
	const reasoning = `{"type":"reasoning","id":"rs_fixture","summary":[]}`
	const encrypted = `{"type":"reasoning","id":"rs_fixture","summary":[],"encrypted_content":"fixture"}`
	var collector openAIWSToolCallReplayCollector
	for _, item := range []string{output, call, reasoning} {
		collector.AddEvent("response.output_item.done", []byte(`{"item":`+item+`}`))
	}
	collector.AddEvent("response.completed", []byte(`{"response":{"output":[`+encrypted+`,`+terminalCall+`,`+output+`]}}`))
	want := []json.RawMessage{json.RawMessage(encrypted), json.RawMessage(terminalCall), json.RawMessage(output)}
	require.Equal(t, want, collector.Items())
	require.Equal(t, want, collector.AllItems())
}

func TestAstraNativeReplayCollectorMatchesIndexedEventWithoutID(t *testing.T) {
	const reasoning = `{"type":"reasoning","summary":[]}`
	const terminalReasoning = `{"type":"reasoning","id":"rs_fixture","summary":[],"encrypted_content":"fixture"}`
	const clock = `{"type":"clock_call","id":"cc_fixture","call_id":"call_clock"}`
	var collector openAIWSToolCallReplayCollector
	collector.AddEvent("response.output_item.done", []byte(`{"output_index":1,"item":`+reasoning+`}`))
	collector.AddEvent("response.completed", []byte(`{"response":{"output":[`+clock+`,`+terminalReasoning+`]}}`))
	require.Equal(t, []json.RawMessage{json.RawMessage(clock), json.RawMessage(terminalReasoning)}, collector.Items())
}

func TestAstraNativeReplayCollectorDoesNotUpgradeOrdinaryTurn(t *testing.T) {
	const reasoning = `{"type":"reasoning","id":"rs_fixture","summary":[]}`
	terminal := `{"type":"reasoning","id":"rs_fixture","summary":[],"encrypted_content":"` + strings.Repeat("a", 1024) + `"}`
	remaining := len(reasoning) + responsesWSBridgeHistoryItemOverhead + len("rs_fixture")
	collector := openAIWSToolCallReplayCollector{all: openAIWSReplayOutput{reserve: func(n int) bool {
		if n > remaining {
			return false
		}
		remaining -= n
		return true
	}}}
	collector.AddEvent("response.output_item.done", []byte(`{"output_index":0,"item":`+reasoning+`}`))
	collector.AddEvent("response.completed", []byte(`{"response":{"output":[`+terminal+`]}}`))
	require.False(t, collector.overflow)
	require.Equal(t, []json.RawMessage{json.RawMessage(reasoning)}, collector.AllItems())
}

func TestAstraNativeReplayVideoReadExecution(t *testing.T) {
	for _, tc := range []struct{ name, fields, want string }{
		{"client", `"video_id":"clip"`, "client"},
		{"server", `"file_id":"file_fixture"`, "server"},
		{"explicit", `"file_id":"file_fixture","execution":"server"`, "server"},
		{"ambiguous", `"video_id":"clip","file_id":"file_fixture"`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const base = `{"type":"video_read_call","id":"read-fixture","call_id":"call_read",`
			call := base + tc.fields + `}`
			var collector openAIWSToolCallReplayCollector
			collector.AddEvent("response.output_item.done", []byte(`{"item":`+call+`}`))
			require.Len(t, collector.Items(), 1)
			require.Equal(t, tc.want, gjson.GetBytes(collector.Items()[0], "execution").String())
		})
	}
}

func TestAstraNativeReplayDoesNotDuplicateResentHistory(t *testing.T) {
	const message = `{"type":"message","role":"user","content":"Read the clip"}`
	const call = `{"type":"video_read_call","id":"read-fixture","call_id":"call_read","video_id":"clip"}`
	const replayedCall = `{"type":"video_read_call","id":"read-fixture","call_id":"call_read","video_id":"clip","execution":"client"}`
	const output = `{"type":"video_read_call_output","call_id":"call_read","output":"fixture"}`
	previous := []json.RawMessage{json.RawMessage(message), json.RawMessage(replayedCall)}
	current := []json.RawMessage{json.RawMessage(message), json.RawMessage(call), json.RawMessage(output)}
	merged, exists := buildOpenAIWSReplayInputSequenceFromItems(previous, true, current, true, true)
	require.True(t, exists)
	require.Equal(t, []json.RawMessage{json.RawMessage(message), json.RawMessage(replayedCall), json.RawMessage(output)}, merged)
	require.Equal(t, call, string(current[1]))
}

func TestAstraNativeReplayDoesNotDuplicateTerminalEnrichment(t *testing.T) {
	const message = `{"type":"message","role":"user","content":"Read the clip"}`
	const reasoning = `{"type":"reasoning","id":"rs_fixture","summary":[]}`
	const enriched = `{"type":"reasoning","id":"rs_fixture","summary":[],"encrypted_content":"fixture"}`
	const read = `{"type":"video_read_call","call_id":"call_read","video_id":"clip","execution":"client"}`
	const identified = `{"type":"video_read_call","id":"read-fixture","call_id":"call_read","video_id":"clip","execution":"client"}`
	const output = `{"type":"video_read_call_output","call_id":"call_read","output":"fixture"}`
	previous := []json.RawMessage{json.RawMessage(message), json.RawMessage(enriched), json.RawMessage(identified)}
	current := []json.RawMessage{json.RawMessage(message), json.RawMessage(reasoning), json.RawMessage(read), json.RawMessage(output)}
	merged, exists := buildOpenAIWSReplayInputSequenceFromItems(previous, true, current, true, true)
	require.True(t, exists)
	require.Equal(t, append(previous, json.RawMessage(output)), merged)

	// A matching item ID alone is insufficient if the client changed content.
	current[1] = json.RawMessage(`{"type":"reasoning","id":"rs_fixture","summary":[{"type":"summary_text","text":"new"}]}`)
	merged, _ = buildOpenAIWSReplayInputSequenceFromItems(previous, true, current, true, true)
	require.Contains(t, merged, current[1])
}

func TestAstraNativeReplayWebSocketVideo(t *testing.T) {
	const user = `{"type":"message","role":"user","content":[{"type":"input_video_reference","execution":"client","video_id":"clip"}]}`
	const metadata = `{"type":"video_metadata_call","id":"meta-item","call_id":"call_meta","execution":"client","video_id":"clip"}`
	const metadataOutput = `{"type":"video_metadata_call_output","id":"meta-result","call_id":"call_meta","execution":"client","output":{"width":16,"height":16,"duration_seconds":2,"source_fps":1,"has_audio":true}}`
	const reasoning = `{"type":"reasoning","id":"rs_fixture","summary":[],"encrypted_content":"fixture"}`
	const read = `{"type":"video_read_call","id":"read-item","call_id":"call_read","video_id":"clip","start_seconds":0,"end_seconds":1,"modalities":["frames","audio"],"frames":{"fps":1},"compression":0.05,"status":"completed"}`
	replayRead := `{"execution":"client",` + read[1:]
	const readOutput = `{"type":"video_read_call_output","id":"read-result","call_id":"call_read","execution":"client","status":"completed","output":{"frames":[{"timestamp_seconds":0.5,"image_url":"data:image/png;base64,AA=="}],"audio":{"start_seconds":0,"audio_url":"data:audio/wav;base64,AA=="}}}`
	const answer = `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"fixture"}]}`
	const followup = `{"type":"message","role":"user","content":[{"type":"input_text","text":"Continue"}]}`
	runAstraNativeWSReplay(t, `[{"type":"video_read","execution":"client"}]`, []astraNativeWSReplayTurn{
		{input: user, output: metadata, wantInput: user},
		{input: `{"type":"item_reference","id":"meta-item"},` + metadataOutput, output: reasoning + "," + read, earlyItem: read,
			wantInput: strings.Join([]string{user, metadata, metadataOutput}, ",")},
		{input: `{"type":"item_reference","id":"call_read"},{"type":"function_call_output","call_id":"call_read","output":"not a video result"},` + readOutput,
			output: answer, wantInput: strings.Join([]string{user, metadata, metadataOutput, reasoning, replayRead, readOutput}, ",")},
		{parent: "resp_3", input: followup, wantInput: strings.Join([]string{user, metadata, metadataOutput, reasoning, replayRead, readOutput, answer, followup}, ",")},
	})
}

func TestAstraNativeReplayWebSocketKeepsPendingFunctionForLaterTurn(t *testing.T) {
	const user = `{"type":"message","role":"user","content":[{"type":"input_video_reference","execution":"client","video_id":"clip"}]}`
	const video = `{"type":"video_metadata_call","id":"meta-item","call_id":"call_meta","execution":"client","video_id":"clip"}`
	const function = `{"type":"function_call","id":"fc_fixture","call_id":"call_function","name":"lookup","arguments":"{}"}`
	const metadata = `{"type":"video_metadata_call_output","call_id":"call_meta","execution":"client","output":{"width":16,"height":16,"duration_seconds":2,"source_fps":1,"has_audio":false}}`
	const functionOutput = `{"type":"function_call_output","call_id":"call_function","output":"fixture"}`
	runAstraNativeWSReplay(t, `[{"type":"video_read","execution":"client"},{"type":"function","name":"lookup","parameters":{"type":"object"}}]`, []astraNativeWSReplayTurn{
		{input: user, output: video + "," + function, wantInput: user},
		{input: metadata, wantInput: strings.Join([]string{user, video, metadata}, ",")},
		{input: functionOutput, wantInput: strings.Join([]string{user, video, function, metadata, functionOutput}, ",")},
	})
}

func TestAstraNativeReplayWebSocketBridgeResolvesOrdinaryReferenceBesideClock(t *testing.T) {
	const user = `{"type":"message","role":"user","content":"Start"}`
	const function = `{"type":"function_call","id":"fc_fixture","call_id":"call_function","name":"lookup","arguments":"{}"}`
	const functionOutput = `{"type":"function_call_output","call_id":"call_function","output":"fixture"}`
	const clock = `{"type":"clock_call","id":"cc_fixture","call_id":"call_clock"}`
	const clockOutput = `{"type":"clock_call_output","id":"cco_fixture","call_id":"call_clock","output":"2026-01-01T01:00:00Z"}`
	const ref = `{"type":"item_reference","id":"call_function"}`
	runAstraNativeWSReplay(t, `[{"type":"clock"},{"type":"function","name":"lookup","parameters":{"type":"object"}}]`, []astraNativeWSReplayTurn{
		{input: user, output: function, wantInput: user},
		{input: strings.Join([]string{clock, clockOutput, ref, functionOutput}, ","),
			wantInput: strings.Join([]string{user, function, clock, clockOutput, functionOutput}, ",")},
	})
}

func TestAstraNativeReplayWebSocketHostedClock(t *testing.T) {
	const ask = `{"type":"message","role":"user","content":[{"type":"input_text","text":"Start"}]}`
	const deadline = `{"type":"reasoning_deadline","id":"rd_fixture","deadline":"2026-01-02T00:00:00Z","reason":"activated"}`
	const reminder = `{"type":"current_time_reminder","id":"ctr_fixture","current_time":"2026-01-01T00:00:00Z"}`
	const call = `{"type":"clock_call","id":"cc_fixture","call_id":"call_clock"}`
	const output = `{"type":"clock_call_output","id":"cco_fixture","call_id":"call_clock","output":"2026-01-01T01:00:00Z"}`
	const reasoning = `{"type":"reasoning","id":"rs_fixture","summary":[],"encrypted_content":"fixture"}`
	const followup = `{"type":"message","role":"user","content":[{"type":"input_text","text":"Continue"}]}`
	clockHistory := strings.Join([]string{deadline, reminder, call, output, reasoning}, ",")
	runAstraNativeWSReplay(t, `[{"type":"clock"}]`, []astraNativeWSReplayTurn{
		{input: ask, output: clockHistory, wantInput: ask},
		{parent: "resp_1", input: followup, wantInput: strings.Join([]string{ask, clockHistory, followup}, ",")},
	})
}

type astraNativeWSReplayTurn struct {
	parent, input, output, earlyItem, wantInput string
}

func runAstraNativeWSReplay(t *testing.T, tools string, turns []astraNativeWSReplayTurn) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	upstream := &httpUpstreamRecorder{}
	for i, turn := range turns {
		var stream strings.Builder
		if turn.earlyItem != "" {
			fmt.Fprintf(&stream, "data: {\"type\":\"response.output_item.done\",\"item\":%s}\n\n", turn.earlyItem)
		}
		fmt.Fprintf(&stream, `data: {"type":"response.completed","response":{"id":"resp_%d","model":"gpt-6.3-astra","status":"completed","output":[%s],"usage":{"input_tokens":1,"output_tokens":1}}}`+"\n\n", i+1, turn.output)
		upstream.responses = append(upstream.responses, &http.Response{StatusCode: http.StatusOK,
			Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(stream.String()))})
	}
	cfg := newWSFailLoudTestConfig()
	cfg.Gateway.OpenAIWS.HTTPBridgeEnabled = true
	cfg.Gateway.OpenAIWS.HTTPBridgeThresholdBytes = 1
	svc := &OpenAIGatewayService{
		cfg: cfg, httpUpstream: upstream, cache: &stubGatewayCache{},
		openaiWSResolver: NewOpenAIWSProtocolResolver(cfg), toolCorrector: NewCodexToolCorrector(),
	}
	account := &Account{
		ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 1, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"access_token": "fixture"},
		Extra:       map[string]any{"responses_websockets_v2_enabled": true},
	}
	server, done := startWSIngressTestServer(t, svc, account)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
	require.NoError(t, err)
	defer func() { _ = client.CloseNow() }()
	for i, turn := range turns {
		req := fmt.Sprintf(`{"type":"response.create","store":false,"model":"gpt-6.3-astra","previous_response_id":%q,"tools":%s,"input":[%s]}`, turn.parent, tools, turn.input)
		require.NoError(t, client.Write(ctx, websocket.MessageText, []byte(req)))
		if turn.earlyItem != "" {
			_, early, err := client.Read(ctx)
			require.NoError(t, err)
			require.JSONEq(t, turn.earlyItem, gjson.GetBytes(early, "item").Raw)
		}
		_, event, err := client.Read(ctx)
		require.NoError(t, err)
		require.Equal(t, fmt.Sprintf("resp_%d", i+1), gjson.GetBytes(event, "response.id").String(), string(event))
		require.JSONEq(t, "["+turn.output+"]", gjson.GetBytes(event, "response.output").Raw)
	}
	require.NoError(t, client.Close(websocket.StatusNormalClosure, "done"))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	require.Len(t, upstream.bodies, len(turns))
	for i, body := range upstream.bodies {
		require.False(t, gjson.GetBytes(body, "previous_response_id").Exists())
		require.JSONEq(t, tools, gjson.GetBytes(body, "tools").Raw)
		require.JSONEq(t, "["+turns[i].wantInput+"]", gjson.GetBytes(body, "input").Raw, "turn %d", i+1)
	}
}
