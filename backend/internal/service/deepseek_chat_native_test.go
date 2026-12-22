//go:build unit

package service

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Exercise the full Chat service boundary, not just the tool selector: the
// nested model turn writes to a private writer, never to the client directly.
func runChatWithToolDefault(t *testing.T, wire string, auto bool, mode string, reply func([]byte) *http.Response) (*gin.Context, *httptest.ResponseRecorder, *OpenAIForwardResult, error) {
	t.Helper()
	cfg := deepSeekChatFallbackTestConfig()
	groupID, price := int64(7), 6.0
	key := &APIKey{ID: 2, UserID: 3, GroupID: &groupID, User: &User{ID: 3, Balance: 10}, DeepSeekToolMode: mode,
		Group: &Group{ID: groupID, Platform: PlatformDeepseek, SubscriptionType: SubscriptionTypeStandard, RateMultiplier: 1, SearchPricePer1k: &price, DeepSeekTools: DeepSeekToolsConfig{Enabled: true, AutoInject: auto, FetchPricePer1K: &price}}}
	account := &Account{ID: 4, Platform: PlatformDeepseek, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{groupID},
		Credentials: map[string]any{"api_key": "fixture-only", "base_url": "https://provider.example/v1", "api_protocol": "chat_completions"}, Extra: deepSeekReadyToolAccountExtra}
	journal := &deepSeekJournalFixture{}
	calls := 0
	upstream := deepSeekHTTPFixture{fn: func(r *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		return reply(body), nil
	}}
	svc := &OpenAIGatewayService{cfg: cfg, httpUpstream: upstream, accountRepo: deepSeekAccountFixture{account: account}, usageBillingRepo: journal, billingService: newTestBillingService(), billingCacheService: &BillingCacheService{cfg: cfg, cache: newMemInflightCache(10)}}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(wire))
	c.Set("api_key", key)
	SetDeepSeekBillingInput(c, &OpenAIRecordUsageInput{APIKey: key, User: key.User, Account: account, PricingAt: time.Now()})
	result, err := svc.ForwardAsChatCompletions(c.Request.Context(), c, account, []byte(wire), "", "")
	require.Equal(t, 1, calls)
	require.Empty(t, journal.checkpoints)
	return c, w, result, err
}

func TestDeepSeekNativeChatPreservesWire(t *testing.T) {
	const history = `[{"role":"user","content":"fixture"}]`
	const frames = "data: " + `{"id":"fixture","object":"chat.completion.chunk","model":"deepseek-flash","system_fingerprint":"fixture","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"logprobs":null,"finish_reason":null}]}` + "\n\n" +
		"data: " + `{"id":"fixture","object":"chat.completion.chunk","model":"deepseek-flash","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":19,"completion_tokens":2,"total_tokens":21,"prompt_cache_hit_tokens":11,"prompt_cache_miss_tokens":8,"prompt_tokens_details":{"cached_tokens":11}}}` + "\n\ndata: [DONE]\n\n"
	for _, tc := range []struct {
		mode  string
		auto  bool
		extra string
	}{
		{"inherit", false, ""}, {"disabled", true, ""}, {"inherit", true, `,"tool_choice":"none"`},
		{"inherit", false, `,"tools":[{"type":"function","function":{"name":"local_lookup","parameters":{"type":"object"}}}]`},
	} {
		t.Run(fmt.Sprintf("%s/auto=%t/extra=%t", tc.mode, tc.auto, tc.extra != ""), func(t *testing.T) {
			input := `{"model":"deepseek-flash","messages":` + history + `,"logprobs":true,"top_logprobs":2,"stream":true,"stream_options":{"include_usage":true}` + tc.extra + "}"
			_, w, result, err := runChatWithToolDefault(t, input, tc.auto, tc.mode, func(body []byte) *http.Response {
				require.Equal(t, input, string(body))
				r := deepSeekFixtureResponse(frames)
				r.Header.Set("Content-Type", "text/event-stream")
				return r
			})
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Nil(t, result.DeepSeekTools)
			require.Equal(t, frames, w.Body.String())
			require.Equal(t, 19, result.Usage.InputTokens)
			require.Equal(t, 2, result.Usage.OutputTokens)
			require.Equal(t, 11, result.Usage.CacheReadInputTokens)
			require.Empty(t, w.Header().Get("X-Sources-Request-Id"))
		})
	}
}

func TestDeepSeekChatFirstTurnParameterRejection(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, tc := range []struct {
			mode                   string
			auto, explicit, hosted bool
		}{
			{"inherit", false, false, false}, {"inherit", true, false, true}, {"disabled", true, false, false}, {"enabled", false, false, true}, {"disabled", false, true, true},
		} {
			t.Run(fmt.Sprintf("%s/auto=%t/explicit=%t/stream=%t", tc.mode, tc.auto, tc.explicit, stream), func(t *testing.T) {
				extra := ""
				if tc.explicit {
					extra = `,"tools":[{"type":"web_search"}]`
				}
				input := fmt.Sprintf(`{"model":"deepseek-flash","messages":[{"role":"user","content":"fixture"}],"stream":%t,"top_p":2%s}`, stream, extra)
				c, w, result, err := runChatWithToolDefault(t, input, tc.auto, tc.mode, func(body []byte) *http.Response {
					require.Equal(t, tc.hosted, gjson.GetBytes(body, "tools").Exists())
					require.Equal(t, "2", gjson.GetBytes(body, "top_p").Raw)
					r := deepSeekFixtureResponse(`{"error":{"type":"invalid_request_error","message":"top_p out of range","internal":"hidden"}}`)
					r.StatusCode = http.StatusBadRequest
					return r
				})
				require.Error(t, err)
				require.Nil(t, result)
				require.Equal(t, http.StatusBadRequest, w.Code)
				require.JSONEq(t, `{"error":{"type":"invalid_request_error","message":"top_p out of range"}}`, w.Body.String())
				require.True(t, IsResponseCommitted(c))
				require.True(t, IsOpsRequestScopedError(c))
				require.Contains(t, w.Header().Get("Content-Type"), "application/json")
				var failover *UpstreamFailoverError
				require.NotErrorAs(t, err, &failover)
			})
		}
	}
}

func TestDeepSeekChatParameterErrorAfterHeartbeatIsOneSSEError(t *testing.T) {
	var outer *gin.Context
	result, journal, wire, err := deepSeekHostedTestFixture(t, map[string]any{"stream": true, "top_p": 2}, func(r *http.Request) (*http.Response, error) {
		rejected := deepSeekFixtureResponse(`{"error":{"message":"invalid top_p"}}`)
		rejected.StatusCode = http.StatusBadRequest
		return rejected, nil
	}, func(c *gin.Context) {
		outer = c
		c.Header("Content-Type", "text/event-stream")
		_, err := c.Writer.WriteString(": keepalive\n\n")
		require.NoError(t, err)
		c.Writer.Flush()
	})
	require.Error(t, err)
	require.Nil(t, result)
	require.Empty(t, journal.checkpoints)
	require.True(t, IsResponseCommitted(outer))
	require.Equal(t, 200, outer.Writer.Status())
	require.Equal(t, 1, strings.Count(wire, "data: "))
	require.Contains(t, wire, "invalid_request_error")
	require.NotContains(t, wire, "upstream_error")
}

func TestDeepSeekChatLateRejectionKeepsEarlierWorkPrivate(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			models, tools := 0, 0
			result, journal, wire, err := deepSeekHostedTestFixture(t, map[string]any{"stream": stream}, func(r *http.Request) (*http.Response, error) {
				if strings.HasSuffix(r.URL.Path, "/tools/search") {
					tools++
					return deepSeekFixtureResponse(`{"results":[{"url":"https://example.com","title":"Source"}]}`), nil
				}
				models++
				if models == 1 {
					return deepSeekFixtureModelResponse(t, stream, deepSeekModelFixtureBody(t, r, "call_1", "query")), nil
				}
				rejected := deepSeekFixtureResponse(`{"error":{"message":"private continuation failure"}}`)
				rejected.StatusCode = http.StatusBadRequest
				return rejected, nil
			})
			require.Error(t, err)
			require.NotNil(t, result)
			require.Equal(t, 2, models)
			require.Equal(t, 1, tools)
			require.Equal(t, 1, result.DeepSeekTools.SearchCount)
			require.NotEmpty(t, journal.checkpoints)
			require.NotContains(t, wire, "private continuation failure")
			require.NotContains(t, wire, "invalid_request_error")
		})
	}
}
