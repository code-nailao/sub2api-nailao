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

	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const (
	astraRenewal  = `{"type":"configuration_update","reasoning":{"effort":null,"experimental":{"other":true,"persistent":{"deadline":"24h"}}}}`
	astraCLI      = `{"type":"configuration_update","reasoning":{"effort":"disabled"}}`
	astraLow      = `{"type":"configuration_update","reasoning":{"effort":"low"}}`
	astraMax      = `{"type":"configuration_update","reasoning":{"effort":"max"}}`
	astraToolPair = `{"type":"function_call","call_id":"call_test","name":"test","arguments":"{}"},{"type":"function_call_output","call_id":"call_test","output":"ok"}`
	astraTerminal = `{"type":"response.completed","response":{"id":"resp_test","status":"completed","model":"gpt-6.3-astra","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":11,"output_tokens":2,"total_tokens":13}}}`
)

func astraTurnBody(model, initial, input string) []byte {
	return []byte(fmt.Sprintf(`{"model":%q,"stream":true,"reasoning":%s,"input":[%s]}`, model, initial, input))
}

func TestSourcesAstraEffectiveTurn(t *testing.T) {
	const public = `{"experimental":{"persistent":{"deadline":"24h"}}}`
	const disabled = `{"effort":"disabled"}`
	const fixed = `{"effort":"xhigh"}`
	const unknown = `{"type":"configuration_update","reasoning":{"effort":"bogus"}},{"type":"configuration_update","reasoning":{"effort":42}},{"type":"configuration_update","text":{"verbosity":"low"}}`
	for _, tc := range []struct{ name, initial, items, want string }{
		{"omitted", `{}`, astraToolPair, ""},
		{"fixed", fixed, astraToolPair, "xhigh"},
		{"cli", disabled, "", "persistent"},
		{"initial-api", public, "", "persistent"},
		{"api-renew", fixed, astraToolPair + "," + astraRenewal, "persistent"},
		{"cli-renew", fixed, astraCLI + "," + unknown, "persistent"},
		{"fixed-after-public", public, astraCLI + "," + astraLow + "," + unknown, "low"},
		{"public-after-fixed", disabled, astraMax + "," + astraRenewal + "," + unknown, "persistent"},
		{"fixed-after-cli", disabled, astraRenewal + "," + astraMax, "max"},
		{"fixed-same-object", `{"effort":"high","experimental":{"persistent":{"deadline":"24h"}}}`, "", "high"},
		{"escaped", fixed, `{"type":"configuration\u005fupdate","reasoning":{"experimental":{"persistent":{"deadline":"24\u0068"}}}}`, "persistent"},
		{"non-deadlines", fixed, `{"type":"reasoning_deadline","deadline":"24h"},{"type":"configuration_update","reasoning":{"experimental":{"persistent":{"deadline":"1h"}}}},{"type":"clock_call_output","deadline":"24h"}`, "xhigh"},
		{"invalid-same-item", fixed, `{"type":"configuration_update","reasoning":{"effort":true,"experimental":{"persistent":{"deadline":"24h"}}}}`, "xhigh"},
		{"blank", `{}`, unknown, ""},
		{"text", fixed, `{"type":"message","content":[{"type":"configuration_update","reasoning":{"effort":"disabled"}}]}`, "xhigh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const model = "gpt-6.3-astra-2026-12-11"
			body := astraTurnBody(model, tc.initial, tc.items)
			view := newOpenAIRequestView(body)
			var decoded map[string]any
			require.NoError(t, json.Unmarshal(body, &decoded))
			for _, effort := range []*string{
				CanonicalRequestedReasoningEffort(body),
				CanonicalRequestedReasoningEffortWithFields(body, view.ReasoningEffort, view.ReasoningEffortTop, "", model),
				CanonicalRequestedReasoningEffortFromReqBody(decoded),
				extractOpenAIReasoningEffortFromBody(body, model),
				extractOpenAIReasoningEffortFromBody(body),
				extractOpenAIReasoningEffort(decoded),
				extractOpenAIReasoningEffortFromView(view, model),
				extractOpenAIReasoningEffort(decoded, model),
			} {
				require.Equal(t, tc.want, optionalStringValue(effort))
				if tc.want == "" {
					require.Nil(t, effort)
				}
			}
			require.Equal(t, tc.want == "persistent", sourcesVerifyAstraStreamID(model, body))
			unchanged, changed, err := ApplyReasoningEffortPolicy(body, "", nil, "")
			require.NoError(t, err)
			require.False(t, changed)
			require.Equal(t, body, unchanged)
		})
	}
}

func TestSourcesAstraTurnPolicy(t *testing.T) {
	const initial = `{"effort":"max","summary":"auto"}`
	const partial = `{"type":"configuration_update","reasoning":{"effort":"unknown"}}`
	mappings := []ReasoningEffortMapping{{From: "max", To: "deny"}, {From: "low", To: "medium", Model: "alias", MatchType: "exact"}, {From: "medium", To: "high"}}
	for _, renew := range []string{astraCLI, astraRenewal} {
		before := astraTurnBody("alias", initial, astraMax+","+astraToolPair+","+renew+","+partial)
		denied, changed, err := ApplyMappedResponsesEffortPolicy(before, "alias", astraPersistentModel, "high", mappings, "deny")
		require.True(t, IsReasoningEffortPolicyDenied(err))
		require.False(t, changed)
		require.Equal(t, before, denied)
		var over *ReasoningEffortOverLimitError
		require.ErrorAs(t, err, &over)
		require.Contains(t, []string{"disabled", "persistent"}, over.Requested)
		capped, changed, err := ApplyMappedResponsesEffortPolicy(before, "alias", astraPersistentModel, "high", mappings, "downgrade")
		require.NoError(t, err)
		require.True(t, changed)
		require.Equal(t, "high", gjson.GetBytes(capped, "input.3.reasoning.effort").Str)
		require.False(t, gjson.GetBytes(capped, "input.3.reasoning.experimental.persistent").Exists())
		require.Equal(t, renew == astraRenewal, gjson.GetBytes(capped, "input.3.reasoning.experimental.other").Bool())
		require.Equal(t, strings.Split(string(before), renew)[0], strings.Split(string(capped), `{"type":"configuration_update","reasoning":{"effort":"high"`)[0])
		require.True(t, strings.HasSuffix(string(capped), partial+`]}`))
		require.False(t, sourcesVerifyAstraStreamID(astraPersistentModel, capped))
		switched := astraTurnBody("alias", initial, renew+","+astraLow+","+partial)
		after, changed, err := ApplyMappedResponsesEffortPolicy(switched, "alias", astraPersistentModel, "high", mappings, "deny")
		require.NoError(t, err)
		require.True(t, changed)
		require.Equal(t, strings.Replace(string(switched), `"low"`, `"medium"`, 1), string(after))
		// Raw model names do not turn a CLI field into an Astra request when mapped away.
		other := astraTurnBody(astraPersistentModel, `{"effort":"disabled"}`, renew)
		out, changed, err := ApplyMappedResponsesEffortPolicy(other, astraPersistentModel, "gpt-6.2-astra", "high", nil, "deny")
		require.NoError(t, err)
		require.False(t, changed)
		require.Equal(t, other, out)
	}
}

func requireAstraTurnUsage(t *testing.T, result *OpenAIForwardResult, requested, actual string) {
	t.Helper()
	require.NotNil(t, result)
	require.Equal(t, requested, optionalStringValue(result.RequestedReasoningEffort))
	require.Equal(t, actual, optionalStringValue(result.ReasoningEffort))
	repo := &openAIRecordUsageLogRepoStub{inserted: true}
	svc := newOpenAIRecordUsageServiceForTest(repo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	err := svc.RecordUsage(t.Context(), &OpenAIRecordUsageInput{Result: result, APIKey: &APIKey{ID: 1}, User: &User{ID: 2}, Account: &Account{ID: 3, Platform: PlatformOpenAI}})
	require.NoError(t, err)
	require.NotNil(t, repo.lastLog)
	require.Equal(t, 11, repo.lastLog.InputTokens)
	require.Equal(t, 2, repo.lastLog.OutputTokens)
	require.Equal(t, requested, optionalStringValue(repo.lastLog.RequestedReasoningEffort))
	require.Equal(t, actual, optionalStringValue(repo.lastLog.ReasoningEffort))
}

func astraTurnResponse(data string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader("data: " + data + "\n\n"))}
}

func TestSourcesAstraHTTPUsage(t *testing.T) {
	for _, transport := range []string{"http", "passthrough", "ws-to-sse"} {
		for _, tc := range []struct{ name, initial, input, max, requested, actual string }{
			{"initial", `{"effort":"disabled"}`, "", "", "persistent", "persistent"},
			{"unspecified", `{}`, astraToolPair, "", "", ""},
			{"renew", `{"effort":"xhigh"}`, astraToolPair + "," + astraRenewal, "", "persistent", "persistent"},
			{"pinned-minimal", `{"effort":"minimal"}`, astraRenewal, "", "persistent", "persistent"},
			{"pinned-none", `{"effort":"none"}`, astraCLI, "", "persistent", "persistent"},
			{"cap-resume", `{"effort":"disabled"}`, astraRenewal + "," + astraMax, "high", "max", "high"},
			{"cap", `{"effort":"xhigh"}`, astraToolPair + "," + astraRenewal, "high", "persistent", "high"},
			{"resume", `{"effort":"disabled"}`, astraRenewal + "," + astraLow, "high", "low", "low"},
		} {
			t.Run(transport+"/"+tc.name, func(t *testing.T) {
				up := &httpUpstreamRecorder{resp: astraTurnResponse(astraTerminal)}
				svc := newOpenAIImageGenerationControlTestService(up)
				a := newOpenAIImageGenerationControlTestAccount()
				a.Extra = map[string]any{"openai_passthrough": transport == "passthrough"}
				ws := &openAIWSCaptureConn{events: [][]byte{[]byte(astraTerminal)}}
				if transport == "ws-to-sse" {
					svc, a = sourcesIDPoolService(ws)
					t.Cleanup(svc.CloseOpenAIWSPool)
				}
				model := astraPersistentModel
				if transport != "passthrough" {
					model = "fixture-alias"
					a.Credentials["model_mapping"] = map[string]any{model: astraPersistentModel}
				}
				body := astraTurnBody(model, tc.initial, tc.input)
				c, _ := newOpenAIImageGenerationControlTestContext(true, "OpenAI/Python")
				ctx := WithOpenAIReasoningEffortPolicy(t.Context(), tc.max, nil, "downgrade")
				result, err := svc.Forward(ctx, c, a, body)
				if tc.name == "pinned-none" || tc.name == "pinned-minimal" {
					require.ErrorContains(t, err, "does not support reasoning effort")
					require.Empty(t, up.requests)
					require.Empty(t, ws.writes)
					return
				}
				require.NoError(t, err)
				var wire []byte
				if transport == "ws-to-sse" {
					require.Len(t, ws.writes, 1)
					wire = []byte(requestToJSONString(ws.writes[0]))
				} else {
					require.Len(t, up.requests, 1)
					wire = up.lastBody
					if tc.actual == "persistent" {
						deadline, ok := up.lastReq.Context().Deadline()
						require.True(t, ok)
						require.WithinDuration(t, time.Now().Add(24*time.Hour), deadline, 5*time.Second)
						require.ErrorIs(t, up.lastReq.Context().Err(), context.Canceled)
					}
				}
				require.Equal(t, tc.actual, sourcesAstraConfiguration(wire).effort)
				require.JSONEq(t, gjson.GetBytes(body, "reasoning").Raw, gjson.GetBytes(wire, "reasoning").Raw)
				if tc.name == "cap" {
					require.Equal(t, "high", gjson.GetBytes(wire, "input.2.reasoning.effort").Str)
					require.False(t, gjson.GetBytes(wire, "input.2.reasoning.experimental.persistent").Exists())
				}
				requireAstraTurnUsage(t, result, tc.requested, tc.actual)
			})
		}
	}
}

func TestSourcesAstraSocketTurns(t *testing.T) {
	for _, mode := range []string{"pool", "bridge", "passthrough"} {
		for _, limit := range []string{"", "high"} {
			t.Run(mode+"/"+limit, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				staged := newStagedPassthroughConn()
				capture := &openAIWSCaptureConn{}
				recorder := &httpUpstreamRecorder{}
				svc, a := sourcesIDPoolService(capture)
				t.Cleanup(svc.CloseOpenAIWSPool)
				switch mode {
				case "passthrough":
					svc = newPassthroughLifecycleService(passthroughLifecycleConfig(), staged)
					a = passthroughLifecycleAccount()
				case "bridge":
					svc.cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = true
					a.Extra = map[string]any{"openai_apikey_responses_websockets_v2_mode": OpenAIWSIngressModeHTTPBridge}
					svc.httpUpstream = recorder
				}
				turns := []struct{ fields, want string }{
					{`"model":"fixture-alias","reasoning":{"effort":"xhigh"},"input":[` + astraRenewal + `]`, "persistent"},
					{`"reasoning":{"effort":"disabled"},"input":[` + astraLow + `]`, "low"},
					{`"reasoning":{"effort":"low"},"input":[` + astraCLI + `]`, "persistent"},
					{`"reasoning":{"effort":"disabled"},"input":[` + astraRenewal + "," + astraMax + `]`, "max"},
					{`"input":[{"role":"user","content":"test"}]`, ""},
				}
				if limit == "" && mode == "pool" {
					// A real WS read outlives the configured one-second idle timeout.
					capture.readDelays = []time.Duration{1250 * time.Millisecond}
				}
				var ends []string
				for i := range turns {
					end := strings.Replace(astraTerminal, "resp_test", fmt.Sprintf("resp_turn%d", i), 1)
					ends = append(ends, end)
					capture.events = append(capture.events, []byte(end))
					recorder.responses = append(recorder.responses, astraTurnResponse(end))
				}
				results := make(chan *OpenAIForwardResult, len(turns)+1)
				server, finished := startPassthroughLifecycleServerWithHooks(t, ctx, svc, a, func(*gin.Context) *OpenAIWSIngressHooks {
					return &OpenAIWSIngressHooks{MaxReasoningEffort: limit,
						MapRequestModel: func(_ int, model string) (string, error) {
							if model == "fixture-alias" {
								return astraPersistentModel, nil
							}
							return model, nil
						}, AfterTurn: func(_ int, r *OpenAIForwardResult, _ error) { results <- r }}
				})
				defer server.Close()
				frame := func(i int) string { return `{"type":"response.create",` + turns[i].fields + `}` }
				conn := dialPassthroughLifecycleClientWithPayload(t, server, frame(0))
				defer func() { _ = conn.CloseNow() }()
				var wires [][]byte
				for i, tc := range turns {
					if i > 0 {
						require.NoError(t, conn.Write(ctx, coderws.MessageText, []byte(frame(i))))
					}
					if mode == "passthrough" {
						wires = append(wires, requirePassthroughUpstreamWrite(t, staged, 2*time.Second))
						if i == 0 && limit == "" {
							time.Sleep(1250 * time.Millisecond)
						}
						staged.Send(ends[i])
					}
					_, err := readPassthroughLifecycleFrame(t, conn, 4*time.Second)
					require.NoError(t, err)
					actual := tc.want
					if limit != "" && (actual == "max" || actual == "persistent") {
						actual = limit
					}
					select {
					case r := <-results:
						requireAstraTurnUsage(t, r, tc.want, actual)
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
				}
				_ = conn.Close(coderws.StatusNormalClosure, "done")
				select {
				case err := <-finished:
					require.NoError(t, err)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				if mode == "pool" {
					for _, v := range capture.writes {
						wires = append(wires, []byte(requestToJSONString(v)))
					}
				}
				if mode == "bridge" {
					wires = recorder.bodies
				}
				require.Len(t, wires, len(turns))
				require.Equal(t, "xhigh", gjson.GetBytes(wires[0], "reasoning.effort").Str)
				require.Equal(t, "disabled", gjson.GetBytes(wires[1], "reasoning.effort").Str)
				for i, tc := range turns {
					actual := tc.want
					if limit != "" && (actual == "max" || actual == "persistent") {
						actual = limit
					}
					require.Equal(t, actual, sourcesAstraConfiguration(wires[i]).effort, "turn %d", i)
				}
			})
		}
	}
}

func TestSourcesAstraOAuthRenewal(t *testing.T) {
	for _, pass := range []bool{false, true} {
		for _, tc := range []struct{ items, limit, want string }{
			{astraRenewal, "", "persistent"},
			{astraCLI, "", "persistent"},
			{astraRenewal, "high", "high"},
			{astraCLI + "," + astraLow, "high", "low"},
		} {
			up := &httpUpstreamRecorder{resp: astraTurnResponse(astraTerminal)}
			svc := newOpenAIImageGenerationControlTestService(up)
			a := newOpenAIImageGenerationControlTestAccount()
			a.Type = AccountTypeOAuth
			a.Credentials = map[string]any{"access_token": "fixture", "chatgpt_account_id": "fixture"}
			a.Extra = map[string]any{"openai_passthrough": pass}
			c, _ := newOpenAIImageGenerationControlTestContext(true, "codex_cli_rs/0.166.0")
			body := []byte(`{"model":"gpt-6.3-astra","stream":true,"store":false,"instructions":"fixture","reasoning":{"effort":"xhigh"},"input":[{"role":"user","content":"test"},` + tc.items + `]}`)
			ctx := WithOpenAIReasoningEffortPolicy(t.Context(), tc.limit, nil, "downgrade")
			r, err := svc.Forward(ctx, c, a, body)
			require.NoError(t, err)
			require.Len(t, up.requests, 1)
			require.Equal(t, "xhigh", gjson.GetBytes(up.lastBody, "reasoning.effort").Str)
			require.Equal(t, tc.want, sourcesAstraConfiguration(up.lastBody).effort)
			require.False(t, gjson.GetBytes(up.lastBody, `tools.#(type=="clock")`).Exists())
			require.False(t, gjson.GetBytes(up.lastBody, "reasoning.experimental.persistent").Exists())
			if tc.limit == "" {
				require.JSONEq(t, tc.items, gjson.GetBytes(up.lastBody, "input.1").Raw)
			}
			requested := "persistent"
			if tc.want == "low" {
				requested = "low"
			}
			requireAstraTurnUsage(t, r, requested, tc.want)
		}
	}
}
