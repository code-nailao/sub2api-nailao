//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestResponsesCodexDeveloperPrefix(t *testing.T) {
	const (
		astra = "gpt-6.3-astra"
		dev   = `{"role":"developer","content":[{"type":"input_text","text":"base","prompt_cache_breakpoint":{"mode":"explicit"}}]}`
		tools = `{"type":"additional_tools","role":"developer","tools":[{"type":"function","name":"lookup"}]}`
		user  = `{"role":"user","content":"question"}`
	)
	for _, tc := range []struct {
		name, model, input, extra, wantInstructions string
	}{
		{"client template", astra, fmt.Sprintf(`{"role":"developer","content":%q},`+user, defaultCodexSynthInstructions(astra)), "", ""},
		{"tools then marked prefix", "gpt-6.2-sol", tools + "," + dev + "," + user, `,"prompt_cache_options":{"mode":"explicit","ttl":"12h"}`, ""},
		{"mapped snapshot", "gpt-6.3-astra-2026-12-11", dev + "," + user, `,"instructions":" "`, ""},
		{"history", "gpt-6.2-astra", dev + "," + user + `,{"role":"assistant","content":"answer"},` + user, "", ""},
		{"explicit instructions", astra, dev + "," + user, `,"instructions":"keep"`, "keep"},
		{"user first", astra, user + "," + dev, "", ""},
		{"later media", astra, user + `,{"role":"user","content":[{"type":"input_video_reference","execution":"client","video_id":"clip"}]}`, "", defaultCodexSynthInstructions(astra)},
		{"continuation without prefix", astra, user, `,"previous_response_id":"resp_previous"`, defaultCodexSynthInstructions(astra)},
		{"tools only prefix", astra, tools + "," + user, "", ""},
		{"empty prefix", astra, `{"role":"developer","content":[{"type":"input_text","text":" "}]},` + user, "", defaultCodexSynthInstructions(astra)},
		{"older target", "gpt-5.4", dev + "," + user, "", defaultCodexSynthInstructions("gpt-5.4")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := instructionsEchoOAuthAccount(false)
			account.Credentials["model_mapping"] = map[string]any{"public-alias": tc.model}
			up := instructionsEchoUpstream("null")
			body := `{"model":"public-alias","stream":true,"input":[` + tc.input + `]` + tc.extra + `}`
			_, _, err := instructionsEchoForward(t, account, up, body)
			require.NoError(t, err)
			require.Len(t, up.requests, 1)
			// The response echo is restored to the client's value. Inspect the actual request.
			wire := gjson.ParseBytes(up.lastBody)
			instructions := wire.Get("instructions")
			require.Equal(t, gjson.String, instructions.Type)
			require.Equal(t, len(tc.wantInstructions), len(instructions.Str))
			require.Equal(t, tc.wantInstructions, instructions.Str)
			expected := gjson.Get(body, "input").Array()
			actual := wire.Get("input").Array()
			if tc.name == "user first" || tc.name == "tools only prefix" {
				position := 0
				if tc.name == "tools only prefix" {
					position = 1
				}
				require.Len(t, actual, len(expected)+1)
				require.Equal(t, "developer", actual[position].Get("role").Str)
				require.Equal(t, defaultCodexSynthInstructions(tc.model), actual[position].Get("content.0.text").Str)
				actual = append(actual[:position], actual[position+1:]...)
			}
			require.Len(t, actual, len(expected))
			for i := range expected {
				require.JSONEq(t, expected[i].Raw, actual[i].Raw)
			}
			require.Equal(t, gjson.Get(body, "prompt_cache_options.ttl").Str, wire.Get("prompt_cache_options.ttl").Str)
		})
	}
}

func TestResponsesCodexDeveloperPrefixTransports(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const model = "gpt-6.3-astra"
	const input = `[{"role":"developer","content":"base"},{"role":"user","content":"question"}]`
	for _, mode := range []string{"lite", "compact", "api-key", "passthrough"} {
		t.Run(mode, func(t *testing.T) {
			path := "/v1/responses"
			if mode == "compact" {
				path += "/compact"
			}
			body := []byte(fmt.Sprintf(`{"model":%q,"stream":%t,"input":%s}`, model, mode != "compact", input))
			c, _ := newAstraCompatibilityContext(path, body)
			c.Request.Header.Set("User-Agent", "codex_cli_rs/0.177.3")
			if mode == "lite" {
				c.Request.Header.Set(responsesLiteHeader, "true")
			}
			account := instructionsEchoOAuthAccount(mode == "passthrough")
			if mode == "api-key" {
				account = newOpenAIImageGenerationControlTestAccount()
			}
			up := &httpUpstreamRecorder{resp: cacheFixtureResponse(mode != "compact", true)}
			svc := newOpenAIImageGenerationControlTestService(up)
			_, err := svc.Forward(t.Context(), c, account, body)
			require.NoError(t, err)
			require.Len(t, up.requests, 1)
			wire := gjson.ParseBytes(up.lastBody)
			require.JSONEq(t, input, wire.Get("input").Raw)
			instructions := wire.Get("instructions")
			switch mode {
			case "lite":
				require.Equal(t, gjson.String, instructions.Type)
				require.Empty(t, instructions.Str)
			case "compact":
				require.Equal(t, defaultCodexSynthInstructions(model), instructions.Str)
			default:
				require.False(t, instructions.Exists())
			}
		})
	}
}

func TestResponsesNativeCacheChoices(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const parts = `[{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/wav;base64,QUJD","prompt_cache_breakpoint":{"mode":"explicit","ttl":"30m"}},{"type":"input_text","text":"Describe"}]}]`
	const options = `{"mode":"explicit","ttl":"12h","prewarm":false}`
	for _, tc := range []struct {
		model, mapped      string
		oauth, passthrough bool
	}{
		{"gpt-6.3-astra", "", false, false},
		{"alias", "gpt-6.3-astra-2026-12-11", false, false},
		{"gpt-6.3-astra", "", true, false},
		{"gpt-6.3-astra", "", false, true},
		{"gpt-6.3-astra", "", true, true},
		{"gpt-5.6-sol", "", false, false},
	} {
		t.Run(fmt.Sprintf("%s/oauth=%t/pass=%t", tc.model, tc.oauth, tc.passthrough), func(t *testing.T) {
			body := []byte(fmt.Sprintf(`{"model":%q,"instructions":"inspect","input":%s,"prompt_cache_options":%s}`, tc.model, parts, options))
			up := &httpUpstreamRecorder{resp: cacheFixtureResponse(false, true)}
			svc := newOpenAIImageGenerationControlTestService(up)
			c, _ := newOpenAIImageGenerationControlTestContext(false, "compat-client")
			account := newOpenAIImageGenerationControlTestAccount()
			account.Extra = map[string]any{"openai_passthrough": tc.passthrough}
			if tc.oauth {
				account.Type = AccountTypeOAuth
				account.Credentials = map[string]any{"access_token": "fixture"}
			}
			if tc.mapped != "" {
				account.Credentials["model_mapping"] = map[string]any{tc.model: tc.mapped}
			}
			result, err := svc.Forward(context.Background(), c, account, body)
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Len(t, up.requests, 1)
			require.JSONEq(t, options, gjson.GetBytes(up.lastBody, "prompt_cache_options").Raw)
			require.JSONEq(t, parts, gjson.GetBytes(up.lastBody, "input").Raw)
		})
	}
}

func cacheFixtureResponse(stream, withUsage bool) *http.Response {
	usage := ""
	if withUsage {
		usage = `,"usage":{"input_tokens":1600,"output_tokens":0,"input_tokens_details":{"audio_tokens":40,"cached_tokens":100,"cache_write_tokens":1200,"cache_write_tokens_details":{"ttl_30m_tokens":200,"ttl_12h_tokens":1000}}}`
	}
	body := `{"id":"resp_cache","object":"response","status":"completed","output":[]` + usage + `}`
	mime := "application/json"
	if stream {
		mime = "text/event-stream"
		body = "data: {\"type\":\"response.completed\",\"response\":" + body + "}\n\n"
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{mime}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestResponsesNativeCachePrewarm(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, pass := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			for _, metered := range []bool{false, true} {
				t.Run(fmt.Sprintf("pass=%t/stream=%t/metered=%t", pass, stream, metered), func(t *testing.T) {
					up := &httpUpstreamRecorder{resp: cacheFixtureResponse(stream, metered)}
					svc := newOpenAIImageGenerationControlTestService(up)
					c, w := newOpenAIImageGenerationControlTestContext(false, "compat-client")
					account := newOpenAIImageGenerationControlTestAccount()
					account.Extra = map[string]any{"openai_passthrough": pass}
					body := []byte(fmt.Sprintf(`{"model":"gpt-6.3-astra","stream":%t,"input":"template","prompt_cache_options":{"prewarm":true,"ttl":"12h"}}`, stream))
					result, err := svc.Forward(context.Background(), c, account, body)
					require.NoError(t, err)
					require.NotNil(t, result)
					require.Len(t, up.requests, 1)
					require.True(t, gjson.GetBytes(up.lastBody, "prompt_cache_options.prewarm").Bool())
					require.Contains(t, w.Body.String(), "resp_cache")
					require.Zero(t, result.Usage.OutputTokens)
					if metered {
						u := result.Usage.billingUsageTokens()
						require.Equal(t, 300, u.InputTokens)
						require.Equal(t, 100, u.CacheReadTokens)
						require.Equal(t, 1200, u.CacheCreationTokens)
						require.Equal(t, 200, u.CacheCreation30mTokens)
						require.Equal(t, 1000, u.CacheCreation12hTokens)
					} else {
						require.False(t, openAIUsageHasTokens(&result.Usage))
					}
				})
			}
		}
	}
}

func TestResponsesNativeCachePrewarmGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, model, value string
		status             int
		pass               bool
	}{
		{"mapped-to-legacy", "gpt-5.4", `true`, 0, false},
		{"malformed", "gpt-6.3-astra", `"true"`, 0, false},
		{"timeout", "gpt-6.3-astra", `true`, 408, false},
		{"passthrough-timeout", "gpt-6.3-astra", `true`, 408, true},
		{"relay-failed", "gpt-6.3-astra", `true`, 502, false},
		{"relay-failed-passthrough", "gpt-6.3-astra", `true`, 502, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up := &httpUpstreamRecorder{resp: &http.Response{StatusCode: tc.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error":{"message":"unavailable"}}`))}}
			svc := newOpenAIImageGenerationControlTestService(up)
			c, w := newOpenAIImageGenerationControlTestContext(false, "compat-client")
			account := newOpenAIImageGenerationControlTestAccount()
			account.Extra = map[string]any{"openai_passthrough": tc.pass}
			account.Credentials["model_mapping"] = map[string]any{"gpt-6.3-astra": tc.model}
			body := []byte(`{"model":"gpt-6.3-astra","input":"template","prompt_cache_options":{"prewarm":` + tc.value + `}}`)
			_, err := svc.Forward(context.Background(), c, account, body)
			require.Error(t, err)
			var failover *UpstreamFailoverError
			if errors.As(err, &failover) {
				require.False(t, failover.ShouldRetryNextAccount())
				require.False(t, failover.RetryableOnSameAccount)
			}
			if tc.status == 0 {
				require.Empty(t, up.requests)
				require.Equal(t, 400, w.Code)
			} else {
				require.Len(t, up.requests, 1)
				require.Equal(t, "false", w.Header().Get("x-should-retry"))
			}
		})
	}
}

func TestResponsesNativeCachePreservesSystemBoundaryOnlyOnce(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, message := range []string{
		`{"role":"system","content":[{"type":"input_text","text":"stable reference","prompt_cache_breakpoint":{"mode":"explicit","ttl":"12h"}}]}`,
		`{"role":"system","content":"stable reference","prompt_cache_breakpoint":{"mode":"explicit"}}`,
	} {
		for _, extra := range []string{"", `,"instructions":"work"`} {
			body := []byte(`{"model":"gpt-6.3-astra","prompt_cache_options":{"mode":"explicit"},"input":[` + message + `,{"role":"user","content":"inspect"}]` + extra + `}`)
			up := &httpUpstreamRecorder{resp: cacheFixtureResponse(false, true)}
			svc := newOpenAIImageGenerationControlTestService(up)
			c, _ := newOpenAIImageGenerationControlTestContext(false, "compat-client")
			_, err := svc.Forward(t.Context(), c, instructionsEchoOAuthAccount(false), body)
			require.NoError(t, err)
			require.Len(t, up.requests, 1)
			wire := gjson.ParseBytes(up.lastBody)
			require.JSONEq(t, strings.Replace(gjson.GetBytes(body, "input").Raw, `"system"`, `"developer"`, 1), wire.Get("input").Raw)
			require.Equal(t, gjson.String, wire.Get("instructions").Type)
			require.Equal(t, gjson.GetBytes(body, "instructions").Str, wire.Get("instructions").Str)
		}
	}
}

func TestResponsesNativeCacheNoReplayAfterRejection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name        string
		status      int
		payload     string
		pass, oauth bool
	}{
		{"ambiguous-processing", 400, `{"error":{"message":"An error occurred while processing your request"}}`, false, false},
		{"passthrough-gateway", 502, `{"error":{"message":"unavailable"}}`, true, true},
		{"breakpoint", 400, `{"error":{"code":"invalid_parameter","message":"input[0].prompt_cache_breakpoint is not supported on this model","param":"input[0].prompt_cache_breakpoint"}}`, false, false},
		{"passthrough-breakpoint", 400, `{"error":{"code":"invalid_parameter","message":"input[0].prompt_cache_breakpoint is not supported on this model","param":"input[0].prompt_cache_breakpoint"}}`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up := &httpUpstreamRecorder{responses: []*http.Response{newOpenAIRejectedFieldTestResponse(tc.status, tc.payload), cacheFixtureResponse(false, true)}}
			svc := newOpenAIImageGenerationControlTestService(up)
			c, w := newOpenAIImageGenerationControlTestContext(false, "compat-client")
			account := newOpenAIImageGenerationControlTestAccount()
			account.Extra = map[string]any{"openai_passthrough": tc.pass}
			if tc.oauth {
				account.Type = AccountTypeOAuth
				account.Credentials = map[string]any{"access_token": "fixture"}
			}
			body := []byte(`{"model":"gpt-6.3-astra","instructions":"inspect","prompt_cache_options":{"mode":"explicit","prewarm":true},"input":[{"type":"message","role":"developer","content":"prefix","prompt_cache_breakpoint":{"mode":"explicit"}}]}`)
			_, err := svc.Forward(t.Context(), c, account, body)
			require.Error(t, err)
			require.Len(t, up.requests, 1)
			var failover *UpstreamFailoverError
			if errors.As(err, &failover) {
				require.False(t, failover.ShouldRetryNextAccount())
				require.False(t, failover.RetryableOnSameAccount)
			}
			if !strings.Contains(tc.name, "breakpoint") {
				require.Equal(t, "false", w.Header().Get("x-should-retry"))
			}
		})
	}
}

func TestResponsesNativeCacheBreakdownAcrossChatBridge(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			body := []byte(fmt.Sprintf(`{"model":"gpt-6.3-astra","stream":%t,"stream_options":{"include_usage":true},"prompt_cache_options":{"mode":"explicit","ttl":"12h"},"messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"QUJD","format":"wav"},"prompt_cache_breakpoint":{"mode":"explicit"}}]}]}`, stream))
			up := &httpUpstreamRecorder{resp: cacheFixtureResponse(true, true)}
			svc := newOpenAIImageGenerationControlTestService(up)
			c, w := newAstraCompatibilityContext("/v1/chat/completions", body)
			result, err := svc.ForwardAsChatCompletions(t.Context(), c, newOpenAIImageGenerationControlTestAccount(), body, "", "")
			require.NoError(t, err)
			require.Len(t, up.requests, 1)
			require.Equal(t, "12h", gjson.GetBytes(up.lastBody, "prompt_cache_options.ttl").Str)
			require.Equal(t, "explicit", gjson.GetBytes(up.lastBody, "input.0.content.0.prompt_cache_breakpoint.mode").Str)
			require.Equal(t, 200, result.Usage.CacheCreation30mInputTokens)
			require.Equal(t, 1000, result.Usage.CacheCreation12hInputTokens)
			var details gjson.Result
			for _, line := range strings.Split(w.Body.String(), "\n") {
				if candidate := gjson.Get(strings.TrimPrefix(line, "data: "), "usage.prompt_tokens_details"); candidate.IsObject() {
					details = candidate
				}
			}
			require.Equal(t, int64(40), details.Get("audio_tokens").Int())
			require.JSONEq(t, `{"ttl_30m_tokens":200,"ttl_12h_tokens":1000}`, details.Get("cache_write_tokens_details").Raw)
		})
	}
}

func TestSourcesExplicitBreakpointContract(t *testing.T) {
	for _, marker := range []string{`{"mode":"explicit"}`, `{"ttl":"30m"}`} {
		body := []byte(`{"model":"gpt-6.3-astra","instructions":"inspect","prompt_cache_key":"fixture","input":[{"role":"user","internal_chat_message_metadata_passthrough":true,"content":[{"type":"input_text","text":"prefix","prompt_cache_breakpoint":` + marker + `}]}]}`)
		for _, transport := range oauthCompatNormalizeCases() {
			wire, _, err := transport.normalize(body)
			require.NoError(t, err, transport.name)
			require.JSONEq(t, marker, gjson.GetBytes(wire, "input.0.content.0.prompt_cache_breakpoint").Raw, transport.name)
			if transport.strip {
				require.False(t, gjson.GetBytes(wire, "input.0.internal_chat_message_metadata_passthrough").Exists(), transport.name)
			}
		}
		for _, reject := range []string{
			`{"error":{"code":"invalid_parameter","message":"prompt_cache_breakpoint is not supported on this model","param":"prompt_cache_breakpoint"}}`,
			`{"error":{"code":"unknown_parameter","message":"Unknown parameter: 'input[0].content[0].prompt_cache_breakpoint'."}}`,
		} {
			_, _, changed, err := normalizeOpenAIResponsesRejectedFieldRetryBody(http.StatusBadRequest, body, []byte(reject))
			require.NoError(t, err)
			require.False(t, changed)
			up := &httpUpstreamRecorder{responses: []*http.Response{
				newOpenAIRejectedFieldTestResponse(http.StatusBadRequest, reject),
				cacheFixtureResponse(false, true),
			}}
			_, err = newOpenAIRejectedFieldTestService(up).Forward(t.Context(), newOpenAIRejectedFieldTestContext(body), newOpenAIRejectedFieldTestAccount(), body)
			require.Error(t, err)
			require.Len(t, up.bodies, 1)
			require.JSONEq(t, marker, gjson.GetBytes(up.bodies[0], "input.0.content.0.prompt_cache_breakpoint").Raw)
		}
	}
}
