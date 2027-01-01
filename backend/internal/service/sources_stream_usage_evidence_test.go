//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func evidenceSSE(wire string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"text/event-stream"}, "X-Request-Id": {"fixture-receipt"}},
		Body:       io.NopCloser(strings.NewReader(wire)),
	}
}

func recordedStreamUsage(t *testing.T, billing *openAIRecordUsageBillingRepoStub) *StreamUsageEvidence {
	t.Helper()
	require.Equal(t, 1, billing.calls)
	cmd := billing.lastCmd
	require.NotNil(t, cmd)
	require.NotNil(t, cmd.Evidence)
	raw := cmd.Evidence.JSON()
	require.NotContains(t, raw, "private-marker")
	require.NotContains(t, raw, "fixture-receipt")
	var stored UsageEvidence
	require.NoError(t, json.Unmarshal([]byte(raw), &stored))
	require.Equal(t, cmd.InputTokens, stored.InputTokens)
	require.Equal(t, cmd.OutputTokens, stored.OutputTokens)
	require.Equal(t, cmd.Evidence.StreamUsage, stored.StreamUsage)
	// The billing identity and any serialized recovery command are unchanged.
	before, err := json.Marshal(cmd)
	require.NoError(t, err)
	without := *cmd
	without.Evidence = nil
	after, err := json.Marshal(&without)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Equal(t, cmd.RequestFingerprint, buildUsageBillingFingerprint(&without))
	return stored.StreamUsage
}

func recordOpenAIStreamUsage(t *testing.T, account *Account, result *OpenAIForwardResult) *StreamUsageEvidence {
	t.Helper()
	logs := &openAIRecordUsageLogRepoStub{inserted: true}
	billing := &openAIRecordUsageBillingRepoStub{}
	s := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	want := expectedOpenAICost(t, s, result.Model, result.Usage, s.cfg.Default.RateMultiplier)
	require.NoError(t, s.RecordUsage(t.Context(), &OpenAIRecordUsageInput{
		Result: result, Account: account, APIKey: &APIKey{ID: 1}, User: &User{ID: 1},
	}))
	require.Equal(t, 1, logs.calls)
	require.NotNil(t, billing.lastCmd)
	require.InDelta(t, want.ActualCost, billing.lastCmd.BalanceCost, 1e-9)
	return recordedStreamUsage(t, billing)
}

func TestSourcesUsageEvidenceResponsesStream(t *testing.T) {
	const initial = `data: {"type":"response.created","response":{"usage":{"input_tokens":7,"output_tokens":1}}}` + "\n\n"
	const update = `data: {"type":"response.in_progress","response":{"usage":{"input_tokens":7,"output_tokens":2}}}` + "\n\n"
	const text = `data: {"type":"response.output_text.delta","delta":"private-marker"}` + "\n\n"
	const noUsage = `data: {"type":"response.completed","response":{"status":"completed"}}` + "\n\n"
	const short = `data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":7,"output_tokens":1}}}` + "\n\n"
	const failed = `data: {"type":"response.failed","response":{"status":"failed","error":{"message":"private-marker"},"usage":{"input_tokens":7,"output_tokens":3}}}` + "\n\n"
	for _, pass := range []bool{false, true} {
		for _, tc := range []struct {
			name, wire       string
			output           int
			aborted, failure bool
			want             StreamUsageEvidence
		}{
			{"short", text + short, 1, false, false, StreamUsageEvidence{TerminalUsage: true, TerminalEvent: "response.completed", EndReason: "completed"}},
			{"terminal without meter", initial + text + noUsage, 1, false, false, StreamUsageEvidence{InitialUsage: true, TerminalEvent: "response.completed", EndReason: "completed"}},
			{"progressive fallback", initial + update + text + noUsage, 2, false, false, StreamUsageEvidence{InitialUsage: true, CumulativeUsage: true, TerminalEvent: "response.completed", EndReason: "completed"}},
			{"drain after disconnect", initial + text + short, 1, true, false, StreamUsageEvidence{InitialUsage: true, TerminalUsage: true, TerminalEvent: "response.completed", EndReason: "completed", DownstreamAborted: true}},
			{"incomplete", update + text + `data: {"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"private-marker"}}}` + "\n\n", 2, false, false, StreamUsageEvidence{CumulativeUsage: true, TerminalEvent: "response.incomplete", EndReason: "incomplete"}},
			{"failed after progress", update + text + failed, 3, false, true, StreamUsageEvidence{CumulativeUsage: true, TerminalUsage: true, TerminalEvent: "response.failed", EndReason: "failed"}},
			{"initial only", initial + text, 1, false, true, StreamUsageEvidence{InitialUsage: true, EndReason: "eof"}},
		} {
			t.Run(fmt.Sprintf("%s/pass=%t", tc.name, pass), func(t *testing.T) {
				account := newOpenAIRejectedFieldTestAccount()
				account.Extra["openai_passthrough"] = pass
				body := []byte(`{"model":"gpt-5.1","stream":true,"input":"private-marker"}`)
				responses := []*http.Response{evidenceSSE(tc.wire)}
				if tc.failure {
					// This existing path settles observed usage even on a failed turn.
					body = []byte(`{"model":"gpt-5.1","stream":true,"input":"private-marker","max_tool_calls":1,"tools":[{"type":"web_search"}]}`)
					responses = append([]*http.Response{newOpenAIRejectedFieldTestResponse(http.StatusBadRequest, toolLimitRejectedJSON)}, responses...)
				}
				wantAttempts := len(responses)
				up := &httpUpstreamRecorder{responses: responses}
				c := newOpenAIRejectedFieldTestContext(body)
				if tc.aborted {
					c.Writer = &failWriteResponseWriter{ResponseWriter: c.Writer}
				}
				result, err := newOpenAIRejectedFieldTestService(up).Forward(t.Context(), c, account, body)
				if tc.failure {
					requireToolLimitStopped(t, err)
				} else {
					require.NoError(t, err)
				}
				require.Len(t, up.bodies, wantAttempts)
				require.NotNil(t, result)
				require.Equal(t, 7, result.Usage.InputTokens)
				require.Equal(t, tc.output, result.Usage.OutputTokens)
				tc.want.Protocol = "responses"
				require.Equal(t, &tc.want, recordOpenAIStreamUsage(t, account, result))
			})
		}
	}
}

func TestSourcesUsageEvidenceMessagesStream(t *testing.T) {
	const initial = `data: {"type":"message_start","message":{"id":"private-marker","usage":{"input_tokens":7,"output_tokens":1}}}` + "\n\n"
	const delta = `data: {"type":"message_delta","delta":{"stop_reason":"private-marker"},"usage":{"output_tokens":1}}` + "\n\n"
	const stop = "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	for _, pass := range []bool{false, true} {
		for _, tc := range []struct {
			name, wire      string
			broken, aborted bool
			want            StreamUsageEvidence
		}{
			{"initial only", initial, false, false, StreamUsageEvidence{InitialUsage: true, EndReason: "eof"}},
			{"stopped without update", initial + stop, false, false, StreamUsageEvidence{InitialUsage: true, TerminalEvent: "message_stop", EndReason: "completed"}},
			{"one token", initial + delta + stop, false, false, StreamUsageEvidence{InitialUsage: true, CumulativeUsage: true, TerminalEvent: "message_stop", EndReason: "completed"}},
			{"client gone", initial + delta + stop, false, true, StreamUsageEvidence{InitialUsage: true, CumulativeUsage: true, TerminalEvent: "message_stop", EndReason: "completed", DownstreamAborted: true}},
			{"broken after update", initial + delta, true, false, StreamUsageEvidence{InitialUsage: true, CumulativeUsage: true, EndReason: "read_error"}},
		} {
			t.Run(fmt.Sprintf("%s/pass=%t", tc.name, pass), func(t *testing.T) {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
				if tc.aborted {
					c.Writer = &failWriteResponseWriter{ResponseWriter: c.Writer}
				}
				up := &anthropicHTTPUpstreamRecorder{resp: evidenceSSE(tc.wire)}
				if tc.broken {
					up.resp.Body = &streamReadCloser{payload: []byte(tc.wire), err: io.ErrUnexpectedEOF}
				}
				account := newAnthropicOAuthAccountForPartialUsageTest()
				if pass {
					account = newAnthropicAPIKeyAccountForTest()
				}
				body := []byte(`{"model":"model-a","stream":true,"messages":[{"role":"user","content":"private-marker"}]}`)
				parsed, err := ParseGatewayRequest(NewRequestBodyRef(body), PlatformAnthropic)
				require.NoError(t, err)
				result, err := newForwardPartialUsageServiceForTest(up).Forward(t.Context(), c, account, parsed)
				if tc.want.TerminalEvent == "" {
					require.Error(t, err)
				} else {
					require.NoError(t, err)
				}
				require.NotNil(t, result)
				require.Equal(t, 7, result.Usage.InputTokens)
				require.Equal(t, 1, result.Usage.OutputTokens)
				require.Equal(t, tc.aborted, result.ClientDisconnect)
				billing := &openAIRecordUsageBillingRepoStub{}
				s := newGatewayRecordUsageServiceWithBillingRepoForTest(&openAIRecordUsageLogRepoStub{inserted: true}, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})
				require.NoError(t, s.RecordUsage(t.Context(), &RecordUsageInput{Result: result, Account: account, APIKey: &APIKey{ID: 1}, User: &User{ID: 1}}))
				tc.want.Protocol = "messages"
				require.Equal(t, &tc.want, recordedStreamUsage(t, billing))
			})
		}
	}
}

func TestSourcesUsageEvidenceChatStream(t *testing.T) {
	const delta = `data: {"choices":[{"index":0,"delta":{"content":"private-marker"}}]}` + "\n\n"
	const trailer = `data: {"choices":[],"usage":{"prompt_tokens":7,"completion_tokens":1}}` + "\n\n"
	c, _ := chatKeepaliveContext()
	up := &httpUpstreamRecorder{resp: evidenceSSE(delta + trailer + "data: [DONE]\n\n")}
	s := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
	account := rawChatCompletionsTestAccount()
	result, err := s.forwardAsRawChatCompletions(t.Context(), c, account, []byte(`{"model":"gpt-5.1","stream":true,"messages":[{"role":"user","content":"private-marker"}]}`), "")
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 1, result.Usage.OutputTokens)
	require.Equal(t, &StreamUsageEvidence{Protocol: "chat", TerminalUsage: true, TerminalEvent: "[DONE]", EndReason: "done"}, recordOpenAIStreamUsage(t, account, result))
}

func TestSourcesUsageEvidenceResponsesConversions(t *testing.T) {
	for _, target := range []string{"chat", "messages"} {
		t.Run(target, func(t *testing.T) {
			c, _ := chatKeepaliveContext()
			account := structuredInputRetryTestAccount()
			cfg := structuredInputRetryTestConfig()
			s := &OpenAIGatewayService{cfg: cfg, responseHeaderFilter: compileResponseHeaderFilter(cfg)}
			resp := evidenceSSE(chatText + chatComplete)
			var result *OpenAIForwardResult
			var err error
			const model = "gpt-5.1"
			if target == "chat" {
				result, err = s.handleChatStreamingResponse(resp, c, account, model, model, model, time.Now(), 0)
			} else {
				result, err = s.handleAnthropicStreamingResponse(resp, c, account, model, model, model, time.Now())
			}
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Equal(t, &StreamUsageEvidence{Protocol: "responses", TerminalUsage: true, TerminalEvent: "response.completed", EndReason: "completed"}, recordOpenAIStreamUsage(t, account, result))
		})
	}
}

func TestSourcesUsageEvidenceStreamUnknown(t *testing.T) {
	var old UsageEvidence
	require.NoError(t, json.Unmarshal([]byte(`{"version":1,"kind":"usage","input_tokens":7,"output_tokens":1}`), &old))
	require.Nil(t, old.StreamUsage)
	meter := &StreamUsageEvidence{Protocol: "responses", TerminalEvent: "response.completed", TerminalUsage: true, EndReason: "completed"}
	for _, tc := range []struct {
		stream, ws, aggregate bool
		meter                 *StreamUsageEvidence
	}{
		{false, false, false, meter}, {true, true, false, meter}, {true, false, true, meter}, {true, false, false, nil},
	} {
		log := &UsageLog{Stream: tc.stream, OpenAIWSMode: tc.ws}
		e := gatewayUsageEvidence(log, &Account{}, nil, UsageTokens{}, ServiceTierBillingResolution{}, time.Now(), false, tc.aggregate).withStreamUsage(log, tc.meter)
		require.Nil(t, e.StreamUsage)
		require.NotContains(t, e.JSON(), "stream_usage")
	}
	cmd := &UsageBillingCommand{}
	cmd.RestoreUsageEvidence(&UsageLog{Stream: true})
	require.Nil(t, cmd.Evidence.StreamUsage)
}

func TestSourcesUsageEvidenceChatConversionIgnoresSyntheticEnd(t *testing.T) {
	const model = "gpt-5.1"
	const start = `data: {"choices":[{"index":0,"delta":{"content":"private-marker"}}],"usage":{"prompt_tokens":7,"completion_tokens":1}}` + "\n\n"
	const finish = `data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\n"
	const end = `data: {"choices":[],"usage":{"prompt_tokens":7,"completion_tokens":3}}` + "\n\ndata: [DONE]\n\n"
	for _, target := range []string{"responses", "messages"} {
		for _, complete := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/complete=%t", target, complete), func(t *testing.T) {
				c, rec := chatKeepaliveContext()
				account := rawChatCompletionsTestAccount()
				s := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig()}
				wire := start
				want := StreamUsageEvidence{Protocol: "chat", InitialUsage: true, EndReason: "eof"}
				if complete {
					if target == "responses" {
						wire += finish
					}
					wire += end
					want.TerminalUsage = true
					want.TerminalEvent = "[DONE]"
					want.EndReason = "done"
				}
				var result *OpenAIForwardResult
				var err error
				if target == "responses" {
					result, err = s.streamChatCompletionsAsResponses(c, evidenceSSE(wire), account, model, nil, nil, false, nil, model, model, nil, nil, time.Now())
					if complete {
						require.NoError(t, err)
						require.Contains(t, rec.Body.String(), "event: response.completed")
					} else {
						require.ErrorIs(t, err, ErrOpenAIUpstreamStreamTruncated)
						require.Contains(t, rec.Body.String(), "event: response.failed")
						require.NotContains(t, rec.Body.String(), "event: response.completed")
					}
				} else {
					result, err = s.streamChatCompletionsAsAnthropic(c, evidenceSSE(wire), account, model, model, model, nil, nil, time.Now())
					require.NoError(t, err)
					require.Contains(t, rec.Body.String(), "message_stop")
				}
				require.NotNil(t, result)
				require.Equal(t, &want, recordOpenAIStreamUsage(t, account, result))
			})
		}
	}
}

func TestSourcesUsageEvidenceMessagesConversions(t *testing.T) {
	for name, handle := range compatStreamHandlers() {
		t.Run(name, func(t *testing.T) {
			c, _ := chatKeepaliveContext()
			res, err := handle(newCompatStreamIdleTestService(0), evidenceSSE(anthropicStreamWithMidStreamText()+"\n"), c)
			require.NoError(t, err)
			require.NotNil(t, res)
			require.Equal(t, &StreamUsageEvidence{Protocol: "messages", InitialUsage: true, CumulativeUsage: true, TerminalEvent: "message_stop", EndReason: "completed"}, res.streamUsage)
		})
	}
}

func TestSourcesUsageEvidenceNonStreamingResponse(t *testing.T) {
	body := []byte(`{"model":"gpt-5.1","stream":false,"input":"private-marker"}`)
	up := &httpUpstreamRecorder{resp: toolLimitResponse(false)}
	account := newOpenAIRejectedFieldTestAccount()
	res, err := newOpenAIRejectedFieldTestService(up).Forward(t.Context(), newOpenAIRejectedFieldTestContext(body), account, body)
	require.NoError(t, err)
	require.NotNil(t, res)
	require.Nil(t, recordOpenAIStreamUsage(t, account, res))
}

func TestSourcesUsageEvidenceNativeMessagesDrain(t *testing.T) {
	for _, target := range []string{"messages", "responses", "chat"} {
		t.Run(target, func(t *testing.T) {
			c, _ := chatKeepaliveContext()
			c.Writer = &failWriteResponseWriter{ResponseWriter: c.Writer}
			s := newNativeAnthropicHangTestService(5)
			resp := evidenceSSE(miniAnthropicSSEStream())
			const model = "gpt-5.1"
			var result *OpenAIForwardResult
			var err error
			switch target {
			case "messages":
				result, err = s.handleNativeAnthropicStreamingResponse(t.Context(), resp, c, newOpenAIRejectedFieldTestAccount(), model, model, model, nil, time.Now())
			case "responses":
				result, err = s.handleResponsesStreamingFromNativeAnthropic(resp, c, model, model, model, nil, time.Now(), apicompat.ResponsesClientToolMapping{})
			case "chat":
				result, err = s.handleCCStreamingFromNativeAnthropic(resp, c, model, model, model, nil, time.Now())
			}
			require.NoError(t, err)
			require.NotNil(t, result)
			require.True(t, result.ClientDisconnect)
			require.Equal(t, 5, result.Usage.OutputTokens)
			require.Equal(t, &StreamUsageEvidence{Protocol: "messages", InitialUsage: true, CumulativeUsage: true, TerminalEvent: "message_stop", EndReason: "completed", DownstreamAborted: true}, result.streamUsage)
		})
	}
}

func TestSourcesUsageEvidenceStreamLabelsAndSize(t *testing.T) {
	meter := StreamUsageEvidence{Protocol: "responses"}
	meter.responsesEvent("private-marker", "private-marker")
	meter.readError(context.DeadlineExceeded)
	require.Equal(t, "timeout", meter.EndReason)
	require.Empty(t, meter.TerminalEvent)
	meter.readError(context.Canceled)
	require.Equal(t, "canceled", meter.EndReason)
	require.False(t, meter.snapshot(nil, false).DownstreamAborted)
	meter.responsesEvent("response.done", `{"response":{"status":"completed"}}`)
	meter.responsesEvent("", "[DONE]")
	meter.readError(io.ErrUnexpectedEOF)
	require.Equal(t, "response.done", meter.TerminalEvent)
	require.Equal(t, "completed", meter.EndReason)
	require.True(t, meter.snapshot(nil, true).DownstreamAborted)

	basis := UsageEvidence{Version: 1, Kind: "usage", InputTokens: 7}
	base := basis.JSON()
	for _, bad := range []StreamUsageEvidence{
		{Protocol: "private-marker", EndReason: "eof"},
		{Protocol: "chat", TerminalEvent: "private-marker", EndReason: "timeout"},
		{Protocol: "messages", EndReason: "private-marker"},
	} {
		basis.StreamUsage = &bad
		require.Equal(t, base, basis.JSON())
	}
	basis.StreamUsage = nil
	basis.SentModel = strings.Repeat("x", 4096-len(base)-len(`,"sent_model":""`))
	base = basis.JSON()
	require.Len(t, base, 4096)
	basis.StreamUsage = &meter
	require.Equal(t, base, basis.JSON())
	require.Equal(t, &meter, basis.StreamUsage)
}
