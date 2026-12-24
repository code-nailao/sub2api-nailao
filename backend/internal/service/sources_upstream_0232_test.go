//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSourcesClaude56Billing(t *testing.T) {
	raw, err := os.ReadFile("../../resources/model-pricing/model_prices_and_context_window.json")
	require.NoError(t, err)
	catalog := &PricingService{}
	catalog.pricingData, err = catalog.parsePricingData(raw)
	require.NoError(t, err)
	stale := &PricingService{pricingData: map[string]*LiteLLMModelPricing{
		"claude-opus-5": {InputCostPerToken: 5e-6}, "claude-opus-5-5": {}, "claude-sonnet-5-5": {},
	}}
	for source, svc := range map[string]*BillingService{
		"catalog":  NewBillingService(&config.Config{}, catalog),
		"stale":    NewBillingService(&config.Config{}, stale),
		"fallback": newTestBillingService(),
	} {
		for _, tc := range []struct {
			model                            string
			input, output, read, short, long float64
		}{
			{"claude-opus-5-6", 4, 20, .2, 5, 8}, {"claude-sonnet-5-6", 2, 10, .1, 2.5, 4},
		} {
			t.Run(source+"/"+tc.model, func(t *testing.T) {
				require.EqualValues(t, 1_000_000, gjson.GetBytes(raw, tc.model+".max_input_tokens").Int())
				require.EqualValues(t, 128_000, gjson.GetBytes(raw, tc.model+".max_output_tokens").Int())
				tokens := UsageTokens{InputTokens: 997000, OutputTokens: 100, CacheReadTokens: 1000, CacheCreationTokens: 2000, CacheCreation5mTokens: 1000, CacheCreation1hTokens: 1000}
				for _, id := range []string{tc.model, "anthropic/" + strings.Replace(tc.model, "5-6", "5.6", 1), "global.anthropic." + tc.model, tc.model + "@20261221", tc.model + "-thinking", "antigravity/" + tc.model + "-high"} {
					c, err := svc.CalculateCost(id, tokens, 1.25)
					require.NoError(t, err)
					require.False(t, c.LongContextBillingApplied)
					require.InDelta(t, .997*tc.input, c.InputCost, 1e-10, id)
					require.InDelta(t, .0001*tc.output, c.OutputCost, 1e-10, id)
					require.InDelta(t, .001*tc.read, c.CacheReadCost, 1e-10, id)
					require.InDelta(t, .001*(tc.short+tc.long), c.CacheCreationCost, 1e-10, id)
					require.InDelta(t, c.TotalCost*1.25, c.ActualCost, 1e-10, id)
					if tc.model == "claude-opus-5-6" {
						fast, err := svc.CalculateCostWithServiceTier(id, tokens, 1.25, "fast")
						require.NoError(t, err)
						require.InDelta(t, 2*c.ActualCost, fast.ActualCost, 1e-10, id)
					}
				}
				card := &ChannelModelPricing{InputPrice: pricingMultiplier(1e-6), OutputPrice: pricingMultiplier(2e-6), CacheReadPrice: pricingMultiplier(0), CacheWritePrice: pricingMultiplier(3e-6), CacheWrite1hPrice: pricingMultiplier(4e-6), FastMultiplier: pricingMultiplier(1.5)}
				cost, err := svc.calculateCostInternal(tc.model, tokens, .8, "fast", card)
				require.NoError(t, err)
				require.InDelta(t, (.997+.0002+.003+.004)*1.5*.8, cost.ActualCost, 1e-10)
				require.Zero(t, cost.CacheReadCost)
			})
		}
	}
}

func TestSourcesClaude56ConfiguredCards(t *testing.T) {
	const model = "claude-opus-5-6"
	g := &Group{ID: 1, Platform: PlatformAnthropic, LongContextPricingEnabled: true}
	card := ChannelModelPricing{
		Platform: PlatformAnthropic, Models: []string{model}, BillingMode: BillingModeToken,
		InputPrice: pricingMultiplier(1e-6), OutputPrice: pricingMultiplier(2e-6),
		CacheWritePrice: pricingMultiplier(3e-6), CacheWrite1hPrice: pricingMultiplier(4e-6),
		CacheReadPrice: pricingMultiplier(0), ImageInputPrice: pricingMultiplier(5e-6),
		FastMultiplier: pricingMultiplier(1.5),
	}
	channel := Channel{ID: 1, Status: StatusActive, GroupIDs: []int64{g.ID}, ModelPricing: []ChannelModelPricing{card}}
	cs := &ChannelService{}
	cs.cache.Store(populateChannelCache([]Channel{channel}, map[int64]string{g.ID: g.Platform}))
	svc := newTestBillingService()
	resolver := NewModelPricingResolver(cs, svc)
	// Check real resolver precedence including the existing dotted spelling.
	for _, source := range []string{PricingSourceChannel, PricingSourceGroup} {
		wantInput := 1e-6
		if source == PricingSourceGroup {
			wantInput = 7e-6
			over := card.Clone()
			over.InputPrice = &wantInput
			g.ModelPricing = []ChannelModelPricing{over}
		}
		for _, id := range []string{model, "claude-opus-5.6"} {
			price := resolver.Resolve(t.Context(), PricingInput{Model: id, GroupID: &g.ID, Group: g})
			require.Equal(t, source, price.Source)
			usage := UsageTokens{InputTokens: 120, ImageInputTokens: 20, OutputTokens: 10, CacheReadTokens: 50,
				CacheCreationTokens: 30, CacheCreation5mTokens: 10, CacheCreation1hTokens: 20}
			cost, err := svc.CalculateCostUnified(CostInput{
				Ctx: t.Context(), Model: id, GroupID: &g.ID, Group: g, Resolver: resolver, Tokens: usage, RateMultiplier: 0.8, ServiceTier: "fast",
			})
			require.NoError(t, err)
			require.InDelta(t, 100*wantInput*1.5, cost.InputCost, 1e-12)
			require.InDelta(t, 20*5e-6*1.5, cost.ImageInputCost, 1e-12)
			require.InDelta(t, (10*3e-6+20*4e-6)*1.5, cost.CacheCreationCost, 1e-12)
			require.Zero(t, cost.CacheReadCost)
			require.InDelta(t, 1.5, cost.ServiceTierMultiplier, 1e-12)
			require.InDelta(t, cost.TotalCost*0.8, cost.ActualCost, 1e-12)
		}
	}
}

func TestSourcesRetainedModelFallbacks(t *testing.T) {
	svc := newTestBillingService()
	for alias, existing := range map[string]string{
		"glm-4.5v": "glm-4.5", "glm-4.6v": "glm-4.6", "glm-4.6v-flash": "glm-4.6", "zhipu/GLM-4.6V-FlashX": "glm-4.6",
		"kimi-k2.7-code": "kimi-k2", "kimi-k2.7-code-highspeed": "kimi-k2", "kimi-for-coding-highspeed": "kimi-for-coding", "k3-256k": "kimi-k3",
		"minimax/MiniMax-M4": "minimax-m4", "claude-sonnet-5": "claude-3-5-sonnet", "claude-opus-5": "claude-opus-5",
	} {
		require.Same(t, svc.fallbackPrices[existing], svc.getFallbackPricing(alias), alias)
	}
	require.Equal(t, .15e-6, svc.getFallbackPricing("kimi-k2.6").CacheReadPricePerToken)
	require.Zero(t, svc.getFallbackPricing("kimi-k3").CacheCreationPricePerToken)
	for _, id := range []string{"kimi-k3.1-pro", "k3.1-pro-highspeed", "minimax/MiniMax-M4-Highspeed"} {
		require.Nil(t, svc.getFallbackPricing(id), id)
	}
}

func TestSourcesClaude56CacheRoutes(t *testing.T) {
	for _, model := range []string{"claude-opus-5-6", "claude-sonnet-5-6"} {
		for route, field := range map[string]string{"/v1/responses": "input", "/v1/chat/completions": "messages"} {
			t.Run(model+route, func(t *testing.T) {
				body := []byte(`{"model":"alias","temperature":null,"top_p":null,"` + field + `":[{"role":"system","content":"prefix"},{"role":"user","content":"test"}]}`)
				upstream := chatMetaStreamUpstream()
				gw := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
				gid := int64(11)
				gw.cfg.Gateway.ClaudeOpenAICacheGroupIDs = []int64{gid}
				c := adaptiveProtocolTestContext(route, body)
				c.Set("api_key", &APIKey{GroupID: &gid, AnthropicCacheTTLMode: "inherit"})
				ctx := context.WithValue(c.Request.Context(), ctxkey.Group, &Group{ID: gid, Platform: PlatformAnthropic})
				acct := &Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture-only", "model_mapping": map[string]any{"alias": model}}, GroupIDs: []int64{gid}}
				var err error
				if field == "input" {
					_, err = gw.ForwardAsResponses(ctx, c, acct, body, nil)
				} else {
					_, err = gw.ForwardAsChatCompletions(ctx, c, acct, body, nil)
				}
				require.NoError(t, err)
				out := gjson.ParseBytes(upstream.lastBody)
				require.Equal(t, model, out.Get("model").String())
				require.Contains(t, out.Raw, "cache_control")
				require.False(t, out.Get("temperature").Exists())
				require.False(t, out.Get("top_p").Exists())
			})
		}
	}
}

func TestSourcesCustomToolChatFallback(t *testing.T) {
	const body = `{"model":"gpt-5.4","input":"test","stream":false,"tools":[null,{"type":"None"},{"type":"custom","name":"edit"}],"tool_choice":{"type":"custom","name":"edit"}}`
	const reply = `{"id":"chatcmpl_test","object":"chat.completion","model":"gpt-5.4","choices":[{"index":0,"message":{"role":"assistant","tool_calls":[{"id":"call_edit","type":"function","function":{"name":"edit","arguments":"{\"input\":\"abc\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`
	upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(reply))}}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
	_, err := svc.Forward(c.Request.Context(), c, forceChatResponsesFallbackAccount(), []byte(body))
	require.NoError(t, err)
	require.Equal(t, "function", gjson.GetBytes(upstream.lastBody, "tools.0.type").String())
	require.Equal(t, "edit", gjson.GetBytes(upstream.lastBody, "tool_choice.function.name").String())
	require.Equal(t, "custom_tool_call", gjson.Get(rec.Body.String(), "output.0.type").String())
	require.Equal(t, "abc", gjson.Get(rec.Body.String(), "output.0.input").String())
}

func TestSourcesCodexExplicitNull(t *testing.T) {
	const body = `{"type":"response.create","model":"gpt-5.4","input":"test","max_tool_calls":null,"tools":[null,{"type":null},{"type":"custom","name":"edit"}],"tool_choice":"none"}`
	for _, account := range []*Account{newCodexMaxOutputTokensTestOAuthAccount(), structuredInputRetryTestAccount()} {
		out, _, err := normalizeOpenAIResponsesWebSocketCompatibilityBody([]byte(body), account, false)
		require.NoError(t, err)
		require.Equal(t, account.Type == AccountTypeAPIKey, gjson.GetBytes(out, "max_tool_calls").Exists())
		require.Equal(t, "custom", gjson.GetBytes(out, "tools.0.type").String())
		require.Equal(t, "none", gjson.GetBytes(out, "tool_choice").String())
	}
}

func TestSourcesClaudeTierPricePrecedence(t *testing.T) {
	base, specific := &LiteLLMModelPricing{InputCostPerToken: 4e-6}, &LiteLLMModelPricing{}
	catalog := &PricingService{pricingData: map[string]*LiteLLMModelPricing{
		"claude-opus-5-6":                  base,
		"antigravity/claude-opus-5-6-high": specific,
	}}
	require.Same(t, specific, catalog.GetModelPricing("antigravity/claude-opus-5-6-high"))
	require.Same(t, base, catalog.GetModelPricing("antigravity/claude-opus-5-6-medium"))
	require.Nil(t, catalog.GetModelPricing("claude-opus-5"))
}

func TestSourcesCodexHTTPMaxToolCalls(t *testing.T) {
	for _, value := range []string{"null", "3"} {
		for _, pass := range []bool{true, false} {
			body := `{"model":"gpt-5.4","instructions":"test","input":"test","stream":true,"max_tool_calls":` + value + `,"tool_choice":"none","tools":[{"type":null},{"type":"function","name":"keep","parameters":{"type":"object","properties":{"max_tool_calls":{"type":"integer"}}}}]}`
			upstream := &httpUpstreamRecorder{resp: &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader(newCodexMaxOutputTokensIncompleteSSE("gpt-5.4", 32))),
			}}
			svc := &OpenAIGatewayService{cfg: structuredInputRetryTestConfig(), httpUpstream: upstream}
			account := newCodexMaxOutputTokensTestOAuthAccount()
			account.Extra = map[string]any{"openai_passthrough": pass}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
			SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
			_, err := svc.Forward(c.Request.Context(), c, account, []byte(body))
			require.NoError(t, err)
			require.Len(t, upstream.bodies, 1)
			out := gjson.ParseBytes(upstream.lastBody)
			require.False(t, out.Get("max_tool_calls").Exists())
			require.Equal(t, "integer", out.Get("tools.0.parameters.properties.max_tool_calls.type").String())
			require.Equal(t, "none", out.Get("tool_choice").String())
		}
	}
}

func TestSourcesNoRetryForAmbiguousMaxToolCalls(t *testing.T) {
	body := []byte(`{"max_tool_calls":3,"input":"test"}`)
	for _, tc := range []struct {
		status int
		reason string
	}{
		{http.StatusGatewayTimeout, `{"error":{"message":"Unsupported parameter: max_tool_calls"}}`},
		{http.StatusBadRequest, `{"error":{"message":"invalid max_tool_calls"}}`},
		{http.StatusBadRequest, `{"error":{"message":"Unsupported parameter: max_tool_calls","param":"tools[0].max_tool_calls"}}`},
	} {
		_, _, retry, err := normalizeOpenAIResponsesRejectedFieldRetryBody(tc.status, body, []byte(tc.reason))
		require.NoError(t, err)
		require.False(t, retry)
	}
}

func TestSourcesClaude56ExtendedCatalog(t *testing.T) {
	const path = "projects/test/locations/global/publishers/anthropic/models/"
	const old = "us.anthropic.claude-opus-5-v1"
	base := &LiteLLMModelPricing{InputCostPerToken: 5e-6}
	other := &LiteLLMModelPricing{InputCostPerToken: 91e-6}
	catalog := &PricingService{pricingData: map[string]*LiteLLMModelPricing{
		path + "claude-opus-5-6": other, "claude-opus-5-6-xhigh": other,
		"claude-opus-5-6-max": other, "claude-opus-5-6-v1": other,
	}}
	// No eligible old card: a 5.6 resource must never satisfy the old family.
	require.Nil(t, catalog.GetModelPricing(old))
	catalog.pricingData["claude-opus-4-8"] = base
	require.Same(t, base, catalog.GetModelPricing(old))
	catalog.pricingData["claude-opus-5"] = base
	require.Same(t, base, catalog.GetModelPricing(old))
	require.Same(t, other, catalog.GetModelPricing(path+"claude-opus-5-6"))
	delete(catalog.pricingData, path+"claude-opus-5-6")
	raw, err := os.ReadFile("../../resources/model-pricing/model_prices_and_context_window.json")
	require.NoError(t, err)
	catalog.pricingData, err = catalog.parsePricingData(raw)
	require.NoError(t, err)
	svc := NewBillingService(&config.Config{}, catalog)
	for _, model := range []string{path + "claude-opus-5-6", path + "claude-opus-5-6@20261221", "anthropic/claude-opus-5.6@20261221", "in.anthropic.claude-opus-5-6", "antigravity/claude-opus-5.6-high"} {
		for _, source := range []*BillingService{svc, newTestBillingService()} {
			usage := UsageTokens{InputTokens: 500000, CacheCreationTokens: 500000, CacheCreation1hTokens: 500000}
			standard, err := source.CalculateCost(model, usage, 1)
			require.NoError(t, err)
			fast, err := source.CalculateCostWithServiceTier(model, usage, 1, "fast")
			require.NoError(t, err)
			require.InDelta(t, 6, standard.TotalCost, 1e-10, model)
			require.InDelta(t, 2*standard.TotalCost, fast.TotalCost, 1e-10, model)
		}
	}
	for _, source := range []*BillingService{svc, newTestBillingService()} {
		price, err := source.GetModelPricing("in.anthropic.claude-sonnet-5-6")
		require.NoError(t, err)
		require.Equal(t, 2e-6, price.InputPricePerToken)
		require.Equal(t, 4e-6, price.CacheCreation1hPrice)
	}
	for short, want := range map[string]float64{"k3.1-pro": 2e-6, "k3.1-pro-highspeed": 4e-6} {
		price, err := svc.GetModelPricing(short)
		require.NoError(t, err)
		require.Equal(t, want, price.InputPricePerToken)
		require.InDelta(t, 5*want, price.OutputPricePerToken, 1e-12)
		_, err = svc.GetModelPricing("kimi-" + short)
		require.ErrorIs(t, err, ErrModelPricingUnavailable)
	}
}
