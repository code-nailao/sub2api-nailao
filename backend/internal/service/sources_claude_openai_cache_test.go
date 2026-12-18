//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Capture the actual Messages wire body after conversion, mapping, filtering and
// Key TTL overrides. The same account is deliberately shared between groups.
func TestClaudeOpenAICacheBridges(t *testing.T) {
	const chat = `"messages":[{"role":"system","content":"fixed Ω"},{"role":"user","content":"first"},{"role":"assistant","content":"yes"},{"role":"user","content":"next"}],"tools":[{"type":"function","function":{"name":"ready"}},{"type":"function","function":{"name":"lazy"},"defer_loading":true}]`
	const responses = `"instructions":"fixed Ω","input":[{"role":"user","content":"first"},{"role":"assistant","content":"yes"},{"role":"user","content":"next"}],"tools":[{"type":"function","name":"ready"},{"type":"function","name":"lazy","defer_loading":true}]`
	account := &Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture-only", "model_mapping": map[string]any{"alias": "claude-sonnet-5-5"}}, GroupIDs: []int64{11, 12}}
	for _, route := range []string{"/v1/chat/completions", "/v1/responses"} {
		for _, tc := range []struct {
			name, extra, mode, ttl string
			group, effective       int64
			markers                int
			top                    bool
		}{
			{"default", "", "inherit", "5m", 11, 11, 4, false},
			{"force hour", `,"stream":true`, "1h", "1h", 11, 11, 4, false},
			{"explicit top", `,"cache_control":{"type":"ephemeral","ttl":"1h"}`, "inherit", "1h", 11, 11, 4, true},
			{"key overrides hour", `,"cache_control":{"type":"ephemeral","ttl":"1h"}`, "5m", "5m", 11, 11, 4, true},
			{"key off", "", "off", "", 11, 11, 0, false},
			{"key off keeps explicit", `,"cache_control":{"type":"ephemeral","ttl":"1h"}`, "off", "1h", 11, 11, 1, true},
			{"client off", `,"cache_control":false`, "1h", "", 11, 11, 0, false},
			{"client null", `,"cache_control":null`, "inherit", "", 11, 11, 0, false},
			{"options disabled", `,"prompt_cache_options":{"enabled":false}`, "inherit", "", 11, 11, 0, false},
			{"explicit disable wins", `,"prompt_cache_options":{"enabled":false},"cache_control":{"type":"ephemeral","ttl":"1h"}`, "1h", "", 11, 11, 0, false},
			{"no implicit markers", `,"prompt_cache_options":{"mode":"explicit"}`, "inherit", "", 11, 11, 0, false},
			{"other group", "", "inherit", "", 12, 12, 0, false},
			{"fallback to other group", "", "inherit", "", 11, 12, 0, false},
			{"fallback from other group", "", "inherit", "", 12, 11, 0, false},
		} {
			t.Run(route+"/"+tc.name, func(t *testing.T) {
				fields := responses
				if route == "/v1/chat/completions" {
					fields = chat
				}
				body := []byte(`{"model":"alias",` + fields + tc.extra + `}`)
				upstream := chatMetaStreamUpstream()
				gateway := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
				gateway.cfg.Gateway.ClaudeOpenAICacheGroupIDs = []int64{11}
				c := adaptiveProtocolTestContext(route, body)
				key := &APIKey{GroupID: &tc.group, AnthropicCacheTTLMode: tc.mode}
				c.Set("api_key", key)
				ctx := context.WithValue(c.Request.Context(), ctxkey.Group, &Group{ID: tc.effective, Platform: PlatformAnthropic})
				var result *ForwardResult
				var err error
				if route == "/v1/chat/completions" {
					result, err = gateway.ForwardAsChatCompletions(ctx, c, account, body, nil)
				} else {
					result, err = gateway.ForwardAsResponses(ctx, c, account, body, nil)
				}
				require.NoError(t, err)
				data := gjson.ParseBytes(upstream.lastBody)
				require.Equal(t, "claude-sonnet-5-5", data.Get("model").String())
				top, count := tc.top, tc.markers
				if (tc.group != 11 || tc.effective != 11) && route == "/v1/chat/completions" {
					top, count = true, 1
				}
				require.Equal(t, count, strings.Count(data.Raw, `"cache_control"`), data.Raw)
				require.Equal(t, top, data.Get("cache_control").Exists())
				if top {
					require.Equal(t, tc.ttl, data.Get("cache_control.ttl").String())
				}
				if count == 4 {
					require.Equal(t, "fixed Ω", data.Get("system.0.text").String())
					require.Equal(t, "ready", data.Get("tools.0.name").String())
					paths := []string{"tools.0", "system.0", "messages.0.content.0"}
					if !top {
						paths = append(paths, "messages.2.content.0")
					}
					for _, path := range paths {
						require.Equal(t, "ephemeral", data.Get(path+".cache_control.type").String(), path)
						require.Equal(t, tc.ttl, data.Get(path+".cache_control.ttl").String(), path)
					}
				}
				if count > 0 && (tc.mode == "1h" || tc.mode == "5m") {
					require.Equal(t, tc.mode, result.anthropicCacheTTLTarget)
				} else {
					require.Empty(t, result.anthropicCacheTTLTarget)
				}
			})
		}
	}
}

func TestClaudeOpenAICacheSignedContent(t *testing.T) {
	markers := claudeCacheMarkers{control: &apicompat.AnthropicCacheControl{Type: "ephemeral", TTL: "5m"}, remaining: maxCacheControlBlocks}
	content := json.RawMessage(`[{"type":"tool_use","id":"toolu_example","name":"lookup","input":{"n":9007199254740993}},{"type":"thinking","signature":"opaque","thinking":"thought"},{"type":"redacted_thinking","data":"opaque"},{"type":"text","text":" "}]`)
	require.True(t, markers.mark(&content))
	require.Equal(t, `9007199254740993`, gjson.GetBytes(content, "0.input.n").Raw)
	require.Equal(t, "5m", gjson.GetBytes(content, "0.cache_control.ttl").String())
	require.Equal(t, "opaque", gjson.GetBytes(content, "1.signature").String())
	before := string(content)
	markers.control.TTL = "1h"
	require.True(t, markers.mark(&content))
	require.Equal(t, maxCacheControlBlocks-1, markers.remaining)
	require.Equal(t, before, string(content))
	for _, in := range []string{
		`" "`, `[]`, `[{"type":"thinking","signature":"opaque"}]`, `[{"type":"redacted_thinking","data":"encrypted"}]`,
		`[{"type":"tool_result","content":[]}]`, `[{"type":"image","source":{"type":"base64","data":""}}]`,
		`[{"type":"document","source":{"type":"base64","data":" "}}]`,
		`[{"type":"tool_result","content":"(empty)"}]`,
		`[{"type":"tool_result","content":[{"type":"text","text":" "}]}]`,
		`[{"type":"image","source":{"media_type":"image/unsupported","data":"YQ=="}}]`,
		`[{"type":"tool_use","name":"","id":"call_x"}]`,
	} {
		part := json.RawMessage(in)
		require.False(t, markers.mark(&part))
		require.Equal(t, in, string(part))
	}
}

func TestClaudeOpenAICacheScope(t *testing.T) {
	gateway := &GatewayService{cfg: rawChatCompletionsTestConfig()}
	gateway.cfg.Gateway.ClaudeOpenAICacheGroupIDs = []int64{12}
	c := adaptiveProtocolTestContext("/v1/responses", nil)
	group := &Group{ID: 12, Platform: PlatformAnthropic}
	ctx := context.WithValue(c.Request.Context(), ctxkey.Group, group)
	c.Set("api_key", &APIKey{GroupID: &group.ID})
	for _, tt := range []struct{ platform, typ, model string }{
		{PlatformOpenAI, AccountTypeAPIKey, "claude-sonnet-5-5"},
		{PlatformAnthropic, AccountTypeOAuth, "claude-sonnet-5-5"},
		{PlatformAnthropic, AccountTypeSetupToken, "claude-opus-5-5"},
		{PlatformAnthropic, AccountTypeBedrock, "claude-fable-5-2"},
		{PlatformAnthropic, AccountTypeAPIKey, "not-claude-5"},
		{PlatformAnthropic, AccountTypeAPIKey, "anthropic/deepseek-v4"},
	} {
		account := &Account{Platform: tt.platform, Type: tt.typ}
		require.False(t, gateway.claudeOpenAICacheEnabled(ctx, c, account, tt.model))
	}
}

func TestClaudeOpenAICacheExplicitAndDeferred(t *testing.T) {
	const marker = `"prompt_cache_breakpoint":{"mode":"explicit","ttl":"30m"}`
	for _, tt := range []struct {
		name, path, fields string
		marked             []string
	}{
		{"Chat explicit", "/v1/chat/completions", `"prompt_cache_options":{"mode":"explicit"},"messages":[{"role":"user","content":[{"type":"text","text":"fixed",` + marker + `},{"type":"text","text":"next"}]}]`, []string{"messages.0.content.0"}},
		{"Responses explicit", "/v1/responses", `"prompt_cache_options":{"mode":"explicit"},"input":[{"role":"user","content":[{"type":"input_text","text":"fixed",` + marker + `},{"type":"input_text","text":"next"}]}]`, []string{"messages.0.content.0"}},
		{"Chat assistant history", "/v1/chat/completions", `"prompt_cache_options":{"mode":"explicit"},"messages":[
			{"role":"user","content":"first"},
			{"role":"assistant","content":[{"type":"text","text":"fixed",` + marker + `},{"type":"text","text":" tail"}]},
			{"role":"user","content":"next"}
		]`, []string{"messages.1.content.0"}},
		{"Responses assistant history", "/v1/responses", `"prompt_cache_options":{"mode":"explicit"},"input":[
			{"role":"user","content":"first"},
			{"role":"assistant","content":[{"type":"input_text","text":"fixed",` + marker + `},{"type":"input_text","text":" tail"}]},
			{"role":"user","content":"next"}
		]`, []string{"messages.1.content.0"}},
		{"disabled assistant history", "/v1/responses", `"cache_control":false,"input":[
			{"role":"user","content":"first"},
			{"role":"assistant","content":[{"type":"input_text","text":"fixed",` + marker + `},{"type":"input_text","text":" tail"}]},
			{"role":"user","content":"next"}
		]`, nil},
		{"Chat tool result", "/v1/chat/completions", `"prompt_cache_options":{"mode":"explicit"},"messages":[
			{"role":"user","content":"search"},
			{"role":"assistant","tool_calls":[{"type":"function","id":"call_lookup","function":{"name":"lookup","arguments":"{}"}}]},
			{"role":"tool","tool_call_id":"call_lookup","content":[{"type":"text","text":"result",` + marker + `}]}
		]`, []string{"messages.2.content.0"}},
		{"Responses tool result", "/v1/responses", `"prompt_cache_options":{"mode":"explicit"},"input":[
			{"role":"user","content":"search"},
			{"type":"function_call","name":"lookup","call_id":"call_lookup","arguments":"{}"},
			{"type":"function_call_output","call_id":"call_lookup","output":[{"type":"input_text","text":"result",` + marker + `}]}
		]`, []string{"messages.2.content.0"}},
		{"explicit budget", "/v1/responses", `"instructions":"preface","input":[{"role":"user","content":[{"type":"input_text","text":"one",` + marker + `},{"type":"input_text","text":"two",` + marker + `},{"type":"input_text","text":"three",` + marker + `},{"type":"input_text","text":"four",` + marker + `},{"type":"input_text","text":"next"}]}]`, []string{"messages.0.content.0", "messages.0.content.1", "messages.0.content.2", "messages.0.content.3"}},
		{"discovered deferred tools", "/v1/responses", `"tools":[{"type":"tool_search"}],"input":[
			{"role":"user","content":"find a tool"},
			{"type":"tool_search_call","call_id":"call_lookup","arguments":{"query":"lookup"}},
			{"type":"tool_search_output","call_id":"call_lookup","status":"completed","tools":[
				{"type":"function","name":"ready"},
				{"type":"function","name":"later","defer_loading":true},
				{"type":"namespace","name":"box","tools":[{"type":"function","name":"skip","defer_loading":true}]}
			]}
		]`, []string{"tools.1", "messages.0.content.0", "messages.2.content.0"}},
		{"additional deferred namespace", "/v1/responses", `"tools":[{"type":"function","name":"ready"}],"input":[{"type":"additional_tools","tools":[{"type":"function","name":"delayed","defer_loading":true},{"type":"namespace","name":"box","children":[{"type":"function","name":"skip","defer_loading":true}]}]},{"role":"user","content":"hello"}]`, []string{"tools.0", "messages.0.content.0"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := []byte(`{"model":"claude-fable-5-2",` + tt.fields + `}`)
			upstream := chatMetaStreamUpstream()
			gateway := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			gateway.cfg.Gateway.ClaudeOpenAICacheGroupIDs = []int64{11}
			c := adaptiveProtocolTestContext(tt.path, body)
			group := &Group{ID: 11, Platform: PlatformAnthropic}
			c.Set("api_key", &APIKey{GroupID: &group.ID})
			ctx := context.WithValue(c.Request.Context(), ctxkey.Group, group)
			account := &Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture-only"}}
			var err error
			if tt.path == "/v1/responses" {
				_, err = gateway.ForwardAsResponses(ctx, c, account, body, nil)
			} else {
				_, err = gateway.ForwardAsChatCompletions(ctx, c, account, body, nil)
			}
			require.NoError(t, err)
			out := gjson.ParseBytes(upstream.lastBody)
			require.Equal(t, len(tt.marked), strings.Count(out.Raw, `"cache_control"`), out.Raw)
			for _, p := range tt.marked {
				require.Equal(t, "5m", out.Get(p+".cache_control.ttl").String(), out.Raw)
			}
			if strings.HasSuffix(tt.name, "assistant history") {
				require.Equal(t, "assistant", out.Get("messages.1.role").Str)
				require.Equal(t, "fixed", out.Get("messages.1.content.0.text").Str)
				require.Equal(t, " tail", out.Get("messages.1.content.1.text").Str)
				require.Equal(t, "next", out.Get("messages.2.content").Str, out.Raw)
			}
			if strings.HasSuffix(tt.name, "tool result") {
				require.Equal(t, "tool_result", out.Get("messages.2.content.0.type").Str)
				require.Equal(t, "call_lookup", out.Get("messages.2.content.0.tool_use_id").Str)
			}
			if tt.name == "discovered deferred tools" {
				require.Equal(t, "ready", out.Get("tools.1.name").Str)
				require.Equal(t, "later", out.Get("tools.2.name").Str)
				require.Equal(t, "box__skip", out.Get("tools.3.name").Str)
			}
			if tt.name == "additional deferred namespace" {
				require.Equal(t, "box__skip", out.Get("tools.2.name").Str)
			}
		})
	}
}

// With a changing question the final automatic boundary must remain the same
// even on an upstream that writes only the last selected prefix.
func TestClaudeOpenAICacheStableFirstTurn(t *testing.T) {
	const marker = `"prompt_cache_breakpoint":{"mode":"explicit"}`
	system := strings.Repeat("reference text. ", 1200) + "end"
	for _, route := range []string{"/v1/chat/completions", "/v1/responses"} {
		t.Run(route, func(t *testing.T) {
			account := &Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture-only"}}
			group := &Group{ID: 11, Platform: PlatformAnthropic}
			chat := route == "/v1/chat/completions"
			forward := func(content, extra string) gjson.Result {
				t.Helper()
				upstream := chatMetaStreamUpstream()
				gateway := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
				gateway.cfg.Gateway.ClaudeOpenAICacheGroupIDs = []int64{group.ID}
				fields := `"tools":[{"type":"function","name":"lookup"}],"instructions":"` + system + `","input":[{"role":"user","content":` + content + `}]`
				if chat {
					fields = `"tools":[{"type":"function","function":{"name":"lookup"}}],"messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":` + content + `}]`
				}
				body := []byte(`{"model":"claude-sonnet-5-5",` + fields + extra + `}`)
				c := adaptiveProtocolTestContext(route, body)
				c.Set("api_key", &APIKey{GroupID: &group.ID, AnthropicCacheTTLMode: "1h"})
				ctx := context.WithValue(c.Request.Context(), ctxkey.Group, group)
				var err error
				if chat {
					_, err = gateway.ForwardAsChatCompletions(ctx, c, account, body, nil)
				} else {
					_, err = gateway.ForwardAsResponses(ctx, c, account, body, nil)
				}
				require.NoError(t, err)
				return gjson.ParseBytes(upstream.lastBody)
			}
			typ := "input_text"
			if chat {
				typ = "text"
			}
			first := forward(`"First question?"`, "")
			second := forward(`[{"type":"`+typ+`","text":"下一题？"}]`, `,"stream":true`)
			for _, wire := range []gjson.Result{first, second} {
				require.Equal(t, 1, strings.Count(wire.Raw, `"cache_control"`))
				require.Equal(t, "1h", wire.Get("system.0.cache_control.ttl").Str)
				require.Equal(t, system, wire.Get("system.0.text").Str)
				require.Equal(t, "lookup", wire.Get("tools.0.name").Str)
			}
			require.Equal(t, first.Get("system").Raw, second.Get("system").Raw)
			require.Equal(t, first.Get("tools").Raw, second.Get("tools").Raw)
			require.Equal(t, "First question?", first.Get("messages.0.content").Str)
			require.Equal(t, "下一题？", second.Get("messages.0.content.0.text").Str)
			marked := forward(`[{"type":"`+typ+`","text":"pinned",`+marker+`}]`, "")
			require.Equal(t, "1h", marked.Get("messages.0.content.0.cache_control.ttl").Str)
			long := forward(`"`+strings.Repeat("document ", 3000)+`"`, "")
			require.Equal(t, "1h", long.Get("messages.0.content.0.cache_control.ttl").Str)
			require.Equal(t, "1h", long.Get("tools.0.cache_control.ttl").Str)
			markers := forward(`"short"`, `,"cache_control":{"type":"ephemeral","ttl":"1h"}`)
			require.Equal(t, "1h", markers.Get("cache_control.ttl").Str)
			off := forward(`"short"`, `,"cache_control":false`)
			require.NotContains(t, off.Raw, `"cache_control"`)
		})
	}
}

// Exercise the final wire body after the shared TTL ordering, cap and Key
// override. No HTTP client or provider credentials are used.
func claudeCacheWire(t *testing.T, path, fields, mode string, enabled bool) gjson.Result {
	t.Helper()
	data := []byte(`{"model":"claude-sonnet-4-5",` + fields + `}`)
	c := adaptiveProtocolTestContext(path, data)
	group := &Group{ID: 11, Platform: PlatformAnthropic, Hydrated: true}
	ctx := context.WithValue(c.Request.Context(), ctxkey.Group, group)
	c.Set("api_key", &APIKey{GroupID: &group.ID, Group: group, AnthropicCacheTTLMode: mode})
	account := &Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture-only"}}
	upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{nativeAnthropicStreamResponse()}}
	svc := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream, rateLimitService: &RateLimitService{}}
	if enabled {
		svc.cfg.Gateway.ClaudeOpenAICacheGroupIDs = []int64{group.ID}
	}
	var err error
	switch path {
	case "/v1/chat/completions":
		_, err = svc.ForwardAsChatCompletions(ctx, c, account, data, nil)
	case "/v1/responses":
		_, err = svc.ForwardAsResponses(ctx, c, account, data, nil)
	case "/v1/messages":
		upstream.responses[0] = newJSONResponse(http.StatusOK, `{"usage":{"input_tokens":5,"output_tokens":1}}`)
		parsed, parseErr := ParseGatewayRequest(NewRequestBodyRef(data), "")
		require.NoError(t, parseErr)
		_, err = svc.Forward(ctx, c, account, parsed)
	}
	require.NoError(t, err)
	require.Len(t, upstream.requestBodies, 1)
	return gjson.ParseBytes(upstream.requestBodies[0])
}

func TestClaudeOpenAICacheNativeMarkers(t *testing.T) {
	const hour = `"cache_control":{"type":"ephemeral","ttl":"1h"}`
	const short = `"cache_control":{"type":"ephemeral","ttl":"5m"}`
	const chat = `"tools":[{"type":"function","function":{"name":"lookup",` + hour + `}},{"type":"function","function":{"name":"lazy","defer_loading":true},` + short + `}],
        "messages":[{"role":"system","content":[{"type":"text","text":"stable",` + hour + `},{"type":"text","text":"suffix"}]},
        {"role":"user","content":[{"type":"text","text":""},{"type":"text","text":"ask",` + short + `}]},
        {"role":"assistant","content":[{"type":"text","text":"a",` + short + `},{"type":"text","text":"b"}]}]`
	const responses = `"tools":[{"type":"function","name":"lookup",` + hour + `},{"type":"function","name":"lazy","defer_loading":true,` + short + `}],
        "input":[{"role":"developer","content":[{"type":"input_text","text":"stable",` + hour + `},{"type":"input_text","text":"suffix"}]},
        {"role":"user","content":"ask",` + short + `},
        {"role":"assistant","content":[{"type":"output_text","text":"a",` + short + `},{"type":"output_text","text":"b"}]}]`
	for path, fields := range map[string]string{"/v1/chat/completions": chat, "/v1/responses": responses} {
		t.Run(path, func(t *testing.T) {
			for _, mode := range []string{"inherit", "off", "5m", "1h"} {
				wire := claudeCacheWire(t, path, fields, mode, true)
				require.Equal(t, 4, strings.Count(wire.Raw, `"cache_control"`), wire.Raw)
				for _, pos := range []string{"tools.0", "system.0", "messages.0.content.0", "messages.1.content.0"} {
					expected := mode
					if mode == "inherit" || mode == "off" {
						expected = "5m"
						if pos == "tools.0" || pos == "system.0" {
							expected = "1h"
						}
					}
					require.Equal(t, expected, wire.Get(pos+".cache_control.ttl").Str, wire.Raw)
				}
				require.Equal(t, "stable", wire.Get("system.0.text").Str)
				require.Equal(t, "\n\nsuffix", wire.Get("system.1.text").Str)
				require.Equal(t, "b", wire.Get("messages.1.content.1.text").Str)
			}
			disabled := claudeCacheWire(t, path, fields+`,"cache_control":null`, "1h", true)
			require.NotContains(t, disabled.Raw, `"cache_control"`)
			legacy := claudeCacheWire(t, path, fields, "inherit", false)
			require.Equal(t, path == "/v1/chat/completions", legacy.Get("cache_control").Exists())
			require.False(t, legacy.Get("system.0.cache_control").Exists())
			require.False(t, legacy.Get("tools.0.cache_control").Exists())
			capped := claudeCacheWire(t, path, fields+`,`+hour, "inherit", true)
			require.Equal(t, 4, strings.Count(capped.Raw, `"cache_control"`))
			require.Equal(t, 4, strings.Count(capped.Raw, `"ttl":"1h"`))
		})
	}
	const native = `"max_tokens":16,"system":"stable","messages":[{"role":"user","content":"hello"}]`
	for _, fields := range []string{native, native + `,` + hour} {
		control := claudeCacheWire(t, "/v1/messages", fields, "inherit", false)
		enabled := claudeCacheWire(t, "/v1/messages", fields, "inherit", true)
		require.JSONEq(t, control.Raw, enabled.Raw)
	}
}

func TestClaudeOpenAICacheToolResultTTL(t *testing.T) {
	const explicit = `"prompt_cache_options":{"mode":"explicit","ttl":"1h"},`
	const marker = `"prompt_cache_breakpoint":{"mode":"explicit"}`
	const call = `"cache_control":{"type":"ephemeral","ttl":"5m"}`
	for path, fields := range map[string]string{
		"/v1/chat/completions": `"messages":[{"role":"user","content":"first"},{"role":"assistant","content":"answer","tool_calls":[{"type":"function","id":"call_a","function":{"name":"lookup","arguments":"{}"},` + call + `}]},{"role":"tool","tool_call_id":"call_a","content":[{"type":"text","text":"ok",` + marker + `}]}]`,
		"/v1/responses":        `"input":[{"role":"user","content":"first"},{"role":"assistant","content":"answer"},{"type":"function_call","call_id":"call_a","name":"lookup","arguments":"{}",` + call + `},{"type":"function_call_output","call_id":"call_a","output":[{"type":"input_text","text":"ok",` + marker + `}]}]`,
	} {
		wire := claudeCacheWire(t, path, explicit+fields, "inherit", true)
		require.Equal(t, 2, strings.Count(wire.Raw, `"cache_control"`), wire.Raw)
		require.Equal(t, "1h", wire.Get("messages.1.content.1.cache_control.ttl").Str, wire.Raw)
		require.Equal(t, "1h", wire.Get("messages.2.content.0.cache_control.ttl").Str, wire.Raw)
		require.Equal(t, "tool_result", wire.Get("messages.2.content.0.type").Str)
	}
}

func TestClaudeOpenAICacheClientDisconnectDrainsUsage(t *testing.T) {
	for path, fields := range map[string]string{"/v1/chat/completions": `"messages":[{"role":"user","content":"ask"}]`, "/v1/responses": `"input":"ask"`} {
		t.Run(path, func(t *testing.T) {
			writer := &disconnectOnMarkerResponseWriter{ResponseRecorder: httptest.NewRecorder(), marker: "first"}
			c, _ := gin.CreateTestContext(writer)
			body := []byte(`{"model":"claude-sonnet-4-6","stream":true,` + fields + `}`)
			c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(body)))
			group := &Group{ID: 11, Platform: PlatformAnthropic}
			ctx := context.WithValue(c.Request.Context(), ctxkey.Group, group)
			c.Set("api_key", &APIKey{GroupID: &group.ID})
			account := &Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture-only"}}
			upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{newJSONResponse(http.StatusOK, anthropicStreamWithMidStreamText())}}
			svc := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			svc.cfg.Gateway.ClaudeOpenAICacheGroupIDs = []int64{group.ID}
			forward := svc.ForwardAsResponses
			if path == "/v1/chat/completions" {
				forward = svc.ForwardAsChatCompletions
			}
			result, err := forward(ctx, c, account, body, nil)
			require.NoError(t, err)
			require.True(t, writer.failed)
			require.Zero(t, writer.writesAfterError)
			require.True(t, result.ClientDisconnect)
			require.Len(t, upstream.requestBodies, 1)
			require.Equal(t, 42, result.Usage.OutputTokens)
			require.Equal(t, 11, result.Usage.CacheReadInputTokens)
			require.Equal(t, 4, result.Usage.CacheCreationInputTokens)
		})
	}
}

func TestClaudeOpenAICacheFollowUpAndOptOut(t *testing.T) {
	for path, field := range map[string]string{"/v1/chat/completions": "messages", "/v1/responses": "input"} {
		t.Run(path, func(t *testing.T) {
			prefix := `"` + field + `":[{"role":"system","content":"fixed"},{"role":"user","content":"first"}`
			first := claudeCacheWire(t, path, prefix+`]`, "inherit", true)
			next := claudeCacheWire(t, path, prefix+`,{"role":"assistant","content":"answer"},{"role":"user","content":"next"}]`, "inherit", true)
			require.Equal(t, first.Get("system").Raw, next.Get("system").Raw)
			require.Equal(t, first.Get("messages.0").Raw, next.Get("messages.0").Raw)
			require.Equal(t, "5m", next.Get("messages.2.content.0.cache_control.ttl").Str)
			for _, disabled := range []string{"false", "null"} {
				wire := claudeCacheWire(t, path, prefix+`,{"role":"assistant","content":"answer"},{"role":"user","content":"next","cache_control":`+disabled+`}]`, "1h", true)
				require.NotContains(t, wire.Raw, `"cache_control"`)
			}
			wire := claudeCacheWire(t, path, prefix+`],"prompt_cache_options":{"ttl":"1h"}`, "inherit", true)
			require.Equal(t, "1h", wire.Get("system.0.cache_control.ttl").Str)
			require.Equal(t, "1h", wire.Get("messages.0.content.0.cache_control.ttl").Str)
		})
	}
}

func TestClaudeOpenAICacheScopeRequiresMatchingGroup(t *testing.T) {
	svc := &GatewayService{cfg: rawChatCompletionsTestConfig()}
	group := &Group{ID: 11, Platform: PlatformAnthropic}
	c := adaptiveProtocolTestContext("/v1/responses", nil)
	ctx := context.WithValue(c.Request.Context(), ctxkey.Group, group)
	account := &Account{Type: AccountTypeAPIKey, Platform: PlatformAnthropic}
	svc.cfg.Gateway.ClaudeOpenAICacheGroupIDs = []int64{group.ID}
	const model = "anthropic/claude-sonnet-4-5"
	require.False(t, svc.claudeOpenAICacheEnabled(ctx, c, account, model))
	key := &APIKey{GroupID: &group.ID, Group: group}
	c.Set("api_key", key)
	require.False(t, svc.claudeOpenAICacheEnabled(c.Request.Context(), c, account, model))
	require.True(t, svc.claudeOpenAICacheEnabled(ctx, c, account, model))
	key.Group = &Group{ID: 11, Platform: PlatformComposite}
	require.False(t, svc.claudeOpenAICacheEnabled(ctx, c, account, model))
	key.Group = group
	group.Platform = PlatformOpenAI
	require.False(t, svc.claudeOpenAICacheEnabled(ctx, c, account, model))
}
