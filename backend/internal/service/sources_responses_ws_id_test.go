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
			turns := [][]string{
				{wsIDStart, wsIDEnd},
				{strings.Replace(wsIDEnd, `"sequence_number"`, `"id":"resp_fake","response_id":"resp_fake","sequence_number"`, 1)},
				{strings.Replace(wsIDStart, "resp_real", "resp_cancel", 1), `{"type":"response.cancelled","response":{"id":"resp_cancel","status":"cancelled"}}`},
				{wsIDEnd},
				{wsIDStart, strings.Replace(wsIDStart, "resp_real", "resp_other", 1), wsIDEnd},
				{strings.Replace(wsIDStart, "resp_real", "resp_next", 1), wsIDEnd},
				{strings.Replace(wsIDStart, "resp_real", "resp_failed", 1), `{"type":"response.failed","response":{"id":"resp_failed","error":{"code":"invalid_request_error"}}}`},
				{wsIDEnd},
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
			server, finished := startPassthroughLifecycleServerWithHooks(t, ctx, svc, account, func(*gin.Context) *OpenAIWSIngressHooks {
				return &OpenAIWSIngressHooks{AfterTurn: func(_ int, r *OpenAIForwardResult, _ error) { results <- r }}
			})
			defer server.Close()
			conn := dialPassthroughLifecycleClientWithPayload(t, server, wsIDInput)
			defer func() { _ = conn.CloseNow() }()
			var failed []*OpenAIForwardResult
			for i, turn := range turns {
				if i > 0 {
					input := wsIDInput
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
					if i == 2 || i == 6 {
						require.JSONEq(t, turn[len(turn)-1], string(last))
						require.Equal(t, gjson.GetBytes(last, "type").String(), r.UpstreamTerminalEvent)
						require.Empty(t, r.wsInvalidResponseBillingID)
					} else {
						id := map[int]string{0: "resp_real", 5: "resp_next"}[i]
						requireSourcesWSTerminal(t, last, r, id)
						if id == "" {
							require.NotEmpty(t, r.wsInvalidResponseBillingID)
							failed = append(failed, r)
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
			requireSourcesWSBillingKeys(t, failed)
			if passthrough {
				require.Empty(t, staged.writes)
			} else {
				require.Len(t, capture.writes, len(turns))
			}
		})
	}
}

func requireSourcesWSBillingKeys(t *testing.T, failed []*OpenAIForwardResult) {
	t.Helper()
	usage := &openAIRecordUsageLogRepoStub{}
	billing := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: true}}
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(usage, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	ctx := context.WithValue(t.Context(), ctxkey.ClientRequestID, "shared-socket")
	seen := map[string]bool{}
	require.Len(t, failed, 4)
	for _, turn := range failed {
		require.False(t, seen[turn.wsInvalidResponseBillingID])
		seen[turn.wsInvalidResponseBillingID] = true
		// Recording the same result again must use the exact same dedup key.
		for range 2 {
			err := svc.RecordUsage(ctx, &OpenAIRecordUsageInput{
				Result: turn, APIKey: &APIKey{ID: 1}, User: &User{ID: 2}, Account: &Account{ID: 3},
			})
			require.NoError(t, err)
			require.NotNil(t, billing.lastCmd)
			require.Equal(t, turn.wsInvalidResponseBillingID, billing.lastCmd.RequestID)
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
