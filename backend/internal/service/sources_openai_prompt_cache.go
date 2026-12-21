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

// Inserting a developer message shifts native audio/video input indexes used
// for replay and capability errors. Keep the default in instructions for those
// inputs, empty prefixes and HTTP requests losing their continuation upstream.
func codexNeedsTopLevelDefault(input any, dropsContinuation bool) bool {
	items, _ := input.([]any)
	for pos, raw := range items {
		item, _ := raw.(map[string]any)
		switch item["type"] {
		case openAIAdditionalToolsItemType, responsesConfigurationUpdate:
			continue
		case nil, "", "message":
		default:
			return false
		}
		switch item["role"] {
		case "developer", "system":
			text, ok := extractLosslessTextFromContent(item["content"])
			return ok && strings.TrimSpace(text) == ""
		case "user":
			// Later media references also carry indexes relative to the original input.
			for _, message := range items[pos:] {
				entry, _ := message.(map[string]any)
				parts, _ := entry["content"].([]any)
				for _, rawPart := range parts {
					part, _ := rawPart.(map[string]any)
					switch part["type"] {
					case "input_audio", "input_video_reference":
						return true
					}
				}
			}
		}
		return dropsContinuation
	}
	return dropsContinuation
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

// Never silently prewarm or charge a different prefix. Legacy markers without
// an explicit mode, a TTL or request-level options still follow upstream.
func hasProtectedCacheBoundaries(body []byte) bool {
	return parseRawJSONView(body).Get("prompt_cache_options").IsObject() ||
		declaredResponsesCapabilities(body)&capCacheBreakpoint != 0
}

func explicitBreakpointMap(value any) bool {
	marker, _ := value.(map[string]any)
	_, ttl := marker["ttl"]
	return marker["mode"] == "explicit" || ttl
}
