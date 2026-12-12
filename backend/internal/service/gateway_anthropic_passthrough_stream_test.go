package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Discard the wire output so the measured allocations belong to the handler.
type anthropicStreamBenchmarkWriter struct {
	header http.Header
}

func (w anthropicStreamBenchmarkWriter) Header() http.Header { return w.header }
func (anthropicStreamBenchmarkWriter) WriteHeader(int)       {}
func (anthropicStreamBenchmarkWriter) Flush()                {}
func (anthropicStreamBenchmarkWriter) Write(p []byte) (int, error) {
	return len(p), nil
}
func (anthropicStreamBenchmarkWriter) WriteString(s string) (int, error) {
	return len(s), nil
}

func BenchmarkAnthropicPassthroughStream(b *testing.B) {
	const model = "claude-sonnet-example"
	const begin = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"model\":\"" + model + "\",\"usage\":{\"input_tokens\":42}}}\n\n"
	const end = "event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":24}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	for _, workload := range []struct {
		name   string
		count  int
		length int
	}{
		{name: "Short", count: 10, length: 16},
		{name: "TokenDeltas", count: 1000, length: 16},
		{name: "LargeDeltas", count: 64, length: 16 << 10},
	} {
		b.Run(workload.name, func(b *testing.B) {
			const deltaPrefix = "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\""
			delta := deltaPrefix + strings.Repeat("x", workload.length) + "\"}}\n\n"
			payload := begin + strings.Repeat(delta, workload.count) + end
			ctx := context.Background()
			svc := &GatewayService{}
			account := &Account{ID: 1}
			b.SetBytes(int64(len(payload)))
			b.ReportAllocs()
			for b.Loop() {
				c, _ := gin.CreateTestContext(anthropicStreamBenchmarkWriter{header: make(http.Header)})
				resp := &http.Response{Body: io.NopCloser(strings.NewReader(payload))}
				result, err := svc.handleStreamingResponseAnthropicAPIKeyPassthrough(ctx, resp, c, account, time.Now(), model)
				if err != nil || result.usage.InputTokens != 42 || result.usage.OutputTokens != 24 || observedUpstreamResponseModel(c) != model {
					b.Fatalf("invalid synthetic stream: result = %+v, error = %v", result, err)
				}
			}
		})
	}
}

func TestAnthropicPassthroughStreamPreservesWireAndObservedUsage(t *testing.T) {
	const model = "claude-sonnet-example"
	const start = "event: message_start\ndata:  \t{\"type\":\"message_start\",\"message\":{\"model\":\"" + model + "\",\"usage\":{\"input_tokens\":42,\"speed\":\"fast\"}}} \n\n"
	const deltaStart = "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\""
	const deltaEnd = "\"}}\n\n"
	const end = "event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":24}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	// Feed multiple scanner buffers and ensure retained model/tier metadata is
	// still correct after all frames have been forwarded.
	body := start + strings.Repeat(deltaStart+strings.Repeat("x", 8192)+deltaEnd, 24) + end
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	svc := &GatewayService{}
	resp := &http.Response{Body: io.NopCloser(strings.NewReader(body))}
	result, err := svc.handleStreamingResponseAnthropicAPIKeyPassthrough(t.Context(), resp, c, &Account{ID: 1}, time.Now(), model)
	require.NoError(t, err)
	require.Equal(t, body, w.Body.String())
	require.Equal(t, 42, result.usage.InputTokens)
	require.Equal(t, 24, result.usage.OutputTokens)
	require.Equal(t, model, observedUpstreamResponseModel(c))
	require.Equal(t, "fast", observedUpstreamResponseServiceTier(c))
}
