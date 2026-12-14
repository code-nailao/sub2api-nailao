//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const (
	wsIDStart = `{"type":"response.created","id":"evt_wrong","response":{"id":"resp_real","created_at":1700000000}}`
	wsIDEnd   = `{"type":"response.completed","sequence_number":7,"response":{"status":"completed","model":"gpt-5.1","service_tier":"default","usage":{"input_tokens":11,"output_tokens":2,"total_tokens":13}}}`
	wsIDInput = `{"type":"response.create","model":"gpt-5.1","stream":true,"input":"test"}`
)

func sourcesIDPoolService(conn *openAIWSCaptureConn) (*OpenAIGatewayService, *Account) {
	cfg := passthroughLifecycleConfig()
	cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = false
	cfg.Gateway.OpenAIWS.MaxConnsPerAccount = 1
	cfg.Gateway.OpenAIWS.MaxIdlePerAccount = 1
	cfg.Gateway.OpenAIWS.QueueLimitPerConn = 8
	svc := newPassthroughLifecycleService(cfg, nil)
	svc.openaiWSPool = newOpenAIWSConnPool(cfg)
	svc.openaiWSPool.setClientDialerForTest(&openAIWSCaptureDialer{conn: conn})
	acct := passthroughLifecycleAccount()
	acct.Extra = map[string]any{"responses_websockets_v2_enabled": true}
	return svc, acct
}

func requireSourcesWSTerminal(t *testing.T, data []byte, result *OpenAIForwardResult, id string) {
	t.Helper()
	require.NotNil(t, result)
	require.Equal(t, "gpt-5.1", result.UpstreamResponseModel)
	require.Equal(t, 11, result.Usage.InputTokens)
	require.Equal(t, 2, result.Usage.OutputTokens)
	require.Equal(t, id, result.RequestID)
	require.Equal(t, id, gjson.GetBytes(data, "response.id").String())
	require.Equal(t, int64(7), gjson.GetBytes(data, "sequence_number").Int())
	require.Equal(t, id != "", result.SucceededForScheduling())
	want := "response.completed"
	if id == "" {
		want = "response.failed"
		require.Equal(t, "invalid_upstream_response_id", gjson.GetBytes(data, "response.error.code").String())
		require.False(t, gjson.GetBytes(data, "response.id").Exists())
	}
	require.Equal(t, want, result.UpstreamTerminalEvent)
	require.Equal(t, want, gjson.GetBytes(data, "type").String())
}

func TestSourcesResponsesWSIDHTTPTransports(t *testing.T) {
	for _, mode := range []string{"bridge", "ws-to-sse"} {
		for _, tc := range []struct{ name, start, id string }{
			{"repair", wsIDStart, "resp_real"},
			{"missing", `{"type":"response.output_text.delta","id":"resp_wrong","delta":"ok"}`, ""},
			{"conflict", wsIDStart + "\n" + strings.Replace(wsIDStart, "resp_real", "resp_other", 1), ""},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				events := strings.Split(tc.start+"\n"+wsIDEnd, "\n")
				c, w := newOpenAIImageGenerationControlTestContext(true, "codex_cli_rs/0.166.0")
				var frames [][]byte
				var result *OpenAIForwardResult
				var err error
				if mode == "bridge" {
					wire := "data: " + strings.Join(events, "\n\ndata: ") + "\n\n"
					up := &httpUpstreamRecorder{resp: &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(wire))}}
					svc := newOpenAIImageGenerationControlTestService(up)
					result, err = svc.proxyOpenAIWSHTTPBridgeTurn(t.Context(), c, newOpenAIImageGenerationControlTestAccount(), "fixture", []byte(wsIDInput), len(wsIDInput), "gpt-5.1", "", "", "", "", 1, nil, func(b []byte) error { frames = append(frames, b); return nil })
					require.Len(t, up.requests, 1)
				} else {
					up := &openAIWSCaptureConn{}
					for _, evt := range events {
						up.events = append(up.events, []byte(evt))
					}
					svc, a := sourcesIDPoolService(up)
					result, err = svc.Forward(t.Context(), c, a, []byte(`{"model":"gpt-5.1","stream":true,"input":"test"}`))
					require.Len(t, up.writes, 1)
					for _, ln := range strings.Split(w.Body.String(), "\n") {
						if data, ok := extractOpenAISSEDataLine(ln); ok {
							frames = append(frames, []byte(data))
						}
					}
					groupID := getOpenAIGroupIDFromContext(c)
					require.False(t, svc.HasPreviousResponseBinding(t.Context(), &groupID, "evt_wrong"))
					require.Equal(t, tc.id != "", svc.HasPreviousResponseBinding(t.Context(), &groupID, "resp_real"))
				}
				require.NoError(t, err)
				require.Len(t, frames, len(events))
				requireSourcesWSTerminal(t, frames[len(frames)-1], result, tc.id)
			})
		}
	}
}

func TestSourcesResponsesWSIDMultipleTurns(t *testing.T) {
	for _, client := range []struct{ name, ua, failure string }{
		{"codex", codexIDUA, "response.incomplete"},
		{"sdk", "OpenAI/Python", "response.failed"},
	} {
		t.Run(client.name, func(t *testing.T) {
			testSourcesResponsesWSIDMultipleTurns(t, client.ua, client.failure)
		})
	}
}

func testSourcesResponsesWSIDMultipleTurns(t *testing.T, ua, failure string) {
	for _, passthrough := range []bool{false, true} {
		mode := "ctx-pool"
		if passthrough {
			mode = "passthrough"
		}
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			staged := newStagedPassthroughConn()
			capture := &openAIWSCaptureConn{}
			call, toolEnd := codexIDEvents(codexIDTool)
			message, textEnd := codexIDEvents(codexIDMessage)
			turns := [][]string{
				{wsIDStart, wsIDEnd},
				{strings.Replace(wsIDEnd, `"sequence_number"`, `"id":"resp_fake","response_id":"resp_fake","sequence_number"`, 1)},
				{strings.Replace(wsIDStart, "resp_real", "resp_cancel", 1), `{"type":"response.cancelled","response":{"id":"resp_cancel","status":"cancelled"}}`},
				{wsIDEnd},
				{wsIDStart, strings.Replace(wsIDStart, "resp_real", "resp_other", 1), wsIDEnd},
				{strings.Replace(wsIDStart, "resp_real", "resp_next", 1), wsIDEnd},
				{strings.Replace(wsIDStart, "resp_real", "resp_failed", 1), `{"type":"response.failed","response":{"id":"resp_failed","error":{"code":"invalid_request_error"}}}`},
				{wsIDEnd},
				{call, toolEnd},
				{message, textEnd},
				{message, strings.Replace(textEnd, "msg_done", "msg_other", 1)},
				{message, textEnd},
				{wsIDStart, textEnd},
			}
			svc, account := sourcesIDPoolService(capture)
			if passthrough {
				svc = newPassthroughLifecycleService(passthroughLifecycleConfig(), staged)
				account = passthroughLifecycleAccount()
			} else {
				for _, turn := range turns {
					for _, ev := range turn {
						capture.events = append(capture.events, []byte(ev))
					}
				}
			}
			results := make(chan *OpenAIForwardResult, len(turns)+1)
			server, finished := startPassthroughLifecycleServerWithHooks(t, ctx, svc, account, func(c *gin.Context) *OpenAIWSIngressHooks {
				c.Request.Header.Set("User-Agent", ua)
				return &OpenAIWSIngressHooks{AfterTurn: func(_ int, r *OpenAIForwardResult, _ error) { results <- r }}
			})
			defer server.Close()
			conn := dialPassthroughLifecycleClientWithPayload(t, server, wsIDInput)
			defer func() { _ = conn.CloseNow() }()
			var unbound []*OpenAIForwardResult
			for i, turn := range turns {
				if i > 0 {
					input := wsIDInput
					if i >= 8 && i != 11 {
						input = strings.Replace(input, `"input"`, `"store":false,"input"`, 1)
					}
					if i == 1 {
						input = strings.Replace(input, `"input"`, `"previous_response_id":"resp_real","input"`, 1)
					}
					require.NoError(t, conn.Write(ctx, coderws.MessageText, []byte(input)))
				}
				if passthrough {
					requirePassthroughUpstreamWrite(t, staged, 2*time.Second)
				}
				var last []byte
				for _, evt := range turn {
					if passthrough {
						staged.Send(evt)
					}
					var err error
					last, err = readPassthroughLifecycleFrame(t, conn, 2*time.Second)
					require.NoError(t, err)
				}
				select {
				case r := <-results:
					require.NotNil(t, r)
					if i >= 8 && i <= 10 {
						require.Empty(t, r.RequestID)
						require.Equal(t, 11, r.Usage.InputTokens)
						require.Equal(t, 2, r.Usage.OutputTokens)
						require.Equal(t, "gpt-5.1", r.UpstreamResponseModel)
						require.Equal(t, i != 10, r.SucceededForScheduling())
						require.Equal(t, r.UpstreamTerminalEvent, gjson.GetBytes(last, "type").Str)
						if i == 10 {
							require.Equal(t, failure, r.UpstreamTerminalEvent)
							require.Equal(t, sourcesInvalidResponseIDCode, gjson.GetBytes(last, "response.error.code").Str)
							if failure == "response.incomplete" {
								require.Equal(t, sourcesInvalidResponseIDCode, gjson.GetBytes(last, "response.incomplete_details.reason").Str)
							}
						} else {
							require.Equal(t, "response.completed", r.UpstreamTerminalEvent)
							require.Equal(t, `""`, gjson.GetBytes(last, "response.id").Raw)
						}
						unbound = append(unbound, r)
					} else if i == 2 || i == 6 {
						require.JSONEq(t, turn[len(turn)-1], string(last))
						require.Equal(t, gjson.GetBytes(last, "type").String(), r.UpstreamTerminalEvent)
						require.Empty(t, r.wsFallbackBillingID)
					} else {
						id := map[int]string{0: "resp_real", 5: "resp_next", 12: "resp_real"}[i]
						requireSourcesWSTerminal(t, last, r, id)
						if id == "" {
							require.NotEmpty(t, r.wsFallbackBillingID)
							unbound = append(unbound, r)
						}
					}
				case <-time.After(2 * time.Second):
					t.Fatalf("missing turn result %d", i)
				}
			}
			_ = conn.Close(coderws.StatusNormalClosure, "done")
			select {
			case err := <-finished:
				require.NoError(t, err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			require.Empty(t, results)
			require.Len(t, unbound, 8)
			requireSourcesWSBillingKeys(t, unbound)
			if passthrough {
				require.Empty(t, staged.writes)
			} else {
				require.Len(t, capture.writes, len(turns))
			}
		})
	}
}

func requireSourcesWSBillingKeys(t *testing.T, unbound []*OpenAIForwardResult) {
	t.Helper()
	usage := &openAIRecordUsageLogRepoStub{}
	billing := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: true}}
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(usage, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	ctx := context.WithValue(t.Context(), ctxkey.ClientRequestID, "shared-socket")
	seen := map[string]bool{}
	for _, turn := range unbound {
		require.NotEmpty(t, turn.wsFallbackBillingID)
		require.False(t, seen[turn.wsFallbackBillingID])
		seen[turn.wsFallbackBillingID] = true
		// Recording the same result again must use the exact same dedup key.
		for range 2 {
			err := svc.RecordUsage(ctx, &OpenAIRecordUsageInput{
				Result: turn, APIKey: &APIKey{ID: 1}, User: &User{ID: 2}, Account: &Account{ID: 3},
			})
			require.NoError(t, err)
			require.NotNil(t, billing.lastCmd)
			require.Equal(t, turn.wsFallbackBillingID, billing.lastCmd.RequestID)
			require.Equal(t, billing.lastCmd.RequestID, usage.lastLog.RequestID)
			require.Empty(t, turn.RequestID)
			require.Empty(t, turn.ResponseID)
		}
	}
}

func TestSourcesResponsesWSIDPrewarmIsolation(t *testing.T) {
	for _, first := range []string{wsIDStart, `{"type":"response.created","id":"resp_fake","response":{}}`} {
		up := &openAIWSCaptureConn{events: [][]byte{[]byte(first), []byte(wsIDEnd), []byte(wsIDEnd)}}
		svc, acct := sourcesIDPoolService(up)
		svc.cfg.Gateway.OpenAIWS.PrewarmGenerateEnabled = true
		c, w := newOpenAIImageGenerationControlTestContext(true, "codex_cli_rs/0.166.0")
		result, err := svc.Forward(t.Context(), c, acct, []byte(`{"model":"gpt-5.1","stream":true,"input":"test"}`))
		require.NoError(t, err)
		require.Len(t, up.writes, 2)
		require.Equal(t, "false", gjson.Get(requestToJSONString(up.writes[0]), "generate").Raw)
		groupID := getOpenAIGroupIDFromContext(c)
		require.False(t, svc.HasPreviousResponseBinding(t.Context(), &groupID, "resp_fake"))
		require.NotContains(t, w.Body.String(), "resp_real")
		require.Contains(t, w.Body.String(), sourcesInvalidResponseIDCode)
		require.Empty(t, result.RequestID)
		require.Equal(t, "response.failed", result.UpstreamTerminalEvent)
		require.Equal(t, 11, result.Usage.InputTokens)
	}
}

func TestSourcesResponsesWSIDTurnBoundaries(t *testing.T) {
	var tracker sourcesResponsesWSID
	for _, typ := range []string{"response.cancelled", "response.canceled", "response.failed", "response.incomplete", "error", "response.done", "response.completed"} {
		tracker.normalize("response.created", []byte(wsIDStart), "")
		tracker.normalize(typ, nil, "")
		event, _, id := tracker.normalize("response.completed", []byte(wsIDEnd), "resp_previous")
		require.Equal(t, "response.failed", event)
		require.Empty(t, id)
	}
	tracker.normalize("response.queued", []byte(strings.Replace(wsIDStart, "response.created", "response.queued", 1)), "")
	event, wire, id := tracker.normalize("response.done", []byte(strings.Replace(wsIDEnd, "response.completed", "response.done", 1)), "")
	require.Equal(t, "response.done", event)
	require.Equal(t, "resp_real", id)
	require.Equal(t, id, gjson.GetBytes(wire, "response.id").String())
	raw := []byte(`{"type":"response.completed","response":{ "id":"resp_next", "output":[] }}`)
	_, unchanged, id := tracker.normalize("response.completed", raw, "evt_wrong")
	require.Equal(t, raw, unchanged)
	require.Equal(t, "resp_next", id)
}

func TestSourcesResponsesCodexBridgePrewarm(t *testing.T) {
	const prewarm = `{"type":"response.create","model":"gpt-5.1","generate":false,"store":false,"input":[]}`
	c, _ := newOpenAIImageGenerationControlTestContext(true, codexIDUA)
	for _, payload := range []string{
		strings.Replace(prewarm, "[]", `["hello"]`, 1),
		strings.Replace(prewarm, `"store":false`, `"store":true`, 1),
		strings.Replace(prewarm, `"generate":false`, `"generate":true`, 1),
		strings.Replace(prewarm, `"input"`, `"previous_response_id":"resp_parent","input"`, 1),
		strings.Replace(prewarm, `"input"`, `"conversation":"conv_parent","input"`, 1),
		strings.Replace(prewarm, `"input"`, `"prompt_cache_options":{},"input"`, 1),
	} {
		require.False(t, sourcesCodexBridgePrewarm(c, []byte(payload)))
	}
	c.Request.Header.Set("User-Agent", "test-client/1.0")
	require.False(t, sourcesCodexBridgePrewarm(c, []byte(prewarm)))

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	svc := newPassthroughLifecycleService(passthroughLifecycleConfig(), nil)
	a := passthroughLifecycleAccount()
	a.Extra["openai_apikey_responses_websockets_v2_mode"] = OpenAIWSIngressModeHTTPBridge
	done, end := codexIDEvents(codexIDMessage)
	up := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader("data: " + done + "\n\ndata: " + end + "\n\n"))}}
	svc.httpUpstream = up
	results := make(chan *OpenAIForwardResult, 3)
	server, finished := startPassthroughLifecycleServerWithHooks(t, ctx, svc, a, func(c *gin.Context) *OpenAIWSIngressHooks {
		c.Request.Header.Set("User-Agent", codexIDUA)
		return &OpenAIWSIngressHooks{AfterTurn: func(_ int, r *OpenAIForwardResult, _ error) { results <- r }}
	})
	defer server.Close()
	conn := dialPassthroughLifecycleClientWithPayload(t, server, prewarm)
	defer func() { _ = conn.CloseNow() }()
	ready, err := readPassthroughLifecycleFrame(t, conn, 2*time.Second)
	require.NoError(t, err)
	require.Equal(t, "response.completed", gjson.GetBytes(ready, "type").Str)
	require.Equal(t, `""`, gjson.GetBytes(ready, "response.id").Raw)
	require.False(t, gjson.GetBytes(ready, "response.usage").Exists())
	require.NoError(t, conn.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.1","store":false,"input":"test"}`)))
	_, err = readPassthroughLifecycleFrame(t, conn, 2*time.Second)
	require.NoError(t, err)
	last, err := readPassthroughLifecycleFrame(t, conn, 2*time.Second)
	require.NoError(t, err)
	require.Equal(t, "response.completed", gjson.GetBytes(last, "type").Str)
	require.Equal(t, `""`, gjson.GetBytes(last, "response.id").Raw)
	_ = conn.Close(coderws.StatusNormalClosure, "done")
	select {
	case err := <-finished:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	require.Len(t, up.requests, 1)
	require.Contains(t, string(up.lastBody), "test")
	require.Len(t, results, 2)
	require.Nil(t, <-results)
	result := <-results
	require.NotNil(t, result)
	require.NotEmpty(t, result.wsFallbackBillingID)
	require.Equal(t, 2, result.Usage.OutputTokens)
}

func TestSourcesResponsesCodexIncompleteOps(t *testing.T) {
	c, _ := gin.CreateTestContext(nil)
	markOpenAIWSClientVisibleFailure(c, "response.incomplete", []byte(`{"response":{"incomplete_details":{"reason":"max_output_tokens"}}}`))
	_, marked := GetOpsStreamError(c)
	require.False(t, marked)

	turn := sourcesResponsesWSID{stream: sourcesResponsesStreamID{mode: sourcesStatelessCodex}}
	typ, wire, _ := turn.normalize("response.completed", []byte(wsIDEnd), "")
	require.Equal(t, "response.incomplete", typ)
	markOpenAIWSClientVisibleFailure(c, typ, wire)
	failure, marked := GetOpsStreamError(c)
	require.True(t, marked)
	require.Equal(t, sourcesInvalidResponseIDCode, failure.Code)
}
