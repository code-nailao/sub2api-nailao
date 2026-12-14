//go:build unit

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSourcesResponsesCapabilityRoutingGuards(t *testing.T) {
	const model = "gpt-6.3-astra"
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	// The embedded nil repo panics on any lookup. Even a populated memory
	// must not require fetching an account or re-resolving its credentials.
	s := &OpenAIGatewayService{accountRepo: struct{ AccountRepository }{}}
	newRequest := func() *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequestWithContext(WithOpenAIForwardModel(t.Context(), model, false), http.MethodPost, "/v1/responses", nil)
		SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
		return c
	}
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
