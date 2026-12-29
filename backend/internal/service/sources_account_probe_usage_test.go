//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccountProbeOnlyFinalUsage(t *testing.T) {
	const usage = `"usage":{"input_tokens":7,"output_tokens":5,"total_tokens":12,"input_tokens_details":{"cached_tokens":0}}`
	const chat = `"usage":{"prompt_tokens":7,"completion_tokens":5,"total_tokens":12,"prompt_tokens_details":{"cached_tokens":0}}`
	finish := probeSSE(`{"type":"response.completed","response":{"status":"completed",` + usage + `}}`)
	trailer := probeSSE(`{"choices":[],` + chat + `}`)
	for _, c := range []struct {
		name, format, wire string
		meter, success     bool
	}{
		{"responses", "responses", probeTextDelta + finish, true, true},
		{"codex done", "codex", probeTextDelta + probeSSE(`{"type":"response.done","response":{`+usage+`}}`), true, true},
		{"chat after stop", "chat", probeChatDelta + probeChatStop + trailer + probeChatEnd, true, true},
		{"chat stop", "chat", probeChatDelta + probeSSE(`{"choices":[{"delta":{},"finish_reason":"stop"}],`+chat+`}`) + probeChatEnd, true, true},
		{"no completion", "chat", probeChatDelta + probeChatStop + trailer, false, false},
		{"before stop", "chat", probeChatDelta + trailer + probeChatStop + probeChatEnd, false, true},
		{"multiple trailers", "chat", probeChatDelta + probeChatStop + trailer + trailer + probeChatEnd, false, true},
		{"missing", "responses", probeTextDelta + probeResponseEnd, false, true},
		{"conflicting totals", "responses", probeTextDelta + probeSSE(`{"type":"response.completed","response":{"usage":{"input_tokens":7,"output_tokens":5,"total_tokens":7}}}`), false, true},
		{"nonfinal", "responses", probeSSE(`{"type":"response.created","response":{"id":"fixture","status":"in_progress",`+usage+`}}`) + probeTextDelta + probeResponseEnd, false, true},
		{"failed terminal", "responses", probeTextDelta + probeSSE(`{"type":"response.failed","response":{`+usage+`}}`), false, false},
		{"ambiguous answer", "responses", probeTextDelta + probeSSE(`{"type":"response.completed","response":{"output_text":"other",`+usage+`}}`), false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, a, up := newProbeScript(c.format, c.wire)
			got := s.ObserveOpenAIAccount(t.Context(), a, "text", "question")
			require.Equal(t, 1, up.count)
			require.Equal(t, c.success, got.ErrorCode == "", got.ErrorCode)
			if c.success {
				require.Equal(t, "OK", got.Output)
			}
			if !c.meter {
				require.Nil(t, got.Usage)
				return
			}
			require.NotNil(t, got.Usage)
			require.Equal(t, int64(12), got.Usage.TotalTokens)
			require.NotNil(t, got.Usage.CacheReadTokens)
			require.Zero(t, *got.Usage.CacheReadTokens)
			require.Nil(t, got.Usage.CacheWriteTokens)
		})
	}
}
