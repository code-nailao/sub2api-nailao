//go:build unit

package handler

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const (
	audioStreamRequest = `{"model":"public-alias","stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"describe"},{"type":"input_audio","audio_url":"data:audio/wav;base64,QUJD"}]}]}`
	audioTextRequest   = `{"model":"public-alias","input":"Explain input_audio and codex_unsupported_capability"}`
	audioGenericEN     = `{"error":{"type":"invalid_request_error","code":"codex_unsupported_capability","param":"input","message":"User codex supports text, image, and file input. Remove unsupported content or use an API key instead."}}`
	audioGenericZH     = `{"error":{"type":"invalid_request_error","code":"codex_unsupported_capability","message":"codex 暂不支持音频或视频输入"}}`
	audioExact         = `{"error":{"type":"invalid_request_error","code":"codex_unsupported_capability","param":"input[0].content[1].type","message":"Unsupported input type: input_audio"}}`
)

func audioStreamSuccess() *http.Response {
	return capabilityReply(http.StatusOK, "text/event-stream", "data: {\"type\":\"response.completed\",\"response\":"+astraProSuccessResponse+"}\n\n")
}

func requireAudioAccountsUnchanged(t *testing.T, repo *grokCredentialHandlerRepo) {
	t.Helper()
	repo.mu.Lock()
	defer repo.mu.Unlock()
	require.Empty(t, repo.setErrorIDs)
	require.Empty(t, repo.setTempIDs)
	require.Empty(t, repo.rateLimitIDs)
	require.Empty(t, repo.updateExtraIDs)
}

func TestSourcesResponsesCapabilityAudioNoReplay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withPart := func(part string) string {
		return strings.Replace(audioStreamRequest, `]}]}`, `,`+part+`]}]}`, 1)
	}
	for _, tc := range []struct {
		name, request, reply string
	}{
		{"accepted input list", audioStreamRequest, audioGenericEN},
		{"combined audio and video", audioStreamRequest, audioGenericZH},
		{"pool retry on 400", audioStreamRequest, audioGenericZH},
		{"transient wording with usage", audioStreamRequest, `{"usage":{"input_tokens":1},"error":{"type":"invalid_request_error","code":"codex_unsupported_capability","message":"An error occurred while processing your request"}}`},
		{"code alone", audioStreamRequest, `{"error":{"code":"codex_unsupported_capability"}}`},
		{"unrelated", audioStreamRequest, `{"error":{"type":"invalid_request_error","code":"codex_unsupported_capability","message":"Invalid tool choice"}}`},
		{"invalid data", audioStreamRequest, `{"error":{"type":"invalid_request_error","code":"codex_unsupported_capability","message":"input_audio 缺少有效的 audio_url 或音频数据，无法转发","param":"input"}}`},
		{"index points to text", audioStreamRequest, strings.Replace(audioExact, "content[1]", "content[0]", 1)},
		{"missing input index", audioStreamRequest, strings.Replace(audioExact, "input[0]", "input[1]", 1)},
		{"missing part index", audioStreamRequest, strings.Replace(audioExact, "content[1]", "content[2]", 1)},
		{"audio and image", withPart(`{"type":"input_image","image_url":"data:image/png;base64,QUJD"}`), audioGenericEN},
		{"audio and video", withPart(`{"type":"input_video_reference","execution":"client","video_id":"clip"}`), audioGenericZH},
		{"two audio parts", withPart(`{"type":"input_audio","audio_url":"data:audio/wav;base64,REVG"}`), audioGenericEN},
		{"text only", audioTextRequest, audioExact},
		{"streaming text only", `{"model":"public-alias","stream":true,"input":"input_audio"}`, audioGenericZH},
		{"reported usage", audioStreamRequest, `{"usage":{"input_tokens":1},` + audioExact[1:]},
		{"reported output", audioStreamRequest, `{"output":[],` + audioExact[1:]},
		{"partial read", audioStreamRequest, audioExact},
		{"turn state", audioStreamRequest, audioExact},
	} {
		for _, pass := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/passthrough=%t", tc.name, pass), func(t *testing.T) {
				reply := capabilityReply(http.StatusBadRequest, "application/json", tc.reply)
				if tc.name == "partial read" {
					reply.Body = io.NopCloser(io.MultiReader(strings.NewReader(tc.reply), iotest.ErrReader(io.ErrUnexpectedEOF)))
				}
				up := newAstraProCapturedUpstream(reply, audioStreamSuccess(), astra200())
				accounts := astraChatCompatibilityAccounts(true, true)
				accounts[0].Extra["openai_passthrough"] = pass
				if tc.name == "pool retry on 400" {
					accounts[0].Credentials["pool_mode"] = true
					accounts[0].Credentials["pool_mode_retry_status_codes"] = []any{400}
				}
				h, repo := newSolToolsFailoverHandler(t, accounts, up)
				c, rec := newAstraProFailoverContext(t, tc.request)
				if tc.name == "turn state" {
					c.Request.Header.Set("x-codex-turn-state", "fixture")
				}
				h.Responses(c)
				_, ids, bodies := up.snapshot()
				require.Equal(t, []int64{1}, ids)
				requireCapabilityWire(t, tc.request, bodies[0])
				require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
				if tc.name == "streaming text only" {
					require.Empty(t, rec.Header().Get("X-Should-Retry"))
				}
				if tc.request == audioStreamRequest && tc.name != "turn state" {
					require.Equal(t, "false", rec.Header().Get("X-Should-Retry"))
				}
				if tc.reply == audioGenericEN || tc.reply == audioGenericZH {
					if pass {
						// Default passthrough errors hide provider details.
						require.Equal(t, "upstream_error", gjson.GetBytes(rec.Body.Bytes(), "error.type").Str)
						require.NotContains(t, rec.Body.String(), "codex_unsupported_capability")
					} else {
						require.Equal(t, "codex_unsupported_capability", gjson.GetBytes(rec.Body.Bytes(), "error.code").Str)
						require.Equal(t, gjson.Get(tc.reply, "error.message").Str, gjson.GetBytes(rec.Body.Bytes(), "error.message").Str)
					}
				}

				// Independent requests must still reach the same route after the rejection.
				requireCapabilitySuccess(t, h, audioStreamRequest, audioTextRequest)
				_, ids, bodies = up.snapshot()
				require.Equal(t, []int64{1, 1, 1}, ids)
				requireCapabilityWire(t, audioStreamRequest, bodies[1])
				requireCapabilityWire(t, audioTextRequest, bodies[2])
				requireAudioAccountsUnchanged(t, repo)
			})
		}
	}
}

func TestSourcesResponsesCapabilityAudioFailedStream(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const bareError = "data: {\"type\":\"error\",\"code\":\"codex_unsupported_capability\",\"message\":\"Please retry\"}\n\n"
	const delta = "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n"
	for _, tc := range []struct{ name, prefix, failure string }{
		{"failed before output", "", audioGenericEN},
		{"bare error", bareError, audioGenericEN},
		{"failed after output", delta, audioGenericZH},
		{"untyped failure", "", `{"error":{"code":"codex_unsupported_capability","message":"Unsupported input type: input_audio"}}`},
		{"untyped failure with usage", "", `{"usage":{"input_tokens":1},"error":{"code":"codex_unsupported_capability","message":"codex 暂不支持音频或视频输入"}}`},
	} {
		for _, pass := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/passthrough=%t", tc.name, pass), func(t *testing.T) {
				frame := tc.prefix + "data: " + `{"type":"response.failed","response":{"id":"resp_failed","status":"failed",` + tc.failure[1:] + "}\n\n"
				up := newAstraProCapturedUpstream(capabilityReply(http.StatusOK, "text/event-stream", frame), audioStreamSuccess())
				accounts := astraChatCompatibilityAccounts(true, true)
				accounts[0].Extra["openai_passthrough"] = pass
				h, repo := newSolToolsFailoverHandler(t, accounts, up)
				c, rec := newAstraProFailoverContext(t, audioStreamRequest)
				h.Responses(c)
				_, ids, _ := up.snapshot()
				require.Equal(t, []int64{1}, ids, rec.Body.String())
				if tc.prefix == bareError && !pass {
					require.Contains(t, rec.Body.String(), `"type":"error"`)
					require.Contains(t, rec.Body.String(), "codex_unsupported_capability")
				} else {
					require.Contains(t, rec.Body.String(), `"type":"response.failed"`)
				}
				require.NotContains(t, rec.Body.String(), "resp_astra")
				if tc.prefix == delta {
					require.Contains(t, rec.Body.String(), "partial")
				}
				requireCapabilitySuccess(t, h, audioStreamRequest)
				_, ids, _ = up.snapshot()
				require.Equal(t, []int64{1, 1}, ids)
				requireAudioAccountsUnchanged(t, repo)
			})
		}
	}
}

func TestSourcesResponsesCapabilityAudioSwitchBudget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	up := newAstraProCapturedUpstream(capabilityReply(http.StatusBadRequest, "application/json", audioExact), audioStreamSuccess())
	h, repo := newSolToolsFailoverHandler(t, astraChatCompatibilityAccounts(true, true), up)
	h.maxAccountSwitches = 0
	c, rec := newAstraProFailoverContext(t, audioStreamRequest)
	h.Responses(c)
	_, ids, _ := up.snapshot()
	require.Equal(t, []int64{1}, ids)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "invalid_request_error", gjson.GetBytes(rec.Body.Bytes(), "error.type").Str)
	require.Contains(t, gjson.GetBytes(rec.Body.Bytes(), "error.message").Str, "input_audio")
	requireAudioAccountsUnchanged(t, repo)
}

func TestSourcesResponsesCapabilityAudioExactRejection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, pass := range []bool{false, true} {
		t.Run(fmt.Sprintf("passthrough=%t", pass), func(t *testing.T) {
			up := newAstraProCapturedUpstream(capabilityReply(http.StatusBadRequest, "application/json", audioExact), audioStreamSuccess(), audioStreamSuccess(), astra200())
			accounts := astraChatCompatibilityAccounts(true, false, true)
			accounts[0].Extra["openai_passthrough"] = pass
			h, repo := newSolToolsFailoverHandler(t, accounts, up)
			requireCapabilitySuccess(t, h, audioStreamRequest, audioStreamRequest, audioTextRequest)
			_, ids, bodies := up.snapshot()
			require.Equal(t, []int64{1, 3, 3, 1}, ids, "preserve native audio, skip Chat fallback and leave text eligible")
			for _, wire := range bodies[:3] {
				requireCapabilityWire(t, audioStreamRequest, wire)
				require.True(t, gjson.GetBytes(wire, "stream").Bool())
			}
			requireAudioAccountsUnchanged(t, repo)
		})
	}
}
