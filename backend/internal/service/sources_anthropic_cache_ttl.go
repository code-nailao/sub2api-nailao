package service

import (
	"context"
	"encoding/json"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const (
	anthropicCacheTTLInherit = "inherit"
	anthropicCacheTTLOff     = "off"
)

func normalizeAnthropicCacheTTLMode(mode string) string {
	if mode == "" {
		return anthropicCacheTTLInherit
	}
	return mode
}

func validateAnthropicCacheTTLMode(mode string) error {
	switch normalizeAnthropicCacheTTLMode(mode) {
	case anthropicCacheTTLInherit, anthropicCacheTTLOff, cacheTTLTarget1h, cacheTTLTarget5m:
		return nil
	default:
		return infraerrors.BadRequest("INVALID_ANTHROPIC_CACHE_TTL_MODE", "anthropic_cache_ttl_mode must be inherit, off, 1h or 5m")
	}
}

// The selected upstream account determines scope. An Anthropic group, route or
// wire protocol does not make a request to another provider eligible.
func anthropicCacheTTLModeForAccount(key *APIKey, account *Account) string {
	if key != nil && account != nil && account.Platform == PlatformAnthropic {
		switch key.AnthropicCacheTTLMode {
		case anthropicCacheTTLOff, cacheTTLTarget1h, cacheTTLTarget5m:
			return key.AnthropicCacheTTLMode
		}
	}
	return anthropicCacheTTLInherit
}

func anthropicRequestCacheTTLMode(c *gin.Context, account *Account) string {
	if c == nil {
		return anthropicCacheTTLInherit
	}
	return anthropicCacheTTLModeForAccount(getAPIKeyFromContext(c), account)
}

// Older Bedrock models cannot receive a TTL, so their reported writes also
// retain their native split. Off still suppresses any inherited override.
func explicitAnthropicCacheTTLTarget(mode string, account *Account, model string) (string, bool) {
	if mode != cacheTTLTarget1h && mode != cacheTTLTarget5m {
		return "", false
	}
	if account.IsBedrock() && !isBedrockClaude45OrNewer(model) {
		return "", false
	}
	return mode, true
}

func applyAnthropicKeyCacheTTL(body []byte, mode string, account *Account, model string) []byte {
	if target, ok := explicitAnthropicCacheTTLTarget(mode, account, model); ok {
		return forceEphemeralCacheControlTTL(body, target)
	}
	return body
}

// Only the body of the accepted attempt can authorize an explicit billing override.
// A matching preexisting TTL counts; markers removed by request cleanup do not.
func anthropicKeyCacheTTLForWireBody(body []byte, mode string, account *Account, model string) string {
	target, ok := explicitAnthropicCacheTTLTarget(mode, account, model)
	if !ok {
		return ""
	}
	matches := func(path string) bool {
		cc := gjson.GetBytes(body, path)
		return cc.Get("type").String() == "ephemeral" && cc.Get("ttl").String() == target
	}
	if matches("cache_control") {
		return target
	}
	_, messages, tools, system := collectCacheControlPaths(body)
	for _, paths := range [][]string{messages, tools, system} {
		for _, path := range paths {
			if matches(path) {
				return target
			}
		}
	}
	return ""
}

type anthropicWireCacheTTLContextKey struct{}

func withAnthropicWireCacheTTL(ctx context.Context, target string) context.Context {
	if target == "" {
		return ctx
	}
	return context.WithValue(ctx, anthropicWireCacheTTLContextKey{}, target)
}

func anthropicWireCacheTTLFromContext(ctx context.Context) string {
	target, _ := ctx.Value(anthropicWireCacheTTLContextKey{}).(string)
	return target
}

// The explicit flag distinguishes the accepted Key mode from legacy handling.
func (s *GatewayService) resolveAnthropicKeyCacheTTLUsageTarget(ctx context.Context, mode string, account *Account, appliedTarget string) (target string, explicit bool) {
	if mode == anthropicCacheTTLInherit {
		target, _ = s.resolveCacheTTLUsageOverrideTarget(ctx, account)
		return target, false
	}
	if (mode == cacheTTLTarget1h || mode == cacheTTLTarget5m) && appliedTarget == mode {
		return appliedTarget, true
	}
	return "", false
}

func rewriteExplicitAnthropicSSECacheCreation(event map[string]any, target string, cumulative ClaudeUsage) bool {
	var usage map[string]any
	switch event["type"] {
	case "message_start":
		message, _ := event["message"].(map[string]any)
		usage, _ = message["usage"].(map[string]any)
	case "message_delta":
		usage, _ = event["usage"].(map[string]any)
	}
	cc, _ := usage["cache_creation"].(map[string]any)
	_, hasAggregate := parseSSEUsageInt(usage["cache_creation_input_tokens"])
	_, has5m := parseSSEUsageInt(cc["ephemeral_5m_input_tokens"])
	_, has1h := parseSSEUsageInt(cc["ephemeral_1h_input_tokens"])
	if !hasAggregate && !has5m && !has1h {
		return false
	}

	// SSE usage fields are cumulative and may be sparse by bucket. Rewrite a
	// copy of the complete raw counters while the next delta can still merge
	// into the untouched upstream buckets.
	applyCacheTTLOverride(&cumulative, target)
	if cumulative.CacheCreation5mTokens+cumulative.CacheCreation1hTokens <= 0 && cc == nil {
		return false
	}
	if cc == nil {
		cc = map[string]any{}
		usage["cache_creation"] = cc
	}
	v5m, has5m := parseSSEUsageInt(cc["ephemeral_5m_input_tokens"])
	v1h, has1h := parseSSEUsageInt(cc["ephemeral_1h_input_tokens"])
	if has5m && has1h && v5m == cumulative.CacheCreation5mTokens && v1h == cumulative.CacheCreation1hTokens {
		return false
	}
	cc["ephemeral_5m_input_tokens"] = cumulative.CacheCreation5mTokens
	cc["ephemeral_1h_input_tokens"] = cumulative.CacheCreation1hTokens
	return true
}

func rewriteExplicitAnthropicSSECacheCreationLine(data, target string, cumulative *ClaudeUsage) (string, bool) {
	if target != cacheTTLTarget1h && target != cacheTTLTarget5m {
		return data, false
	}
	eventType := gjson.Get(data, "type").String()
	if eventType != "message_start" && eventType != "message_delta" {
		return data, false
	}
	var event map[string]any
	if json.Unmarshal([]byte(data), &event) != nil || !rewriteExplicitAnthropicSSECacheCreation(event, target, *cumulative) {
		return data, false
	}
	out, err := json.Marshal(event)
	return string(out), err == nil
}

// Update the wire representation and leave the aggregate/cache-read untouched.
func rewriteAnthropicCacheCreationBody(body []byte, usage *ClaudeUsage, target string, explicit bool) []byte {
	changed := applyCacheTTLOverride(usage, target)
	if !changed || (!explicit && !gjson.GetBytes(body, "usage.cache_creation").IsObject()) {
		return body
	}
	if next, err := sjson.SetBytes(body, "usage.cache_creation.ephemeral_5m_input_tokens", usage.CacheCreation5mTokens); err == nil {
		body = next
	}
	if next, err := sjson.SetBytes(body, "usage.cache_creation.ephemeral_1h_input_tokens", usage.CacheCreation1hTokens); err == nil {
		body = next
	}
	return body
}
