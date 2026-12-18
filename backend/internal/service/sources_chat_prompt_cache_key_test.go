//go:build unit

package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestDeriveCompatPromptCacheKey_InstructionPrefix(t *testing.T) {
	system := apicompat.ChatMessage{Role: "system", Content: json.RawMessage(`"base"`)}
	dev := apicompat.ChatMessage{Role: "developer", Content: json.RawMessage(`[{"type":"text","text":"rule"}]`)}
	user := apicompat.ChatMessage{Role: "user", Content: json.RawMessage(`"first"`)}
	other := apicompat.ChatMessage{Role: "user", Content: json.RawMessage(`"next"`)}
	assistant := apicompat.ChatMessage{Role: "assistant", Content: json.RawMessage(`"reply"`)}
	key := func(messages ...apicompat.ChatMessage) string {
		return deriveCompatPromptCacheKey(&apicompat.ChatCompletionsRequest{Messages: messages}, "gpt-5.4")
	}

	base := key(system, dev, user)
	require.Regexp(t, `^compat_cc_[0-9a-f]{16}$`, base)
	require.Equal(t, base, key(system, dev, user, assistant, other))
	require.Equal(t, base, key(system, dev, user, system))
	require.Equal(t, base, key(system, dev, user, dev))
	changed := dev
	changed.Content = json.RawMessage(`[{"type":"text","text":"changed"}]`)
	require.NotEqual(t, base, key(system, changed, user))
	require.NotEqual(t, key(dev, user), key(user))
	require.NotEqual(t, base, key(dev, user))
	require.NotEqual(t, base, key(dev, system, user))
	require.NotEqual(t, base, key(system, dev, other))
	req := &apicompat.ChatCompletionsRequest{Messages: []apicompat.ChatMessage{system, dev, user}}
	require.NotEqual(t, base, deriveCompatPromptCacheKey(req, "gpt-5.5"))

	// A non-instruction closes the prefix even when the first user is still ahead.
	for _, role := range []string{"assistant", "tool", "function"} {
		gap := apicompat.ChatMessage{Role: role}
		require.Equal(t, base, key(system, dev, gap, system, dev, user), role)
		require.NotEqual(t, base, key(system, dev, gap, system, dev, other), role)
		require.Equal(t, key(dev), key(dev, gap, system, dev), role)
	}
}

func TestDeriveCompatPromptCacheKey_EffectiveTools(t *testing.T) {
	const function = `{"name":"lookup","parameters":{"type":"object","properties":{"q":{"type":"string"}}}}`
	const tools = `"tools":[{"type":"function","function":` + function + `}]`
	key := func(fields string) string {
		t.Helper()
		var req apicompat.ChatCompletionsRequest
		require.NoError(t, json.Unmarshal([]byte(`{`+fields+`}`), &req))
		return deriveCompatPromptCacheKey(&req, "gpt-5.4")
	}

	base := key(tools)
	for _, choice := range []string{`"none"`, `"auto"`, `"required"`, `{"type":"function","function":{"name":"lookup"}}`} {
		require.Equal(t, base, key(tools+`,"tool_choice":`+choice))
	}
	require.Equal(t, base, key(`"functions":[`+function+`],"function_call":"auto"`))
	require.Equal(t, base, key(`"tools":[{"type":"function","function":{"name":"lookup","parameters":{"properties":{"q":{"type":"string"}},"type":"object"}}}]`))
	require.NotEqual(t, base, key(strings.Replace(tools, "string", "integer", 1)))
	require.NotEqual(t, base, key(tools+`,"functions":[{"name":"extra"}]`))
	require.NotEqual(t, base, key(tools+`,"reasoning_effort":"high"`))
	require.NotEqual(t, base, key(""))
	require.Equal(t, key(""), key(`"tools":[{"type":"unsupported"}]`))
	search := key(`"web_search_options":{}`)
	require.NotEqual(t, key(""), search)
	require.Equal(t, search, key(`"tools":[{"type":"web_search"}],"web_search_options":{}`))
}

func TestForwardAsChatCompletions_PromptCacheKeyScopeAndProtocol(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const prefix = `{"model":"gpt-5.4","messages":[{"role":"developer","content":"rule"},{"role":"user","content":"first"}`
	const first = prefix + `],"tool_choice":"auto"}`
	const next = prefix + `,{"role":"system","content":"late"},{"role":"user","content":"next"}],"tool_choice":"none"}`
	forward := func(id int64, body string, responses bool) (gjson.Result, string) {
		t.Helper()
		raw := []byte(body)
		c := openAIChatSessionTestContext("/v1/chat/completions", id, nil, raw)
		account := structuredInputRetryTestAccount()
		account.Extra[openai_compat.ExtraKeyResponsesSupported] = responses
		var up *httpUpstreamRecorder
		if responses {
			up = &httpUpstreamRecorder{resp: openAICompatSSECompletedResponse("resp_fixture", gjson.Get(body, "model").Str)}
		} else {
			up = openAIChatSessionTestUpstream()
		}
		svc := &OpenAIGatewayService{cfg: structuredInputRetryTestConfig(), httpUpstream: up}
		result, err := svc.ForwardAsChatCompletions(t.Context(), c, account, raw, svc.ExtractSessionID(c, raw), "")
		require.NoError(t, err)
		// Reusing a key alone cannot establish a cache hit.
		require.Zero(t, result.Usage.CacheReadInputTokens)
		require.Len(t, up.requests, 1)
		if responses {
			require.Equal(t, "/v1/responses", up.lastReq.URL.Path)
		} else {
			require.Equal(t, "/v1/chat/completions", up.lastReq.URL.Path)
		}
		return gjson.ParseBytes(up.lastBody), up.lastReq.Header.Get("session_id")
	}

	start, session := forward(1, first, true)
	key := start.Get("prompt_cache_key").Str
	require.NotEmpty(t, key)
	require.Equal(t, generateSessionUUID(key), session)
	later, laterSession := forward(1, next, true)
	require.Equal(t, key, later.Get("prompt_cache_key").Str)
	require.Equal(t, session, laterSession)
	require.Equal(t, "none", later.Get("tool_choice").Str)
	require.Equal(t, "system", later.Get("input.2.role").Str)
	other, otherSession := forward(2, next, true)
	require.NotEmpty(t, other.Get("prompt_cache_key").Str)
	require.NotEqual(t, key, other.Get("prompt_cache_key").Str)
	require.NotEqual(t, session, otherSession)
	require.Equal(t, generateSessionUUID(other.Get("prompt_cache_key").Str), otherSession)

	oauthKey := func(body string) string {
		wire := forwardOAuthChatCompletionsForUpstreamBody(t, []byte(body))
		return gjson.GetBytes(wire, "prompt_cache_key").Str
	}
	oauthFirst := oauthKey(first)
	require.NotEmpty(t, oauthFirst)
	require.Equal(t, oauthFirst, oauthKey(next))
	require.NotEqual(t, oauthFirst, oauthKey(strings.Replace(first, "rule", "changed", 1)))

	for _, id := range []int64{1, 2} {
		explicit, scoped := forward(id, prefix+`],"prompt_cache_key":"client-key"}`, true)
		require.Equal(t, "client-key", explicit.Get("prompt_cache_key").Str)
		require.Equal(t, generateSessionUUID(isolateOpenAISessionID(id, "client-key")), scoped)
	}
	for _, tc := range []struct {
		body      string
		responses bool
	}{
		{first, false},
		{strings.Replace(first, "gpt-5.4", "gpt-4o", 1), true},
		{`{"model":"gpt-5.4","input":[{"role":"developer","content":"rule"}]}`, true},
	} {
		wire, header := forward(1, tc.body, tc.responses)
		require.False(t, wire.Get("prompt_cache_key").Exists())
		require.Empty(t, header)
	}
}
