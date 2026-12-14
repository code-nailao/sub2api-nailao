//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIResponsesChatOnlyAvoidsLossyDispatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const pcm = `{"type":"input_audio","audio_url":"data:audio/pcm;base64,AAAAAA==","format":{"type":"audio/pcm","sample_rate":16000}}`
	const file = `{"type":"input_audio","file_id":"file_example"}`
	const wav = `{"type":"input_audio","audio_url":"data:audio/wav;base64,QUJD"}`
	for _, tc := range []struct{ name, fields, feature string }{
		{"video tool", `"input":"hello","tools":[{"type":"video_read","execution":"client"}]`, "video_read"},
		{"additional clock tool", `"input":[{"type":"additional_tools","tools":[{"type":"clock"}]},{"role":"user","content":"hello"}]`, "clock"},
		{"video reference", `"input":[{"role":"user","content":[{"type":"input_text","text":"hello"},{"type":"input_video_reference","execution":"server","file_id":"file_example"}]}]`, "video input"},
		{"video metadata history", `"input":[{"type":"video_metadata_call_output","call_id":"call_example","output":{}}]`, "video_metadata_call_output"},
		{"video read history", `"input":[{"type":"video_read_call","call_id":"call_example","compression":0.05}]`, "video_read_call"},
		{"clock history", `"input":[{"type":"clock_call_output","call_id":"call_example","output":"now"}]`, "clock_call_output"},
		{"time reminder", `"input":[{"type":"current_time_reminder"}]`, "current_time_reminder"},
		{"deadline", `"input":[{"type":"reasoning_deadline"}]`, "reasoning_deadline"},
		{"persistent after model mapping", `"input":"hello","reasoning":{"effort":"disabled"}`, "persistent reasoning"},
		{"persistent configuration update", `"input":[{"type":"configuration_update","reasoning":{"experimental":{"persistent":{"deadline":"24h"}}}}]`, "persistent reasoning"},
		{"audio file", `"input":[{"role":"user","content":[` + file + `]}]`, "input_audio"},
		{"pcm sample rate with image", `"input":[{"role":"user","content":[{"type":"input_image","image_url":"https://example.invalid/image.jpg"},` + pcm + `]}]`, "input_audio"},
		{"other inline audio", `"input":[{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/ogg;base64,QUJD"}]}]`, "input_audio"},
		{"tool output audio file", `"input":[{"type":"function_call_output","call_id":"call_example","output":[` + file + `]}]`, "input_audio"},
		{"tool content inline audio", `"input":[{"type":"function_call_output","call_id":"call_example","content":[` + wav + `]}]`, "input_audio"},
		{"cache mode", `"input":"hello","prompt_cache_options":{"mode":"explicit"}`, "prompt_cache_options"},
		{"cache duration", `"input":"hello","prompt_cache_options":{"ttl":"12h"}`, "prompt_cache_options"},
		{"cache prewarm", `"input":"hello","prompt_cache_options":{"prewarm":true}`, "prompt_cache_options"},
		{"cache breakpoint", `"input":[{"role":"user","content":[{"type":"input_text","text":"hello","prompt_cache_breakpoint":{"mode":"explicit"}}]}]`, "prompt_cache_breakpoint"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(fmt.Sprintf(`{"model":"public-alias",%s}`, tc.fields))
			account := forceChatResponsesFallbackAccount()
			account.Credentials["model_mapping"] = map[string]any{"public-alias": "gpt-6.3-astra"}
			upstream := &httpUpstreamRecorder{}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), accountRepo: &accountRepoStub{}, httpUpstream: upstream}
			c, rec := newAstraCompatibilityContext("/v1/responses", body)

			result, err := svc.Forward(context.Background(), c, account, body)

			require.Nil(t, result)
			var failover *UpstreamFailoverError
			require.ErrorAs(t, err, &failover, rec.Body.String())
			require.Equal(t, OpenAIResponsesChatIncompatibleReason, failover.Reason)
			require.Contains(t, failover.ClientMessage, tc.feature)
			require.Equal(t, http.StatusBadRequest, failover.ClientStatusCode)
			require.True(t, failover.ShouldRetryNextAccount())
			require.False(t, failover.RetryableOnSameAccount)
			require.False(t, failover.ShouldReportAccountScheduleFailure())
			require.False(t, c.Writer.Written())
			require.Empty(t, upstream.requests)
		})
	}
}

func TestOpenAIResponsesChatFallbackPreservesRepresentableMedia(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const input = `[{"role":"user","content":[{"type":"input_text","text":"Please explain the term input_video_reference"},{"type":"input_image","image_url":"https://example.invalid/image.jpg"},{"type":"input_audio","audio_url":"data:audio/wav;base64,QUJD"},{"type":"input_audio","audio_url":"data:audio/mpeg;base64,REVG"}]}]`
	for _, endpoint := range []string{"/v1/responses", "/v1/chat/completions"} {
		t.Run(endpoint, func(t *testing.T) {
			body := []byte(`{"model":"public-alias","input":` + input + `}`)
			account := forceChatResponsesFallbackAccount()
			account.Credentials["model_mapping"] = map[string]any{"public-alias": "gpt-6.3-astra"}
			upstream := &httpUpstreamRecorder{resp: &http.Response{
				StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"id":"chat_test","model":"gpt-6.3-astra","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)),
			}}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			c, rec := newAstraCompatibilityContext(endpoint, body)

			var result *OpenAIForwardResult
			var err error
			if endpoint == "/v1/responses" {
				result, err = svc.Forward(context.Background(), c, account, body)
			} else {
				result, err = svc.ForwardAsChatCompletions(context.Background(), c, account, body, "", "")
			}

			require.NoError(t, err, rec.Body.String())
			require.NotNil(t, result)
			require.Len(t, upstream.requests, 1)
			require.Equal(t, "/v1/chat/completions", upstream.lastReq.URL.Path)
			require.Equal(t, "gpt-6.3-astra", gjson.GetBytes(upstream.lastBody, "model").String())
			const want = `[{"type":"text","text":"Please explain the term input_video_reference"},{"type":"image_url","image_url":{"url":"https://example.invalid/image.jpg"}},{"type":"input_audio","input_audio":{"data":"QUJD","format":"wav"}},{"type":"input_audio","input_audio":{"data":"REVG","format":"mp3"}}]`
			require.JSONEq(t, want, gjson.GetBytes(upstream.lastBody, "messages.0.content").Raw)
		})
	}
}

func TestOpenAIResponsesChatOnlyInvalidAudioDoesNotRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct{ name, fields string }{
		{"base64", `"audio_url":"data:audio/wav;base64,..."`},
		{"MIME", `"audio_url":"data:text/plain;base64,QUJD"`},
		{"file", `"file_id":"   "`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{"model":"gpt-6.3-astra","input":[{"role":"user","content":[{"type":"input_audio",` + tc.fields + `}]}]}`)
			upstream := &httpUpstreamRecorder{}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), accountRepo: &accountRepoStub{}, httpUpstream: upstream}
			c, rec := newAstraCompatibilityContext("/v1/responses", body)

			result, err := svc.Forward(context.Background(), c, forceChatResponsesFallbackAccount(), body)

			var failover *UpstreamFailoverError
			require.ErrorIs(t, err, apicompat.ErrInvalidInputAudio)
			require.False(t, errors.As(err, &failover))
			require.Nil(t, result)
			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.Equal(t, "invalid_request_error", gjson.GetBytes(rec.Body.Bytes(), "error.type").String())
			require.Empty(t, upstream.requests)
		})
	}
}

func TestOpenAIChatAudioBridgePreservesMediaOnResponses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const body = `{"model":"public-alias","messages":[{"role":"user","content":[{"type":"text","text":"Describe both the image and audio"},{"type":"image_url","image_url":{"url":"https://example.invalid/image.jpg"}},{"type":"input_audio","input_audio":{"data":"QUJD","format":"wav"}},{"type":"input_audio","input_audio":{"data":"REVG","format":"mp3"}}]}]}`
	const want = `[{"type":"input_text","text":"Describe both the image and audio"},{"type":"input_image","image_url":"https://example.invalid/image.jpg"},{"type":"input_audio","audio_url":"data:audio/wav;base64,QUJD"},{"type":"input_audio","audio_url":"data:audio/mpeg;base64,REVG"}]`
	for _, accountType := range []string{AccountTypeAPIKey, AccountTypeOAuth} {
		t.Run(accountType, func(t *testing.T) {
			account := rawChatCompletionsTestAccount()
			account.Type = accountType
			if accountType == AccountTypeOAuth {
				account.Credentials = map[string]any{"access_token": "test-token", "chatgpt_account_id": "test-account"}
			}
			account.Credentials["model_mapping"] = map[string]any{"public-alias": "gpt-6.3-astra"}
			upstream := &httpUpstreamRecorder{err: errors.New("stop after capture")}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			c, _ := newAstraCompatibilityContext("/v1/chat/completions", []byte(body))

			_, err := svc.ForwardAsChatCompletions(context.Background(), c, account, []byte(body), "", "")

			require.Error(t, err)
			require.Len(t, upstream.requests, 1)
			require.True(t, strings.HasSuffix(upstream.lastReq.URL.Path, "/responses"))
			require.Equal(t, "gpt-6.3-astra", gjson.GetBytes(upstream.lastBody, "model").String())
			require.JSONEq(t, want, gjson.GetBytes(upstream.lastBody, "input.0.content").Raw)
		})
	}
}

func TestOpenAIChatCachePrewarmDoesNotUseAnthropic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := []byte(`{"model":"public-alias","messages":[{"role":"user","content":"hello"}],"prompt_cache_options":{"prewarm":true}}`)
	account := adaptiveProtocolTestAccount(PlatformKimi, nil)
	account.Credentials["api_protocol"] = APIProtocolAnthropic
	upstream := &httpUpstreamRecorder{}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), accountRepo: &accountRepoStub{}, httpUpstream: upstream}
	c, _ := newAstraCompatibilityContext("/v1/chat/completions", body)

	_, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body, "", "")

	var failover *UpstreamFailoverError
	require.ErrorAs(t, err, &failover)
	require.Contains(t, failover.ClientMessage, "prompt_cache_options.prewarm")
	require.False(t, c.Writer.Written())
	require.Empty(t, upstream.requests)
}

func TestOpenAIChatCachePrewarmDoesNotRetryOnRawChat(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := []byte(`{"model":"gpt-6.3-astra","messages":[{"role":"user","content":"hello"}],"prompt_cache_options":{"prewarm":true}}`)
	upstream := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusNotFound, Header: http.Header{"Content-Type": []string{"application/json"}},
		Body: io.NopCloser(strings.NewReader(`{"error":{"message":"endpoint not found"}}`)),
	}}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), accountRepo: &accountRepoStub{}, httpUpstream: upstream}
	c, _ := newAstraCompatibilityContext("/v1/chat/completions", body)

	_, err := svc.ForwardAsChatCompletions(context.Background(), c, rawChatCompletionsTestAccount(), body, "", "")

	var failover *UpstreamFailoverError
	require.ErrorAs(t, err, &failover)
	require.Contains(t, failover.ClientMessage, "prompt_cache_options.prewarm")
	require.False(t, c.Writer.Written())
	require.Len(t, upstream.requests, 1)
	require.Equal(t, "/v1/responses", upstream.lastReq.URL.Path)
	require.True(t, gjson.GetBytes(upstream.lastBody, "prompt_cache_options.prewarm").Bool())
}

func TestOpenAIChatThirdPartyNativePassPreservesAudioFormat(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := []byte(`{"model":"public-alias","messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"QUJD","format":"flac"}}]}]}`)
	for _, modalities := range [][]string{nil, {"text", "audio"}} {
		account := forceChatResponsesFallbackAccount()
		account.Credentials["model_mapping"] = map[string]any{"public-alias": "relay-model"}
		if modalities != nil {
			account.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{
				"relay-model": {ID: "relay-model", InputModalities: modalities},
			}})
		}
		upstream := &httpUpstreamRecorder{err: errors.New("stop after capture")}
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
		c, _ := newAstraCompatibilityContext("/v1/chat/completions", body)

		_, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body, "", "")

		require.Error(t, err)
		require.Len(t, upstream.requests, 1)
		require.Equal(t, "/v1/chat/completions", upstream.lastReq.URL.Path)
		require.JSONEq(t, gjson.GetBytes(body, "messages").Raw, gjson.GetBytes(upstream.lastBody, "messages").Raw)
	}
}

func TestOpenAIChatRequiresAudioCapableUpstreamAfterMapping(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const responsesInput = `"input":[{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/wav;base64,QUJD"}]}]`
	const chatMessages = `"messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"QUJD","format":"wav"}}]}]`
	for _, tc := range []struct{ name, path, input string }{
		{"Responses fallback", "/v1/responses", responsesInput},
		{"Responses-shaped Chat", "/v1/chat/completions", responsesInput},
		{"native Chat", "/v1/chat/completions", chatMessages},
	} {
		for _, firstParty := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/first_party=%v", tc.name, firstParty), func(t *testing.T) {
				account := forceChatResponsesFallbackAccount()
				model := "relay-model"
				if firstParty {
					delete(account.Credentials, "base_url")
					model = "gpt-6.3-astra"
				} else {
					account.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{
						model: {ID: model, InputModalities: []string{"text", "image"}},
					}})
				}
				account.Credentials["model_mapping"] = map[string]any{"public-alias": model}
				body := []byte(`{"model":"public-alias",` + tc.input + `}`)
				upstream := &httpUpstreamRecorder{err: errors.New("unexpected upstream request")}
				svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), accountRepo: &accountRepoStub{}, httpUpstream: upstream}
				c, _ := newAstraCompatibilityContext(tc.path, body)

				var err error
				if tc.path == "/v1/responses" {
					_, err = svc.Forward(context.Background(), c, account, body)
				} else {
					_, err = svc.ForwardAsChatCompletions(context.Background(), c, account, body, "", "")
				}

				assertAstraMediaRouteRejected(t, c, upstream, err, "input_audio")
			})
		}
	}
}

func TestOpenAIChatToAnthropicRejectsTypedMediaBeforeConversion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct{ name, input, feature string }{
		{"Chat audio", `"messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"QUJD","format":"wav"}}]}]`, "input_audio"},
		{"Chat video", `"messages":[{"role":"user","content":[{"type":"video_url","video_url":{"url":"https://example.invalid/clip"}}]}]`, "video input"},
		{"Chat tool content", `"messages":[{"role":"tool","tool_call_id":"call_example","content":[{"type":"result","content":[{"type":"input_audio"}]}]}]`, "input_audio"},
		{"legacy Chat tool content", `"messages":[{"role":"function","name":"lookup","content":{"content":[{"type":"input_audio"}]}}]`, "input_audio"},
		{"Responses video", `"input":[{"role":"user","content":[{"type":"input_video_reference","video_id":"clip"}]}]`, "video input"},
		{"Responses tool output", `"input":[{"type":"function_call_output","call_id":"call_example","output":{"content":[{"type":"input_audio","file_id":"file_example"}]}}]`, "input_audio"},
		{"Responses clock history", `"input":[{"type":"clock_call_output","call_id":"call_example","output":"now"}]`, "clock_call_output"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{"model":"public-alias",` + tc.input + `}`)
			account := adaptiveProtocolTestAccount(PlatformKimi, nil)
			account.Credentials["api_protocol"] = APIProtocolAnthropic
			upstream := &httpUpstreamRecorder{err: errors.New("unexpected upstream request")}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), accountRepo: &accountRepoStub{}, httpUpstream: upstream}
			c, _ := newAstraCompatibilityContext("/v1/chat/completions", body)

			_, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body, "", "")

			assertAstraMediaRouteRejected(t, c, upstream, err, tc.feature)
		})
	}
	const text = `{"model":"public-alias","messages":[{"role":"user","content":"Explain the schema {\"type\":\"input_video_reference\"}."}]}`
	account := adaptiveProtocolTestAccount(PlatformKimi, nil)
	account.Credentials["api_protocol"] = APIProtocolAnthropic
	upstream := &httpUpstreamRecorder{err: errors.New("stop after capture")}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), accountRepo: &accountRepoStub{}, httpUpstream: upstream}
	c, _ := newAstraCompatibilityContext("/v1/chat/completions", []byte(text))
	_, err := svc.ForwardAsChatCompletions(context.Background(), c, account, []byte(text), "", "")
	require.Error(t, err)
	require.Len(t, upstream.requests, 1)
	require.True(t, strings.HasSuffix(upstream.lastReq.URL.Path, "/messages"))
}

func TestOpenAIThirdPartyChatFallbackGuardsVideoButKeepsCacheCompatibility(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const video = `{"model":"public-alias","input":[{"type":"function_call_output","call_id":"call_example","output":{"content":[{"type":"input_video_reference","video_id":"clip"}]}}]}`
	const cache = `{"model":"public-alias","input":[{"role":"user","content":[{"type":"input_text","text":"hi","prompt_cache_breakpoint":{"mode":"explicit"}}]},{"type":"function_call","name":"lookup","call_id":"call_example","arguments":"{}"},{"type":"function_call_output","call_id":"call_example","output":{"type":"video","details":{"type":"input_video_reference"}}}],"prompt_cache_options":{"mode":"explicit","ttl":"12h"}}`
	for _, path := range []string{"/v1/responses", "/v1/chat/completions"} {
		t.Run(path, func(t *testing.T) {
			account := adaptiveProtocolTestAccount(PlatformZhipu, nil)
			account.Credentials["api_protocol"] = APIProtocolChatCompletions
			upstream := &httpUpstreamRecorder{err: errors.New("stop after capture")}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), accountRepo: &accountRepoStub{}, httpUpstream: upstream}
			forward := func(payload string) (*gin.Context, error) {
				body := []byte(payload)
				c, _ := newAstraCompatibilityContext(path, body)
				var err error
				if path == "/v1/responses" {
					_, err = svc.Forward(context.Background(), c, account, body)
				} else {
					_, err = svc.ForwardAsChatCompletions(context.Background(), c, account, body, "", "")
				}
				return c, err
			}

			c, err := forward(video)
			assertAstraMediaRouteRejected(t, c, upstream, err, "video input")

			_, err = forward(cache)
			require.Error(t, err)
			require.Len(t, upstream.requests, 1)
			require.True(t, strings.HasSuffix(upstream.lastReq.URL.Path, "/chat/completions"))
		})
	}
}

func assertAstraMediaRouteRejected(t *testing.T, c *gin.Context, upstream *httpUpstreamRecorder, err error, feature string) {
	t.Helper()
	var failover *UpstreamFailoverError
	require.ErrorAs(t, err, &failover)
	require.Equal(t, GatewayFailureStageRequestCompatibility, failover.Stage)
	require.Contains(t, failover.ClientMessage, feature)
	require.True(t, failover.ShouldRetryNextAccount())
	require.False(t, c.Writer.Written())
	require.Empty(t, upstream.requests)
}

func newAstraCompatibilityContext(path string, body []byte) (*gin.Context, *httptest.ResponseRecorder) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(body)))
	c.Request.Header.Set("Content-Type", "application/json")
	return c, rec
}
