package service

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const openAIResponsesCacheUnsupportedReason GatewayFailureReason = "openai_responses_cache_unsupported"

type openAICachePrewarmKey struct{}

func openAICachePrewarm(ctx context.Context) bool {
	return ctx != nil && ctx.Value(openAICachePrewarmKey{}) == true
}

// Only the mapped model and native protocol determine whether the ordinary
// Responses normalizer may keep these fields. Legacy {enabled:true} and other
// vendors' cache options retain the previous compatibility behavior.
func (s *OpenAIGatewayService) checkResponsesCacheOptions(c *gin.Context, account *Account, opts gjson.Result, model string) (keep, warm bool, err error) {
	prewarm := opts.Get("prewarm")
	if !account.IsOpenAI() {
		if prewarm.Type == gjson.True {
			return false, false, s.rejectOpenAIRequestCompatibility(c, openAIResponsesCacheUnsupportedReason,
				"Cache prewarm requires a compatible Responses account")
		}
		return false, false, nil
	}
	if prewarm.Exists() && prewarm.Type != gjson.True && prewarm.Type != gjson.False {
		err = errors.New("prompt_cache_options.prewarm must be a boolean")
		writeOpenAIResponsesFallbackError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return false, false, err
	}
	if !prewarm.Exists() && !hasNativeCacheSettings(opts) {
		return false, false, nil
	}
	keep = isOpenAIGPT56Model(model) || isOpenAIGPT6Model(model)
	warm = prewarm.Type == gjson.True
	if warm && !keep && !account.IsOpenAIPassthroughEnabled() {
		return false, false, s.rejectOpenAIRequestCompatibility(c, openAIResponsesCacheUnsupportedReason,
			"Cache prewarm requires a compatible Responses model")
	}
	return keep, warm, nil
}

func hasNativeCacheSettings(opts gjson.Result) bool {
	return opts.Get("mode").Exists() || opts.Get("ttl").Exists() || opts.Get("comparison_response_id").Exists()
}

// A timed-out or interrupted cache write may already have been billed. An
// account rejected before dispatch, on the other hand, can still be skipped.
func stopAmbiguousCachePrewarmRetry(c *gin.Context, err error) {
	var failure *UpstreamFailoverError
	if !errors.As(err, &failure) || failure.Stage == GatewayFailureStageRequestCompatibility || failure.IsCredentialFailure() {
		return
	}
	switch failure.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed,
		http.StatusRequestEntityTooLarge, http.StatusTooManyRequests:
		return
	case http.StatusBadRequest:
		if isOpenAICompatibleModelNotFound400(failure.ResponseBody) {
			return
		}
	}
	stopOpenAIUnknownUpstreamSubmission(c, failure)
}

// additional_tools can itself have role developer. Only the leading message
// supplies the base instructions, never a later item in conversation history.
func hasCodexDeveloperPrefix(input any) bool {
	items, _ := input.([]any)
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		switch item["type"] {
		case openAIAdditionalToolsItemType:
			continue
		case nil, "", "message":
		default:
			return false
		}
		// A marked system message stays in input as developer during OAuth conversion.
		markedSystem := item["role"] == "system" && hasOpenAISystemCacheBreakpoint(item)
		if item["role"] != "developer" && !markedSystem {
			return false
		}
		text, ok := extractLosslessTextFromContent(item["content"])
		return ok && strings.TrimSpace(text) != ""
	}
	return false
}

func hasOpenAISystemCacheBreakpoint(item map[string]any) bool {
	if item["prompt_cache_breakpoint"] != nil {
		return true
	}
	parts, _ := item["content"].([]any)
	for _, v := range parts {
		if part, ok := v.(map[string]any); ok && part["prompt_cache_breakpoint"] != nil {
			return true
		}
	}
	return false
}
