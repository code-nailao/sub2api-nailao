package service

import (
	"encoding/json"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/tidwall/gjson"
)

// isClaudeAnthropicModel reports whether the resolved upstream model is a
// Claude model that supports Anthropic automatic prompt caching.
func isClaudeAnthropicModel(model string) bool {
	return strings.Contains(strings.ToLower(strings.TrimSpace(model)), "claude")
}

// applyChatCompletionsAnthropicAutoCache configures top-level automatic prompt
// caching on an Anthropic Messages request converted from OpenAI Chat
// Completions for Anthropic API-key upstreams serving Claude models.
//
// OAuth/SetupToken accounts follow the Claude Code mimicry breakpoint pipeline,
// and non-API-key upstreams (such as Vertex or Bedrock) or non-Claude models
// are left untouched. If the incoming Chat Completions payload explicitly sets
// top-level cache_control to null or false, automatic injection is skipped; if
// it supplies an ephemeral cache_control object, that object (including its
// trimmed ttl) is preserved. The key's off mode disables only the implicit
// default; it does not discard client-supplied cache settings.
func applyChatCompletionsAnthropicAutoCache(
	account *Account,
	mappedModel string,
	chatBody []byte,
	anthropicReq *apicompat.AnthropicRequest,
	cacheTTLMode string,
) {
	if account == nil || anthropicReq == nil || anthropicReq.CacheControl != nil {
		return
	}
	if account.Type != AccountTypeAPIKey || !isClaudeAnthropicModel(mappedModel) {
		return
	}

	if control, explicit := explicitAnthropicCacheControl(gjson.GetBytes(chatBody, "cache_control")); explicit {
		anthropicReq.CacheControl = control
		return
	}
	if cacheTTLMode == anthropicCacheTTLOff {
		return
	}
	anthropicReq.CacheControl = &apicompat.AnthropicCacheControl{
		Type: "ephemeral",
	}
}

// A present null or false is an explicit opt-out, distinct from omission.
func explicitAnthropicCacheControl(raw gjson.Result) (*apicompat.AnthropicCacheControl, bool) {
	if !raw.Exists() {
		return nil, false
	}
	if raw.Type == gjson.Null || raw.Type == gjson.False {
		return nil, true
	}
	var cc apicompat.AnthropicCacheControl
	if raw.IsObject() && json.Unmarshal([]byte(raw.Raw), &cc) == nil {
		cc.Type = strings.TrimSpace(cc.Type)
		cc.TTL = strings.TrimSpace(cc.TTL)
		if cc.Type == "ephemeral" {
			return &cc, true
		}
	}
	return nil, false
}
