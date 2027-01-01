//go:build unit

package service

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/stretchr/testify/require"
)

func TestSourcesUsageEvidenceStreamConflictResponses(t *testing.T) {
	for _, tc := range []struct{ name, header, outer, inner, end, reason string }{
		{"failed", "", "", `"status":"failed"`, "\n\n", "failed"},
		{"nested error", "", "", `"status":"completed","error":{"message":"private-marker"}`, "\n\n", "failed"},
		{"outer error", "", `"error":"private-marker",`, `"status":"completed"`, "\n\n", "failed"},
		{"active", "", "", `"status":"in_progress"`, "\n\n", "incomplete"},
		{"incomplete", "", "", `"status":"incomplete"`, "\n\n", "incomplete"},
		{"details", "", "", `"status":"completed","incomplete_details":{"reason":"private-marker"}`, "\n\n", "incomplete"},
		{"canceled", "", "", `"status":"cancelled"`, "\n\n", "canceled"},
		{"outer failure", "", `"status":"failed",`, `"status":"completed"`, "\n\n", "failed"},
		{"header failure", "event: response.failed\n", "", `"status":"completed"`, "\n\n", "failed"},
		{"unterminated", "", "", `"status":"completed"`, "\n", "eof"},
		{"empty errors", "", `"error":null,`, `"status":"completed","error":{},"incomplete_details":null`, "\n\n", "completed"},
	} {
		wire := chatText + tc.header + `data: {"type":"response.completed",` + tc.outer +
			`"response":{` + tc.inner + `,"usage":{"input_tokens":7,"output_tokens":2}}}` + tc.end
		for _, route := range []string{"direct", "passthrough", "chat", "messages"} {
			t.Run(tc.name+"/"+route, func(t *testing.T) {
				const model = "gpt-5.1"
				c, _ := chatKeepaliveContext()
				account := newOpenAIRejectedFieldTestAccount()
				up := &httpUpstreamRecorder{resp: evidenceSSE(wire)}
				s := newOpenAIRejectedFieldTestService(up)
				var result *OpenAIForwardResult
				var err error
				switch route {
				case "direct", "passthrough":
					account.Extra["openai_passthrough"] = route == "passthrough"
					body := []byte(`{"model":"gpt-5.1","stream":true,"input":"private-marker"}`)
					result, err = s.Forward(t.Context(), newOpenAIRejectedFieldTestContext(body), account, body)
					require.Len(t, up.requests, 1)
				case "chat":
					result, err = s.handleChatStreamingResponse(up.resp, c, account, model, model, model, time.Now(), 0)
				case "messages":
					result, err = s.handleAnthropicStreamingResponse(up.resp, c, account, model, model, model, time.Now())
				}
				require.NoError(t, err)
				require.NotNil(t, result)
				require.Equal(t, 7, result.Usage.InputTokens)
				require.Equal(t, 2, result.Usage.OutputTokens)
				facts := recordOpenAIStreamUsage(t, account, result)
				require.NotNil(t, facts)
				require.Equal(t, tc.reason, facts.EndReason)
				require.Equal(t, tc.reason != "eof", facts.TerminalUsage)
				require.Equal(t, tc.reason == "completed", facts.TerminalEvent == "response.completed")
			})
		}
	}
}

func TestSourcesUsageEvidenceStreamBoundaryMessages(t *testing.T) {
	const start = "event: message_start\n" + `data: {"type":"message_start","message":{"usage":{"input_tokens":7,"output_tokens":1}}}` + "\n\n"
	const label = "event: message_stop\n"
	const stop = `data: {"type":"message_stop"}`
	for _, tc := range []struct {
		name, tail, reason string
		broken             bool
	}{
		{"header only", label, "eof", false},
		{"no data", label + "\n", "eof", false},
		{"no boundary", label + stop + "\n", "eof", false},
		{"unexpected EOF", label + stop, "read_error", true},
		{"malformed", label + `data: {"type":"message_stop"` + "\n\n", "eof", false},
		{"mismatch", label + `data: {"type":"ping"}` + "\n\n", "eof", false},
		{"embedded error", label + `data: {"type":"message_stop","error":{"message":"private-marker"}}` + "\n\n", "failed", false},
		{"multiple data", label + stop + "\ndata: {}\n\n", "eof", false},
		{"error then stop", "event: error\n" + `data: {"type":"error","error":{"message":"private-marker"}}` + "\n\n" + label + stop + "\n\n", "failed", false},
		{"complete", label + stop + "\n\n", "completed", false},
	} {
		for _, route := range []string{"passthrough", "native"} {
			t.Run(tc.name+"/"+route, func(t *testing.T) {
				const model = "gpt-5.1"
				wire := start + tc.tail
				resp := evidenceSSE(wire)
				if tc.broken {
					resp.Body = &streamReadCloser{payload: []byte(wire), err: io.ErrUnexpectedEOF}
				}
				c, rec := chatKeepaliveContext()
				var facts *StreamUsageEvidence
				if route == "passthrough" {
					s := newForwardPartialUsageServiceForTest(nil)
					result, err := s.handleStreamingResponseAnthropicAPIKeyPassthrough(t.Context(), resp, c, newAnthropicAPIKeyAccountForTest(), time.Now(), model)
					require.NoError(t, err)
					require.Equal(t, 7, result.usage.InputTokens)
					require.Equal(t, 1, result.usage.OutputTokens)
					facts = result.streamUsage
				} else {
					s := newNativeAnthropicHangTestService(5)
					result, err := s.handleNativeAnthropicStreamingResponse(t.Context(), resp, c, newOpenAIRejectedFieldTestAccount(), model, model, model, nil, time.Now())
					require.NoError(t, err)
					require.Equal(t, 7, result.Usage.InputTokens)
					require.Equal(t, 1, result.Usage.OutputTokens)
					facts = result.streamUsage
				}
				if !tc.broken {
					require.Equal(t, wire, rec.Body.String())
				}
				require.NotNil(t, facts)
				require.True(t, facts.InitialUsage)
				require.Equal(t, tc.reason, facts.EndReason)
				require.Equal(t, tc.reason == "completed", facts.TerminalEvent == "message_stop")
			})
		}
	}
}

func TestSourcesUsageEvidenceStreamBoundaryMessageConversions(t *testing.T) {
	wire := strings.TrimSuffix(miniAnthropicSSEStream(), "\n")
	for _, route := range []string{"chat", "responses", "chat_completions", "gateway-responses"} {
		t.Run(route, func(t *testing.T) {
			const model = "gpt-5.1"
			c, _ := chatKeepaliveContext()
			s := newNativeAnthropicHangTestService(5)
			var facts *StreamUsageEvidence
			switch route {
			case "chat", "responses":
				var result *OpenAIForwardResult
				var err error
				if route == "chat" {
					result, err = s.handleCCStreamingFromNativeAnthropic(evidenceSSE(wire), c, model, model, model, nil, time.Now())
				} else {
					result, err = s.handleResponsesStreamingFromNativeAnthropic(evidenceSSE(wire), c, model, model, model, nil, time.Now(), apicompat.ResponsesClientToolMapping{})
				}
				require.NoError(t, err)
				require.Equal(t, 5, result.Usage.OutputTokens)
				facts = result.streamUsage
			default:
				handle := compatStreamHandlers()[strings.TrimPrefix(route, "gateway-")]
				result, err := handle(newCompatStreamIdleTestService(0), evidenceSSE(wire), c)
				require.NoError(t, err)
				require.Equal(t, 5, result.Usage.OutputTokens)
				facts = result.streamUsage
			}
			require.Equal(t, &StreamUsageEvidence{Protocol: "messages", InitialUsage: true, CumulativeUsage: true, TerminalEvent: "message_delta", EndReason: "done"}, facts)
		})
	}
}

func TestSourcesUsageEvidenceStreamConflictChat(t *testing.T) {
	const model = "gpt-5.1"
	const text = `data: {"choices":[{"index":0,"delta":{"content":"private-marker"}}]}` + "\n\n"
	const finish = `data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\n"
	const trailer = `data: {"choices":[],"usage":{"prompt_tokens":7,"completion_tokens":1}}` + "\n\n"
	for i, problem := range []string{
		`data: {"error":{"message":"private-marker"}}`,
		`data: {"type":"error","message":"private-marker"}`,
		"event: error\ndata: {}",
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"error"}]}`,
	} {
		for _, route := range []string{"raw", "responses", "messages"} {
			t.Run(fmt.Sprintf("%d/%s", i, route), func(t *testing.T) {
				wire := text + problem + "\n\n" + finish + trailer + "data: [DONE]\n\n"
				c, rec := chatKeepaliveContext()
				s := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig()}
				account := rawChatCompletionsTestAccount()
				var result *OpenAIForwardResult
				var err error
				switch route {
				case "raw":
					result, err = s.streamRawChatCompletions(c, evidenceSSE(wire), account, model, model, model, nil, nil, time.Now(), 0)
					require.Equal(t, wire, rec.Body.String())
				case "responses":
					result, err = s.streamChatCompletionsAsResponses(c, evidenceSSE(wire), account, model, nil, nil, false, nil, model, model, nil, nil, time.Now())
				case "messages":
					result, err = s.streamChatCompletionsAsAnthropic(c, evidenceSSE(wire), account, model, model, model, nil, nil, time.Now())
				}
				if route == "responses" {
					require.ErrorIs(t, err, errChatResponsesStreamFailed)
					require.Equal(t, 1, strings.Count(rec.Body.String(), "event: response.failed"))
					require.NotContains(t, rec.Body.String(), "event: response.completed")
				} else {
					require.NoError(t, err)
				}
				require.NotNil(t, result)
				require.Equal(t, 7, result.Usage.InputTokens)
				require.Equal(t, 1, result.Usage.OutputTokens)
				facts := recordOpenAIStreamUsage(t, account, result)
				require.Equal(t, "failed", facts.EndReason)
				require.Equal(t, "error", facts.TerminalEvent)
			})
		}
	}
}

func TestSourcesUsageEvidenceStreamBoundaryDisconnected(t *testing.T) {
	for _, interval := range []int{0, 5} {
		for _, ending := range []string{"", "\n", "\n\n", "\r\n\r\n"} {
			t.Run(fmt.Sprintf("interval=%d/ending=%q", interval, ending), func(t *testing.T) {
				c, _ := chatKeepaliveContext()
				c.Writer = &failWriteResponseWriter{ResponseWriter: c.Writer}
				s := newOpenAIRejectedFieldTestService(nil)
				s.cfg.Gateway.StreamDataIntervalTimeout = interval
				wire := chatText + strings.TrimRight(chatComplete, "\n") + ending
				got, err := s.handleStreamingResponse(t.Context(), evidenceSSE(wire), c, newOpenAIRejectedFieldTestAccount(), time.Now(), "model", "model")
				require.NoError(t, err)
				require.Equal(t, 2, got.usage.OutputTokens)
				require.True(t, got.streamUsage.DownstreamAborted)
				complete := strings.Count(ending, "\n") == 2
				require.Equal(t, complete, got.streamUsage.TerminalUsage)
				require.Equal(t, complete, got.streamUsage.EndReason == "completed")
			})
		}
	}
}

func TestSourcesUsageEvidenceStreamOrdering(t *testing.T) {
	for _, tc := range []struct{ first, last, reason string }{
		{"error", "response.completed", "failed"},
		{"response.failed", "response.done", "failed"},
		{"response.incomplete", "response.completed", "incomplete"},
		{"response.canceled", "response.done", "canceled"},
		{"response.completed", "response.failed", "failed"},
		{"error", "message_delta", "failed"},
		{"error", "message_stop", "failed"},
		{"error", "finish_reason", "failed"},
	} {
		t.Run(tc.first+"/"+tc.last, func(t *testing.T) {
			var m StreamUsageEvidence
			m.terminal(tc.first)
			m.terminal(tc.last)
			m.terminal("[DONE]")
			require.Equal(t, tc.reason, m.EndReason)
		})
	}
}

func TestSourcesUsageEvidenceStreamBoundaryMessagesGateway(t *testing.T) {
	const start = "event: message_start\n" + `data: {"type":"message_start","message":{"usage":{"input_tokens":7}}}` + "\n\n"
	for _, tc := range []struct{ name, frame, reason string }{
		{"bad json", `data: {"type":"message_stop"`, "eof"},
		{"wrong name", `data: {"type":"ping"}`, "eof"},
		{"error", `data: {"type":"message_stop","error":"private-marker"}`, "failed"},
		{"valid", `data: {"type":"message_stop"}`, "completed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := chatKeepaliveContext()
			s := newForwardPartialUsageServiceForTest(nil)
			resp := evidenceSSE(start + "event: message_stop\n" + tc.frame + "\n\n")
			got, err := s.handleStreamingResponse(t.Context(), resp, c, newAnthropicOAuthAccountForPartialUsageTest(), time.Now(), "model", "model", false)
			require.NoError(t, err)
			require.Equal(t, 7, got.usage.InputTokens)
			require.True(t, got.streamUsage.InitialUsage)
			require.Equal(t, tc.reason, got.streamUsage.EndReason)
		})
	}
}

func TestSourcesUsageEvidenceStreamBoundaryPreservesBilledCounters(t *testing.T) {
	const model = "gpt-5.1"
	const start = `data: {"type":"message_start","message":{"usage":{"input_tokens":7,"output_tokens":1}}}` + "\n\n"
	const stop = `data: {"type":"message_stop"}` + "\n\n"
	const delta = `data: {"type":"message_delta","usage":{"output_tokens":5}}`
	for _, tc := range []struct{ name, wire, end string }{
		{"truncated counter", start + delta, "eof"},
		{"late counter", start + stop + delta + "\n\n", "completed"},
		{"late error", start + delta + "\n\n" + stop + "event: error\ndata: {}\n\n" + stop, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := chatKeepaliveContext()
			account := newOpenAIRejectedFieldTestAccount()
			s := newNativeAnthropicHangTestService(5)
			got, err := s.handleNativeAnthropicStreamingResponse(t.Context(), evidenceSSE(tc.wire), c, account, model, model, model, nil, time.Now())
			if tc.end == "eof" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.NotNil(t, got)
			require.Equal(t, 7, got.Usage.InputTokens)
			require.Equal(t, 5, got.Usage.OutputTokens)
			facts := recordOpenAIStreamUsage(t, account, got)
			require.Equal(t, tc.end, facts.EndReason)
			require.True(t, facts.InitialUsage)
			require.Equal(t, tc.name == "late error", facts.CumulativeUsage)
		})
	}
}
