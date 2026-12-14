//go:build unit

package handler

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAstraResponsesChatCompatibilitySwitchesBeforeSending(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const body = `{"model":"public-alias","input":[{"role":"user","content":[{"type":"input_text","text":"Describe both the image and audio"},{"type":"input_image","image_url":"https://example.invalid/image.jpg"},{"type":"input_audio","audio_url":"data:audio/pcm;base64,AAAAAA==","format":{"type":"audio/pcm","sample_rate":16000}}]}],"stream":false}`
	const answer = `{"id":"resp_test","model":"gpt-6.3-astra","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1}}`

	for _, path := range []string{"/v1/responses", "/v1/chat/completions"} {
		t.Run(path, func(t *testing.T) {
			contentType, response := "application/json", answer
			if path == "/v1/chat/completions" {
				contentType = "text/event-stream"
				response = "data: {\"type\":\"response.completed\",\"response\":" + answer + "}\n\n"
			}
			upstream := newAstraProCapturedUpstream(&http.Response{
				StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{contentType}},
				Body: io.NopCloser(strings.NewReader(response)),
			})
			h, repo := newSolToolsFailoverHandler(t, astraChatCompatibilityAccounts(false, true), upstream)
			c, rec := newAstraProFailoverContext(t, body)
			c.Request.URL.Path = path

			if path == "/v1/responses" {
				h.Responses(c)
			} else {
				h.ChatCompletions(c)
			}

			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			urls, accountIDs, bodies := upstream.snapshot()
			require.Equal(t, []int64{2}, accountIDs)
			require.Len(t, urls, 1)
			require.True(t, strings.HasSuffix(urls[0], "/v1/responses"))
			require.Equal(t, "gpt-6.3-astra", gjson.GetBytes(bodies[0], "model").String())
			require.JSONEq(t, gjson.Get(body, "input").Raw, gjson.GetBytes(bodies[0], "input").Raw)
			require.Equal(t, 2, repo.selectorCalls())
			require.Empty(t, repo.errorIDs())
			require.Empty(t, repo.rateLimitedAccountIDs())
		})
	}
}

func TestAstraResponsesChatCompatibilityExhaustionWrites400(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct{ name, endpoint, body, feature string }{
		{"video history", "/v1/responses", `{"model":"public-alias","input":[{"type":"video_metadata_call_output","call_id":"call_example","output":{}},{"role":"user","content":"hello"}]}`, "video_metadata_call_output"},
		{"clock tool", "/v1/chat/completions", `{"model":"public-alias","input":"hello","tools":[{"type":"clock"}]}`, "clock"},
		{"plain Chat prewarm", "/v1/chat/completions", `{"model":"public-alias","messages":[{"role":"user","content":"hello"}],"prompt_cache_options":{"prewarm":true}}`, "prompt_cache_options.prewarm"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := newAstraProCapturedUpstream()
			h, repo := newSolToolsFailoverHandler(t, astraChatCompatibilityAccounts(false, false), upstream)
			c, rec := newAstraProFailoverContext(t, tc.body)
			c.Request.URL.Path = tc.endpoint

			if tc.endpoint == "/v1/responses" {
				h.Responses(c)
			} else {
				h.ChatCompletions(c)
			}

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Equal(t, "invalid_request_error", gjson.GetBytes(rec.Body.Bytes(), "error.type").String())
			require.Contains(t, gjson.GetBytes(rec.Body.Bytes(), "error.message").String(), tc.feature)
			_, accountIDs, _ := upstream.snapshot()
			require.Empty(t, accountIDs)
			_, hasUpstreamError := c.Get(service.OpsUpstreamStatusCodeKey)
			require.False(t, hasUpstreamError)
			require.Empty(t, repo.errorIDs())
		})
	}
}

func TestAstraChatToResponsesInvalidAudioWrites400(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct{ name, body, message string }{
		{"malformed audio", `{"model":"public-alias","messages":[{"role":"user","content":[{"type":"text","text":"hello"},{"type":"input_audio","input_audio":{"data":"....","format":"wav"}}]}]}`, "input_audio"},
		{"malformed messages", `{"model":"public-alias","messages":"hello"}`, "messages"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := newAstraProCapturedUpstream()
			h, repo := newSolToolsFailoverHandler(t, astraChatCompatibilityAccounts(true, true), upstream)
			c, rec := newAstraProFailoverContext(t, tc.body)
			c.Request.URL.Path = "/v1/chat/completions"

			h.ChatCompletions(c)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Equal(t, "invalid_request_error", gjson.GetBytes(rec.Body.Bytes(), "error.type").String())
			require.Contains(t, gjson.GetBytes(rec.Body.Bytes(), "error.message").String(), tc.message)
			_, accountIDs, _ := upstream.snapshot()
			require.Empty(t, accountIDs)
			require.Equal(t, 1, repo.selectorCalls(), "changing accounts cannot fix invalid input")
		})
	}
}

func astraChatCompatibilityAccounts(responsesSupported ...bool) []service.Account {
	accounts := solToolsTestAccounts(responsesSupported...)
	for i := range accounts {
		accounts[i].Credentials["model_mapping"] = map[string]any{"public-alias": "gpt-6.3-astra"}
	}
	return accounts
}

func TestAstraNativeAudioSkipsTextOnlyModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const body = `{"model":"public-alias","input":[{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/wav;base64,QUJD"}]}]}`
	accounts := astraChatCompatibilityAccounts(true, true)
	accounts[0].SetUpstreamModelMetadataSnapshot(service.UpstreamModelMetadataSnapshot{Models: map[string]service.UpstreamModelMetadata{
		"gpt-6.3-astra": {ID: "gpt-6.3-astra", InputModalities: []string{"text", "image"}},
	}})
	up := newAstraProCapturedUpstream(astra200())
	h, repo := newSolToolsFailoverHandler(t, accounts, up)
	c, rec := newAstraProFailoverContext(t, body)
	h.Responses(c)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	_, ids, bodies := up.snapshot()
	require.Equal(t, []int64{2}, ids)
	require.JSONEq(t, gjson.Get(body, "input").Raw, gjson.GetBytes(bodies[0], "input").Raw)
	require.Empty(t, repo.errorIDs())
}

func TestAstraNativeRequestSkipsMappedChatBeforeSending(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct{ name, fields, path string }{
		{"video", `"input":[{"role":"user","content":[{"type":"input_video_reference","execution":"client","video_id":"clip"}]}],"tools":[{"type":"video_read","execution":"client"}]`, "input"},
		{"clock", `"input":[{"type":"clock_call","id":"cc_test","call_id":"call_clock"},{"type":"clock_call_output","id":"cco_test","call_id":"call_clock","output":"now"}]`, "input"},
		{"prewarm", `"input":"prefix","prompt_cache_options":{"prewarm":true,"ttl":"12h"}`, "prompt_cache_options"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"model":"public-alias",` + tc.fields + `}`
			accounts := astraChatCompatibilityAccounts(false, true)
			accounts[0].Credentials["model_mapping"] = map[string]any{"public-alias": "gpt-4o"}
			up := newAstraProCapturedUpstream(astra200())
			h, repo := newSolToolsFailoverHandler(t, accounts, up)
			c, rec := newAstraProFailoverContext(t, body)
			h.Responses(c)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			_, ids, bodies := up.snapshot()
			require.Equal(t, []int64{2}, ids)
			require.JSONEq(t, gjson.Get(body, tc.path).Raw, gjson.GetBytes(bodies[0], tc.path).Raw)
			require.Empty(t, repo.errorIDs())
			require.Empty(t, repo.rateLimitedAccountIDs())
		})
	}
}
