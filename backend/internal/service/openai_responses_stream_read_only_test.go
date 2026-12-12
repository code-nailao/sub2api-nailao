package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const (
	responsesReadOnlyUpstreamModel = "gpt-upstream-example"
	responsesReadOnlyClientModel   = "gpt-client-example"
	responsesReadOnlyCreated       = "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_example\",\"created_at\":1700000000,\"model\":\"" + responsesReadOnlyUpstreamModel + "\"}}\n\n"
	responsesReadOnlyCompleted     = "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_example\",\"created_at\":1700000000,\"model\":\"" + responsesReadOnlyUpstreamModel + "\",\"service_tier\":\"priority\",\"output\":[{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"completed\"}]}],\"usage\":{\"input_tokens\":42,\"output_tokens\":24,\"input_tokens_details\":{\"cached_tokens\":6}}}}\n\n"
)

func TestOpenAIResponsesStreamReadOnlyPayloadPreservesWire(t *testing.T) {
	// Omit the JSON type on one event to cover the SSE event-name fallback.
	const headerTypeDelta = "event: response.output_text.delta\ndata: \t{\"delta\":\"first\"} \n\n"
	// Exceed the scanner buffer and keep an upstream model ID in user-visible
	// text. Only the protocol model fields may be rewritten.
	deltaPrefix := "event: response.output_text.delta\ndata: \t{\"type\":\"response.output_text.delta\",\"delta\":\"" + responsesReadOnlyUpstreamModel + " "
	delta := deltaPrefix + strings.Repeat("x", 8192) + "\"} \n\n"
	deltas := headerTypeDelta + strings.Repeat(delta, 16)
	payload := responsesReadOnlyCreated + deltas + responsesReadOnlyCompleted
	want := strings.ReplaceAll(responsesReadOnlyCreated, responsesReadOnlyUpstreamModel, responsesReadOnlyClientModel) + deltas +
		strings.ReplaceAll(responsesReadOnlyCompleted, responsesReadOnlyUpstreamModel, responsesReadOnlyClientModel)

	for _, mode := range []string{"normal", "normal-async", "passthrough"} {
		t.Run(mode, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			svc := &OpenAIGatewayService{cfg: &config.Config{}, toolCorrector: NewCodexToolCorrector()}
			if mode == "normal-async" {
				svc.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 10
			}
			resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}
			account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
			start := time.Now()
			var usage *OpenAIUsage
			if mode == "passthrough" {
				result, err := svc.handleStreamingResponsePassthrough(t.Context(), resp, c, account, start, responsesReadOnlyClientModel, responsesReadOnlyUpstreamModel)
				require.NoError(t, err)
				require.Equal(t, "resp_example", result.responseID)
				require.NotNil(t, result.firstTokenMs)
				usage = result.usage
			} else {
				result, err := svc.handleStreamingResponse(t.Context(), resp, c, account, start, responsesReadOnlyClientModel, responsesReadOnlyUpstreamModel)
				require.NoError(t, err)
				require.Equal(t, "resp_example", result.responseID)
				require.NotNil(t, result.firstTokenMs)
				usage = result.usage
			}
			require.Equal(t, want, w.Body.String())
			require.Equal(t, 42, usage.InputTokens)
			require.Equal(t, 24, usage.OutputTokens)
			require.Equal(t, 6, usage.CacheReadInputTokens)
			require.Equal(t, responsesReadOnlyUpstreamModel, observedUpstreamResponseModel(c))
			require.Equal(t, "priority", observedUpstreamResponseServiceTier(c))
		})
	}
}

// Discard response bytes so the benchmark measures the handler's allocations.
type responsesStreamBenchmarkWriter struct{ header http.Header }

func (w responsesStreamBenchmarkWriter) Header() http.Header { return w.header }
func (responsesStreamBenchmarkWriter) WriteHeader(int)       {}
func (responsesStreamBenchmarkWriter) Flush()                {}
func (responsesStreamBenchmarkWriter) Write(p []byte) (int, error) {
	return len(p), nil
}
func (responsesStreamBenchmarkWriter) WriteString(s string) (int, error) {
	return len(s), nil
}

func BenchmarkOpenAIResponsesStreamReadOnlyPayload(b *testing.B) {
	const delta = "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":42,\"delta\":\"synthetic stream text\"}\n\n"
	payload := responsesReadOnlyCreated + strings.Repeat(delta, 1000) + responsesReadOnlyCompleted
	for _, mode := range []string{"normal", "passthrough", "passthrough-model-rewrite"} {
		b.Run(mode, func(b *testing.B) {
			model := responsesReadOnlyUpstreamModel
			if mode == "passthrough-model-rewrite" {
				model = responsesReadOnlyClientModel
			}
			svc := &OpenAIGatewayService{toolCorrector: NewCodexToolCorrector()}
			account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
			ctx := b.Context()
			b.SetBytes(int64(len(payload)))
			b.ReportAllocs()
			for b.Loop() {
				c, _ := gin.CreateTestContext(responsesStreamBenchmarkWriter{header: make(http.Header)})
				resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}
				var usage *OpenAIUsage
				if mode == "normal" {
					result, err := svc.handleStreamingResponse(ctx, resp, c, account, time.Now(), model, responsesReadOnlyUpstreamModel)
					if err != nil {
						b.Fatal(err)
					}
					usage = result.usage
				} else {
					result, err := svc.handleStreamingResponsePassthrough(ctx, resp, c, account, time.Now(), model, responsesReadOnlyUpstreamModel)
					if err != nil {
						b.Fatal(err)
					}
					usage = result.usage
				}
				if usage.InputTokens != 42 || usage.OutputTokens != 24 || observedUpstreamResponseModel(c) != responsesReadOnlyUpstreamModel {
					b.Fatalf("unexpected stream metadata: %+v", usage)
				}
			}
		})
	}
}
