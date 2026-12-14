package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestNativeCallReferencesOnlyPreserveMatchingOpaqueIDs(t *testing.T) {
	const opaqueCallID = " call_opaque:/ "
	input := []any{
		map[string]any{"type": "item_reference", "id": "call_previous_turn"},
		map[string]any{"type": "item_reference", "id": "call_clock_item"},
		map[string]any{"type": "item_reference", "id": opaqueCallID},
		map[string]any{"type": "item_reference", "id": strings.TrimSpace(opaqueCallID)},
		map[string]any{"type": "clock_call_output", "id": "call_clock_item", "call_id": opaqueCallID, "output": "fixture"},
	}
	got := filterCodexInput(input, true)
	require.Equal(t, []any{
		map[string]any{"type": "item_reference", "id": "fc_previous_turn"},
		input[1],
		input[2],
		map[string]any{"type": "item_reference", "id": "fc_opaque:/"},
		input[4],
	}, got)
}

func TestNativeCallContinuationRequiresMatchingPairs(t *testing.T) {
	const clockCall = `{"type":"clock_call","call_id":"call_clock"}`
	const clockOutput = `{"type":"clock_call_output","call_id":"call_clock","output":"fixture"}`
	const legacyCall = `{"type":"function_call","call_id":"call_legacy","name":"lookup","arguments":"{}"}`
	const legacyOutput = `{"type":"function_call_output","call_id":"call_legacy","output":"fixture"}`
	for _, tc := range []struct {
		name  string
		items []string
		infer bool
	}{
		{"clock pair and ordinary reference", []string{clockCall, clockOutput, `{"type":"item_reference","id":"call_legacy"}`, legacyOutput}, true},
		{"ordinary output shares native call ID", []string{clockCall, clockOutput, `{"type":"function_call_output","call_id":"call_clock","output":"fixture"}`}, true},
		{"ordinary pair and clock reference", []string{legacyCall, legacyOutput, `{"type":"item_reference","id":"call_clock"}`, clockOutput}, true},
		{"both call contexts are present", []string{clockCall, clockOutput, legacyCall, legacyOutput}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{"input":[`+strings.Join(tc.items, ",")+`]}`), &body))
			require.Equal(t, tc.infer, shouldInferIngressFunctionCallOutputPreviousResponseID(
				true, 2, AnalyzeToolContinuationSignals(body), "", "resp_parent",
			))
		})
	}
}

func TestNativeCallWebSocketInfersParentForUnrelatedOrdinaryOutput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := newWSFailLoudTestConfig()
	capture := &openAIWSCaptureConn{events: [][]byte{
		[]byte(`{"type":"response.completed","response":{"id":"resp_parent","model":"gpt-6.3-astra","output":[{"type":"function_call","id":"fc_lookup","call_id":"call_lookup","name":"lookup","arguments":"{}"}]}}`),
		[]byte(`{"type":"response.completed","response":{"id":"resp_followup","model":"gpt-6.3-astra","output":[]}}`),
	}}
	pool := newOpenAIWSConnPool(cfg)
	t.Cleanup(pool.Close)
	pool.setClientDialerForTest(&openAIWSQueueDialer{conns: []openAIWSClientConn{capture}})
	svc := &OpenAIGatewayService{
		cfg: cfg, cache: &stubGatewayCache{}, openaiWSResolver: NewOpenAIWSProtocolResolver(cfg),
		toolCorrector: NewCodexToolCorrector(), openaiWSPool: pool,
	}
	account := &Account{
		ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"api_key": "fixture"},
		Extra:       map[string]any{"responses_websockets_v2_enabled": true},
	}
	server, done := startWSIngressTestServer(t, svc, account)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	client, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
	require.NoError(t, err)
	defer func() { _ = client.CloseNow() }()
	for _, turn := range []struct{ request, responseID string }{
		{`{"type":"response.create","store":false,"model":"gpt-6.3-astra","input":[{"type":"message","role":"user","content":"Start"}]}`, "resp_parent"},
		{`{"type":"response.create","store":false,"model":"gpt-6.3-astra","input":[{"type":"clock_call","call_id":"call_clock"},{"type":"clock_call_output","call_id":"call_clock","output":"fixture"},{"type":"item_reference","id":"call_lookup"},{"type":"function_call_output","call_id":"call_lookup","output":"fixture"}]}`, "resp_followup"},
	} {
		require.NoError(t, client.Write(ctx, websocket.MessageText, []byte(turn.request)))
		_, event, err := client.Read(ctx)
		require.NoError(t, err)
		require.Equal(t, turn.responseID, gjson.GetBytes(event, "response.id").String(), string(event))
	}
	require.NoError(t, client.Close(websocket.StatusNormalClosure, "done"))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	require.Len(t, capture.writes, 2)
	require.Equal(t, "resp_parent", gjson.Get(requestToJSONString(capture.writes[1]), "previous_response_id").String())
}
