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

const capabilityVideoRequest = `{"model":"public-alias","input":[{"role":"user","content":[{"type":"input_video_reference","execution":"client","video_id":"clip"}]}],"tools":[{"type":"video_read","execution":"client"}]}`
const capabilityAudioRequest = `{"model":"public-alias","input":[{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/wav;base64,QUJD"}]}]}`
const capabilityVideoRejected = `{"error":{"type":"invalid_request_error","message":"Unsupported tool type: video_read"}}`
const capabilityOptionsRejected = `{"error":{"type":"invalid_request_error","code":"unsupported_parameter","message":"Unsupported parameter: 'prompt_cache_options'.","param":"prompt_cache_options"}}`
const capabilityBreakpointRejected = `{"error":{"type":"invalid_request_error","code":"invalid_parameter","message":"prompt_cache_breakpoint is not supported on this model","param":"prompt_cache_breakpoint"}}`

func capabilityReply(status int, contentType, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{contentType}}, Body: io.NopCloser(strings.NewReader(body))}
}

func requireCapabilitySuccess(t *testing.T, h *OpenAIGatewayHandler, requests ...string) {
	t.Helper()
	for _, body := range requests {
		c, rec := newAstraProFailoverContext(t, body)
		h.Responses(c)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), "resp_astra")
		require.NotContains(t, rec.Body.String(), "Unsupported tool")
	}
}

func requireCapabilityWire(t *testing.T, request string, wire []byte) {
	t.Helper()
	for _, field := range []string{"tools", "input", "prompt_cache_options", "prompt_cache_breakpoint"} {
		if expected := gjson.Get(request, field); expected.Exists() {
			require.JSONEq(t, expected.Raw, gjson.GetBytes(wire, field).Raw, field)
		}
	}
}

func TestSourcesResponsesCapabilitySwitchAndRemember(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const text = `{"model":"public-alias","input":"Explain video_read and input_video_reference"}`
	for _, stream := range []bool{false, true} {
		for _, pass := range []bool{false, true} {
			t.Run(fmt.Sprintf("stream=%t/passthrough=%t", stream, pass), func(t *testing.T) {
				video := fmt.Sprintf(`{"stream":%t,`, stream) + capabilityVideoRequest[1:]
				success := func() *http.Response {
					if !stream {
						return astra200()
					}
					return capabilityReply(200, "text/event-stream", "data: {\"type\":\"response.completed\",\"response\":"+astraProSuccessResponse+"}\n\n")
				}
				up := newAstraProCapturedUpstream(capabilityReply(400, "application/json", capabilityVideoRejected), success(), success(), astra200(), astra200())
				accounts := astraChatCompatibilityAccounts(true, true)
				for i := range accounts {
					accounts[i].Extra["openai_passthrough"] = pass
				}
				h, repo := newSolToolsFailoverHandler(t, accounts, up)
				requireCapabilitySuccess(t, h, video, video, capabilityAudioRequest, text)
				_, ids, bodies := up.snapshot()
				require.Equal(t, []int64{1, 2, 2, 1, 1}, ids)
				for _, wire := range bodies[:3] {
					requireCapabilityWire(t, video, wire)
				}
				requireCapabilityWire(t, capabilityAudioRequest, bodies[3])
				require.Empty(t, repo.errorIDs())
				require.Empty(t, repo.rateLimitedAccountIDs())
			})
		}
	}
}

func TestSourcesResponsesCapabilityIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const clock = `{"model":"public-alias","input":"test","tools":[{"type":"clock"}]}`
	const clockRejected = `{"error":{"type":"invalid_request_error","message":"Unsupported tool type: clock"}}`
	const audioRejected = `{"error":{"type":"invalid_request_error","message":"Unsupported input type: input_audio"}}`
	const marked = `{"model":"public-alias","input":[{"role":"user","content":[{"type":"input_text","text":"prefix","prompt_cache_breakpoint":{"mode":"explicit"}}]}],"prompt_cache_options":{"mode":"explicit","ttl":"12h"}}`
	mixed := strings.Replace(capabilityVideoRequest, `"tools":[`, `"tools":[{"type":"clock"},`, 1)
	optionsOnly := strings.Replace(marked, `,"prompt_cache_breakpoint":{"mode":"explicit"}`, "", 1)
	breakpointOnly := strings.Replace(marked, `,"prompt_cache_options":{"mode":"explicit","ttl":"12h"}`, "", 1)
	for _, tc := range []struct {
		name, first, repeat, unaffected, rejection string
		oauth                                      bool
	}{
		{"mixed tools", mixed, clock, capabilityVideoRequest, clockRejected, false},
		{"breakpoint", marked, marked, optionsOnly, capabilityBreakpointRejected, false},
		{"options", marked, optionsOnly, breakpointOnly, capabilityOptionsRejected, false},
		{"audio", capabilityAudioRequest, capabilityAudioRequest, capabilityVideoRequest, audioRejected, false},
		{"oauth video", capabilityVideoRequest, capabilityVideoRequest, capabilityAudioRequest, capabilityVideoRejected, true},
		{"oauth audio", capabilityAudioRequest, capabilityAudioRequest, capabilityVideoRequest, audioRejected, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up := newAstraProCapturedUpstream(capabilityReply(400, "application/json", tc.rejection), astra200(), astra200(), astra200())
			var h *OpenAIGatewayHandler
			if tc.oauth {
				h = newOpenAIResponsesFailoverTestHandler(t, up)
				tc.first = strings.Replace(tc.first, "public-alias", "gpt-6.3-astra", 1)
				tc.repeat = strings.Replace(tc.repeat, "public-alias", "gpt-6.3-astra", 1)
				tc.unaffected = strings.Replace(tc.unaffected, "public-alias", "gpt-6.3-astra", 1)
			} else {
				h, _ = newSolToolsFailoverHandler(t, astraChatCompatibilityAccounts(true, true), up)
			}
			requireCapabilitySuccess(t, h, tc.first, tc.repeat, tc.unaffected)
			_, ids, bodies := up.snapshot()
			require.Equal(t, []int64{1, 2, 2, 1}, ids)
			for i, body := range []string{tc.first, tc.first, tc.repeat, tc.unaffected} {
				requireCapabilityWire(t, body, bodies[i])
			}
		})
	}
}

func TestSourcesResponsesCapabilitySkipLossyCacheFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const request = `{"model":"public-alias","input":"prefix","prompt_cache_options":{"mode":"explicit","ttl":"12h"}}`
	accounts := astraChatCompatibilityAccounts(true, true, true)
	accounts[1].Credentials["model_mapping"] = map[string]any{"public-alias": "gpt-5.4"}
	up := newAstraProCapturedUpstream(capabilityReply(400, "application/json", capabilityOptionsRejected), astra200())
	h, repo := newSolToolsFailoverHandler(t, accounts, up)
	requireCapabilitySuccess(t, h, request)
	_, ids, bodies := up.snapshot()
	require.Equal(t, []int64{1, 3}, ids, "the middle account strips cache options and must not receive the request")
	for _, wire := range bodies {
		require.Equal(t, "gpt-6.3-astra", gjson.GetBytes(wire, "model").Str)
		requireCapabilityWire(t, request, wire)
	}
	require.Empty(t, repo.errorIDs())
	require.Empty(t, repo.rateLimitedAccountIDs())
}

func TestSourcesResponsesCapabilityNoBreakpointReplay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const marked = `{"model":"public-alias","input":"prefix","prompt_cache_breakpoint":{"mode":"explicit"}}`
	const invalid = `{"error":{"type":"invalid_request_error","code":"invalid_parameter","message":"Invalid breakpoint value","param":"prompt_cache_breakpoint"}}`
	prewarm := `{"prompt_cache_options":{"mode":"explicit","ttl":"12h","prewarm":true},` + marked[1:]
	for _, tc := range []struct{ name, request, reply string }{
		{"explicit without options", marked, invalid},
		{"explicit with reported usage", marked, `{"usage":{"input_tokens":1},` + capabilityBreakpointRejected[1:]},
		{"prewarm", prewarm, capabilityBreakpointRejected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up := newAstraProCapturedUpstream(capabilityReply(400, "application/json", tc.reply), astra200())
			h, _ := newSolToolsFailoverHandler(t, astraChatCompatibilityAccounts(true, true), up)
			c, rec := newAstraProFailoverContext(t, tc.request)
			h.Responses(c)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			_, ids, bodies := up.snapshot()
			require.Equal(t, []int64{1}, ids, "do not strip the breakpoint or replay on another account")
			requireCapabilityWire(t, tc.request, bodies[0])
			requireCapabilitySuccess(t, h, marked)
			_, ids, bodies = up.snapshot()
			require.Equal(t, []int64{1, 1}, ids)
			requireCapabilityWire(t, marked, bodies[1])
		})
	}
}

func TestSourcesResponsesCapabilityNoReplay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, body, rejected string
	}{
		{"generic", capabilityVideoRequest, `{"error":{"type":"invalid_request_error","message":"Bad request"}}`},
		{"not declared", `{"model":"public-alias","input":"a video_read example"}`, capabilityVideoRejected},
		{"usage reported", capabilityVideoRequest, `{"usage":{"input_tokens":1},` + capabilityVideoRejected[1:]},
		{"file", `{"model":"public-alias","input":[{"role":"user","content":[{"type":"input_video_reference","execution":"server","file_id":"file_clip"}]}],"tools":[{"type":"video_read","execution":"server"}]}`, capabilityVideoRejected},
		{"turn state", capabilityVideoRequest, capabilityVideoRejected},
		{"short read", capabilityVideoRequest, capabilityVideoRejected},
		{"length mismatch", capabilityVideoRequest, capabilityVideoRejected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rejected := capabilityReply(400, "application/json", tc.rejected)
			switch tc.name {
			case "short read":
				// Valid JSON alone cannot prove that the entire response was received.
				rejected.Body = io.NopCloser(io.MultiReader(strings.NewReader(tc.rejected), iotest.ErrReader(io.ErrUnexpectedEOF)))
			case "length mismatch":
				rejected.ContentLength = int64(len(tc.rejected) + 1)
			}
			up := newAstraProCapturedUpstream(rejected, astra200())
			h, _ := newSolToolsFailoverHandler(t, astraChatCompatibilityAccounts(true, true), up)
			c, rec := newAstraProFailoverContext(t, tc.body)
			if tc.name == "turn state" {
				c.Request.Header.Set("x-codex-turn-state", "fixture-turn")
			}
			h.Responses(c)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			_, ids, _ := up.snapshot()
			require.Equal(t, []int64{1}, ids)
			requireCapabilitySuccess(t, h, capabilityVideoRequest)
			_, ids, _ = up.snapshot()
			require.Equal(t, []int64{1, 1}, ids, "an ambiguous or state-bound rejection must not poison later requests")
		})
	}
}

func TestSourcesResponsesCapabilitySwitchLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	up := newAstraProCapturedUpstream(capabilityReply(400, "application/json", capabilityVideoRejected), astra200())
	h, _ := newSolToolsFailoverHandler(t, astraChatCompatibilityAccounts(true, true), up)
	h.maxAccountSwitches = 0
	c, rec := newAstraProFailoverContext(t, capabilityVideoRequest)
	h.Responses(c)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	_, ids, _ := up.snapshot()
	require.Equal(t, []int64{1}, ids)
}

func TestSourcesResponsesCapabilityBoundContinuation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	up := newAstraProCapturedUpstream(astra200(), capabilityReply(400, "application/json", capabilityVideoRejected), astra200())
	h, _ := newSolToolsFailoverHandler(t, astraChatCompatibilityAccounts(true, true), up)
	c, rec := newAstraProFailoverContext(t, `{"model":"public-alias","input":"test"}`)
	h.Responses(c)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	parent := gjson.GetBytes(rec.Body.Bytes(), "id").Str
	require.NotEmpty(t, parent)
	c, rec = newAstraProFailoverContext(t, fmt.Sprintf(`{"previous_response_id":%q,`, parent)+capabilityVideoRequest[1:])
	h.Responses(c)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	_, ids, bodies := up.snapshot()
	require.Equal(t, []int64{1, 1}, ids)
	require.Equal(t, parent, gjson.GetBytes(bodies[1], "previous_response_id").Str)
}

func TestSourcesResponsesCapabilityExhaustion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const limited = `{"error":{"type":"rate_limit_error","message":"Rate limit exceeded"}}`
	for _, tc := range []struct {
		name                string
		first, second, want int
		wantType            string
	}{
		{"no compatible route", 400, 400, 400, "invalid_request_error"},
		{"compatible route at capacity", 429, 400, 429, "rate_limit_error"},
		{"fallback at capacity", 400, 429, 429, "rate_limit_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := func(status int) *http.Response {
				payload := capabilityVideoRejected
				if status == http.StatusTooManyRequests {
					payload = limited
				}
				return capabilityReply(status, "application/json", payload)
			}
			up := newAstraProCapturedUpstream(response(tc.first), response(tc.second))
			h, repo := newSolToolsFailoverHandler(t, astraChatCompatibilityAccounts(true, true), up)
			c, rec := newAstraProFailoverContext(t, capabilityVideoRequest)
			h.Responses(c)
			_, ids, _ := up.snapshot()
			require.Equal(t, []int64{1, 2}, ids)
			require.Equal(t, tc.want, rec.Code, rec.Body.String())
			require.Equal(t, tc.wantType, gjson.GetBytes(rec.Body.Bytes(), "error.type").Str)
			if tc.want == http.StatusBadRequest {
				require.Contains(t, rec.Body.String(), "video")
				require.Empty(t, repo.errorIDs())
				require.Empty(t, repo.rateLimitedAccountIDs())
				c, rec = newAstraProFailoverContext(t, capabilityVideoRequest)
				h.Responses(c)
				require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
				_, ids, _ = up.snapshot()
				require.Equal(t, []int64{1, 2}, ids, "both accounts are known incompatible")
			}
		})
	}
}
