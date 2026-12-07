//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestForwardAsChatCompletions_TopLevelAutoCache(t *testing.T) {
	t.Run("api key claude model injects top-level ephemeral cache_control", func(t *testing.T) {
		body := []byte(`{"model":"claude-opus-5-5","messages":[{"role":"system","content":"be concise"},{"role":"user","content":"hi"}],"stream":true}`)
		upstream := chatMetaStreamUpstream()
		svc := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
		account := &Account{
			ID:          1,
			Platform:    PlatformAnthropic,
			Type:        AccountTypeAPIKey,
			Credentials: map[string]any{"api_key": "sk-test"},
		}

		_, err := svc.ForwardAsChatCompletions(context.Background(), chatMetaContext(body), account, body, nil)
		require.NoError(t, err)
		require.NotEmpty(t, upstream.lastBody)
		require.Equal(t, `{"type":"ephemeral"}`, gjson.GetBytes(upstream.lastBody, "cache_control").Raw, string(upstream.lastBody))
	})

	t.Run("api key preserves explicit client top-level cache_control", func(t *testing.T) {
		body := []byte(`{"model":"claude-opus-5-5","cache_control":{"type":"ephemeral","ttl":"1h"},"messages":[{"role":"user","content":"hi"}],"stream":true}`)
		upstream := chatMetaStreamUpstream()
		svc := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
		account := &Account{
			ID:          1,
			Platform:    PlatformAnthropic,
			Type:        AccountTypeAPIKey,
			Credentials: map[string]any{"api_key": "sk-test"},
		}

		_, err := svc.ForwardAsChatCompletions(context.Background(), chatMetaContext(body), account, body, nil)
		require.NoError(t, err)
		require.Equal(t, "ephemeral", gjson.GetBytes(upstream.lastBody, "cache_control.type").String())
		require.Equal(t, "1h", gjson.GetBytes(upstream.lastBody, "cache_control.ttl").String())
	})

	t.Run("api key respects explicit null or false opt-out", func(t *testing.T) {
		for _, optOut := range []string{"null", "false"} {
			t.Run(optOut, func(t *testing.T) {
				body := []byte(`{"model":"claude-opus-5-5","cache_control":` + optOut + `,"messages":[{"role":"user","content":"hi"}],"stream":true}`)
				upstream := chatMetaStreamUpstream()
				svc := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
				account := &Account{
					ID:          1,
					Platform:    PlatformAnthropic,
					Type:        AccountTypeAPIKey,
					Credentials: map[string]any{"api_key": "sk-test"},
				}

				_, err := svc.ForwardAsChatCompletions(context.Background(), chatMetaContext(body), account, body, nil)
				require.NoError(t, err)
				require.False(t, gjson.GetBytes(upstream.lastBody, "cache_control").Exists(), string(upstream.lastBody))
			})
		}
	})

	t.Run("key TTL off suppresses only implicit injection", func(t *testing.T) {
		for _, tc := range []struct {
			name         string
			cacheControl string
			wantTTL      string
		}{
			{name: "no client cache control"},
			{name: "explicit client cache control survives", cacheControl: `,"cache_control":{"type":"ephemeral","ttl":"1h"}`, wantTTL: "1h"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				body := []byte(`{"model":"claude-opus-5-5","messages":[{"role":"user","content":"hi"}],"stream":true` + tc.cacheControl + `}`)
				upstream := chatMetaStreamUpstream()
				svc := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
				account := &Account{
					Platform:    PlatformAnthropic,
					Type:        AccountTypeAPIKey,
					Credentials: map[string]any{"api_key": "fixture-only"},
				}
				c := chatMetaContext(body)
				c.Set("api_key", &APIKey{AnthropicCacheTTLMode: anthropicCacheTTLOff})
				result, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body, nil)
				require.NoError(t, err)
				require.NotNil(t, result)
				require.Empty(t, result.anthropicCacheTTLTarget)
				wireCacheControl := gjson.GetBytes(upstream.lastBody, "cache_control")
				if tc.wantTTL == "" {
					require.False(t, wireCacheControl.Exists(), string(upstream.lastBody))
					return
				}
				require.Equal(t, "ephemeral", wireCacheControl.Get("type").String())
				require.Equal(t, tc.wantTTL, wireCacheControl.Get("ttl").String())
			})
		}
	})

	t.Run("api key non-claude model skips top-level cache_control", func(t *testing.T) {
		body := []byte(`{"model":"deepseek-v4","messages":[{"role":"user","content":"hi"}],"stream":true}`)
		upstream := chatMetaStreamUpstream()
		svc := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
		account := &Account{
			ID:          1,
			Platform:    PlatformAnthropic,
			Type:        AccountTypeAPIKey,
			Credentials: map[string]any{"api_key": "sk-test"},
		}

		_, err := svc.ForwardAsChatCompletions(context.Background(), chatMetaContext(body), account, body, nil)
		require.NoError(t, err)
		require.False(t, gjson.GetBytes(upstream.lastBody, "cache_control").Exists(), string(upstream.lastBody))
	})

	t.Run("oauth account keeps mimicry path without top-level cache_control", func(t *testing.T) {
		body := []byte(`{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hi"}],"stream":true}`)
		upstream := chatMetaStreamUpstream()
		svc := &GatewayService{
			cfg:          rawChatCompletionsTestConfig(),
			httpUpstream: upstream,
			identityService: NewIdentityService(&stubIdentityCache{fingerprint: &Fingerprint{
				UserAgent: "claude-cli/2.9.0 (external, cli)", ClientID: "test-client", UpdatedAt: time.Now().Unix(),
			}}),
		}
		account := &Account{
			ID:          1,
			Platform:    PlatformAnthropic,
			Type:        AccountTypeOAuth,
			Credentials: map[string]any{"access_token": "tok"},
		}

		_, err := svc.ForwardAsChatCompletions(context.Background(), chatMetaContext(body), account, body, nil)
		require.NoError(t, err)
		require.False(t, gjson.GetBytes(upstream.lastBody, "cache_control").Exists(), string(upstream.lastBody))
	})

	t.Run("setup-token account keeps mimicry path without top-level cache_control", func(t *testing.T) {
		body := []byte(`{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hi"}],"stream":true}`)
		upstream := chatMetaStreamUpstream()
		svc := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
		account := &Account{
			ID:          2,
			Platform:    PlatformAnthropic,
			Type:        AccountTypeSetupToken,
			Credentials: map[string]any{"access_token": "setup-tok"},
		}

		_, err := svc.ForwardAsChatCompletions(context.Background(), chatMetaContext(body), account, body, nil)
		require.NoError(t, err)
		require.False(t, gjson.GetBytes(upstream.lastBody, "cache_control").Exists(), string(upstream.lastBody))
	})
}

func TestApplyChatCompletionsAnthropicAutoCache_AccountAndModelGuard(t *testing.T) {
	chatBody := []byte(`{"model":"claude-opus-5-5","messages":[{"role":"user","content":"hi"}]}`)

	t.Run("skips non-api-key account types", func(t *testing.T) {
		for _, accountType := range []string{
			AccountTypeOAuth,
			AccountTypeSetupToken,
			AccountTypeServiceAccount,
			AccountTypeBedrock,
		} {
			req := &apicompat.AnthropicRequest{Model: "claude-opus-5-5"}
			applyChatCompletionsAnthropicAutoCache(&Account{Platform: PlatformAnthropic, Type: accountType}, "claude-opus-5-5", chatBody, req, anthropicCacheTTLInherit)
			require.Nil(t, req.CacheControl, "account type %s should not get top-level cache_control", accountType)
		}
	})

	t.Run("skips nil inputs and keeps existing cache_control", func(t *testing.T) {
		req := &apicompat.AnthropicRequest{Model: "claude-opus-5-5"}
		applyChatCompletionsAnthropicAutoCache(nil, "claude-opus-5-5", chatBody, req, anthropicCacheTTLInherit)
		require.Nil(t, req.CacheControl)

		existing := &apicompat.AnthropicCacheControl{Type: "ephemeral", TTL: "1h"}
		req.CacheControl = existing
		applyChatCompletionsAnthropicAutoCache(&Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey}, "claude-opus-5-5", chatBody, req, anthropicCacheTTLInherit)
		require.Same(t, existing, req.CacheControl)
	})

	t.Run("matches claude models case-insensitively and ignores other families", func(t *testing.T) {
		apiKeyAcc := &Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey}
		for _, model := range []string{"claude-opus-5-5", "CLAUDE-SONNET-4-6", "anthropic/claude-fable-5-2"} {
			req := &apicompat.AnthropicRequest{Model: model}
			applyChatCompletionsAnthropicAutoCache(apiKeyAcc, model, chatBody, req, anthropicCacheTTLInherit)
			require.Equal(t, &apicompat.AnthropicCacheControl{Type: "ephemeral"}, req.CacheControl, model)
		}
		for _, model := range []string{"deepseek-v4", "glm-4.7", "kimi-k3", "gpt-5.5"} {
			req := &apicompat.AnthropicRequest{Model: model}
			applyChatCompletionsAnthropicAutoCache(apiKeyAcc, model, chatBody, req, anthropicCacheTTLInherit)
			require.Nil(t, req.CacheControl, model)
		}
	})

	t.Run("trims client cache_control whitespace and falls back on non-ephemeral type", func(t *testing.T) {
		apiKeyAcc := &Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey}

		req := &apicompat.AnthropicRequest{Model: "claude-opus-5-5"}
		applyChatCompletionsAnthropicAutoCache(apiKeyAcc, "claude-opus-5-5",
			[]byte(`{"model":"claude-opus-5-5","cache_control":{"type":" ephemeral ","ttl":"   "},"messages":[{"role":"user","content":"hi"}]}`), req, anthropicCacheTTLInherit)
		require.Equal(t, &apicompat.AnthropicCacheControl{Type: "ephemeral"}, req.CacheControl)

		req2 := &apicompat.AnthropicRequest{Model: "claude-opus-5-5"}
		applyChatCompletionsAnthropicAutoCache(apiKeyAcc, "claude-opus-5-5",
			[]byte(`{"model":"claude-opus-5-5","cache_control":{"type":"disabled"},"messages":[{"role":"user","content":"hi"}]}`), req2, anthropicCacheTTLInherit)
		require.Equal(t, &apicompat.AnthropicCacheControl{Type: "ephemeral"}, req2.CacheControl)
	})
}

func TestForwardChatCompletionsViaNativeAnthropic_TopLevelAutoCache(t *testing.T) {
	t.Run("claude model injects top-level ephemeral cache_control", func(t *testing.T) {
		body := []byte(`{"model":"claude-opus-5-5","messages":[{"role":"user","content":"hi"}],"stream":true}`)
		upstream := chatMetaStreamUpstream()
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}

		_, err := svc.forwardChatCompletionsViaNativeAnthropic(context.Background(), chatMetaContext(body), nativeAnthropicTestAccount(), body, "")
		require.NoError(t, err)
		require.Equal(t, `{"type":"ephemeral"}`, gjson.GetBytes(upstream.lastBody, "cache_control").Raw, string(upstream.lastBody))
	})

	t.Run("non-claude model skips top-level cache_control", func(t *testing.T) {
		body := []byte(`{"model":"glm-4.7","messages":[{"role":"user","content":"hi"}],"stream":true}`)
		upstream := chatMetaStreamUpstream()
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}

		_, err := svc.forwardChatCompletionsViaNativeAnthropic(context.Background(), chatMetaContext(body), nativeAnthropicTestAccount(), body, "")
		require.NoError(t, err)
		require.False(t, gjson.GetBytes(upstream.lastBody, "cache_control").Exists(), string(upstream.lastBody))
	})
}
