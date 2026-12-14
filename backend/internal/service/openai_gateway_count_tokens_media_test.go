//go:build unit

package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEstimateOpenAIInputTokens_IgnoresEncodedToolMedia(t *testing.T) {
	const textPart = `{"type":"input_text","text":"The sample is ready to compare"}`
	const note = `"note":"The sample is ready to compare"`
	const detail = `{"values":["clip label",42]}`
	large := strings.Repeat("AQIDBAUG", 512)
	for _, tc := range []struct{ name, item, output, textOnly string }{
		{
			name:     "mixed audio and image tool output",
			item:     `{"type":"function_call_output","call_id":"call_example"`,
			output:   `[` + textPart + `,{"type":"input_audio","audio_url":"data:audio/wav;base64,` + large + `"},{"type":"input_image","image_url":"data:image/jpeg;base64,` + large + `"},` + detail + `]`,
			textOnly: `[` + textPart + `,` + detail + `]`,
		},
		{
			name:     "video read audio and frames",
			item:     `{"type":"video_read_call_output","call_id":"call_example"`,
			output:   `{"audio":{"audio_url":"data:audio/wav;base64,` + large + `"},"frames":[{"image_url":"data:image/jpeg;base64,` + large + `"}],` + note + `}`,
			textOnly: `{` + note + `}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			estimate := func(fields string) int {
				t.Helper()
				n, err := estimateOpenAIInputTokens(openAIInputTokensCountRequest{
					Model: "gpt-6.3-astra",
					Input: json.RawMessage("[" + tc.item + fields + "}]"),
				})
				require.NoError(t, err)
				return n
			}
			want := estimate(`,"output":` + tc.textOnly)
			require.Greater(t, want, estimate(""))
			require.Equal(t, want, estimate(`,"output":`+tc.output))
		})
	}
}

func TestEstimateOpenAIInputTokens_PreservesStructuredToolText(t *testing.T) {
	const item = `[{"type":"function_call_output","call_id":"call_example"`
	const output = `[{"content":[{"type":"input_audio","description":"a type name in nested data"}]},"some text"]`
	codec, err := openAIInputTokensCodecForModel("gpt-6.3-astra")
	require.NoError(t, err)
	count, err := codec.Count(output)
	require.NoError(t, err)
	empty, err := estimateOpenAIInputTokensForInput(codec, json.RawMessage(item+"}]"))
	require.NoError(t, err)
	actual, err := estimateOpenAIInputTokensForInput(codec, json.RawMessage(item+`,"output":`+output+"}]"))
	require.NoError(t, err)
	require.Equal(t, empty+count, actual)
}

func TestEstimateOpenAIInputTokens_StillCountsJSONAsPlainText(t *testing.T) {
	const text = `[{"type":"input_audio","audio_url":"data:audio/wav;base64,AQID"}]`
	quoted, err := json.Marshal(text)
	require.NoError(t, err)
	codec, err := openAIInputTokensCodecForModel("gpt-6.3-astra")
	require.NoError(t, err)
	count, err := codec.Count(text)
	require.NoError(t, err)
	for _, item := range []string{
		`{"role":"user","content":`,
		`{"type":"function_call_output","call_id":"call_example","output":`,
		`{"type":"video_read_call_output","call_id":"call_example","output":`,
	} {
		empty, err := estimateOpenAIInputTokensForInput(codec, json.RawMessage("["+item+`""}]`))
		require.NoError(t, err)
		actual, err := estimateOpenAIInputTokensForInput(codec, json.RawMessage("["+item+string(quoted)+"}]"))
		require.NoError(t, err)
		require.Equal(t, empty+count, actual)
	}
}
