//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const (
	chatCreated  = `data: {"type":"response.created","response":{"id":"resp_pending","status":"in_progress"}}` + "\n\n"
	chatProgress = `data: {"type":"response.in_progress"}` + "\n\n"
	chatText     = `data: {"type":"response.output_text.delta","delta":"ready"}` + "\n\n"
	chatComplete = `data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":7,"output_tokens":2}}}` + "\n\n"
	chatEmpty    = `data: {"type":"response.completed","response":{"status":"completed","output":[]}}` + "\n\n"
	chatOverload = `data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded","status":529}}` + "\n\n"
)

type chatStreamOutcome struct {
	result *OpenAIForwardResult
	err    error
}

// Keep the upstream open until the test supplies the next frame. Inside a
// synctest bubble, Wait lets us inspect actual flushes between timer ticks.
func runChatKeepaliveStream(t *testing.T, c *gin.Context, size, interval, timeout int) (*io.PipeWriter, <-chan chatStreamOutcome) {
	t.Helper()
	reader, writer := io.Pipe()
	t.Cleanup(func() { _ = writer.Close() })
	cfg := structuredInputRetryTestConfig()
	cfg.Gateway.StreamKeepaliveInterval = interval
	cfg.Gateway.StreamDataIntervalTimeout = timeout
	svc := &OpenAIGatewayService{cfg: cfg, responseHeaderFilter: compileResponseHeaderFilter(cfg)}
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"X-Request-Id": {"pending-attempt"}}, Body: reader}
	done := make(chan chatStreamOutcome, 1)
	go func() {
		defer reader.Close()
		result, err := svc.handleChatStreamingResponse(resp, c, structuredInputRetryTestAccount(), "model", "model", "model", time.Now(), size)
		done <- chatStreamOutcome{result, err}
	}()
	synctest.Wait()
	return writer, done
}

func chatKeepaliveContext() (*gin.Context, *httptest.ResponseRecorder) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	return c, rec
}

func TestChatStreamKeepaliveThreshold(t *testing.T) {
	const limit = 64 << 10
	for _, tc := range []struct {
		name                    string
		size, interval, timeout int
		buffered                bool
	}{
		{"below", limit - 1, 1, 0, false},
		{"at", limit, 1, 0, true},
		{"above", limit + 1, 1, 0, true},
		{"compatible_pool", limit + 1, 1, 0, true},
		{"pinned", limit + 1, 1, 0, true},
		{"disabled", limit, 0, 0, true},
		{"watchdog_only", limit + 1, 0, 10, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, rec := chatKeepaliveContext()
				switch tc.name {
				case "compatible_pool":
					c.Request = c.Request.WithContext(WithCompositeCandidatePlatforms(t.Context(), []string{PlatformOpenAI, PlatformKimi}))
				case "pinned":
					pool := WithCompositeCandidatePlatforms(t.Context(), []string{PlatformOpenAI, PlatformAnthropic})
					c.Request = c.Request.WithContext(WithResolvedTargetPlatform(pool, PlatformOpenAI))
				}
				w, done := runChatKeepaliveStream(t, c, tc.size, tc.interval, tc.timeout)
				time.Sleep(500 * time.Millisecond)
				require.False(t, c.Writer.Written())
				_, err := io.WriteString(w, chatCreated)
				require.NoError(t, err)
				if tc.buffered {
					// Upstream activity never reaches the client while the role is held.
					time.Sleep(time.Second)
					_, err = io.WriteString(w, chatProgress)
					require.NoError(t, err)
					time.Sleep(time.Second)
					synctest.Wait()
					require.Equal(t, strings.Repeat(":\n\n", 2*tc.interval), rec.Body.String())
					require.Equal(t, tc.interval > 0, rec.Flushed)
					require.False(t, openAIStreamClientOutputStarted(c, false))
					require.False(t, IsResponseCommitted(c))
					require.Empty(t, rec.Header().Get("X-Request-Id"))
				} else {
					time.Sleep(2 * time.Second)
					synctest.Wait()
					require.Contains(t, rec.Body.String(), `"role":"assistant"`)
					require.Equal(t, 1, strings.Count(rec.Body.String(), ":\n\n"))
				}
				_, err = io.WriteString(w, chatText+chatComplete)
				require.NoError(t, err)
				got := <-done
				require.NoError(t, got.err)
				require.Equal(t, 7, got.result.Usage.InputTokens)
				require.Equal(t, 2, got.result.Usage.OutputTokens)
				wire := rec.Body.String()
				require.Equal(t, 1, strings.Count(wire, `"role":"assistant"`))
				require.Equal(t, 1, strings.Count(wire, `"content":"ready"`))
				require.Less(t, strings.Index(wire, `"role":"assistant"`), strings.Index(wire, `"content":"ready"`))
				require.Equal(t, 1, strings.Count(wire, "data: [DONE]"))
				require.True(t, strings.HasSuffix(wire, "data: [DONE]\n\n"))
				require.True(t, openAIStreamClientOutputStarted(c, false))
			})
		})
	}
}

func TestChatStreamKeepaliveBeforeFirstFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, rec := chatKeepaliveContext()
		w, done := runChatKeepaliveStream(t, c, openAISilentRefusalMinRequestBodyBytes, 1, 0)
		time.Sleep(2500 * time.Millisecond)
		synctest.Wait()
		require.Equal(t, ":\n\n:\n\n", rec.Body.String())
		require.Equal(t, -1, OpenAICompactKeepaliveAdjustedWrittenSize(c))
		_, err := io.WriteString(w, chatText+chatComplete)
		require.NoError(t, err)
		got := <-done
		require.NoError(t, got.err)
		require.Equal(t, 2500, *got.result.FirstTokenMs)
		require.Equal(t, len(rec.Body.String())-6, OpenAICompactKeepaliveAdjustedWrittenSize(c))
	})
}

func TestChatStreamKeepaliveTermination(t *testing.T) {
	for _, tc := range []struct {
		name, frame string
	}{
		{"silent", chatCreated + chatEmpty},
		{"overloaded", chatCreated + chatOverload},
		{"after_output", chatCreated + chatText + chatOverload},
		{"policy", chatCreated + `data: {"type":"response.failed","response":{"error":{"code":"invalid_request_error","message":"input exceeds the context window"}}}` + "\n\n"},
		{"done", "data: [DONE]\n\n"},
		{"eof", ""},
		{"read_error", ""},
		{"partial_usage", `data: {"type":"response.in_progress","response":{"usage":{"input_tokens":8,"output_tokens":3}}}` + "\n\n"},
		{"timeout", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, rec := chatKeepaliveContext()
				start := time.Now()
				w, done := runChatKeepaliveStream(t, c, openAISilentRefusalMinRequestBodyBytes, 1, 3)
				time.Sleep(1500 * time.Millisecond)
				switch tc.name {
				case "eof":
					require.NoError(t, w.Close())
				case "read_error", "partial_usage":
					if tc.frame != "" {
						_, err := io.WriteString(w, tc.frame)
						require.NoError(t, err)
					}
					require.NoError(t, w.CloseWithError(io.ErrUnexpectedEOF))
				case "timeout":
					// Leave the upstream blocked until the existing watchdog fires.
				default:
					_, err := io.WriteString(w, tc.frame)
					require.NoError(t, err)
				}
				got := <-done
				require.Error(t, got.err)
				wire := rec.Body.String()
				require.True(t, strings.HasPrefix(wire, ":\n\n"))
				require.NotContains(t, wire, "[DONE]")
				var failover *UpstreamFailoverError
				if tc.name == "silent" || tc.name == "overloaded" {
					require.ErrorAs(t, got.err, &failover)
					require.Equal(t, tc.name == "silent", IsOpenAISilentRefusalErrorBody(failover.ResponseBody))
					require.Nil(t, got.result)
					require.Equal(t, -1, OpenAICompactKeepaliveAdjustedWrittenSize(c))
					require.Equal(t, ":\n\n", wire)
					return
				}
				require.False(t, errors.As(got.err, &failover))
				require.NotNil(t, got.result)
				if tc.name == "partial_usage" {
					require.ErrorIs(t, got.err, io.ErrUnexpectedEOF)
					require.Equal(t, 8, got.result.Usage.InputTokens)
					require.Equal(t, 3, got.result.Usage.OutputTokens)
					require.Equal(t, ":\n\n", wire)
					return
				}
				require.Zero(t, got.result.Usage)
				if tc.name == "policy" {
					failure, ok := GetOpsStreamError(c)
					require.True(t, ok)
					require.Equal(t, http.StatusBadGateway, failure.IntendedStatus)
				}
				if tc.name == "policy" || tc.name == "after_output" {
					require.Equal(t, 1, strings.Count(wire, `data: {"error":`))
					require.Equal(t, tc.name == "after_output", strings.Contains(wire, `"content":"ready"`))
					return
				}
				require.Nil(t, got.result.FirstTokenMs)
				require.NotContains(t, wire, "data:")
				switch tc.name {
				case "read_error":
					require.ErrorIs(t, got.err, io.ErrUnexpectedEOF)
				case "timeout":
					require.ErrorContains(t, got.err, "data interval timeout")
					require.Equal(t, 3*time.Second, time.Since(start))
				default:
					require.ErrorContains(t, got.err, "missing terminal event")
				}
			})
		})
	}
}

type brokenChatKeepaliveWriter struct {
	gin.ResponseWriter
	calls int
}

func (w *brokenChatKeepaliveWriter) Write(p []byte) (int, error) {
	w.calls++
	n, _ := w.ResponseWriter.Write(p[:1])
	return n, io.ErrClosedPipe
}

func TestChatStreamKeepaliveDisconnect(t *testing.T) {
	for _, tc := range []struct {
		name, tail string
	}{
		{"confirmed_usage", chatComplete},
		{"silent", chatEmpty},
		{"overload", chatOverload},
		{"canceled", chatComplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, rec := chatKeepaliveContext()
				ctx, cancel := context.WithCancel(c.Request.Context())
				defer cancel()
				c.Request = c.Request.WithContext(ctx)
				broken := &brokenChatKeepaliveWriter{ResponseWriter: c.Writer}
				c.Writer = broken
				w, done := runChatKeepaliveStream(t, c, openAISilentRefusalMinRequestBodyBytes, 1, 0)
				if tc.name == "canceled" {
					cancel()
				}
				time.Sleep(2500 * time.Millisecond)

				_, err := io.WriteString(w, tc.tail)
				require.NoError(t, err)
				got := <-done
				if tc.name == "canceled" {
					require.Zero(t, broken.calls)
					require.Empty(t, rec.Body.String())
				} else {
					require.Equal(t, 1, broken.calls)
					require.Equal(t, ":", rec.Body.String())
					require.Equal(t, -1, OpenAICompactKeepaliveAdjustedWrittenSize(c))
				}
				if tc.tail == chatComplete {
					require.NoError(t, got.err)
					require.Equal(t, 7, got.result.Usage.InputTokens)
					require.Equal(t, 2, got.result.Usage.OutputTokens)
				} else {
					require.Error(t, got.err)
					require.Nil(t, got.result)
					var failover *UpstreamFailoverError
					require.False(t, errors.As(got.err, &failover))
				}
			})
		})
	}
}

func TestChatStreamKeepaliveManagerAcrossRefusal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, rec := chatKeepaliveContext()
		stop := startOpenAISSEKeepalive(c, time.Second)
		defer stop()
		w, done := runChatKeepaliveStream(t, c, openAISilentRefusalMinRequestBodyBytes, 1, 0)
		time.Sleep(2500 * time.Millisecond)
		synctest.Wait()
		require.Equal(t, 2*len(": keepalive\n\n"), c.Writer.Size())
		_, err := io.WriteString(w, chatCreated+chatEmpty)
		require.NoError(t, err)
		var failover *UpstreamFailoverError
		require.ErrorAs(t, (<-done).err, &failover)
		time.Sleep(time.Second)
		synctest.Wait()
		require.Equal(t, 3*len(": keepalive\n\n"), c.Writer.Size())
		require.Equal(t, -1, OpenAICompactKeepaliveAdjustedWrittenSize(c))
		w, done = runChatKeepaliveStream(t, c, openAISilentRefusalMinRequestBodyBytes, 1, 0)
		_, err = io.WriteString(w, chatText)
		require.NoError(t, err)
		time.Sleep(2500 * time.Millisecond)
		synctest.Wait()
		_, err = io.WriteString(w, chatComplete)
		require.NoError(t, err)
		require.NoError(t, (<-done).err)
		require.True(t, strings.HasPrefix(rec.Body.String(), strings.Repeat(": keepalive\n\n", 3)))
		require.Equal(t, 3, strings.Count(rec.Body.String(), ": keepalive\n\n"))
		require.Equal(t, 2, strings.Count(rec.Body.String(), ":\n\n"))
		require.Equal(t, 1, strings.Count(rec.Body.String(), "[DONE]"))
	})
}
