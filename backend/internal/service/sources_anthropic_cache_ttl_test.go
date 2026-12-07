//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAnthropicKeyCacheTTLModeAuthRoundTrip(t *testing.T) {
	for _, mode := range []string{"inherit", "off", "1h", "5m"} {
		key := &APIKey{ID: 1, UserID: 2, User: &User{ID: 2}, AnthropicCacheTTLMode: mode}
		svc := &APIKeyService{}
		data, err := json.Marshal(&APIKeyAuthCacheEntry{Snapshot: svc.snapshotFromAPIKey(context.Background(), key)})
		require.NoError(t, err)
		var entry APIKeyAuthCacheEntry
		require.NoError(t, json.Unmarshal(data, &entry))
		got, used, err := svc.applyAuthCacheEntry("fixture-only", &entry)
		require.NoError(t, err)
		require.True(t, used)
		require.Equal(t, mode, got.AnthropicCacheTTLMode)
	}
	require.Error(t, validateAnthropicCacheTTLMode("12h"))
}

func TestAnthropicKeyCacheTTLRequests(t *testing.T) {
	const payload = `{"model":"claude-sonnet-4","max_tokens":16,"messages":[{"role":"user","content":[{"type":"text","text":"first","cache_control":{"type":"ephemeral","ttl":"1h"}},{"type":"text","text":"second"}]}]}`
	for _, accountType := range []string{AccountTypeAPIKey, AccountTypeOAuth, AccountTypeSetupToken} {
		for _, mode := range []string{"inherit", "off", "1h", "5m"} {
			t.Run(accountType+"/"+mode, func(t *testing.T) {
				account := &Account{Platform: PlatformAnthropic, Type: accountType}
				key := &APIKey{AnthropicCacheTTLMode: mode}
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
				c.Set("api_key", key)
				svc := &GatewayService{cfg: &config.Config{}}
				tokenType := "oauth"
				if accountType == AccountTypeAPIKey {
					tokenType = "apikey"
				}
				req, wire, err := svc.buildUpstreamRequest(context.Background(), c, account, []byte(payload), "fixture-only", tokenType, "claude-sonnet-4", false, false)
				require.NoError(t, err)
				out, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.Equal(t, wire, out)
				want := "1h"
				if mode == "5m" {
					want = "5m"
				}
				require.Equal(t, want, gjson.GetBytes(wire, "messages.0.content.0.cache_control.ttl").String())
				require.False(t, gjson.GetBytes(wire, "messages.0.content.1.cache_control").Exists())
				if accountType == AccountTypeAPIKey {
					_, passWire, err := svc.buildUpstreamRequestAnthropicAPIKeyPassthrough(context.Background(), c, account, []byte(payload), "fixture-only")
					require.NoError(t, err)
					require.Equal(t, want, gjson.GetBytes(passWire, "messages.0.content.0.cache_control.ttl").String())
				}
			})
		}
	}
	key := &APIKey{AnthropicCacheTTLMode: "5m", Group: &Group{Platform: PlatformAnthropic}}
	const syntheticAnthropicBase = "https://anthropic.example"
	account := &Account{
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": syntheticAnthropicBase},
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	c.Set("api_key", key)
	req, wire, err := (&GatewayService{cfg: &config.Config{}}).buildUpstreamRequest(context.Background(), c, account, []byte(payload), "fixture-only", "apikey", "claude-sonnet-4", false, false)
	require.NoError(t, err)
	require.Equal(t, syntheticAnthropicBase+"/v1/messages?beta=true", req.URL.String())
	require.Equal(t, payload, string(wire))
}

func TestAnthropicKeyCacheTTLBilling(t *testing.T) {
	const model = "claude-sonnet-4"
	for _, route := range []string{"messages", "messages stream", "passthrough stream", "responses", "chat"} {
		for _, test := range []struct {
			mode       string
			want5m     int
			want1h     int
			overridden bool
		}{
			{"inherit", 0, 30, true},
			{"off", 10, 20, false},
			{"1h", 0, 30, true},
			{"5m", 30, 0, true},
			{"5m/no wire breakpoint", 10, 20, false},
		} {
			t.Run(route+"/"+test.mode, func(t *testing.T) {
				account, settings, _ := cacheTTLOverrideBoundaryAccount(t, "account/1h/global")
				mode, _, _ := strings.Cut(test.mode, "/")
				key := &APIKey{ID: 1, AnthropicCacheTTLMode: mode}
				fixture := cacheTTLOverrideBoundaryCase{
					snapshots: []string{
						`{"cache_creation":{"ephemeral_5m_input_tokens":10,"ephemeral_1h_input_tokens":20}}`,
						`{"cache_creation_input_tokens":30}`,
					},
					aggregate: 30, present: true, ttl5m: 10, ttl1h: 20,
				}
				payload := cacheTTLOverrideBoundaryResponse(fixture, route != "messages", 0)
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
				c.Set("api_key", key)
				resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(payload))}
				appliedTarget := ""
				if test.mode == "1h" || test.mode == "5m" {
					appliedTarget = test.mode
				}
				ctx := withAnthropicWireCacheTTL(c.Request.Context(), appliedTarget)
				usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
				billingRepo := &openAIRecordUsageBillingRepoStub{}
				svc := newGatewayRecordUsageServiceWithBillingRepoForTest(usageRepo, billingRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})
				svc.cfg, svc.rateLimitService, svc.settingService = &config.Config{}, &RateLimitService{}, settings
				svc.billingService = newTestBillingServiceWithPrices(map[string]*ModelPricing{
					model: {SupportsCacheBreakdown: true, CacheCreationPricePerToken: 0.002, CacheCreation5mPrice: 0.002, CacheCreation1hPrice: 0.004},
				})
				var usage ClaudeUsage
				switch route {
				case "messages":
					result, err := svc.handleNonStreamingResponse(ctx, resp, c, account, "k3", "k3")
					require.NoError(t, err)
					usage = *result
				case "messages stream":
					result, err := svc.handleStreamingResponse(ctx, resp, c, account, time.Now(), "k3", "k3", false)
					require.NoError(t, err)
					usage = *result.usage
				case "passthrough stream":
					result, err := svc.handleStreamingResponseAnthropicAPIKeyPassthrough(ctx, resp, c, account, time.Now(), "k3")
					require.NoError(t, err)
					usage = *result.usage
				case "responses":
					result, err := svc.handleResponsesBufferedStreamingResponse(resp, c, "k3", "k3", nil, time.Now(), apicompat.ResponsesClientToolMapping{})
					require.NoError(t, err)
					usage = result.Usage
				case "chat":
					result, err := svc.handleCCStreamingFromAnthropic(resp, c, "k3", "k3", nil, time.Now())
					require.NoError(t, err)
					usage = result.Usage
				}
				if !test.overridden && (strings.Contains(route, "messages") || route == "passthrough stream") {
					require.Equal(t, payload, recorder.Body.String())
				}
				require.NoError(t, svc.RecordUsage(context.Background(), &RecordUsageInput{
					Result: &ForwardResult{Usage: usage, Model: model, UpstreamModel: model, anthropicCacheTTLTarget: appliedTarget},
					APIKey: key, User: &User{ID: 2}, Account: account,
				}))
				log := usageRepo.lastLog
				require.NotNil(t, log)
				require.Equal(t, 30, log.CacheCreationTokens)
				require.Equal(t, test.want5m, log.CacheCreation5mTokens)
				require.Equal(t, test.want1h, log.CacheCreation1hTokens)
				require.Equal(t, test.overridden, log.CacheTTLOverridden)
				wantCost := float64(test.want5m)*0.002 + float64(test.want1h)*0.004
				require.InDelta(t, wantCost, log.CacheCreationCost, 1e-12)
			})
		}
	}
}

func TestAnthropicKeyCacheTTLDoesNotInventCacheWrites(t *testing.T) {
	const data = `{"type":"message_delta","usage":{"output_tokens":4}}`
	got, changed := rewriteExplicitAnthropicSSECacheCreationLine(data, "1h", &ClaudeUsage{})
	require.False(t, changed)
	require.Equal(t, data, got)
	const aggregate = `{"type":"message_delta","usage":{"cache_creation_input_tokens":12}}`
	got, changed = rewriteExplicitAnthropicSSECacheCreationLine(aggregate, "1h", &ClaudeUsage{CacheCreationInputTokens: 12})
	require.True(t, changed)
	require.EqualValues(t, 12, gjson.Get(got, "usage.cache_creation_input_tokens").Int())
	require.EqualValues(t, 12, gjson.Get(got, "usage.cache_creation.ephemeral_1h_input_tokens").Int())
}

func TestAnthropicKeyCacheTTLSparseStreamBuckets(t *testing.T) {
	const start = `{"type":"message_start","message":{"usage":{"cache_creation":{"ephemeral_5m_input_tokens":60}}}}`
	const delta = `{"type":"message_delta","usage":{"cache_creation":{"ephemeral_1h_input_tokens":40}}}`
	const stop = `{"type":"message_stop"}`
	for _, route := range []string{"native", "passthrough", "bedrock"} {
		t.Run(route, func(t *testing.T) {
			var stream bytes.Buffer
			for _, data := range []string{start, delta, stop} {
				if route == "bedrock" {
					stream.Write(bedrockChunkFrame(data))
				} else {
					stream.WriteString("event: " + gjson.Get(data, "type").String() + "\ndata: " + data + "\n\n")
				}
			}
			account := &Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			c.Set("api_key", &APIKey{AnthropicCacheTTLMode: "1h"})
			ctx := withAnthropicWireCacheTTL(c.Request.Context(), "1h")
			resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(&stream)}
			svc := &GatewayService{cfg: &config.Config{}, rateLimitService: &RateLimitService{}}
			var result *streamingResult
			var err error
			switch route {
			case "native":
				result, err = svc.handleStreamingResponse(ctx, resp, c, account, time.Now(), "claude-sonnet-4-5", "claude-sonnet-4-5", false)
			case "passthrough":
				result, err = svc.handleStreamingResponseAnthropicAPIKeyPassthrough(ctx, resp, c, account, time.Now(), "claude-sonnet-4-5")
			case "bedrock":
				result, err = svc.handleBedrockStreamingResponse(ctx, resp, c, account, time.Now(), "claude-sonnet-4-5", "1h")
			}
			require.NoError(t, err)
			require.Equal(t, 100, result.usage.CacheCreationInputTokens)
			require.Equal(t, 60, result.usage.CacheCreation5mTokens)
			require.Equal(t, 40, result.usage.CacheCreation1hTokens)
			var downstream ClaudeUsage
			for _, line := range strings.Split(rec.Body.String(), "\n") {
				if data, ok := extractAnthropicSSEDataLine(line); ok {
					parseSSEUsagePassthrough(data, &downstream)
				}
			}
			require.Equal(t, 100, downstream.CacheCreationInputTokens)
			require.Equal(t, 0, downstream.CacheCreation5mTokens)
			require.Equal(t, 100, downstream.CacheCreation1hTokens)
		})
	}
}

func TestAnthropicKeyCacheTTLFollowsAcceptedWireBody(t *testing.T) {
	const plainMessages = `{"model":"claude-sonnet-4-5","max_tokens":16,"messages":[{"role":"user","content":"hello"}]}`
	const markedMessages = `{"model":"claude-sonnet-4-5","max_tokens":16,"cache_control":{"type":"ephemeral","ttl":"1h"},"messages":[{"role":"user","content":"hello"}]}`
	const retryMessages = `{"model":"claude-sonnet-4-5","max_tokens":16,"messages":[{"role":"user","content":"hello"},{"role":"assistant","content":[{"type":"tool_use","id":"toolu_fixture","name":"example","input":{},"cache_control":{"type":"ephemeral"}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_fixture","content":"done"}]}]}`
	const plainChat = `{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hello"}]}`
	const uncachedChat = `{"model":"claude-sonnet-4-5","cache_control":false,"messages":[{"role":"user","content":"hello"}]}`
	for _, test := range []struct {
		name, body, path, accountType, want string
		passthrough, retry                  bool
	}{
		{"native/no breakpoint", plainMessages, "/v1/messages", AccountTypeAPIKey, "", false, false},
		{"native/already matches", markedMessages, "/v1/messages", AccountTypeAPIKey, "1h", false, false},
		{"passthrough/no breakpoint", plainMessages, "/v1/messages", AccountTypeAPIKey, "", true, false},
		{"passthrough/already matches", markedMessages, "/v1/messages", AccountTypeAPIKey, "1h", true, false},
		{"native/retry removes last breakpoint", retryMessages, "/v1/messages", AccountTypeAPIKey, "", false, true},
		{"chat/explicitly disables automatic cache", uncachedChat, "/v1/chat/completions", AccountTypeAPIKey, "", false, false},
		{"chat/default automatic cache uses key TTL", plainChat, "/v1/chat/completions", AccountTypeAPIKey, "1h", false, false},
		{"responses/no breakpoint", `{"model":"claude-sonnet-4-5","input":"hello"}`, "/v1/responses", AccountTypeAPIKey, "", false, false},
		{"chat/mimicry adds breakpoint", `{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hello"}],"tools":[{"type":"function","function":{"name":"example","parameters":{"type":"object"}}}]}`, "/v1/chat/completions", AccountTypeOAuth, "1h", false, false},
		{"responses/mimicry adds breakpoint", `{"model":"claude-sonnet-4-5","input":"hello","tools":[{"type":"function","name":"example","parameters":{"type":"object"}}]}`, "/v1/responses", AccountTypeOAuth, "1h", false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			resetGatewayForwardingSettingsCacheForTest(t)
			key := &APIKey{ID: 1, AnthropicCacheTTLMode: "1h"}
			account := &Account{Platform: PlatformAnthropic, Type: test.accountType, Credentials: map[string]any{"api_key": "fixture-only", "access_token": "fixture-only"}}
			if test.passthrough {
				account.Extra = map[string]any{"anthropic_passthrough": true}
			}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
			c.Set("api_key", key)
			upstream := &queuedHTTPUpstreamStub{}
			if test.retry {
				for range 2 {
					upstream.responses = append(upstream.responses, newJSONResponse(http.StatusBadRequest, `{"error":{"message":"invalid tool_use signature"}}`))
				}
			}
			if test.path == "/v1/messages" {
				upstream.responses = append(upstream.responses, newJSONResponse(http.StatusOK, `{"usage":{"cache_creation":{"ephemeral_5m_input_tokens":60,"ephemeral_1h_input_tokens":40}}}`))
			} else {
				caseData := cacheTTLOverrideBoundaryCase{snapshots: []string{`{"cache_creation":{"ephemeral_5m_input_tokens":60,"ephemeral_1h_input_tokens":40}}`}}
				upstream.responses = append(upstream.responses, newJSONResponse(http.StatusOK, cacheTTLOverrideBoundaryResponse(caseData, true, 0)))
			}
			usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
			billingRepo := &openAIRecordUsageBillingRepoStub{}
			svc := newGatewayRecordUsageServiceWithBillingRepoForTest(usageRepo, billingRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})
			svc.cfg, svc.httpUpstream, svc.rateLimitService = rawChatCompletionsTestConfig(), upstream, &RateLimitService{}
			svc.settingService = NewSettingService(&gatewayTTLSettingRepo{data: map[string]string{
				SettingKeyRectifierSettings: `{"enabled":true,"apikey_signature_enabled":true}`,
			}}, svc.cfg)
			svc.billingService = newTestBillingServiceWithPrices(map[string]*ModelPricing{
				"claude-sonnet-4": {SupportsCacheBreakdown: true, CacheCreationPricePerToken: 0.002, CacheCreation5mPrice: 0.002, CacheCreation1hPrice: 0.004},
			})

			ctx := c.Request.Context()
			var result *ForwardResult
			var err error
			switch test.path {
			case "/v1/messages":
				parsed, parseErr := ParseGatewayRequest(NewRequestBodyRef([]byte(test.body)), "")
				require.NoError(t, parseErr)
				result, err = svc.Forward(ctx, c, account, parsed)
			case "/v1/chat/completions":
				result, err = svc.ForwardAsChatCompletions(ctx, c, account, []byte(test.body), nil)
			case "/v1/responses":
				result, err = svc.ForwardAsResponses(ctx, c, account, []byte(test.body), nil)
			}
			require.NoError(t, err)
			if test.retry {
				require.Len(t, upstream.requestBodies, 3)
				require.Equal(t, "1h", gjson.GetBytes(upstream.requestBodies[0], "messages.1.content.0.cache_control.ttl").String())
				require.NotContains(t, string(upstream.requestBodies[2]), `"cache_control"`)
			}
			if test.path == "/v1/chat/completions" && test.accountType == AccountTypeAPIKey {
				require.Len(t, upstream.requestBodies, 1)
				wire := upstream.requestBodies[0]
				if test.want == "" {
					require.NotContains(t, string(wire), `"cache_control"`)
				} else {
					require.Equal(t, "ephemeral", gjson.GetBytes(wire, "cache_control.type").String())
					require.Equal(t, test.want, gjson.GetBytes(wire, "cache_control.ttl").String())
				}
			}
			require.Equal(t, test.want, result.anthropicCacheTTLTarget)
			require.NoError(t, svc.RecordUsage(context.Background(), &RecordUsageInput{Result: result, APIKey: key, User: &User{ID: 2}, Account: account}))
			require.Equal(t, 100, usageRepo.lastLog.CacheCreationTokens)
			if test.want == "" {
				require.False(t, usageRepo.lastLog.CacheTTLOverridden)
				require.Equal(t, 60, usageRepo.lastLog.CacheCreation5mTokens)
				require.Equal(t, 40, usageRepo.lastLog.CacheCreation1hTokens)
				require.InDelta(t, 0.28, usageRepo.lastLog.CacheCreationCost, 1e-12)
			} else {
				require.True(t, usageRepo.lastLog.CacheTTLOverridden)
				require.Equal(t, 0, usageRepo.lastLog.CacheCreation5mTokens)
				require.Equal(t, 100, usageRepo.lastLog.CacheCreation1hTokens)
				require.InDelta(t, 0.4, usageRepo.lastLog.CacheCreationCost, 1e-12)
			}
		})
	}
}
