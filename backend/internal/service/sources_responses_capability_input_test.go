//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSourcesResponsesCapabilityDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want responsesCapability
	}{
		{"text", `{"input":"What is input_audio?"}`, 0},
		{"quoted JSON", `{"input":[{"role":"user","content":[{"type":"input_text","text":"{\"type\":\"input_audio\"}"}]}],"metadata":{"type":"video_read"}}`, 0},
		{"schema", `{"input":"video_read","tools":[{"type":"function","name":"clock","parameters":{"type":"object","properties":{"prompt_cache_breakpoint":{},"type":{"const":"input_audio"}}}}]}`, 0},
		{"opaque output", `{"input":[{"type":"function_call_output","output":{"type":"input_audio","tools":[{"type":"clock"}]}}]}`, 0},
		{"history", `{"input":[{"type":"video_read_call_output","output":{"audio":{"audio_url":"sample"}}},{"type":"clock_call"}]}`, 0},
		{"legacy settings", `{"prompt_cache_options":{"enabled":true},"prompt_cache_breakpoint":null}`, 0},
		{"empty options", `{"prompt_cache_options":{"prewarm":false}}`, 0},
		{"video", `{"tools":[{"type":"video_read","execution":"client"}],"input":"read"}`, capVideoRead},
		{"client video", `{"input":[{"role":"user","content":[{"type":"input_video_reference","execution":"client","video_id":"clip"}]}]}`, capVideoReference},
		{"audio", `{"input":[{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/wav;base64,QUJD"}]}]}`, capAudioInput},
		{"choice", `{"tool_choice":{"type":"clock"}}`, capClock},
		{"escaped", `{"\u0074ools":[{"type":"cl\u006fck"}]}`, capClock},
		{"additional tools", `{"input":[{"type":"additional_tools","tools":[{"type":"clock"}]}]}`, capClock},
		{"namespace", `{"tools":[{"type":"namespace","children":[{"type":"video_read"},{"type":"clock"}]}]}`, capVideoRead | capClock},
		{"options", `{"prompt_cache_options":{"ttl":"12h"}}`, capCacheOptions},
		{"prewarm", `{"prompt_cache_options":{"prewarm":true}}`, capCacheOptions},
		{"item boundary", `{"input":[{"role":"developer","content":"base","prompt_cache_breakpoint":{"mode":"explicit"}}]}`, capCacheBreakpoint},
		{"combined", `{"tools":[{"type":"video_read"},{"type":"clock"}],"input":[{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/wav;base64,QUJD","prompt_cache_breakpoint":{"mode":"explicit"}}]}],"prompt_cache_options":{"mode":"explicit"}}`, capVideoRead | capClock | capAudioInput | capCacheOptions | capCacheBreakpoint},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, declaredResponsesCapabilities([]byte(tc.body)))
		})
	}
}

func TestSourcesResponsesCapabilityStateless(t *testing.T) {
	for _, body := range []string{
		`{"model":"fixture","input":"hello","stream":true,"tools":[{"type":"clock"}]}`,
		`{"input":"hello","background":false,"prompt_cache_options":{"mode":"explicit","ttl":"12h","prewarm":false},"prompt_cache_key":"session"}`,
		`{"input":[{"type":"additional_tools","tools":[{"type":"namespace","children":[{"type":"clock"}]}]},{"role":"developer","content":"base"},{"role":"user","content":"hello"}]}`,
		`{"input":[{"role":"user","content":[{"type":"input_video_reference","execution":"client","video_id":"clip"},{"type":"input_audio","audio_url":"data:audio/wav;base64,QUJD"},{"type":"input_text","text":"describe"}]}],"tools":[{"type":"video_read","execution":"client"}]}`,
		`{"input":"hello","tools":[{"type":"function","name":"lookup","parameters":{"type":"object","properties":{"file_id":{"type":"string"}}}}]}`,
	} {
		require.True(t, responsesCapabilityStateless([]byte(body)), body)
	}
	for _, field := range []string{
		`"previous_response_id":"resp_previous"`, `"conversation":{"id":"conv_example"}`, `"prompt":{"id":"prompt_example"}`,
		`"file_id":"file_example"`, `"project_id":"project_example"`, `"container":"example"`, `"metadata":{"task_id":"task_example"}`,
		`"client_metadata":{"x-codex-turn-state":"bound"}`, `"background":true`, `"prompt_cache_options":{"prewarm":true}`,
		`"prompt_cache_options":{"prewarm":false,"prewarm":true}`, `"prompt_cache_options":{"comparison_response_id":"resp_previous"}`,
		`"reasoning":{"experimental":{"persistent":{"deadline":"24h"}}}`, `"reasoning":{"effort":"disabled"}`,
		`"tools":[{"type":"namespace","tools":[{"type":"file_search","vector_store_ids":["store"]}]}]`,
		`"tools":[{"type":"video_read","execution":"server"}]`, `"tools":[{"type":"clock","type":"mcp"}]`,
		`"input":[{"type":"item_reference","id":"item"}]`,
	} {
		require.False(t, responsesCapabilityStateless([]byte(`{"input":"hello",`+field+`}`)), field)
	}
	for _, item := range []string{
		`{"type":"message","id":"msg_example","role":"user","content":"hello"}`,
		`{"role":"assistant","content":"answer"}`,
		`{"type":"item_reference","id":"item"}`,
		`{"type":"function_call_output","call_id":"call_example","output":"result"}`,
		`{"type":"video_read_call_output","call_id":"call_video","output":"result"}`,
		`{"type":"configuration_update","reasoning":{"effort":"disabled"}}`,
		`{"role":"user","content":[{"type":"input_file","file_id":"file_sample"}]}`,
		`{"role":"user","content":[{"type":"input_audio","file_id":"file_audio"}]}`,
		`{"role":"user","content":[{"type":"input_video_reference","execution":"server","file_id":"file_video"}]}`,
		`{"role":"user","content":[{"type":"input_video_reference","execution":"client","video_id":"clip","file_id":"file_video"}]}`,
		`{"role":"user","content":[{"type":"input_video_reference","video_id":"clip"}]}`,
		`{"role":"user","content":[{"type":"input_text","text":"hello","type":"input_file"}]}`,
	} {
		require.False(t, responsesCapabilityStateless([]byte(`{"input":[{"role":"user","content":"hi"},`+item+`]}`)), item)
	}
}
