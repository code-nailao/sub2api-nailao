package apicompat

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAIInputAudioRoundTrip(t *testing.T) {
	const chatContent = `[
		{"type":"text","text":"Compare the clips","prompt_cache_breakpoint":{"mode":"explicit"}},
		{"type":"input_audio","input_audio":{"data":"AQI=","format":"wav"},"prompt_cache_breakpoint":{"mode":"explicit","ttl":"12h"}},
		{"type":"image_url","image_url":{"url":"data:image/png;base64,BAUG"}},
		{"type":"input_audio","input_audio":{"data":"BwgJCg==","format":"mp3"}},
		{"type":"text","text":"Then describe the image"}
	]`
	body := []byte(`{"model":"gpt-6.3-astra","messages":[
		{"role":"user","content":` + chatContent + `},
		{"role":"assistant","tool_calls":[{"id":"call_example","type":"function","function":{"name":"lookup","arguments":"{}"}}]},
		{"role":"tool","tool_call_id":"call_example","content":"ordinary result"},
		{"role":"user","content":"Thanks"}
	]}`)
	hasAudio, err := InspectChatInputAudio(body)
	require.NoError(t, err)
	require.True(t, hasAudio)
	var chat ChatCompletionsRequest
	require.NoError(t, json.Unmarshal(body, &chat))
	responses, err := ChatCompletionsToResponses(&chat)
	require.NoError(t, err)
	require.JSONEq(t, `[
		{"type":"message","role":"user","content":[
			{"type":"input_text","text":"Compare the clips","prompt_cache_breakpoint":{"mode":"explicit"}},
			{"type":"input_audio","audio_url":"data:audio/wav;base64,AQI=","prompt_cache_breakpoint":{"mode":"explicit","ttl":"12h"}},
			{"type":"input_image","image_url":"data:image/png;base64,BAUG"},
			{"type":"input_audio","audio_url":"data:audio/mpeg;base64,BwgJCg=="},
			{"type":"input_text","text":"Then describe the image"}
		]},
		{"type":"function_call","call_id":"call_example","name":"lookup","arguments":"{}"},
		{"type":"function_call_output","call_id":"call_example","output":"ordinary result"},
		{"type":"message","role":"user","content":"Thanks"}
	]`, string(responses.Input))
	encoded, err := json.Marshal(responses)
	require.NoError(t, err)
	info, err := InspectResponsesInputAudio(encoded)
	require.NoError(t, err)
	require.Equal(t, ResponsesInputAudioInfo{HasAudio: true}, info)
	converted, err := ResponsesToChatCompletionsRequest(responses)
	require.NoError(t, err)
	require.Len(t, converted.Messages, 4)
	require.JSONEq(t, chatContent, string(converted.Messages[0].Content))
	require.Equal(t, chat.Messages[1:], converted.Messages[1:])
}

func TestChatInputAudioRejectsInvalidParts(t *testing.T) {
	for _, tc := range []struct{ name, role, content string }{
		{"missing", "user", `[{"type":"input_audio"}]`},
		{"missing type", "user", `[{"input_audio":{"data":"AQID","format":"wav"}}]`},
		{"empty", "user", `[{"type":"input_audio","input_audio":{"data":"","format":"wav"}}]`},
		{"null", "user", `[{"type":"input_audio","input_audio":null}]`},
		{"data number", "user", `[{"type":"input_audio","input_audio":{"data":1,"format":"mp3"}}]`},
		{"bad alphabet", "user", `[{"type":"input_audio","input_audio":{"data":"@QID","format":"mp3"}}]`},
		{"bad padding", "user", `[{"type":"input_audio","input_audio":{"data":"A===","format":"wav"}}]`},
		{"noncanonical padding bits", "user", `[{"type":"input_audio","input_audio":{"data":"AB==","format":"wav"}}]`},
		{"wrapped base64", "user", `[{"type":"input_audio","input_audio":{"data":"AQID\nBAUG","format":"wav"}}]`},
		{"invalid format", "user", `[{"type":"input_audio","input_audio":{"data":"AQID","format":"pcm"}}]`},
		{"competing source", "user", `[{"type":"input_audio","input_audio":{"data":"AQID","format":"wav"},"file_id":"file_example"}]`},
		{"extra metadata", "user", `[{"type":"input_audio","input_audio":{"data":"AQID","format":"wav","sample_rate":16000}}]`},
		{"duplicate format", "user", `[{"type":"input_audio","input_audio":{"data":"AQID","format":"wav","format":"mp3"}}]`},
		{"noncanonical field name", "user", `[{"TYPE":"input_audio","input_audio":{"data":"AQID","format":"wav"}}]`},
		{"singular", "user", `{"type":"input_audio","input_audio":{"data":"AQID","format":"wav"}}`},
		{"assistant", "assistant", `[{"type":"input_audio","input_audio":{"data":"AQID","format":"mp3"}}]`},
		{"tool", "tool", `[{"type":"input_audio","input_audio":{"data":"AQID","format":"mp3"}}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{"messages":[{"role":"` + tc.role + `","content":` + tc.content + `}]}`)
			hasAudio, err := InspectChatInputAudio(body)
			require.True(t, hasAudio)
			require.ErrorIs(t, err, ErrInvalidInputAudio)
			var req ChatCompletionsRequest
			require.NoError(t, json.Unmarshal(body, &req))
			out, err := ChatCompletionsToResponses(&req)
			require.Nil(t, out)
			require.ErrorIs(t, err, ErrInvalidInputAudio)
		})
	}
}

func TestResponsesInputAudioRequiresNative(t *testing.T) {
	const pcm = `{"type":"input_audio","audio_url":"data:audio/pcm;base64,AQI=","format":{"type":"audio/pcm","sample_rate":16000}}`
	const file = `{"type":"input_audio","file_id":"file_example"}`
	const wav = `{"type":"input_audio","audio_url":"data:audio/wav;base64,AQID"}`
	for _, tc := range []struct {
		name, item string
		file       bool
	}{
		{"pcm at 16 kHz", `{"role":"user","content":[` + pcm + `]}`, false},
		{"pcm at 24 kHz", `{"role":"user","content":[` + strings.Replace(pcm, "16000", "24000", 1) + `]}`, false},
		{"other container", `{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/ogg;base64,AQID"}]}`, false},
		{"file", `{"role":"user","content":[` + file + `]}`, true},
		{"tool inline", `{"type":"function_call_output","call_id":"call_example","output":[{"type":"input_text","text":"ready"},` + wav + `]}`, false},
		{"tool file", `{"type":"custom_tool_call_output","call_id":"call_example","output":[` + file + `]}`, true},
		{"tool content alias", `{"type":"function_call_output","call_id":"call_example","content":[` + wav + `]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := `[` + tc.item + `]`
			body := []byte(`{"model":"gpt-6.3-astra","input":` + input + `}`)
			info, err := InspectResponsesInputAudio(body)
			require.NoError(t, err)
			require.Equal(t, ResponsesInputAudioInfo{HasAudio: true, RequiresResponses: true, HasFileReference: tc.file}, info)
			var req ResponsesRequest
			require.NoError(t, json.Unmarshal(body, &req))
			out, err := ResponsesToChatCompletionsRequest(&req)
			require.Nil(t, out)
			require.ErrorIs(t, err, ErrInputAudioRequiresResponses)
			roundTrip, err := json.Marshal(req)
			require.NoError(t, err)
			require.JSONEq(t, string(body), string(roundTrip))
		})
	}
}

func TestResponsesInputAudioRejectsInvalidParts(t *testing.T) {
	for _, tc := range []struct{ name, fields string }{
		{"no source", ``},
		{"two sources", `,"audio_url":"data:audio/wav;base64,AQID","file_id":"file_example"`},
		{"empty file", `,"file_id":" "`},
		{"null file", `,"file_id":null`},
		{"remote URL", `,"audio_url":"https://example.invalid/clip.wav"`},
		{"nested URL", `,"audio_url":{"url":"data:audio/wav;base64,AQID"}`},
		{"wrong media type", `,"audio_url":"data:image/png;base64,AQID"`},
		{"empty data", `,"audio_url":"data:audio/wav;base64,"`},
		{"ambiguous type", `,"type":"input_text","audio_url":"data:audio/wav;base64,AQID"`},
		{"bad encoding", `,"audio_url":"data:audio/wav;base64,AQ-D"`},
		{"mismatched format", `,"audio_url":"data:audio/wav;base64,AQID","format":{"type":"audio/mpeg"}`},
		{"container sample rate", `,"audio_url":"data:audio/wav;base64,AQID","format":{"type":"audio/wav","sample_rate":16000}`},
		{"missing PCM format", `,"audio_url":"data:audio/pcm;base64,AQI="`},
		{"invalid PCM rate", `,"audio_url":"data:audio/pcm;base64,AQI=","format":{"type":"audio/pcm","sample_rate":1000}`},
		{"string PCM rate", `,"audio_url":"data:audio/pcm;base64,AQI=","format":{"type":"audio/pcm","sample_rate":"16000"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			part := `{"type":"input_audio"` + tc.fields + `}`
			for _, item := range []string{
				`{"role":"user","content":[` + part + `]}`,
				`{"type":"function_call_output","call_id":"call_example","output":[` + part + `]}`,
			} {
				input := `[` + item + `]`
				_, err := InspectResponsesInputAudio([]byte(`{"input":` + input + `}`))
				require.ErrorIs(t, err, ErrInvalidInputAudio)
				out, err := ResponsesToChatCompletionsRequest(&ResponsesRequest{Input: json.RawMessage(input)})
				require.Nil(t, out)
				require.ErrorIs(t, err, ErrInvalidInputAudio)
			}
		})
	}
}

func TestInspectInputAudioOnlyReadsTypedParts(t *testing.T) {
	for _, body := range []string{
		`{"input":"a literal input_audio mention"}`,
		`{"input":[{"type":"function_call_output","output":"[{\"type\":\"input_audio\"}]"}]}`,
		`{"input":[{"type":"function_call","arguments":{"type":"input_audio"}}]}`,
		`{"input":[{"type":"function_call_output","output":[{"content":[{"type":"input_audio"}]}]}]}`,
		`{"input":[{"type":"function_call_output","output":[` + strings.Repeat("[", 128) + `{"type":"input_audio"}` + strings.Repeat("]", 128) + `]}]}`,
	} {
		info, err := InspectResponsesInputAudio([]byte(body))
		require.NoError(t, err)
		require.Equal(t, ResponsesInputAudioInfo{}, info)
	}
	info, err := InspectResponsesInputAudio([]byte(`{"input":[{"type":"\u0069nput\u005faudio","audio_url":"data:audio/wav;base64,AQID","format":{"type":"audio/wav"}}]}`))
	require.NoError(t, err)
	require.Equal(t, ResponsesInputAudioInfo{HasAudio: true}, info)
}

func TestInlineAudioSizeLimitIncludesHeader(t *testing.T) {
	const header = "data:audio/wav;base64,"
	data := strings.Repeat("A", maxInlineAudioURLBytes)
	err := validateInlineAudio(header, data)
	require.ErrorIs(t, err, ErrInvalidInputAudio)
	require.ErrorContains(t, err, "50 MiB")
}
