//go:build unit

package handler

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func claudeCacheRequest(endpoint string, stream bool, opts string) string {
	fields := `"instructions":"fixed","input":"question"`
	if endpoint == "chat/completions" {
		fields = `"messages":[{"role":"system","content":"fixed"},{"role":"user","content":"question"}]`
	}
	return fmt.Sprintf(`{"model":"claude-sonnet-4.5","stream":%t,%s%s}`, stream, fields, opts)
}

func claudeCacheClientUsage(out string, stream bool) gjson.Result {
	if !stream {
		return gjson.Get(out, "usage")
	}
	for line := range strings.SplitSeq(out, "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		if usage := gjson.Get(data, "usage"); usage.IsObject() {
			return usage
		}
		if usage := gjson.Get(data, "response.usage"); usage.IsObject() {
			return usage
		}
	}
	return gjson.Result{}
}

// Replaying identical inputs does not predict cache hits. The upstream
// reports a write, a read, and a miss independently for the same prefix.
func TestClaudeOpenAICacheHandlerAccounting(t *testing.T) {
	for _, endpoint := range []string{"chat/completions", "responses"} {
		for _, stream := range []bool{false, true} {
			request := claudeCacheRequest(endpoint, stream, "")
			for _, tc := range []struct {
				name, start, delta, extra       string
				input, read, write, short, hour int
			}{
				{"write", `"input_tokens":12,"cache_creation_input_tokens":40,"cache_creation":{"ephemeral_5m_input_tokens":40}`, "", "", 12, 0, 40, 40, 0},
				{"read", `"input_tokens":12,"cache_read_input_tokens":40`, "", "", 12, 40, 0, 0, 0},
				{"miss", `"input_tokens":52`, "", "", 52, 0, 0, 0, 0},
				{"sparse", `"input_tokens":12,"cache_read_input_tokens":10,"cache_creation":{"ephemeral_5m_input_tokens":20}`, `,"cache_creation":{"ephemeral_1h_input_tokens":10}`, "", 12, 10, 30, 20, 10},
				{"disabled", `"input_tokens":52`, "", `,"cache_control":false`, 52, 0, 0, 0, 0},
			} {
				t.Run(fmt.Sprintf("%s/stream=%t/%s", endpoint, stream, tc.name), func(t *testing.T) {
					prefix := strings.Replace(compatStreamUsagePartialStream, `"input_tokens":12`, tc.start, 1)
					completion := strings.Replace(compatStreamUsageCompletion, `"output_tokens":7`, `"output_tokens":7`+tc.delta, 1)
					body := request
					if tc.extra != "" {
						body = claudeCacheRequest(endpoint, stream, tc.extra)
					}
					run := runCompatUsageRequest(t, endpoint, prefix+completion, true, body)
					require.Equal(t, 1, run.upstream.calls)
					require.Equal(t, http.StatusOK, run.rec.Code, run.rec.Body.String())
					wire := gjson.ParseBytes(run.upstream.wire)
					require.Equal(t, tc.extra == "", wire.Get("system.0.cache_control").Exists(), wire.Raw)
					require.Equal(t, tc.extra == "", wire.Get("messages.0.content.0.cache_control").Exists(), wire.Raw)
					out := run.rec.Body.String()
					usage := claudeCacheClientUsage(out, stream)
					require.True(t, usage.IsObject(), out)
					input, read, write := "input_tokens", "input_tokens_details.cached_tokens", "cache_creation_input_tokens"
					if endpoint == "chat/completions" {
						input, read, write = "prompt_tokens", "prompt_tokens_details.cached_tokens", "prompt_tokens_details.cache_creation_tokens"
					}
					require.EqualValues(t, tc.input+tc.read+tc.write, usage.Get(input).Int(), out)
					require.EqualValues(t, tc.read, usage.Get(read).Int(), out)
					require.EqualValues(t, tc.write, usage.Get(write).Int(), out)
					require.EqualValues(t, tc.input+tc.read+tc.write+7, usage.Get("total_tokens").Int())
					require.Len(t, run.billingRepo.commands, 1)
					cmd := run.billingRepo.commands[0]
					require.Equal(t, service.BillingTypeBalance, cmd.BillingType)
					require.Equal(t, tc.input, cmd.InputTokens)
					require.Equal(t, tc.read, cmd.CacheReadTokens)
					require.Equal(t, tc.write, cmd.CacheCreationTokens)
					require.Equal(t, 7, cmd.OutputTokens)
					require.Len(t, run.usageRepo.created, 1)
					log := <-run.usageRepo.created
					require.Equal(t, tc.short, log.CacheCreation5mTokens)
					require.Equal(t, tc.hour, log.CacheCreation1hTokens)
					require.Equal(t, cmd.CacheReadTokens, log.CacheReadTokens)
					require.Equal(t, cmd.CacheCreationTokens, log.CacheCreationTokens)
					require.Positive(t, cmd.BalanceCost)
					require.InDelta(t, log.ActualCost, cmd.BalanceCost, 1e-12)
					require.InDelta(t, log.InputCost+log.OutputCost+log.CacheCreationCost+log.CacheReadCost, cmd.BalanceCost, 1e-12)
					require.Equal(t, tc.write > 0, log.CacheCreationCost > 0)
					require.Equal(t, tc.read > 0, log.CacheReadCost > 0)
				})
			}
		}
	}
}

func TestClaudeOpenAICacheHandlerInterrupted(t *testing.T) {
	partial := strings.Replace(compatStreamUsagePartialStream, `"input_tokens":12`, `"input_tokens":12,"cache_read_input_tokens":20,"cache_creation_input_tokens":30`, 1)
	upstreamErr := "event: error\n" + `data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}` + "\n\n"
	for _, endpoint := range []string{"chat/completions", "responses"} {
		success, failure := compatStreamUsageMarkers(endpoint)
		for _, stream := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/stream=%t", endpoint, stream), func(t *testing.T) {
				request := claudeCacheRequest(endpoint, stream, "")
				run := runCompatUsageRequest(t, endpoint, partial, true, request)
				require.Equal(t, 1, run.upstream.calls)
				out := run.rec.Body.String()
				require.NotContains(t, out, success)
				if stream {
					require.Equal(t, 1, strings.Count(out, failure), out)
					require.Contains(t, out, "stream_incomplete")
				} else {
					require.Equal(t, http.StatusBadGateway, run.rec.Code)
					require.True(t, gjson.Get(out, "error").IsObject())
				}
				require.Len(t, run.billingRepo.commands, 1)
				cmd := run.billingRepo.commands[0]
				require.Equal(t, 12, cmd.InputTokens)
				require.Equal(t, 1, cmd.OutputTokens)
				require.Equal(t, 20, cmd.CacheReadTokens)
				require.Equal(t, 30, cmd.CacheCreationTokens)
				require.Len(t, run.usageRepo.created, 1)
				require.Positive(t, cmd.BalanceCost)
			})
		}
		t.Run(endpoint+"/no_usage", func(t *testing.T) {
			withoutUsage := strings.Replace(compatStreamUsagePartialStream, `,"usage":{"input_tokens":12,"output_tokens":1}`, "", 1)
			run := runCompatUsageRequest(t, endpoint, withoutUsage, true, claudeCacheRequest(endpoint, true, ""))
			require.Equal(t, 1, run.upstream.calls)
			require.Contains(t, run.rec.Body.String(), failure)
			require.Empty(t, run.billingRepo.commands)
			require.Empty(t, run.usageRepo.created)
		})
		t.Run(endpoint+"/stream_error", func(t *testing.T) {
			run := runCompatUsageRequest(t, endpoint, partial+upstreamErr, true, claudeCacheRequest(endpoint, true, ""))
			require.Equal(t, 1, run.upstream.calls)
			require.NotContains(t, run.rec.Body.String(), success)
			require.Equal(t, 1, strings.Count(run.rec.Body.String(), failure))
			require.Empty(t, run.billingRepo.commands)
			require.Empty(t, run.usageRepo.created)
		})
		t.Run(endpoint+"/prewarm", func(t *testing.T) {
			run := runCompatUsageRequest(t, endpoint, "", true, claudeCacheRequest(endpoint, false, `,"prompt_cache_options":{"prewarm":true}`))
			require.Equal(t, http.StatusBadRequest, run.rec.Code)
			require.Zero(t, run.upstream.calls)
			require.Empty(t, run.billingRepo.commands)
			require.Empty(t, run.usageRepo.created)
		})
	}
}
