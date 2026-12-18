package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestResponsesToAnthropicCacheBreakpointsPreserveSystemText(t *testing.T) {
	req := &ResponsesRequest{
		Model:        "claude-sonnet-4-20250514",
		Instructions: "  top-level instructions  ",
		Input: json.RawMessage(`[
			{"role":"system","content":"plain system text"},
			{"role":"developer","content":[
				{"type":"text","text":"opening"},
				{"type":"input_text","text":"first boundary","prompt_cache_breakpoint":{"mode":"explicit","ttl":"12h"}},
				{"type":"input_text","text":" ","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"input_text","text":"","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"thinking","text":"ignored","prompt_cache_breakpoint":{"mode":"explicit"}}
			]},
			{"role":"system","content":[
				{"type":"input_text","text":"second boundary","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"text","text":"tail","prompt_cache_breakpoint":{"mode":"auto"}}
			]},
			{"role":"user","content":"question"}
		]`),
	}

	defaultRequest, err := ResponsesToAnthropicRequest(req)
	require.NoError(t, err)
	var defaultSystem string
	require.NoError(t, json.Unmarshal(defaultRequest.System, &defaultSystem))
	require.Equal(t, "top-level instructions\n\nplain system text\n\nopening\n\nfirst boundary\n\n \n\nsecond boundary\n\ntail", defaultSystem)

	converted, err := (&ClaudeCacheBreakpoints{TTL: "5m"}).ToAnthropic(req)
	require.NoError(t, err)
	var blocks []AnthropicContentBlock
	require.NoError(t, json.Unmarshal(converted.System, &blocks))
	control := &AnthropicCacheControl{Type: "ephemeral", TTL: "5m"}
	require.Equal(t, []AnthropicContentBlock{
		{Type: "text", Text: "top-level instructions\n\nplain system text\n\nopening\n\nfirst boundary", CacheControl: control},
		{Type: "text", Text: "\n\n \n\nsecond boundary", CacheControl: control},
		{Type: "text", Text: "\n\ntail"},
	}, blocks)
	require.Equal(t, defaultRequest.Messages, converted.Messages)
}

func TestResponsesToAnthropicCacheBreakpointsMarkSupportedUserParts(t *testing.T) {
	req := &ResponsesRequest{
		Model:              "claude-sonnet-4-20250514",
		PromptCacheOptions: json.RawMessage(`{"mode":"explicit","ttl":"30m"}`),
		Input: json.RawMessage(`[
			{"role":"user","content":[
				{"type":"text","text":"prefix","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"input_image","image_url":"data:image/png;base64,YQ==","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"input_file","file_data":"data:application/pdf;base64,JVBERi0=","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"input_text","text":"  ","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"input_file","file_data":"data:application/pdf;base64,","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"input_file","file_id":"file_example","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"input_image","image_url":"data:image/unsupported;base64,YQ==","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"input_image","image_url":"invalid image","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"thinking","text":"ignored","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"input_text","text":"ordinary text","prompt_cache_breakpoint":"explicit"}
			]},
			{"type":"unknown","content":[{"type":"input_text","text":"fallback text","prompt_cache_breakpoint":{"mode":"explicit"}}]}
		]`),
	}
	converted, err := (&ClaudeCacheBreakpoints{TTL: "5m"}).ToAnthropic(req)
	require.NoError(t, err)
	require.Nil(t, converted.CacheControl)
	require.Len(t, converted.Messages, 1)
	blocks := parseContentBlocks(converted.Messages[0].Content)
	require.Len(t, blocks, 8)
	require.Equal(t, "prefix", blocks[0].Text)
	require.Equal(t, "image", blocks[1].Type)
	require.Equal(t, "document", blocks[2].Type)
	for i := range 3 {
		require.Equal(t, &AnthropicCacheControl{Type: "ephemeral", TTL: "5m"}, blocks[i].CacheControl)
		blocks[i].CacheControl = nil
	}

	defaultRequest, err := ResponsesToAnthropicRequest(req)
	require.NoError(t, err)
	require.Len(t, defaultRequest.Messages, 1)
	require.Equal(t, parseContentBlocks(defaultRequest.Messages[0].Content), blocks)
}

func TestResponsesToAnthropicCacheBreakpointsKeepThinkingAndToolPairing(t *testing.T) {
	thinking := AnthropicContentBlock{Type: "thinking", Thinking: "plan", Signature: "example-signature"}
	req := &ResponsesRequest{
		Model: "claude-opus-5-5",
		Input: json.RawMessage(`[
			{"role":"user","content":"start"},
			{"type":"reasoning","encrypted_content":"` + encodeAnthropicThinking(thinking) + `","content":[
				{"type":"reasoning_text","text":"plan","prompt_cache_breakpoint":{"mode":"explicit"}}
			]},
			{"role":"assistant","content":[
				{"type":"output_text","text":"checking","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"input_text","text":"ordinary assistant input"},
				{"type":"input_text","text":"marked assistant input","prompt_cache_breakpoint":{"mode":"explicit"}}
			]},
			{"type":"function_call","call_id":"call_example","name":"lookup","arguments":"{}"},
			{"role":"user","content":[{"type":"input_text","text":"continue","prompt_cache_breakpoint":{"mode":"explicit"}}]},
			{"type":"function_call_output","call_id":"call_example","output":[
				{"type":"input_text","text":"result","prompt_cache_breakpoint":{"mode":"explicit"}}
			]}
		]`),
	}
	converted, err := (&ClaudeCacheBreakpoints{TTL: "5m"}).ToAnthropic(req)
	require.NoError(t, err)
	require.Len(t, converted.Messages, 3)
	assistant := parseContentBlocks(converted.Messages[1].Content)
	require.Len(t, assistant, 5)
	require.Equal(t, thinking, assistant[0])
	require.Nil(t, assistant[1].CacheControl)
	require.Equal(t, AnthropicContentBlock{Type: "text", Text: "ordinary assistant input"}, assistant[2])
	control := &AnthropicCacheControl{Type: "ephemeral", TTL: "5m"}
	require.Equal(t, AnthropicContentBlock{Type: "text", Text: "marked assistant input", CacheControl: control}, assistant[3])
	require.Equal(t, "tool_use", assistant[4].Type)
	result := parseContentBlocks(converted.Messages[2].Content)
	require.Len(t, result, 2)
	require.Equal(t, "tool_result", result[0].Type)
	require.Equal(t, assistant[4].ID, result[0].ToolUseID)
	require.Equal(t, control, result[0].CacheControl)
	require.NotContains(t, string(result[0].Content), "cache_control")
	require.Equal(t, "continue", result[1].Text)
	require.Equal(t, control, result[1].CacheControl)

	withoutBreakpoints, err := (&ClaudeCacheBreakpoints{}).ToAnthropic(req)
	require.NoError(t, err)
	assistant[3].CacheControl = nil
	result[0].CacheControl, result[1].CacheControl = nil, nil
	require.Equal(t, assistant, parseContentBlocks(withoutBreakpoints.Messages[1].Content))
	require.Equal(t, result, parseContentBlocks(withoutBreakpoints.Messages[2].Content))

	defaultRequest, err := ResponsesToAnthropicRequest(req)
	require.NoError(t, err)
	require.Equal(t, []AnthropicContentBlock{assistant[0], assistant[1], assistant[4]}, parseContentBlocks(defaultRequest.Messages[1].Content))
	require.Equal(t, result, parseContentBlocks(defaultRequest.Messages[2].Content))
}

func TestResponsesToAnthropicCacheBreakpointsKeepTrailingSystemWhitespace(t *testing.T) {
	req := &ResponsesRequest{
		Input: json.RawMessage(`[
			{"role":"system","content":[{"type":"text","text":"prefix","prompt_cache_breakpoint":{"mode":"explicit"}}]},
			{"role":"system","content":" \t"}
		]`),
	}
	converted, err := (&ClaudeCacheBreakpoints{TTL: "5m"}).ToAnthropic(req)
	require.NoError(t, err)
	var blocks []AnthropicContentBlock
	require.NoError(t, json.Unmarshal(converted.System, &blocks))
	require.Len(t, blocks, 1)
	require.Equal(t, "prefix\n\n \t", blocks[0].Text)
	require.Equal(t, &AnthropicCacheControl{Type: "ephemeral", TTL: "5m"}, blocks[0].CacheControl)
}

func TestChatToClaudeCacheBreakpointsPreserveHistory(t *testing.T) {
	var req ChatCompletionsRequest
	require.NoError(t, json.Unmarshal([]byte(`{
		"model":"claude-sonnet-4-20250514",
		"max_tokens":7,
		"messages":[
			{"role":"user","content":"start"},
			{"role":"assistant","reasoning_content":"prior thought","content":[
				{"type":"thinking","thinking":"plan","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"text","text":"你好","prompt_cache_breakpoint":{"mode":"explicit","ttl":"12h"}},
				{"type":"text","text":" ","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"text","text":"done","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"text","text":" tail"}
			],"tool_calls":[{"id":"call_example","type":"function","function":{"name":"lookup","arguments":"{}"}}]},
			{"role":"user","content":"interleaved"},
			{"role":"tool","tool_call_id":"call_example","content":[
				{"type":"text","text":"row "},
				{"type":"text","text":"end","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"text","text":"","prompt_cache_breakpoint":{"mode":"explicit"}}
			]},
			{"role":"assistant","content":[{"type":"text","text":"middle","prompt_cache_breakpoint":{"mode":"explicit"}}],
			"tool_calls":[{"id":"call_another","type":"function","function":{"name":"lookup","arguments":"{}"}}]},
			{"role":"tool","tool_call_id":"call_another","content":[
				{"type":"text","text":"before","prompt_cache_breakpoint":{"mode":"explicit"}},
				{"type":"text","text":" after"}
			]},
			{"role":"assistant","content":[{"type":"thinking","thinking":"later","prompt_cache_breakpoint":{"mode":"explicit"}}]}
		]
	}`), &req))
	standard, err := ChatCompletionsToResponsesWithMinOutputTokens(&req, 23)
	require.NoError(t, err)
	cache := &ClaudeCacheBreakpoints{TTL: "5m"}
	source, err := json.Marshal(req.Messages)
	require.NoError(t, err)
	withBreakpoints, err := cache.ChatToResponses(&req, 23, gjson.ParseBytes(source))
	require.NoError(t, err)
	require.Equal(t, standard.Input, withBreakpoints.Input)
	require.NotNil(t, withBreakpoints.MaxOutputTokens)
	require.Equal(t, 23, *withBreakpoints.MaxOutputTokens)

	standardClaude, err := ResponsesToAnthropicRequest(standard)
	require.NoError(t, err)
	withoutBreakpoints, err := (&ClaudeCacheBreakpoints{}).ToAnthropic(withBreakpoints)
	require.NoError(t, err)
	require.Equal(t, standardClaude, withoutBreakpoints)
	converted, err := cache.ToAnthropic(withBreakpoints)
	require.NoError(t, err)
	require.Len(t, converted.Messages, 6)
	control := &AnthropicCacheControl{Type: "ephemeral", TTL: "5m"}
	assistant := parseContentBlocks(converted.Messages[1].Content)
	standardAssistant := parseContentBlocks(standardClaude.Messages[1].Content)
	require.Equal(t, []AnthropicContentBlock{
		{Type: "text", Text: "<thinking>prior thought</thinking>\n<thinking>plan</thinking>你好", CacheControl: control},
		{Type: "text", Text: " done", CacheControl: control},
		{Type: "text", Text: " tail"},
		standardAssistant[1],
	}, assistant)
	require.Equal(t, standardAssistant[0].Text, assistant[0].Text+assistant[1].Text+assistant[2].Text)
	toolResult := parseContentBlocks(converted.Messages[2].Content)
	standardResult := parseContentBlocks(standardClaude.Messages[2].Content)
	require.Len(t, toolResult, 2)
	require.Equal(t, assistant[3].ID, toolResult[0].ToolUseID)
	require.Equal(t, control, toolResult[0].CacheControl)
	require.Equal(t, `"row end"`, string(toolResult[0].Content))
	toolResult[0].CacheControl = nil
	require.Equal(t, standardResult, toolResult)
	require.Equal(t, standardClaude.Messages[4], converted.Messages[4])
	require.Equal(t, standardClaude.Messages[5], converted.Messages[5])
}

func TestResponsesToAnthropicCacheBreakpointsRequireEndOfToolOutput(t *testing.T) {
	const marked = `"prompt_cache_breakpoint":{"mode":"explicit"}`
	for _, tt := range []struct {
		name, output string
		wantMarker   bool
	}{
		{"marked text at end", `[{"type":"input_text","text":"start"},{"type":"input_text","text":"end",` + marked + `}]`, true},
		{"marked image at end", `[{"type":"input_image","image_url":"data:image/png;base64,YQ==",` + marked + `}]`, true},
		{"text after marker", `[{"type":"input_text","text":"start",` + marked + `},{"type":"input_text","text":"end"}]`, false},
		{"blank marker", `[{"type":"input_text","text":"start"},{"type":"input_text","text":"  ",` + marked + `}]`, false},
		{"file after marker", `[{"type":"input_text","text":"start",` + marked + `},{"type":"input_file","file_id":"file_example"}]`, false},
		{"image reference after marker", `[{"type":"input_text","text":"start",` + marked + `},{"type":"input_image","file_id":"file_example"}]`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := &ResponsesRequest{Input: json.RawMessage(`[
				{"type":"function_call","call_id":"call_example","name":"lookup","arguments":"{}"},
				{"type":"function_call_output","call_id":"call_example","output":` + tt.output + `}
			]`)}
			standard, err := ResponsesToAnthropicRequest(req)
			require.NoError(t, err)
			converted, err := (&ClaudeCacheBreakpoints{TTL: "5m"}).ToAnthropic(req)
			require.NoError(t, err)
			require.Len(t, converted.Messages, 2)
			blocks := parseContentBlocks(converted.Messages[1].Content)
			require.Len(t, blocks, 1)
			require.Equal(t, tt.wantMarker, blocks[0].CacheControl != nil)
			require.NotContains(t, string(blocks[0].Content), "cache_control")
			blocks[0].CacheControl = nil
			require.Equal(t, parseContentBlocks(standard.Messages[1].Content), blocks)
		})
	}
}
