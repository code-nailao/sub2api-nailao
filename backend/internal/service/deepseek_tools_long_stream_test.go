//go:build unit

package service

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// The numbered deltas let the test detect omission, reordering and replay.
func deepSeekLongChatDeltas(field, prefix string, count int) (wire, content string) {
	var stream, text strings.Builder
	for i := range count {
		delta := fmt.Sprintf("%s%05d ", prefix, i)
		fmt.Fprintf(&stream, "data: {\"id\":\"chat-fixture\",\"object\":\"chat.completion.chunk\",\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{%q:%q},\"finish_reason\":null}]}\n\n", field, delta)
		text.WriteString(delta)
	}
	return stream.String(), text.String()
}

func TestDeepSeekHostedLongResponsesStream(t *testing.T) {
	for _, tc := range []struct {
		name            string
		reasoningDeltas int
		textDeltas      int
		search          bool
	}{
		{name: "declared_search", reasoningDeltas: 24000},
		// Each model turn is shorter than the old cumulative limit, but
		// together they exceed it. The first turn performs a real tool call
		// against the synthetic upstream fixture.
		{name: "search_continuation", reasoningDeltas: 12000, textDeltas: 12000, search: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reasoningWire, wantReasoning := deepSeekLongChatDeltas("reasoning_content", "r", tc.reasoningDeltas)
			textWire, wantText := deepSeekLongChatDeltas("content", "t", tc.textDeltas)
			wantText += "Final answer"

			wantModels, wantSearch := 1, 0
			if tc.search {
				wantModels, wantSearch = 2, 1
			}
			wantInputTokens := 100 * wantModels
			wantOutputTokens := tc.reasoningDeltas + tc.textDeltas + wantModels
			modelCalls, searchCalls := 0, 0
			result, journal, wire, err := deepSeekHostedProtocolFixture(t, "responses", map[string]any{
				"stream":         true,
				"tools":          []any{map[string]any{"type": "web_search"}},
				"max_tool_calls": 1,
			}, func(req *http.Request) (*http.Response, error) {
				body, readErr := io.ReadAll(req.Body)
				require.NoError(t, readErr)
				if strings.HasSuffix(req.URL.Path, "/tools/search") {
					searchCalls++
					require.True(t, tc.search)
					require.Equal(t, 1, modelCalls)
					require.Equal(t, "fixture search", gjson.GetBytes(body, "query").String())
					return deepSeekFixtureResponse(`{"results":[{"url":"https://example.test/reference","title":"Fixture source"}]}`), nil
				}
				require.True(t, strings.HasSuffix(req.URL.Path, "/chat/completions"))
				require.True(t, gjson.GetBytes(body, "stream").Bool())
				req.Body = io.NopCloser(bytes.NewReader(body))
				modelCalls++
				require.LessOrEqual(t, modelCalls, wantModels)

				prefix := reasoningWire + textWire
				outputTokens := tc.reasoningDeltas + tc.textDeltas + 1
				callID := ""
				switch {
				case modelCalls == 1 && tc.search:
					callID = "fixture_search"
					prefix = reasoningWire
					outputTokens = tc.reasoningDeltas + 1
				case modelCalls == 2:
					require.Equal(t, 1, searchCalls)
					require.Contains(t, string(body), "Fixture source")
					prefix = textWire
					outputTokens = tc.textDeltas + 1
				}
				if modelCalls == 1 {
					require.Contains(t, string(body), "sources_web_search_")
				}
				modelBody := deepSeekModelFixtureBody(t, req, callID, "fixture search")
				modelBody, setErr := sjson.Set(modelBody, "usage.completion_tokens", outputTokens)
				require.NoError(t, setErr)
				modelBody, setErr = sjson.Set(modelBody, "usage.total_tokens", 100+outputTokens)
				require.NoError(t, setErr)
				resp := deepSeekFixtureModelResponse(t, true, modelBody)
				resp.Body = io.NopCloser(io.MultiReader(strings.NewReader(prefix), resp.Body))
				return resp, nil
			}, func(c *gin.Context) {
				c.Request.URL.Path = "/v1/responses"
				key := c.MustGet("api_key").(*APIKey)
				key.Group.DeepSeekTools.AutoInject = false
			})

			require.Equal(t, wantModels, modelCalls)
			require.Equal(t, wantSearch, searchCalls)
			require.NoError(t, err)
			require.NotNil(t, result)
			require.True(t, strings.HasPrefix(result.RequestID, "deepseek-tools:"))
			require.False(t, result.ClientDisconnect)
			require.Greater(t, len(wire), 4<<20, "the delivered SSE must exceed the former cumulative limit")
			require.Equal(t, wantInputTokens, result.Usage.InputTokens)
			require.Equal(t, wantOutputTokens, result.Usage.OutputTokens)
			require.Equal(t, wantSearch, result.DeepSeekTools.SearchCount)
			require.Zero(t, result.DeepSeekTools.FetchCount)
			require.Len(t, result.DeepSeekModelTurns, wantModels)
			require.Len(t, journal.checkpoints, wantModels+wantSearch)
			last := journal.checkpoints[len(journal.checkpoints)-1]
			require.Equal(t, wantInputTokens, last.Usage.InputTokens)
			require.Equal(t, wantOutputTokens, last.Usage.OutputTokens)
			require.Equal(t, wantSearch, last.Usage.BillingSnapshot.DeepSeekTools.SearchCount)

			var streamedReasoning, streamedText strings.Builder
			var terminal gjson.Result
			reasoningCount, textCount, toolCount, createdCount, completedCount, sequence := 0, 0, 0, 0, 0, 0
			lastType := ""
			for _, line := range strings.Split(wire, "\n") {
				payload, ok := strings.CutPrefix(line, "data: ")
				if !ok {
					continue
				}
				require.True(t, gjson.Valid(payload))
				event := gjson.Parse(payload)
				require.Equal(t, int64(sequence), event.Get("sequence_number").Int())
				sequence++
				lastType = event.Get("type").String()
				switch lastType {
				case "response.created":
					createdCount++
					require.Equal(t, result.RequestID, event.Get("response.id").String())
				case "response.reasoning_summary_text.delta":
					reasoningCount++
					streamedReasoning.WriteString(event.Get("delta").String())
				case "response.output_text.delta":
					textCount++
					streamedText.WriteString(event.Get("delta").String())
				case "response.output_item.done":
					if event.Get("item.type").String() == "web_search_call" {
						toolCount++
						require.Equal(t, "completed", event.Get("item.status").String())
					}
				case "response.completed":
					completedCount++
					terminal = event.Get("response")
				case "response.failed", "response.incomplete", "error":
					t.Fatalf("unexpected terminal event %s", lastType)
				}
			}
			require.Equal(t, tc.reasoningDeltas, reasoningCount)
			require.Equal(t, tc.textDeltas+1, textCount)
			require.Equal(t, wantReasoning, streamedReasoning.String())
			require.Equal(t, wantText, streamedText.String())
			require.Equal(t, wantSearch, toolCount)
			require.Equal(t, 1, createdCount)
			require.Equal(t, 1, completedCount)
			require.Equal(t, "response.completed", lastType)
			require.Equal(t, result.RequestID, terminal.Get("id").String())
			require.Equal(t, "completed", terminal.Get("status").String())
			require.Equal(t, int64(wantInputTokens), terminal.Get("usage.input_tokens").Int())
			require.Equal(t, int64(wantOutputTokens), terminal.Get("usage.output_tokens").Int())
			require.Equal(t, int64(wantSearch), terminal.Get("usage.server_tool_use.tool_search").Int())
			require.NotContains(t, wire, "sources_web_search_")

			var finalReasoning, finalText strings.Builder
			finalTools := 0
			for _, item := range terminal.Get("output").Array() {
				switch item.Get("type").String() {
				case "reasoning":
					for _, part := range item.Get("summary").Array() {
						finalReasoning.WriteString(part.Get("text").String())
					}
				case "message":
					for _, part := range item.Get("content").Array() {
						if part.Get("type").String() == "output_text" {
							finalText.WriteString(part.Get("text").String())
						}
					}
				case "web_search_call":
					finalTools++
				case "function_call":
					t.Fatal("gateway-owned search call leaked into terminal output")
				}
			}
			require.Equal(t, wantReasoning, finalReasoning.String())
			require.Equal(t, wantText, finalText.String())
			require.Equal(t, wantSearch, finalTools)
		})
	}
}
