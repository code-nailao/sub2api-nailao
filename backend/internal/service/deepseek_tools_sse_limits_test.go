//go:build unit

package service

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func newDeepSeekSSELimitsTest(cfg *config.Config) (*deepSeekIncremental, *httptest.ResponseRecorder) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	result := &OpenAIForwardResult{
		RequestID:     "deepseek-tools:fixture",
		Model:         "synthetic-model",
		DeepSeekTools: &DeepSeekToolUsage{},
	}
	return newDeepSeekIncremental(c, "responses", nil, &deepSeekHeartbeat{}, result, time.Now(), cfg), rec
}

func writeDeepSeekSSETest(t *testing.T, turn *deepSeekIncrementalTurn, data []byte) {
	t.Helper()
	n, err := turn.write(data)
	require.NoError(t, err)
	require.Equal(t, len(data), n)
}

func TestDeepSeekSSEFrameLimitsAllowLargeCumulativeWrites(t *testing.T) {
	cfg := &config.Config{Gateway: config.GatewayConfig{
		MaxLineSize: 8192, SSEEventMaxBytes: 8192, SSEEventMaxLines: 2,
	}}
	event := []byte(": " + strings.Repeat("x", 4096) + "\n\n")
	for _, tc := range []struct {
		name   string
		frames []int
	}{
		{"one large write", []int{1280}},
		{"two smaller turns", []int{700, 700}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output, rec := newDeepSeekSSELimitsTest(cfg)
			total := 0
			for _, n := range tc.frames {
				turn := output.turn("responses")
				capture := newDeepSeekCapture(output.c.Writer)
				capture.incremental = turn
				require.False(t, capture.Written())
				batch := bytes.Repeat(event, n)
				total += len(batch)
				writeDeepSeekSSETest(t, turn, batch)
				require.True(t, capture.Written())
				require.Equal(t, len(batch), capture.Size())
				require.Zero(t, cap(turn.pending))
				require.Zero(t, turn.limits.bytes)
				require.Zero(t, turn.limits.lines)

				// Both a visible delta and a terminal remain usable after a
				// large batch of complete SSE events.
				writeDeepSeekSSETest(t, turn, []byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"visible\"}\n\n"))
				writeDeepSeekSSETest(t, turn, []byte("data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[]}}\n\n"))
				_, err := turn.finish()
				require.NoError(t, err)
			}
			require.Greater(t, total, 4<<20)
			require.Equal(t, len(tc.frames), strings.Count(rec.Body.String(), `"delta":"visible"`))
		})
	}
}

func TestDeepSeekSSEFrameLimitsHandleSplitAndMixedSeparators(t *testing.T) {
	cfg := &config.Config{Gateway: config.GatewayConfig{
		MaxLineSize: 256, SSEEventMaxBytes: 256, SSEEventMaxLines: 3,
	}}
	frames := []byte(": heartbeat\r\n\r\n" +
		"event: response.output_text.delta\r\ndata: {\"type\":\"response.output_text.delta\",\ndata: \"delta\":\"first\"}\r\n\n" +
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"second\"}\n\r\n")
	for _, chunkSize := range []int{1, 7, len(frames)} {
		output, rec := newDeepSeekSSELimitsTest(cfg)
		turn := output.turn("responses")
		for offset := 0; offset < len(frames); offset += chunkSize {
			writeDeepSeekSSETest(t, turn, frames[offset:min(offset+chunkSize, len(frames))])
		}
		require.Equal(t, 1, strings.Count(rec.Body.String(), `"delta":"first"`))
		require.Equal(t, 1, strings.Count(rec.Body.String(), `"delta":"second"`))
		require.Zero(t, cap(turn.pending))
		require.Zero(t, turn.limits.bytes)
		require.Zero(t, turn.limits.lines)
	}
}

func TestDeepSeekSSEFrameLimitsResetAtSplitSeparator(t *testing.T) {
	line := ": heartbeat\r\n"
	cfg := &config.Config{Gateway: config.GatewayConfig{
		MaxLineSize: len(line), SSEEventMaxBytes: int64(len(line)), SSEEventMaxLines: 1,
	}}
	output, _ := newDeepSeekSSELimitsTest(cfg)
	turn := output.turn("responses")
	for range 2 {
		writeDeepSeekSSETest(t, turn, []byte(line+"\r"))
		require.Equal(t, int64(len(line)), turn.limits.bytes)
		require.Equal(t, 1, turn.limits.lines)
		writeDeepSeekSSETest(t, turn, []byte("\n"))
		require.Zero(t, turn.limits.bytes)
		require.Zero(t, turn.limits.lines)
		require.Zero(t, cap(turn.pending))
	}
}

func TestDeepSeekSSEFrameLimitsRejectOversizedPendingEvent(t *testing.T) {
	for _, tc := range []struct {
		name     string
		gateway  config.GatewayConfig
		prefix   string
		rejected string
	}{
		{
			name:     "single line",
			gateway:  config.GatewayConfig{MaxLineSize: 16, SSEEventMaxBytes: 128},
			prefix:   ": " + strings.Repeat("x", 14),
			rejected: "x",
		},
		{
			name:     "event bytes",
			gateway:  config.GatewayConfig{MaxLineSize: 64, SSEEventMaxBytes: 16},
			prefix:   ": 12345\n: 12345\n",
			rejected: ":",
		},
		{
			name:     "event lines",
			gateway:  config.GatewayConfig{MaxLineSize: 64, SSEEventMaxBytes: 128, SSEEventMaxLines: 2},
			prefix:   ": 1\n: 2\n",
			rejected: ":",
		},
		{
			name:     "large unfinished write",
			gateway:  config.GatewayConfig{MaxLineSize: 64, SSEEventMaxBytes: 16},
			rejected: strings.Repeat("x", 4096),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output, rec := newDeepSeekSSELimitsTest(&config.Config{Gateway: tc.gateway})
			turn := output.turn("responses")
			writeDeepSeekSSETest(t, turn, []byte(tc.prefix))
			n, err := turn.write([]byte(tc.rejected))
			require.Zero(t, n)
			require.ErrorIs(t, err, errSSETransportLimit)
			require.ErrorIs(t, err, bufio.ErrTooLong)
			require.Zero(t, cap(turn.pending))
			_, laterErr := turn.write([]byte("\n\n"))
			require.ErrorIs(t, laterErr, errSSETransportLimit)
			_, finishErr := turn.finish()
			require.ErrorIs(t, finishErr, errSSETransportLimit)
			require.Empty(t, rec.Body.String())
		})
	}
}

func TestDeepSeekSSEFrameLimitsPreservePartialEventBoundary(t *testing.T) {
	output, rec := newDeepSeekSSELimitsTest(nil)
	turn := output.turn("responses")
	writeDeepSeekSSETest(t, turn, []byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\r\n\r"))
	require.Empty(t, rec.Body.String())
	_, err := turn.finish()
	require.ErrorContains(t, err, "partial SSE frame")
	writeDeepSeekSSETest(t, turn, []byte("\n"))
	require.Equal(t, 1, strings.Count(rec.Body.String(), `"delta":"partial"`))
	require.Zero(t, cap(turn.pending))
}

func TestDeepSeekSSEFrameLimitsPreserveLargeTerminalOutput(t *testing.T) {
	output, _ := newDeepSeekSSELimitsTest(nil)
	turn := output.turn("responses")
	content := strings.Repeat("x", 5<<20)
	terminal := apicompat.ResponsesStreamEvent{
		Type: "response.completed",
		Response: &apicompat.ResponsesResponse{
			Status: "completed",
			Output: []apicompat.ResponsesOutput{{
				Type: "message", ID: "item_fixture", Role: "assistant", Status: "completed",
				Content: []apicompat.ResponsesContentPart{{Type: "output_text", Text: content}},
			}},
		},
	}
	wire, err := apicompat.ResponsesEventToSSE(terminal)
	require.NoError(t, err)
	require.Greater(t, len(wire), 4<<20)
	writeDeepSeekSSETest(t, turn, []byte(wire))
	require.Zero(t, cap(turn.pending))

	snapshot, err := turn.finish()
	require.NoError(t, err)
	var response apicompat.ResponsesResponse
	require.NoError(t, json.Unmarshal(snapshot, &response))
	require.Len(t, response.Output, 1)
	require.Len(t, response.Output[0].Content, 1)
	require.True(t, response.Output[0].Content[0].Text == content, "incomplete continuation snapshot")
	require.Len(t, output.outputs, 1)
	require.True(t, output.outputs[0].Content[0].Text == content, "incomplete public snapshot")
}

func TestDeepSeekEventLimitUsesOnlyPrivateWriterEvidence(t *testing.T) {
	s, _ := newDeepSeekSSELimitsTest(nil)
	capture := &deepSeekCapture{incremental: s.turn("responses"), status: 200}
	err := capture.incremental.limits.exceeded()
	require.False(t, s.failure(err, err, capture).EventTooLarge)
	capture.incremental.err = err
	require.True(t, s.failure(err, err, capture).EventTooLarge)
}
