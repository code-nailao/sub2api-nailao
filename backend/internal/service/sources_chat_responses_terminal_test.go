//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestChatResponsesBridgeRequiresConfirmedTerminal(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const partial = `data: {"id":"chat-fixture","choices":[{"delta":{"content":"fixture text"},"finish_reason":null}]}` + "\n\n"
	const finish = `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\n"
	const usage = `data: {"choices":[],"usage":{"prompt_tokens":4,"completion_tokens":3,"total_tokens":7}}` + "\n\n"
	const zeroUsage = `data: {"choices":[],"usage":{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0}}` + "\n\n"
	const done = "data: [DONE]\n\n"
	const errorData = `data: {"error":{"message":"private fixture detail"},"usage":{"prompt_tokens":70,"completion_tokens":90}}` + "\n\n"

	for _, tc := range []struct {
		name, wire, endReason    string
		terminal                 string
		cause                    error
		usage                    int
		sse, heartbeat           bool
		wantOutput, rejectOutput string
	}{
		{name: "empty EOF", cause: ErrOpenAIUpstreamStreamTruncated, endReason: "eof"},
		{name: "comments only", wire: ": ping\n\n", cause: ErrOpenAIUpstreamStreamTruncated, endReason: "eof"},
		{name: "done only", wire: done, cause: ErrOpenAIUpstreamStreamTruncated, endReason: "eof"},
		{name: "EOF after downstream heartbeat", heartbeat: true, cause: ErrOpenAIUpstreamStreamTruncated, endReason: "eof", sse: true},
		{name: "partial EOF", wire: partial, cause: ErrOpenAIUpstreamStreamTruncated, endReason: "eof", sse: true, wantOutput: "fixture text"},
		{name: "partial done", wire: partial + done, cause: ErrOpenAIUpstreamStreamTruncated, endReason: "eof", sse: true},
		{name: "usage is not terminal", wire: usage + done, cause: ErrOpenAIUpstreamStreamTruncated, endReason: "eof", usage: 3, sse: true},
		{name: "last JSON missing frame separator", wire: partial + strings.TrimSuffix(finish, "\n"), cause: ErrOpenAIUpstreamStreamTruncated, endReason: "eof", sse: true},
		{name: "invalid terminal JSON", wire: partial + "data: {bad}\n\n" + finish + done, cause: errChatResponsesInvalidEvent, endReason: "eof", sse: true},
		{name: "invalid finish reason", wire: partial + strings.Replace(finish, "stop", "unknown", 1) + done, cause: errChatResponsesInvalidEvent, endReason: "eof", sse: true},
		{name: "canceled finish", wire: partial + strings.Replace(finish, "stop", "cancelled", 1) + done, cause: errChatResponsesStreamFailed, endReason: "failed", sse: true},
		{name: "contradictory finish", wire: partial + finish + strings.Replace(finish, "stop", "length", 1) + done, cause: errChatResponsesInvalidEvent, endReason: "eof", sse: true},
		{name: "post finish text with repeated stop", wire: partial + finish + `data: {"choices":[{"delta":{"content":"fixture late text"},"finish_reason":"stop"}]}` + "\n\n" + done, cause: errChatResponsesInvalidEvent, endReason: "eof", sse: true, rejectOutput: "fixture late text"},
		{name: "post finish tool with repeated stop", wire: partial + finish + `data: {"choices":[{"delta":{"tool_calls":[{"id":"call_late","function":{"name":"lookup","arguments":"{}"}}]},"finish_reason":"stop"}]}` + "\n\n" + done, cause: errChatResponsesInvalidEvent, endReason: "eof", sse: true, rejectOutput: "call_late"},
		{name: "post finish legacy function without a finish reason", wire: partial + finish + `data: {"choices":[{"delta":{"function_call":{"name":"lookup","arguments":"{}"}},"finish_reason":null}]}` + "\n\n" + done, cause: errChatResponsesInvalidEvent, endReason: "eof", sse: true},
		{name: "post finish repeated stop with empty delta", wire: partial + finish + `data: {"choices":[{"delta":{"content":"","function_call":null},"finish_reason":"stop"}]}` + "\n\n" + usage + done, terminal: "response.completed", endReason: "done", usage: 3, sse: true},
		{name: "first finish can carry text", wire: `data: {"choices":[{"delta":{"content":"fixture final text"},"finish_reason":"stop"}]}` + "\n\n" + done, terminal: "response.completed", endReason: "done", sse: true, wantOutput: "fixture final text"},
		{name: "duplicate finish key", wire: strings.Replace(finish, `"finish_reason":"stop"`, `"finish_reason":"error","finish_reason":"stop"`, 1), cause: errChatResponsesInvalidEvent, endReason: "eof"},
		{name: "error alone with unconfirmed usage", wire: errorData + done, cause: errChatResponsesStreamFailed, endReason: "failed"},
		{name: "error between usage and finish", wire: partial + usage + errorData + finish + done, cause: errChatResponsesStreamFailed, endReason: "failed", usage: 3, sse: true},
		{name: "error event followed by usage", wire: partial + finish + "event: error\ndata: {}\n\n" + usage + zeroUsage + done, cause: errChatResponsesStreamFailed, endReason: "failed", usage: 3, sse: true},
		{name: "provider error string", wire: partial + finish + "data: {\"error\":\"private fixture detail\"}\n\n" + done, cause: errChatResponsesStreamFailed, endReason: "failed", sse: true},
		{name: "clean EOF with finish and trailer", wire: partial + finish + usage, terminal: "response.completed", endReason: "done", usage: 3, sse: true, wantOutput: "fixture text"},
		{name: "valid finish with partial usage trailer", wire: partial + finish + strings.TrimSuffix(usage, "\n"), terminal: "response.completed", endReason: "done", sse: true},
		{name: "success with empty output and null error field", wire: "data: {\"error\":null,\"choices\":[{\"finish_reason\":\"stop\",\"delta\":{\"content\":\"\"}}]}\n\n" + done, terminal: "response.completed", endReason: "done", sse: true},
		{name: "length", wire: partial + strings.Replace(finish, "stop", "length", 1) + usage + done, terminal: "response.incomplete", endReason: "done", usage: 3, sse: true, wantOutput: "max_output_tokens"},
		{name: "content filter", wire: strings.Replace(finish, "stop", "content_filter", 1) + done, terminal: "response.incomplete", endReason: "done", sse: true},
		{name: "refusal", wire: "data: {\"choices\":[{\"delta\":{\"refusal\":\"fixture refusal\"},\"finish_reason\":\"stop\"}]}\n\n" + done, terminal: "response.completed", endReason: "done", sse: true, wantOutput: "response.refusal.done"},
		{name: "tool call", wire: "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"id\":\"call_fixture\",\"function\":{\"name\":\"lookup\",\"arguments\":\"{}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n" + usage, terminal: "response.completed", endReason: "done", usage: 3, sse: true, wantOutput: "response.function_call_arguments.done"},
		{name: "multiline CRLF finish", wire: partial + "event: message\r\ndata: {\"choices\":[\r\ndata: {\"delta\":{},\"finish_reason\":\"stop\"}]}\r\n\r\n", terminal: "response.completed", endReason: "done", sse: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{"model":"gpt-5.4","input":"fixture","stream":true}`)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			if tc.heartbeat {
				_, writeErr := c.Writer.WriteString(": ping\n\n")
				require.NoError(t, writeErr)
				c.Writer.Flush()
			}
			SetOpsUpstreamError(c, http.StatusTooManyRequests, "prior attempt", "")
			appendOpsUpstreamError(c, OpsUpstreamErrorEvent{UpstreamStatusCode: http.StatusTooManyRequests, Kind: "failover", Message: "prior attempt"})

			upstream := &httpUpstreamRecorder{resp: &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader(tc.wire)),
			}}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			result, err := svc.Forward(context.Background(), c, forceChatResponsesFallbackAccount(), body)
			require.Len(t, upstream.requests, 1)
			require.NotNil(t, result)
			require.False(t, result.ClientDisconnect)
			require.Equal(t, tc.usage, result.Usage.OutputTokens)

			wire := rec.Body.String()
			if tc.wantOutput != "" {
				require.Contains(t, wire, tc.wantOutput)
			}
			if tc.rejectOutput != "" {
				require.NotContains(t, wire, tc.rejectOutput)
			}
			require.NotContains(t, wire, "private fixture detail")
			if tc.cause != nil {
				require.ErrorIs(t, err, tc.cause)
				var retry *UpstreamFailoverError
				require.NotErrorAs(t, err, &retry)
				require.True(t, IsResponseCommitted(c), "the handler must not append another terminal")
				if !tc.sse {
					require.Equal(t, http.StatusBadGateway, rec.Code)
					require.NotEmpty(t, gjson.Get(wire, "error.code").Str)
					require.Equal(t, "false", rec.Header().Get("X-Should-Retry"))
					require.Equal(t, tc.endReason, result.streamUsage.EndReason)
					return
				}
				ops, ok := GetOpsStreamError(c)
				require.True(t, ok)
				require.True(t, ops.CountTowardsSLA)
				require.Equal(t, http.StatusBadGateway, ops.UpstreamStatus)
				require.Equal(t, http.StatusTooManyRequests, ops.UpstreamErrors[0].UpstreamStatusCode)
				require.Equal(t, "stream_error", ops.UpstreamErrors[len(ops.UpstreamErrors)-1].Kind)
				require.NotContains(t, wire, "data: [DONE]")
			} else {
				require.NoError(t, err)
				require.Equal(t, 1, strings.Count(wire, "data: [DONE]"))
			}

			require.Equal(t, tc.endReason, result.streamUsage.EndReason)
			require.Equal(t, http.StatusOK, rec.Code)
			createdID, lastNumber := "", -1
			var terminal *apicompat.ResponsesResponse
			terminalEvent := ""
			for line := range strings.SplitSeq(wire, "\n") {
				payload, ok := extractOpenAISSEDataLine(line)
				if !ok || payload == "[DONE]" {
					continue
				}
				event := gjson.Parse(payload)
				number := int(event.Get("sequence_number").Int())
				require.Greater(t, number, lastNumber)
				lastNumber = number
				switch event.Get("type").Str {
				case "response.created":
					createdID = event.Get("response.id").Str
				case "response.completed", "response.incomplete", "response.failed":
					require.Empty(t, terminalEvent, "exactly one public terminal")
					terminalEvent = event.Get("type").Str
					terminal = &apicompat.ResponsesResponse{ID: event.Get("response.id").Str, Status: event.Get("response.status").Str}
				}
			}
			if tc.cause != nil {
				require.Equal(t, "response.failed", terminalEvent)
				require.NotEmpty(t, terminal.ID)
				if !tc.heartbeat {
					require.NotEmpty(t, createdID)
					require.Equal(t, createdID, terminal.ID)
				}
				require.Equal(t, "failed", terminal.Status)
			} else {
				require.Equal(t, tc.terminal, terminalEvent)
				require.Equal(t, strings.TrimPrefix(tc.terminal, "response."), terminal.Status)
			}
		})
	}
}

func TestHostedChatResponsesBridgeSettlesConfirmedUsageWithoutReplaying(t *testing.T) {
	const partial = `data: {"id":"chat-fixture","choices":[{"delta":{"content":"fixture text"},"finish_reason":null}]}` + "\n\n"
	const usage = `data: {"choices":[],"usage":{"prompt_tokens":4,"completion_tokens":3,"total_tokens":7}}` + "\n\n"
	for _, tc := range []struct {
		name, wire string
		completed  bool
		usage      int
	}{
		{name: "empty EOF"},
		{name: "partial EOF", wire: partial},
		{name: "partial metered EOF", wire: partial + usage, usage: 3},
		{name: "late error", wire: partial + usage + `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\nevent: error\ndata: {}\n\ndata: [DONE]\n\n", usage: 3},
		{name: "finish before EOF", wire: partial + `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\n" + usage, usage: 3, completed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			result, journal, wire, err := deepSeekHostedProtocolFixture(t, "responses", map[string]any{"stream": true}, func(req *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, "/v1/chat/completions", req.URL.Path)
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader(tc.wire)),
				}, nil
			})
			require.Equal(t, 1, calls)
			require.NotNil(t, result)
			require.Len(t, result.DeepSeekModelTurns, 1)
			require.False(t, result.ClientDisconnect)
			require.Zero(t, result.DeepSeekTools.SearchCount)
			require.Zero(t, result.DeepSeekTools.FetchCount)
			require.Equal(t, tc.usage, result.Usage.OutputTokens)
			require.NotEmpty(t, journal.checkpoints)
			checkpoint := journal.checkpoints[len(journal.checkpoints)-1]
			require.Equal(t, tc.usage, checkpoint.Usage.OutputTokens)
			if tc.usage > 0 {
				require.Positive(t, checkpoint.Command.BalanceCost)
			} else {
				require.Zero(t, checkpoint.Command.BalanceCost)
			}
			if tc.completed {
				require.NoError(t, err)
				require.Equal(t, 1, strings.Count(wire, "event: response.completed"))
			} else {
				require.Error(t, err)
				var retry *UpstreamFailoverError
				require.NotErrorAs(t, err, &retry)
				require.NotContains(t, wire, "event: response.completed")
				if strings.Contains(tc.wire, "fixture text") {
					var failure *DeepSeekStreamFailure
					require.ErrorAs(t, err, &failure)
					require.Equal(t, "responses", failure.Protocol)
					require.Contains(t, wire, "fixture text")
					// The hosted handler owns the public failure event.
					require.NotContains(t, wire, "event: response.failed")
				}
			}
		})
	}
}

func TestChatResponsesBridgeKeepsPerRequestChargeBoundToConfirmedWork(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const model = "gpt-5.4"
	const partial = `data: {"choices":[{"delta":{"content":"fixture"},"finish_reason":null}]}` + "\n\n"
	const finish = `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\n"
	const usage = `data: {"choices":[],"usage":{"prompt_tokens":4,"completion_tokens":3,"total_tokens":7}}` + "\n\n"
	for _, tc := range []struct {
		name, wire string
		completed  bool
		charged    bool
	}{
		{name: "no evidence of work", wire: partial},
		{name: "confirmed metering before truncation", wire: partial + usage, charged: true},
		{name: "legitimate empty completion", wire: finish, completed: true, charged: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &httpUpstreamRecorder{resp: &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader(tc.wire)),
			}}
			account := forceChatResponsesFallbackAccount()
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			forwarder := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			result, err := forwarder.Forward(context.Background(), c, account, []byte(`{"model":"gpt-5.4","input":"fixture","stream":true}`))
			require.NotNil(t, result)
			if tc.completed {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrOpenAIUpstreamStreamTruncated)
			}

			user := &User{ID: 2}
			group := &Group{ID: 1, Platform: PlatformOpenAI, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{{
				Models: []string{model}, BillingMode: BillingModePerRequest, PerRequestPrice: testPtrFloat64(0.05),
			}}}
			key := &APIKey{ID: 1, GroupID: &group.ID, User: user, Group: group}
			billingRepo := &openAIRecordUsageBillingRepoStub{}
			usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
			usageSvc := newOpenAIRecordUsageServiceForTest(usageRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
			usageSvc.usageBillingRepo = billingRepo
			usageSvc.resolver = NewModelPricingResolver(nil, usageSvc.billingService)
			require.NoError(t, usageSvc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
				Result: result, APIKey: key, User: user, Account: account,
			}))
			require.NotNil(t, usageRepo.lastLog)
			if tc.charged {
				require.Equal(t, 1, billingRepo.calls)
				require.Positive(t, billingRepo.lastCmd.BalanceCost)
			} else {
				require.Zero(t, usageRepo.lastLog.ActualCost)
				if billingRepo.lastCmd != nil {
					require.Zero(t, billingRepo.lastCmd.BalanceCost)
				}
			}
		})
	}
}
