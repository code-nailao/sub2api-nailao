//go:build unit

package service

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

const responsesCapabilityErrorWire = `{
	"tools":[{"type":"video_read"},{"type":"function","name":"test"},{"type":"clock"}],
	"input":[{"role":"user","content":[
		{"type":"input_text","text":"fixture"},
		{"type":"input_audio","audio_url":"data:audio/wav;base64,QUJD","prompt_cache_breakpoint":{"mode":"explicit"}},
		{"type":"input_video_reference","execution":"client","video_id":"clip"}
	]}, {"role":"user","content":"fixture","prompt_cache_breakpoint":{"mode":"explicit"}}],
	"prompt_cache_options":{"mode":"explicit"}
}`

func TestRejectedResponsesCapability(t *testing.T) {
	wire := []byte(responsesCapabilityErrorWire)
	all := declaredResponsesCapabilities(wire)
	for _, tc := range []struct {
		name string
		body string
		want responsesCapability
	}{
		{"video", `{"error":{"type":"invalid_request_error","message":"Unsupported tool type: video_read"}}`, capVideoRead},
		{"video reference", `{"error":{"code":"unsupported_input_type","message":"Unsupported input type: input_video_reference","param":"input[0].content[2].type"}}`, capVideoReference},
		{"codex video", `{"error":{"code":"codex_unsupported_capability","message":"Unsupported tool type: video_read"}}`, capVideoRead},
		{"clock", `{"error":{"type":"invalid_request_error","message":"Unsupported tool type: clock","param":"tools[2].type","code":null}}`, capClock},
		{"audio", `{"error":{"type":"invalid_request_error","param":"input[0].content[1].type","message":"Unsupported input type: input_audio"}}`, capAudioInput},
		{"codex audio", `{"error":{"code":"subscription_sharing_unsupported_capability","message":"input_audio is not supported on this model.","param":"input"}}`, capAudioInput},
		{"cache options", `{"error":{"code":"unsupported_parameter","message":"Unsupported parameter: 'prompt_cache_options'.","param":"prompt_cache_options"}}`, capCacheOptions},
		{"cache breakpoint", `{"error":{"type":"invalid_request_error","code":"invalid_parameter","message":"prompt_cache_breakpoint is not supported on this model","param":"prompt_cache_breakpoint"}}`, capCacheBreakpoint},
		{"cache block", `{"error":{"type":"invalid_request_error","message":"Unknown parameter: 'input[0].content[1].prompt_cache_breakpoint'."}}`, capCacheBreakpoint},
		{"cache item", `{"error":{"code":"invalid_parameter","message":"input[1].prompt_cache_breakpoint is not supported on this model","param":"input[1].prompt_cache_breakpoint"}}`, capCacheBreakpoint},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := []byte(tc.body)
			require.Equal(t, tc.want, rejectedResponsesCapability(http.StatusBadRequest, payload, all, wire))
			require.Equal(t, tc.want, rejectedResponsesCapability(http.StatusBadRequest, payload, tc.want, wire))
			require.Zero(t, rejectedResponsesCapability(http.StatusBadRequest, payload, all&^tc.want, wire))
			require.Zero(t, rejectedResponsesCapability(http.StatusBadRequest, payload, 0, wire))
			for _, status := range []int{200, 403, 408, 429, 500, 503} {
				require.Zero(t, rejectedResponsesCapability(status, payload, all, wire))
			}
		})
	}
}

func TestRejectedResponsesCapabilityRequiresUnambiguousValidation(t *testing.T) {
	const video = `"error":{"type":"invalid_request_error","message":"Unsupported tool type: video_read"}`
	wire := []byte(responsesCapabilityErrorWire)
	all := declaredResponsesCapabilities(wire)
	for _, tc := range []struct {
		name string
		body string
	}{
		{"plaintext", "Unsupported tool type: video_read"},
		{"truncated", `{` + video},
		{"untyped", `{"error":{"message":"Unsupported tool type: video_read"}}`},
		{"generic code", `{"error":{"code":"codex_unsupported_capability","param":"tools","message":"Unsupported tool"}}`},
		{"generic content", `{"error":{"code":"codex_unsupported_capability","param":"input","message":"User codex supports text, image, and file input."}}`},
		{"example embedded", `{"error":{"type":"invalid_request_error","message":"Example: Unsupported tool type: video_read"}}`},
		{"echoed input", `{"error":{"type":"invalid_request_error","message":"Invalid content"},"input":"Unsupported tool type: video_read"}`},
		{"ambiguous tools", `{"error":{"type":"invalid_request_error","message":"Unsupported tool type: clock or video_read"}}`},
		{"parameter mismatch", `{"error":{"type":"invalid_request_error","message":"Unsupported tool type: video_read","param":"input"}}`},
		{"different tool at index", `{"error":{"type":"invalid_request_error","message":"Unsupported tool type: video_read","param":"tools[2].type"}}`},
		{"missing tool index", `{"error":{"type":"invalid_request_error","message":"Unsupported tool type: clock","param":"tools[3].type"}}`},
		{"different part at index", `{"error":{"type":"invalid_request_error","message":"Unsupported input type: input_audio","param":"input[0].content[0].type"}}`},
		{"video reported for audio", `{"error":{"code":"unsupported_input_type","message":"Unsupported input type: input_video_reference","param":"input[0].content[1].type"}}`},
		{"missing part index", `{"error":{"type":"invalid_request_error","message":"Unsupported input type: input_audio","param":"input[0].content[9].type"}}`},
		{"breakpoint on different item", `{"error":{"code":"invalid_parameter","message":"input[0].prompt_cache_breakpoint is not supported on this model"}}`},
		{"breakpoint on different part", `{"error":{"type":"invalid_request_error","message":"Unknown parameter: 'input[0].content[0].prompt_cache_breakpoint'."}}`},
		{"breakpoint outside input", `{"error":{"code":"invalid_parameter","message":"input[5].prompt_cache_breakpoint is not supported on this model"}}`},
		{"code mismatch", `{"error":{"code":"unsupported_input_type","message":"Unsupported tool type: video_read"}}`},
		{"wrong type", `{"error":{"type":"server_error","code":"invalid_parameter","message":"Unsupported tool type: clock"}}`},
		{"policy", `{"error":{"code":"cyber_policy","type":"invalid_request_error","message":"Unsupported tool type: clock"}}`},
		{"wrong audio format", `{"error":{"type":"invalid_request_error","message":"Unsupported parameter: input_audio.format"}}`},
		{"wrong cache duration", `{"error":{"code":"unsupported_parameter","message":"Unsupported parameter: prompt_cache_options.ttl"}}`},
		{"invalid value", `{"error":{"code":"invalid_parameter","message":"Invalid parameter: prompt_cache_breakpoint","param":"prompt_cache_breakpoint"}}`},
		{"conflicting cache fields", `{"error":{"code":"invalid_parameter","message":"prompt_cache_breakpoint is not supported on this model","param":"prompt_cache_options"}}`},
		{"duplicate error", `{` + video + `,"error":{"type":"server_error"}}`},
		{"duplicate message", `{"error":{"type":"invalid_request_error","message":"Unsupported tool type: video_read","message":"Unknown"}}`},
		{"usage", `{` + video + `,"usage":{"input_tokens":1}}`},
		{"output", `{` + video + `,"output":[]}`},
		{"response", `{` + video + `,"response":{"status":"failed"}}`},
		{"response id", `{` + video + `,"response_id":"resp_fixture"}`},
		{"nested usage", `{"error":{"type":"invalid_request_error","message":"Unsupported tool type: clock","usage":{}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Zero(t, rejectedResponsesCapability(http.StatusBadRequest, []byte(tc.body), all, wire))
		})
	}
}
