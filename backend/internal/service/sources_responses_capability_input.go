package service

import (
	"bytes"
	"strings"

	"github.com/tidwall/gjson"
)

type responsesCapability uint8

const (
	capVideoRead responsesCapability = 1 << iota
	capVideoReference
	capAudioInput
	capClock
	capCacheOptions
	capCacheBreakpoint
	allResponsesCapabilities = capVideoRead | capVideoReference | capAudioInput | capClock | capCacheOptions | capCacheBreakpoint
)

// Search only for a fast negative. A snippet of JSON in a prompt or a
// function schema must never cause account exclusion.
func declaredResponsesCapabilities(body []byte) responsesCapability {
	if !bytes.Contains(body, []byte(`"video_read"`)) && !bytes.Contains(body, []byte(`"input_video_reference"`)) &&
		!bytes.Contains(body, []byte(`"clock"`)) && !bytes.Contains(body, []byte(`"input_audio"`)) &&
		!bytes.Contains(body, []byte(`"prompt_cache_options"`)) && !bytes.Contains(body, []byte(`"prompt_cache_breakpoint"`)) &&
		!JSONMayEscapePlainASCII(body) {
		return 0
	}
	req := parseRawJSONView(body)
	var caps responsesCapability
	req.ForEach(func(k, v gjson.Result) bool {
		switch k.Str {
		case "prompt_cache_options":
			if v.IsObject() && (hasNativeCacheSettings(v) || v.Get("prewarm").Type == gjson.True) {
				caps |= capCacheOptions
			}
		case "prompt_cache_breakpoint":
			if explicitResponsesBreakpoint(v) {
				caps |= capCacheBreakpoint
			}
		case "tools", openAIAdditionalToolsItemType:
			caps |= responsesToolCapabilities(v, 0)
		case "tool_choice":
			caps |= responsesToolCapability(v)
		case "input":
			if !v.IsArray() {
				break
			}
			v.ForEach(func(_, item gjson.Result) bool {
				if !item.IsObject() {
					return true
				}
				caps |= responsesPartCapabilities(item)
				switch item.Get("type").Str {
				case openAIAdditionalToolsItemType:
					caps |= responsesToolCapabilities(item.Get("tools"), 0)
				case "", "message":
					if content := item.Get("content"); content.IsArray() {
						content.ForEach(func(_, part gjson.Result) bool {
							caps |= responsesPartCapabilities(part)
							return true
						})
					}
				}
				return true
			})
		}
		return true
	})
	return caps
}

func explicitResponsesBreakpoint(v gjson.Result) bool {
	return v.IsObject() && (v.Get("mode").Str == "explicit" || v.Get("ttl").Exists())
}

func responsesPartCapabilities(part gjson.Result) responsesCapability {
	if !part.IsObject() {
		return 0
	}
	var caps responsesCapability
	if explicitResponsesBreakpoint(part.Get("prompt_cache_breakpoint")) {
		caps |= capCacheBreakpoint
	}
	switch part.Get("type").Str {
	case "input_audio":
		caps |= capAudioInput
	case "input_video_reference":
		caps |= capVideoReference
	}
	return caps
}

func responsesToolCapability(tool gjson.Result) responsesCapability {
	if !tool.IsObject() {
		return 0
	}
	switch tool.Get("type").Str {
	case "video_read":
		return capVideoRead
	case "clock":
		return capClock
	}
	return 0
}

func responsesToolCapabilities(tools gjson.Result, depth int) responsesCapability {
	if !tools.IsArray() || depth > 6 {
		return 0
	}
	var caps responsesCapability
	tools.ForEach(func(_, tool gjson.Result) bool {
		caps |= responsesToolCapability(tool)
		if tool.Get("type").Str == "namespace" {
			caps |= responsesToolCapabilities(tool.Get("tools"), depth+1)
			caps |= responsesToolCapabilities(tool.Get("children"), depth+1)
		}
		return true
	})
	return caps
}

// Only an unbound first turn can be restarted with another upstream identity.
// Check this against both the original and outbound payloads: normalization
// can drop previous_response_id, orphan tool outputs or other state.
func responsesCapabilityStateless(body []byte) bool {
	req := parseRawJSONView(body)
	if !gjson.ValidBytes(body) || !req.IsObject() || hasDuplicateJSONObjectKeys(req) {
		return false
	}
	safe, hasInput := true, false
	req.ForEach(func(key, value gjson.Result) bool {
		switch key.Str {
		case "input":
			hasInput = value.Type == gjson.String || statelessResponsesItems(value, statelessResponsesInput)
		case "tools", openAIAdditionalToolsItemType:
			safe = statelessResponsesTools(value, 0)
		case "tool_choice":
			safe = value.Type == gjson.String || statelessResponsesTool(value, 0)
		case "reasoning":
			safe = responsesUnboundObject(value) && !value.Get("experimental").Exists() &&
				!strings.EqualFold(strings.TrimSpace(value.Get("effort").Str), "disabled")
		case "reasoning_effort":
			safe = !strings.EqualFold(strings.TrimSpace(value.Str), "disabled")
		case "background":
			safe = value.Type == gjson.False
		case "prompt_cache_options":
			prewarm := value.Get("prewarm")
			safe = responsesUnboundObject(value) && !value.Get("comparison_response_id").Exists() &&
				(!prewarm.Exists() || prewarm.Type == gjson.False)
		case "metadata", "client_metadata":
			safe = responsesUnboundObject(value)
		case "type":
			safe = value.Str == "response.create"
		case "model", "instructions", "store", "stream", "stream_options", "service_tier",
			"temperature", "top_p", "top_logprobs", "max_output_tokens", "max_tokens", "max_completion_tokens", "max_tool_calls",
			"parallel_tool_calls", "include", "text", "truncation", "user", "safety_identifier", "response_format",
			"prompt_cache_key", "prompt_cache_retention", "prompt_cache_breakpoint":
		default:
			// Includes conversation/response IDs, saved prompts, project
			// resources, session state and unknown protocol extensions.
			safe = false
		}
		return safe
	})
	return safe && hasInput
}

func responsesUnboundObject(obj gjson.Result) bool {
	if !obj.IsObject() || hasDuplicateJSONObjectKeys(obj) {
		return false
	}
	safe := true
	obj.ForEach(func(key, _ gjson.Result) bool {
		switch key.Str {
		case "id", "file", "file_id", "file_ids", "project_id", "container", "container_id", "vector_store_ids", "task_id",
			"previous_response_id", "response_id", "conversation", "conversation_id", "call_id", "tool_call_id",
			"turn_state", "x-codex-turn-state", "encrypted_content", "tool_calls", "status", "output":
			safe = false
		}
		return safe
	})
	return safe
}

func statelessResponsesItems(items gjson.Result, accept func(gjson.Result) bool) bool {
	if !items.IsArray() {
		return false
	}
	safe := false
	items.ForEach(func(_, item gjson.Result) bool {
		safe = responsesUnboundObject(item) && accept(item)
		return safe
	})
	return safe
}

func statelessResponsesInput(item gjson.Result) bool {
	switch item.Get("type").Str {
	case openAIAdditionalToolsItemType:
		return statelessResponsesTools(item.Get("tools"), 0)
	case "", "message":
		if typ := item.Get("type"); typ.Exists() && typ.Type != gjson.String {
			return false
		}
		switch item.Get("role").Str {
		case "user", "developer", "system":
			content := item.Get("content")
			return content.Type == gjson.String || statelessResponsesItems(content, statelessResponsesPart)
		}
	}
	return false
}

func statelessResponsesPart(part gjson.Result) bool {
	switch part.Get("type").Str {
	case "input_text":
		return part.Get("text").Type == gjson.String
	case "input_video_reference":
		return part.Get("execution").Str == "client" && strings.TrimSpace(part.Get("video_id").Str) != ""
	case "input_audio":
		header, data, ok := strings.Cut(part.Get("audio_url").Str, ",")
		return ok && data != "" && strings.HasPrefix(header, "data:audio/") && strings.HasSuffix(header, ";base64")
	case "input_image":
		return strings.HasPrefix(part.Get("image_url").Str, "data:image/")
	}
	return false
}

func statelessResponsesTools(tools gjson.Result, depth int) bool {
	if depth > 6 || !tools.IsArray() {
		return false
	}
	safe := true
	tools.ForEach(func(_, tool gjson.Result) bool {
		safe = statelessResponsesTool(tool, depth)
		return safe
	})
	return safe
}

func statelessResponsesTool(tool gjson.Result, depth int) bool {
	if !responsesUnboundObject(tool) {
		return false
	}
	switch tool.Get("type").Str {
	case "clock", "function", "custom":
		return true
	case "video_read":
		return !tool.Get("execution").Exists() || tool.Get("execution").Str == "client"
	case "namespace":
		for _, field := range []string{"tools", "children"} {
			if nested := tool.Get(field); nested.Exists() && !statelessResponsesTools(nested, depth+1) {
				return false
			}
		}
		return true
	}
	return false
}
