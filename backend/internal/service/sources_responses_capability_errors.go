package service

import (
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

var (
	responsesToolTypeParam = regexp.MustCompile(`^tools\[(\d{1,9})\]\.type$`)
	responsesInputParam    = regexp.MustCompile(`^input\[(\d{1,9})\](?:\.content\[(\d{1,9})\])?$`)
)

// rejectedResponsesCapability returns one bit, never the entire request mask.
// A capability code by itself (including Codex's generic content rejection)
// cannot tell us which of several inputs or tools was rejected.
func rejectedResponsesCapability(status int, payload []byte, declared responsesCapability, wire []byte) responsesCapability {
	if status != http.StatusBadRequest || declared == 0 || !gjson.ValidBytes(payload) || !utf8.Valid(payload) {
		return 0
	}
	root := parseRawJSONView(payload)
	diagnostic := root.Get("error")
	if !responsesCapabilityEnvelope(root, diagnostic) {
		return 0
	}
	kind := diagnostic.Get("type").Str
	code := diagnostic.Get("code").Str
	if kind != "" && kind != "invalid_request_error" && kind != "invalid_parameter" {
		return 0
	}
	message := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(diagnostic.Get("message").Str)), ".")
	param := diagnostic.Get("param").Str
	capability := responsesCapabilityDiagnostic(message, param, wire)
	if capability&declared == 0 {
		return 0
	}
	switch code {
	case "":
		if kind == "" {
			return 0
		}
	case "invalid_request_error", "invalid_parameter", "unsupported_parameter", "unknown_parameter",
		"codex_unsupported_capability", "subscription_sharing_unsupported_capability":
	case "unsupported_tool_type":
		if capability != capVideoRead && capability != capClock {
			return 0
		}
	case "unsupported_input_type":
		if capability != capAudioInput && capability != capVideoReference {
			return 0
		}
	default:
		return 0
	}
	return capability
}

// Only accept a validation error. Mixed envelopes (response, usage, output,
// policy or other diagnostics) cannot establish a pre-execution rejection.
func responsesCapabilityEnvelope(root, diagnostic gjson.Result) bool {
	if !root.IsObject() || !diagnostic.IsObject() || hasDuplicateJSONObjectKeys(root) || hasDuplicateJSONObjectKeys(diagnostic) {
		return false
	}
	valid := true
	root.ForEach(func(k, v gjson.Result) bool {
		switch k.Str {
		case "error":
		case "type":
			valid = v.Str == "error"
		case "status":
			valid = v.Raw == "400"
		case "request_id":
			valid = v.Type == gjson.String || v.Type == gjson.Null
		default:
			valid = false
		}
		return valid
	})
	if !valid {
		return false
	}
	diagnostic.ForEach(func(k, v gjson.Result) bool {
		switch k.Str {
		case "type", "code", "message", "param", "request_id":
			valid = v.Type == gjson.String || v.Type == gjson.Null
		default:
			valid = false
		}
		return valid
	})
	return valid
}

func responsesCapabilityDiagnostic(message, param string, wire []byte) responsesCapability {
	// Match the whole diagnostic. An example, invalid value or echoed request
	// mentioning one of these names must not poison other requests.
	switch message {
	case "unsupported tool type: video_read", "unsupported tool type: 'video_read'", "video_read is not supported on this model":
		if matchesResponsesToolParam(param, "video_read", wire) {
			return capVideoRead
		}
	case "unsupported tool type: clock", "unsupported tool type: 'clock'", "clock is not supported on this model":
		if matchesResponsesToolParam(param, "clock", wire) {
			return capClock
		}
	case "unsupported input type: input_audio", "unsupported input type: 'input_audio'", "unsupported content type: input_audio", "unsupported content part type: input_audio",
		"input_audio is not supported on this model", "this model does not support audio input", "the selected model does not support audio input":
		if matchesResponsesInputParam(param, "input_audio", wire) {
			return capAudioInput
		}
	case "unsupported input type: input_video_reference", "unsupported input type: 'input_video_reference'", "unsupported content type: input_video_reference",
		"unsupported content part type: input_video_reference", "input_video_reference is not supported on this model":
		if matchesResponsesInputParam(param, "input_video_reference", wire) {
			return capVideoReference
		}
	default:
		field, ok := strings.CutSuffix(message, " is not supported on this model")
		if !ok {
			field, ok = strings.CutPrefix(message, "unsupported parameter: ")
		}
		if !ok {
			field, ok = strings.CutPrefix(message, "unknown parameter: ")
		}
		if !ok {
			return 0
		}
		if len(field) >= 2 && (field[0] == '\'' || field[0] == '"') && field[len(field)-1] == field[0] {
			field = field[1 : len(field)-1]
		}
		if param != "" && param != field {
			return 0
		}
		switch field {
		case "prompt_cache_options":
			return capCacheOptions
		case "prompt_cache_breakpoint":
			return capCacheBreakpoint
		}
		if path, ok := strings.CutSuffix(field, ".prompt_cache_breakpoint"); ok &&
			explicitResponsesBreakpoint(responsesRejectedInputAt(wire, path).Get("prompt_cache_breakpoint")) {
			return capCacheBreakpoint
		}
	}
	return 0
}

// A diagnostic may name an index in the transformed payload. Finding the
// capability elsewhere in the same request does not validate that index.
func matchesResponsesToolParam(param, tool string, wire []byte) bool {
	if param == "" || param == "tools" || param == tool {
		return true
	}
	match := responsesToolTypeParam.FindStringSubmatch(param)
	if match == nil {
		return false
	}
	tools := parseRawJSONView(wire).Get("tools")
	return tools.IsArray() && tools.Get(match[1]).Get("type").Str == tool
}

func matchesResponsesInputParam(param, kind string, wire []byte) bool {
	if param == "" || param == kind || param == "input" {
		return true
	}
	path, ok := strings.CutSuffix(param, ".type")
	return ok && responsesRejectedInputAt(wire, path).Get("type").Str == kind
}

func responsesRejectedInputAt(wire []byte, path string) gjson.Result {
	match := responsesInputParam.FindStringSubmatch(path)
	if match == nil {
		return gjson.Result{}
	}
	input := parseRawJSONView(wire).Get("input")
	if !input.IsArray() {
		return gjson.Result{}
	}
	item := input.Get(match[1])
	if match[2] == "" {
		return item
	}
	content := item.Get("content")
	if !content.IsArray() {
		return gjson.Result{}
	}
	return content.Get(match[2])
}
