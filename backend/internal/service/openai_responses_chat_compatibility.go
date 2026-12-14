package service

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const OpenAIResponsesChatIncompatibleReason GatewayFailureReason = "openai_responses_chat_incompatible"
const openAIAnthropicMediaIncompatibleReason GatewayFailureReason = "openai_anthropic_media_incompatible"

// Let the existing account selector retry a capability mismatch before any
// upstream request or client response is sent.
func (s *OpenAIGatewayService) rejectOpenAIRequestCompatibility(c *gin.Context, reason GatewayFailureReason, message string) error {
	if s.accountRepo != nil {
		return &UpstreamFailoverError{
			StatusCode:        http.StatusBadRequest,
			Stage:             GatewayFailureStageRequestCompatibility,
			Scope:             GatewayFailureScopeRequest,
			Reason:            reason,
			NextAccountAction: NextAccountRetry,
			ClientStatusCode:  http.StatusBadRequest,
			ClientMessage:     message,
		}
	}
	writeOpenAIResponsesFallbackError(c, http.StatusBadRequest, "invalid_request_error", message)
	return errors.New(message)
}

// checkOpenAIAnthropicMediaCompatibility runs before either OpenAI request
// shape is converted to Anthropic. Those converters do not carry OpenAI
// audio, video or the native clock and video tool history.
func (s *OpenAIGatewayService) checkOpenAIAnthropicMediaCompatibility(c *gin.Context, body []byte) error {
	req := parseRawJSONView(body)
	feature := openAINativeMediaTool(req)
	if feature == "" {
		feature = openAIMediaScan{audioInputs: true}.inValue(req.Get("input"), false)
	}
	if feature == "" {
		feature = openAIMediaScan{audioInputs: true}.inValue(req.Get("messages"), false)
	}
	if feature == "" {
		return nil
	}
	return s.rejectOpenAIRequestCompatibility(c, openAIAnthropicMediaIncompatibleReason,
		fmt.Sprintf("%s requires a compatible Responses account", feature))
}

func (s *OpenAIGatewayService) checkOpenAIResponsesChatCompatibility(
	c *gin.Context, account *Account, body []byte, tools []apicompat.ResponsesTool, upstreamModel string,
) error {
	if feature := openAIResponsesChatIncompatibleFeature(body, upstreamModel, account.IsOpenAI()); feature != "" {
		return s.rejectOpenAIResponsesChatFeature(c, feature)
	}
	if openai.RequiresResponsesForToolCalls(upstreamModel) && len(tools) > 0 {
		return s.rejectOpenAIRequestCompatibility(c, OpenAIResponsesToolsUnsupportedReason,
			fmt.Sprintf("%s requires Responses for tool calls; this account only supports Chat Completions", normalizeKnownOpenAICodexModel(upstreamModel)))
	}
	return nil
}

func (s *OpenAIGatewayService) rejectOpenAIResponsesChatFeature(c *gin.Context, feature string) error {
	return s.rejectOpenAIRequestCompatibility(c, OpenAIResponsesChatIncompatibleReason,
		fmt.Sprintf("%s requires a compatible Responses account; this account only supports Chat Completions", feature))
}

func openAIChatUpstreamRejectsAudio(account *Account, upstreamModel string) bool {
	if isOpenAIStandardAudioEndpoint(account) && openai.GPT63ModelID(upstreamModel) != "" {
		// Astra audio is provided by the official Responses endpoint.
		return true
	}
	return openAIModelMetadataRejectsAudio(account, upstreamModel)
}

func openAIModelMetadataRejectsAudio(account *Account, upstreamModel string) bool {
	metadata, ok := account.GetUpstreamModelMetadata(upstreamModel)
	return ok && len(metadata.InputModalities) > 0 && !stringSliceContains(metadata.InputModalities, "audio")
}

func convertedChatRequestHasAudio(messages []apicompat.ChatMessage) bool {
	for _, msg := range messages {
		content := parseRawJSONView(msg.Content)
		if !content.IsArray() {
			continue
		}
		var found bool
		content.ForEach(func(_, part gjson.Result) bool {
			found = part.Get("type").Str == "input_audio"
			return !found
		})
		if found {
			return true
		}
	}
	return false
}

// Inspect the original wire fields, before the typed bridge can discard them.
// Only examine protocol fields: arbitrary JSON embedded in text or function
// arguments does not describe the request's required capabilities.
func openAIResponsesChatIncompatibleFeature(body []byte, upstreamModel string, openAIAccount bool) string {
	req := parseRawJSONView(body)
	if options := req.Get("prompt_cache_options"); options.Get("prewarm").Type == gjson.True ||
		openAIAccount && hasNativeCacheSettings(options) {
		return "prompt_cache_options"
	}
	if feature := openAINativeMediaTool(req); feature != "" {
		return feature
	}
	if openAIAccount && openAIResponsesPersistentReasoningRequiresNative(req, upstreamModel) {
		return "persistent reasoning"
	}
	input := req.Get("input")
	if !input.IsArray() {
		return ""
	}
	var feature string
	input.ForEach(func(_, item gjson.Result) bool {
		if openAIAccount && item.Get("type").Str == responsesConfigurationUpdate && openAIResponsesPersistentReasoningRequiresNative(item, upstreamModel) {
			feature = "persistent reasoning"
		} else {
			feature = openAIMediaScan{cacheBreakpoints: openAIAccount}.inValue(item, false)
		}
		return feature == ""
	})
	return feature
}

func openAIResponsesPersistentReasoningRequiresNative(value gjson.Result, upstreamModel string) bool {
	return value.Get("reasoning.experimental.persistent").Type != gjson.Null ||
		isGPT63PersistentEffort(upstreamModel, value.Get("reasoning.effort").String())
}

func openAINativeMediaTool(req gjson.Result) string {
	if typ := req.Get("tool_choice.type").Str; typ == "video_read" || typ == "clock" {
		return typ
	}
	return openAINativeMediaToolDeclaration(req.Get("tools"))
}

func openAINativeMediaToolDeclaration(tools gjson.Result) string {
	return mediaToolInNamespace(tools, 0)
}

func mediaToolInNamespace(tools gjson.Result, depth int) string {
	if !tools.IsArray() {
		return ""
	}
	var feature string
	tools.ForEach(func(_, tool gjson.Result) bool {
		typ := tool.Get("type").String()
		switch typ {
		case "video_read", "clock":
			feature = typ
		case "namespace":
			if depth >= 6 {
				return true
			}
			feature = mediaToolInNamespace(tool.Get("tools"), depth+1)
			if feature == "" {
				feature = mediaToolInNamespace(tool.Get("children"), depth+1)
			}
		}
		return feature == ""
	})
	return feature
}

type openAIMediaScan struct {
	audioInputs      bool
	cacheBreakpoints bool
}

func (scan openAIMediaScan) inValue(part gjson.Result, toolData bool) string {
	return scan.inProtocolValue(part, toolData, 0)
}

func (scan openAIMediaScan) inProtocolValue(part gjson.Result, toolData bool, depth int) string {
	// Covers the request item, its content/output array and a structured
	// output's nested content array. Arbitrary tool JSON is opaque to this scan.
	if depth > 6 {
		return ""
	}
	if part.IsObject() {
		if scan.cacheBreakpoints && part.Get("prompt_cache_breakpoint").Type != gjson.Null {
			return "prompt_cache_breakpoint"
		}
		typ := strings.TrimSpace(part.Get("type").Str)
		if isCodexCompleteReplayItemType(typ) {
			return typ
		}
		switch typ {
		case "additional_tools", "tool_search_output":
			if feature := openAINativeMediaToolDeclaration(part.Get("tools")); feature != "" {
				return feature
			}
		case "input_video", "input_video_reference", "video_url":
			return "video input"
		case "input_audio":
			if scan.audioInputs || toolData {
				return "input_audio"
			}
		case "output_audio", "audio_url":
			return "audio content"
		case "input_file", "file":
			if feature := openAIFileMediaFeature(part); feature != "" {
				return feature
			}
		}
		if !toolData {
			role := part.Get("role").Str
			if role == "assistant" && part.Get("audio").IsObject() {
				return "audio history"
			}
			content := part.Get("content")
			toolContent := role == "tool" || role == "function" || strings.HasSuffix(typ, "_call_output") || isCodexToolCallOutputItemType(typ)
			if feature := scan.inProtocolValue(content, toolContent, depth+1); feature != "" {
				return feature
			}
			if toolContent {
				return scan.inProtocolValue(part.Get("output"), true, depth+1)
			}
			return ""
		}
		return scan.inProtocolValue(part.Get("content"), true, depth+1)
	} else if !part.IsArray() {
		return ""
	}

	var feature string
	part.ForEach(func(_, child gjson.Result) bool {
		feature = scan.inProtocolValue(child, toolData, depth+1)
		return feature == ""
	})
	return feature
}

func openAIFileMediaFeature(part gjson.Result) string {
	if file := part.Get("file"); file.IsObject() {
		part = file
	}
	data := part.Get("file_data").Str
	mediaType := part.Get("mime_type").Str
	if mediaType == "" {
		mediaType = part.Get("content_type").Str
	}
	if strings.HasPrefix(data, "data:audio/") || strings.HasPrefix(mediaType, "audio/") {
		return "audio file input"
	}
	if strings.HasPrefix(data, "data:video/") || strings.HasPrefix(mediaType, "video/") {
		return "video file input"
	}
	return ""
}
