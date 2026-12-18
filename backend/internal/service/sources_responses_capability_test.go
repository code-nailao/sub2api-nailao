//go:build unit

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func newCapabilityRequest(t *testing.T, model string) *gin.Context {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequestWithContext(WithOpenAIForwardModel(t.Context(), model, false), http.MethodPost, "/v1/responses", nil)
	SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
	return c
}

func TestSourcesResponsesCapabilityRoutingGuards(t *testing.T) {
	const model = "gpt-6.3-astra"
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	// The embedded nil repo panics on any lookup. Even a populated memory
	// must not require fetching an account or re-resolving its credentials.
	s := &OpenAIGatewayService{accountRepo: struct{ AccountRepository }{}}
	newRequest := func() *gin.Context { return newCapabilityRequest(t, model) }
	body := []byte(`{"tools":[{"type":"clock"}],"input":"hello"}`)
	resp := &http.Response{StatusCode: http.StatusBadRequest}
	payload := []byte(`{"error":{"type":"invalid_request_error","message":"Unsupported tool type: clock"}}`)
	lookup := func(c *gin.Context, b []byte) *UpstreamFailoverError {
		return s.responsesCapabilityFailure(c, account, model, b, b, nil, nil)
	}
	require.Nil(t, lookup(newRequest(), body))
	for _, alter := range []func(*gin.Context){
		func(c *gin.Context) { SetOpenAIClientTransport(c, OpenAIClientTransportWS) },
		func(c *gin.Context) { c.Request.URL.Path += "/compact" },
		func(c *gin.Context) { c.Request = c.Request.WithContext(t.Context()) },
	} {
		c := newRequest()
		alter(c)
		require.Nil(t, s.responsesCapabilityFailure(c, account, model, body, body, resp, payload))
	}
	for _, b := range []string{
		`{"tools":[{"type":"clock"}],"reasoning":{"effort":"disabled"},"input":"hello"}`,
		`{"tools":[{"type":"clock"}],"reasoning":{"experimental":{"persistent":{"deadline":"24h"}}},"input":"hello"}`,
		`{"tools":[{"type":"clock"}],"input":[{"type":"configuration_update","reasoning":{"effort":"disabled"}}]}`,
	} {
		require.Nil(t, s.responsesCapabilityFailure(newRequest(), account, model, []byte(b), []byte(b), resp, payload))
	}
	require.False(t, s.responsesCapabilities.active())
	c := newRequest()
	rejected := s.responsesCapabilityFailure(c, account, model, body, body, resp, payload)
	require.NotNil(t, rejected)
	require.True(t, rejected.ShouldRetryNextAccount())
	require.False(t, rejected.ShouldReportAccountScheduleFailure())
	require.Equal(t, capClock, responsesRetryCapabilities(c))
	// A later ambiguous response can never be treated as a local skip.
	text := []byte(`{"input":"clock"}`)
	require.Nil(t, s.responsesCapabilityFailure(c, account, model, body, text, resp, []byte(`{}`)))
	require.Nil(t, lookup(newRequest(), text))
	lite := newRequest()
	lite.Request.Header.Set(responsesLiteHeader, "true")
	require.Nil(t, lookup(lite, body))
	require.NotNil(t, lookup(newRequest(), body))
	for _, bind := range []func(*gin.Context){
		func(c *gin.Context) { c.Request.Header.Set("OpenAI-Project", "fixture") },
		func(c *gin.Context) { c.Request.Header.Set(openAICodexTurnStateHeader, "fixture") },
		func(c *gin.Context) { MarkResponseCommitted(c) },
		func(c *gin.Context) { _, _ = c.Writer.WriteString("data: {}\n\n") },
		func(c *gin.Context) {
			ctx, cancel := context.WithCancel(c.Request.Context())
			cancel()
			c.Request = c.Request.WithContext(ctx)
		},
	} {
		c := newRequest()
		bind(c)
		require.Nil(t, lookup(c, body))
		got := s.responsesCapabilityFailure(c, account, model, body, body, resp, payload)
		require.NotNil(t, got)
		require.False(t, got.ShouldRetryNextAccount())
		require.Zero(t, responsesRetryCapabilities(c))
	}
}

const capabilityAudioBody = `{"stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"describe"},{"type":"input_audio","audio_url":"data:audio/wav;base64,QUJD"}]}]}`
const capabilityAudioError = `{"error":{"type":"invalid_request_error","code":"codex_unsupported_capability","message":"Unsupported input type: input_audio","param":"input[0].content[1].type"}}`

func TestSourcesResponsesCapabilityAudioAttribution(t *testing.T) {
	const model = "mapped"
	const text = `{"stream":true,"input":"input_audio"}`
	const generic = `{"error":{"type":"invalid_request_error","code":"codex_unsupported_capability","message":"codex 暂不支持音频或视频输入","param":"input[0].content[1].type"}}`
	const audio = capabilityAudioBody
	shifted := strings.Replace(audio, `"input":[`, `"input":[{"role":"developer","content":"prefix"},`, 1)
	shiftedError := strings.Replace(capabilityAudioError, "input[0]", "input[1]", 1)
	image := strings.Replace(audio, `]}]}`, `,{"type":"input_image","image_url":"data:image/png;base64,QUJD"}]}]}`, 1)
	tools := `{"tools":[{"type":"clock"}],` + audio[1:]
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	resp := &http.Response{StatusCode: http.StatusBadRequest}
	for _, tc := range []struct{ name, original, wire, reply string }{
		{"audio added", text, audio, capabilityAudioError},
		{"audio removed", audio, text, strings.Replace(capabilityAudioError, "input[0].content[1].type", "input", 1)},
		{"stale input index", audio, shifted, capabilityAudioError},
		{"valid index with generic message", audio, audio, generic},
		{"original image", image, audio, generic},
		{"outbound image", audio, image, generic},
		{"original tool", tools, audio, generic},
		{"outbound tool", audio, tools, generic},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &OpenAIGatewayService{accountRepo: struct{ AccountRepository }{}}
			c := newCapabilityRequest(t, model)
			require.Nil(t, s.responsesCapabilityFailure(c, account, model, []byte(tc.original), []byte(tc.wire), resp, []byte(tc.reply)))
			require.Zero(t, responsesRetryCapabilities(c))
			require.False(t, s.responsesCapabilities.active())
		})
	}

	// A validated index refers to the actual outbound order. It does not
	// authorize dropping audio when preparing the next attempt.
	s := &OpenAIGatewayService{accountRepo: struct{ AccountRepository }{}}
	c := newCapabilityRequest(t, model)
	got := s.responsesCapabilityFailure(c, account, model, []byte(audio), []byte(shifted), resp, []byte(shiftedError))
	require.NotNil(t, got)
	require.True(t, got.ShouldRetryNextAccount())
	require.False(t, got.ShouldReportAccountScheduleFailure())
	require.Equal(t, capAudioInput, responsesRetryCapabilities(c))
	next := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	missing := s.responsesCapabilityFailure(c, next, model, []byte(audio), []byte(text), nil, nil)
	require.NotNil(t, missing)
	require.Contains(t, missing.ClientMessage, "input_audio")
	require.Nil(t, s.responsesCapabilityFailure(c, next, model, []byte(audio), []byte(audio), nil, nil))
}

func TestSourcesResponsesCapabilityAudioReplayScope(t *testing.T) {
	const model = "mapped"
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	c := newCapabilityRequest(t, model)
	wire := []byte(capabilityAudioBody)
	rejection := []byte(`{"type":"response.failed","response":{"error":{"code":"codex_unsupported_capability"}}}`)
	ctx := withResponsesAudioStream(c.Request.Context(), c, account, wire)
	require.True(t, responsesAudioStreamRejection(ctx, rejection))
	require.True(t, responsesAudioStreamRejection(ctx, []byte(`{"type":"error","code":"codex_unsupported_capability"}`)))
	require.False(t, responsesAudioStreamRejection(ctx, []byte(`{"error":{"code":"rate_limit_exceeded","message":"codex_unsupported_capability"}}`)))
	require.False(t, stopResponsesAudioRetry(c, account, true, http.StatusTooManyRequests, true, rejection, wire))
	require.False(t, stopResponsesAudioRetry(c, account, false, http.StatusBadRequest, true, rejection, wire))
	require.False(t, stopResponsesAudioRetry(c, account, true, http.StatusBadRequest, true, []byte(`{"error":{"code":"other"}}`), wire))
	require.Empty(t, c.Writer.Header().Get("X-Should-Retry"))

	// Even if a caller reuses the prior context, eligibility follows the new wire.
	for _, text := range []string{
		`{"input":"input_audio"}`,
		`{"input":[{"role":"user","content":[{"type":"input_text","text":"{\"type\":\"input_audio\"}"}]}]}`,
		`{"input":"hello","tools":[{"type":"function","name":"example","parameters":{"properties":{"input_audio":{"type":"string"}}}}]}`,
	} {
		require.False(t, responsesAudioStreamRejection(withResponsesAudioStream(ctx, c, account, []byte(text)), rejection))
		require.False(t, stopResponsesAudioRetry(c, account, true, http.StatusBadRequest, true, rejection, []byte(text)))
	}
	escaped := strings.Replace(capabilityAudioBody, "input_audio", `input_\u0061udio`, 1)
	require.True(t, nativeResponsesAudioAttempt(c, account, []byte(escaped)))
	for _, restrict := range []func(*gin.Context){
		func(c *gin.Context) { SetOpenAIClientTransport(c, OpenAIClientTransportWS) },
		func(c *gin.Context) { c.Request.URL.Path += "/compact" },
		func(c *gin.Context) { c.Request = c.Request.WithContext(t.Context()) },
		func(c *gin.Context) { setOpenAICompatMessagesBridgeContext(c, true) },
	} {
		other := newCapabilityRequest(t, model)
		restrict(other)
		require.False(t, nativeResponsesAudioAttempt(other, account, wire))
	}
}

func TestSourcesResponsesCapabilityAudioMemoryExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const model = "mapped"
		account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
		s := &OpenAIGatewayService{accountRepo: struct{ AccountRepository }{}}
		body := []byte(capabilityAudioBody)
		lookup := func() *UpstreamFailoverError {
			return s.responsesCapabilityFailure(newCapabilityRequest(t, model), account, model, body, body, nil, nil)
		}
		resp := &http.Response{StatusCode: http.StatusBadRequest}
		require.NotNil(t, s.responsesCapabilityFailure(newCapabilityRequest(t, model), account, model, body, body, resp, []byte(capabilityAudioError)))
		time.Sleep(5*time.Minute - time.Nanosecond)
		require.NotNil(t, lookup())
		time.Sleep(time.Nanosecond)
		require.Nil(t, lookup(), "looking up an audio rejection must not extend its lifetime")
	})
}

func TestSourcesResponsesCapabilityAudioRestrictions(t *testing.T) {
	const model = "mapped"
	const audio = capabilityAudioBody
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	resp := &http.Response{StatusCode: http.StatusBadRequest}
	check := func(t *testing.T, c *gin.Context, original, wire string) {
		t.Helper()
		s := &OpenAIGatewayService{accountRepo: struct{ AccountRepository }{}}
		rejected := s.responsesCapabilityFailure(c, account, model, []byte(original), []byte(wire), resp, []byte(capabilityAudioError))
		require.NotNil(t, rejected)
		require.False(t, rejected.ShouldRetryNextAccount())
		require.False(t, rejected.RetryableOnSameAccount)
		require.False(t, rejected.ShouldReportAccountScheduleFailure())
		require.Contains(t, rejected.ClientMessage, "input_audio")
		require.Zero(t, responsesRetryCapabilities(c))
		require.False(t, s.responsesCapabilities.active())
	}
	for _, tc := range []struct{ name, body string }{
		{"previous response", `{"previous_response_id":"resp_previous",` + audio[1:]},
		{"conversation", `{"conversation":{"id":"conv_example"},` + audio[1:]},
		{"prewarm", `{"prompt_cache_options":{"prewarm":true},` + audio[1:]},
		{"tool result", strings.TrimSuffix(audio, `]}`) + `,{"type":"function_call_output","call_id":"call_example","output":"result"}]}`},
		{"file", strings.Replace(audio, `"audio_url":"data:audio/wav;base64,QUJD"`, `"file_id":"file_audio"`, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			check(t, newCapabilityRequest(t, model), tc.body, audio)
			check(t, newCapabilityRequest(t, model), audio, tc.body)
		})
	}
	for _, header := range []string{openAICodexTurnStateHeader, codexParentThreadIDHeader, "OpenAI-Project", "OpenAI-Organization"} {
		t.Run(header, func(t *testing.T) {
			c := newCapabilityRequest(t, model)
			c.Request.Header.Set(header, "bound")
			check(t, c, audio, audio)
		})
	}
	committed := newCapabilityRequest(t, model)
	MarkResponseCommitted(committed)
	check(t, committed, audio, audio)
	written := newCapabilityRequest(t, model)
	_, err := written.Writer.WriteString("data: {}\n\n")
	require.NoError(t, err)
	check(t, written, audio, audio)
	canceled := newCapabilityRequest(t, model)
	ctx, cancel := context.WithCancel(canceled.Request.Context())
	cancel()
	canceled.Request = canceled.Request.WithContext(ctx)
	check(t, canceled, audio, audio)
	ws := newCapabilityRequest(t, model)
	SetOpenAIClientTransport(ws, OpenAIClientTransportWS)
	s := &OpenAIGatewayService{accountRepo: struct{ AccountRepository }{}}
	require.Nil(t, s.responsesCapabilityFailure(ws, account, model, []byte(audio), []byte(audio), resp, []byte(capabilityAudioError)))
	require.Zero(t, responsesRetryCapabilities(ws))
	require.False(t, s.responsesCapabilities.active())
}
