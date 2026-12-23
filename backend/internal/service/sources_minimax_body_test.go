//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func miniMaxNativeAccount(protocol string) *Account {
	account := adaptiveProtocolTestAccount(PlatformMiniMax, nil)
	account.Credentials["api_protocol"] = protocol
	account.Extra = map[string]any{"minimax_body_passthrough": true}
	return account
}

func TestMiniMaxBodyResponses(t *testing.T) {
	const input = `{ "model":"MiniMax-M4","input":[{"role":"user","content":"fixture"}],"max_output_tokens":8192,"reasoning":{"effort":"none"},"reasoning_effort":"none","max_completion_tokens":256,"prompt_cache_retention":"24h","safety_identifier":"fixture","vendor":{"large":9007199254740993},"tools":[{"type":"function","name":"lookup","parameters":{"type":null}}]}`
	const reply = `{"id":"resp_fixture","object":"response","status":"completed","output":[],"usage":{"input_tokens":17,"output_tokens":6}}`
	for _, tc := range []struct {
		name, protocol, platform string
		flag                     any
		preserve                 bool
	}{
		{"unset", APIProtocolResponses, PlatformMiniMax, nil, false},
		{"disabled", APIProtocolAdaptive, PlatformMiniMax, false, false},
		{"not a boolean", APIProtocolResponses, PlatformMiniMax, "true", false},
		{"another platform", APIProtocolAdaptive, PlatformKimi, true, false},
		{"native", APIProtocolResponses, PlatformMiniMax, true, true},
		{"adaptive", APIProtocolAdaptive, PlatformMiniMax, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := miniMaxNativeAccount(tc.protocol)
			account.Platform = tc.platform
			if tc.flag == nil {
				account.Extra = nil
			} else {
				account.Extra["minimax_body_passthrough"] = tc.flag
			}
			upstream := &httpUpstreamRecorder{resp: &http.Response{
				StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(reply)),
			}}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			body := []byte(input)
			c := adaptiveProtocolTestContext("/v1/responses", body)
			c.Request.Header.Set("Authorization", "Bearer client-placeholder")
			result, err := svc.Forward(context.Background(), c, account, body)
			require.NoError(t, err)
			require.Len(t, upstream.requests, 1)
			require.Equal(t, "/v1/responses", upstream.lastReq.URL.Path)
			require.Equal(t, "Bearer "+account.GetCredential("api_key"), upstream.lastReq.Header.Get("Authorization"))
			require.Equal(t, input, string(body), "the original request must survive an account switch")
			if tc.preserve {
				require.Equal(t, input, string(upstream.lastBody))
			} else {
				require.False(t, gjson.GetBytes(upstream.lastBody, "max_output_tokens").Exists())
				require.False(t, gjson.GetBytes(upstream.lastBody, "reasoning.effort").Exists())
				require.Equal(t, gjson.False, gjson.GetBytes(upstream.lastBody, "store").Type)
			}
			require.EqualValues(t, 17, result.Usage.InputTokens)
			require.EqualValues(t, 6, result.Usage.OutputTokens)
		})
	}
}

func TestMiniMaxBodyResponsesStreamMappingAndBilling(t *testing.T) {
	const input = `{"model":"public-alias","stream":true,"input":"fixture","reasoning":{"effort":"minimal"},"max_output_tokens":1024,"store":false,"client_extension":{"mode":"vendor"}}`
	const completed = `{"type":"response.completed","response":{"id":"resp_fixture","model":"MiniMax-M4","status":"completed","output":[],"usage":{"input_tokens":1200,"input_tokens_details":{"cached_tokens":800},"output_tokens":300}}}`
	upstream := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: io.NopCloser(strings.NewReader("data: " + completed + "\n\n")),
	}}
	usage := &openAIRecordUsageLogRepoStub{inserted: true}
	billing := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: true}}
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(usage, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	svc.cfg.Default.RateMultiplier = 1
	svc.httpUpstream = upstream
	account := miniMaxNativeAccount(APIProtocolAdaptive)
	account.Credentials["model_mapping"] = map[string]any{"public-alias": "MiniMax-M4"}
	require.False(t, account.IsModelSupported("not-allowed"))
	require.False(t, account.IsOpenAIPassthroughEnabled())
	body := []byte(input)
	c := adaptiveProtocolTestContext("/v1/responses", body)
	ctx := context.Background()
	result, err := svc.Forward(ctx, c, account, body)
	require.NoError(t, err)
	require.Equal(t, strings.Replace(input, "public-alias", "MiniMax-M4", 1), string(upstream.lastBody))
	require.True(t, result.Stream)
	require.Equal(t, "MiniMax-M4", result.UpstreamModel)
	require.NoError(t, svc.RecordUsage(ctx, &OpenAIRecordUsageInput{
		Result: result, Account: account, User: &User{ID: 21},
		APIKey: &APIKey{ID: 22, Group: &Group{Platform: PlatformMiniMax, RateMultiplier: 1}},
	}))
	require.NotNil(t, usage.lastLog)
	require.Equal(t, 800, usage.lastLog.CacheReadTokens)
	require.Equal(t, 400, usage.lastLog.InputTokens)
	require.Equal(t, 300, usage.lastLog.OutputTokens)
	require.NotNil(t, billing.lastCmd)
	require.Positive(t, usage.lastLog.ActualCost)
	require.Equal(t, usage.lastLog.ActualCost, billing.lastCmd.BalanceCost)
}

func TestMiniMaxBodyNeverRetriesByDroppingRejectedField(t *testing.T) {
	body := []byte(`{"model":"MiniMax-M4","input":"fixture","reasoning":{"effort":"none"},"max_output_tokens":128}`)
	for _, field := range []string{"max_output_tokens", "reasoning.effort"} {
		t.Run(field, func(t *testing.T) {
			reply := `{"error":{"type":"invalid_request_error","code":"unsupported_parameter","param":"` + field + `","message":"Unsupported parameter: '` + field + `'."}}`
			upstream := &httpUpstreamRecorder{resp: &http.Response{
				StatusCode: http.StatusBadRequest, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(reply)),
			}}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			r := newConversationGuardRecorder("/v1/responses", body)
			result, err := svc.Forward(context.Background(), r.c, miniMaxNativeAccount(APIProtocolResponses), body)
			require.Error(t, err)
			var failover *UpstreamFailoverError
			require.NotErrorAs(t, err, &failover)
			require.Nil(t, result)
			require.Len(t, upstream.requests, 1)
			require.Equal(t, body, upstream.lastBody)
			require.Equal(t, http.StatusBadRequest, r.rec.Code)
			require.Equal(t, field, gjson.Get(r.rec.Body.String(), "error.param").String())
		})
	}
}

func TestMiniMaxBodyStatelessAndAdmissionGuards(t *testing.T) {
	for _, field := range []string{`"conversation":"conv_fixture"`, `"previous_response_id":"resp_fixture"`, `"store":true`, `"prompt_cache_options":{"prewarm":true}`} {
		body := []byte(`{"model":"MiniMax-M4","input":"fixture",` + field + `}`)
		upstream := &httpUpstreamRecorder{err: errors.New("must not be sent")}
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
		c := adaptiveProtocolTestContext("/v1/responses", body)
		_, err := svc.Forward(context.Background(), c, miniMaxNativeAccount(APIProtocolAdaptive), body)
		require.Error(t, err)
		require.Empty(t, upstream.requests)
	}
}

func TestMiniMaxBodyNativeMessages(t *testing.T) {
	const input = `{"model":"MiniMax-M4","max_tokens":32,"messages":[{"role":"user","content":[{"type":"text","text":""},{"type":"text","text":"fixture"}]}],"context_management":{"edits":[]},"tools":[{"name":"lookup","input_schema":{"type":null}}],"thinking":{"type":"enabled","budget_tokens":16}}`
	for _, stream := range []bool{false, true} {
		body := []byte(input)
		resp := nativeAnthropicBufferedResponse()
		if stream {
			resp = nativeAnthropicStreamResponse()
			body = []byte(strings.Replace(input, `"max_tokens"`, `"stream":true,"max_tokens"`, 1))
		}
		upstream := &httpUpstreamRecorder{resp: resp}
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
		c := adaptiveProtocolTestContext("/v1/messages", body)
		result, err := svc.ForwardAsAnthropic(context.Background(), c, miniMaxNativeAccount(APIProtocolAdaptive), body, "", "")
		require.NoError(t, err)
		require.True(t, strings.HasSuffix(upstream.lastReq.URL.Path, "/v1/messages"))
		require.Equal(t, string(body), string(upstream.lastBody))
		require.Equal(t, stream, result.Stream)
		require.EqualValues(t, 93, result.Usage.InputTokens)
		require.EqualValues(t, 16, result.Usage.OutputTokens)
	}
}

func TestMiniMaxBodyNativeChatStillMeters(t *testing.T) {
	body := []byte(`{"model":"MiniMax-M4","stream":true,"stream_options":{"include_usage":false,"vendor":true},"messages":[{"role":"developer","content":"fixture"}],"reasoning_effort":"none","max_tokens":128,"client_extension":{"mode":"vendor"}}`)
	chunk := `data: {"id":"chatcmpl_fixture","object":"chat.completion.chunk","model":"MiniMax-M4","choices":[{"index":0,"delta":{"content":"ok"}}]}

data: {"id":"chatcmpl_fixture","object":"chat.completion.chunk","model":"MiniMax-M4","choices":[],"usage":{"prompt_tokens":9,"completion_tokens":4,"total_tokens":13}}

data: [DONE]

`
	upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(chunk))}}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
	result, err := svc.ForwardAsChatCompletions(context.Background(), adaptiveProtocolTestContext("/v1/chat/completions", body), miniMaxNativeAccount(APIProtocolChatCompletions), body, "", "")
	require.NoError(t, err)
	require.Equal(t, "/v1/chat/completions", upstream.lastReq.URL.Path)
	require.Equal(t, strings.Replace(string(body), `"include_usage":false`, `"include_usage":true`, 1), string(upstream.lastBody))
	require.EqualValues(t, 9, result.Usage.InputTokens)
	require.EqualValues(t, 4, result.Usage.OutputTokens)
}

func TestMiniMaxBodyKeepsProtocolBridges(t *testing.T) {
	for _, tc := range cnProtocolIngressCases() {
		t.Run(tc.name, func(t *testing.T) {
			account := miniMaxNativeAccount(APIProtocolResponses)
			if tc.name == "responses" {
				account.Credentials["api_protocol"] = APIProtocolChatCompletions
			}
			body := []byte(strings.Replace(string(tc.body), "deepseek-chat", "MiniMax-M4", 1))
			upstream := &httpUpstreamRecorder{err: errors.New("stop after capture")}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			require.Error(t, tc.forward(svc, adaptiveProtocolTestContext(tc.path, body), account, body))
			require.Len(t, upstream.requests, 1)
			if tc.name == "responses" {
				require.Equal(t, "/v1/chat/completions", upstream.lastReq.URL.Path)
				require.True(t, gjson.GetBytes(upstream.lastBody, "messages").IsArray())
			} else {
				require.Equal(t, "/v1/responses", upstream.lastReq.URL.Path)
				require.True(t, gjson.GetBytes(upstream.lastBody, "input").Exists())
				require.Equal(t, gjson.False, gjson.GetBytes(upstream.lastBody, "store").Type)
			}
		})
	}
}

func TestMiniMaxBodyStopsOnAmbiguousTransport(t *testing.T) {
	for _, tc := range cnProtocolIngressCases() {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(strings.Replace(string(tc.body), "deepseek-chat", "MiniMax-M4", 1))
			upstream := &httpUpstreamRecorder{err: io.ErrUnexpectedEOF}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			c := adaptiveProtocolTestContext(tc.path, body)
			err := tc.forward(svc, c, miniMaxNativeAccount(APIProtocolAdaptive), body)
			require.Error(t, err)
			require.Len(t, upstream.requests, 1)
			require.Nil(t, upstream.lastReq.GetBody)
			var failover *UpstreamFailoverError
			if errors.As(err, &failover) {
				require.Equal(t, NextAccountStop, failover.NextAccountAction)
			}
		})
	}
}

func TestMiniMaxBodyAccountAndProtocolBoundary(t *testing.T) {
	var absent *Account
	require.False(t, absent.PreservesMiniMaxBody(APIProtocolResponses))
	account := miniMaxNativeAccount(APIProtocolAdaptive)
	for _, protocol := range []string{APIProtocolChatCompletions, APIProtocolAnthropic, APIProtocolResponses} {
		require.True(t, account.PreservesMiniMaxBody(protocol))
	}
	account.Type = AccountTypeOAuth
	require.False(t, account.PreservesMiniMaxBody(APIProtocolResponses))
	account.Type = AccountTypeAPIKey
	delete(account.Credentials, "api_protocol")
	require.False(t, account.PreservesMiniMaxBody(APIProtocolResponses))
	require.True(t, account.PreservesMiniMaxBody(APIProtocolChatCompletions))
}

func TestMiniMaxBodyImageAdmissionAfterMapping(t *testing.T) {
	account := miniMaxNativeAccount(APIProtocolAdaptive)
	account.Credentials["model_mapping"] = map[string]any{"alias": "gpt-image-2"}
	body := []byte(`{"model":"alias","input":"fixture"}`)
	r := newConversationGuardRecorder("/v1/responses", body)
	r.c.Set("api_key", &APIKey{Group: &Group{AllowImageGeneration: false}})
	upstream := &httpUpstreamRecorder{err: errors.New("not expected")}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
	_, err := svc.Forward(context.Background(), r.c, account, body)
	require.Error(t, err)
	require.Equal(t, http.StatusForbidden, r.rec.Code)
	require.Empty(t, upstream.requests)
}

func TestMiniMaxBodyTimeoutNotReplayed(t *testing.T) {
	for _, tc := range cnProtocolIngressCases() {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(strings.Replace(string(tc.body), "deepseek-chat", "MiniMax-M4", 1))
			r := newConversationGuardRecorder(tc.path, body)
			upstream := &httpUpstreamRecorder{resp: &http.Response{
				StatusCode: http.StatusRequestTimeout, Header: make(http.Header), Body: http.NoBody,
			}}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			err := tc.forward(svc, r.c, miniMaxNativeAccount(APIProtocolAdaptive), body)
			require.Error(t, err)
			require.Len(t, upstream.requests, 1)
			var failover *UpstreamFailoverError
			require.NotErrorAs(t, err, &failover)
			require.Equal(t, http.StatusRequestTimeout, r.rec.Code)
			require.Equal(t, "false", r.rec.Header().Get("x-should-retry"))
		})
	}
}

func TestMiniMaxBodyAmbiguousHTTPResponses(t *testing.T) {
	for _, tc := range cnProtocolIngressCases() {
		for _, status := range []int{http.StatusGatewayTimeout, http.StatusBadGateway, http.StatusTooManyRequests, http.StatusOK} {
			t.Run(tc.name+"/"+http.StatusText(status), func(t *testing.T) {
				body := []byte(strings.Replace(string(tc.body), "deepseek-chat", "MiniMax-M4", 1))
				mime := "application/json"
				if status == http.StatusOK && tc.name != "messages" {
					body = []byte(strings.Replace(string(body), `"stream":false`, `"stream":true`, 1))
					mime = "text/event-stream"
				}
				r := newConversationGuardRecorder(tc.path, body)
				up := &httpUpstreamRecorder{resp: &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {mime}}, Body: http.NoBody}}
				svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
				err := tc.forward(svc, r.c, miniMaxNativeAccount(APIProtocolAdaptive), body)
				require.Error(t, err)
				require.Len(t, up.requests, 1)
				var failure *UpstreamFailoverError
				if status == http.StatusTooManyRequests {
					require.ErrorAs(t, err, &failure)
					require.True(t, failure.ShouldRetryNextAccount(), "explicit rate limiting must keep ordinary failover")
				} else if errors.As(err, &failure) {
					require.False(t, failure.ShouldRetryNextAccount(), "gateway cannot know whether the request ran")
					require.False(t, failure.RetryableOnSameAccount)
					require.False(t, failure.SafeToFailoverAfterWrite)
				}
			})
		}
	}
}
