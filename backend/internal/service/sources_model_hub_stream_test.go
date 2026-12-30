//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	hubTextStart  = "data: " + `{"id":"remote_1","model":"demo/text-2026-01-01","choices":[{"index":0,"delta":{"role":"assistant","content":"X"}}],"usage":null}` + "\n\n"
	hubTextFinish = "data: " + `{"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\n"
	hubTextUsage  = "data: " + `{"choices":[],"usage":{"prompt_tokens":2,"completion_tokens":3,"total_tokens":5,"cost":7e-4,"is_byok":false}}` + "\n\n"
	hubTextDone   = "data: [DONE]\n\n"
)

func hubStreamFixture(data string) (*HubTask, *http.Response) {
	task := &HubTask{ID: "local", Path: "/chat/completions", Capability: "text", Stream: true, Model: "demo/text"}
	resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(data)),
		Header: http.Header{"Content-Type": {"text/event-stream; charset=UTF-8"}}}
	return task, resp
}

type hubStreamRecorder struct {
	*httptest.ResponseRecorder
	flushes int
}

func (r *hubStreamRecorder) Flush() {
	r.ResponseRecorder.Flush()
	r.flushes++
}

type hubStreamReader func([]byte) (int, error)

func (r hubStreamReader) Read(p []byte) (int, error) { return r(p) }

func TestModelHubStreamForwardsCompleteFramesAndSanitizes(t *testing.T) {
	task, resp := hubStreamFixture("")
	dst := &hubStreamRecorder{ResponseRecorder: httptest.NewRecorder()}
	frames := []string{
		": private\r\n\r\n",
		"event: message\r\nid: remote_1\r\ndata: " + `{"id":"remote_1","generation_id":"remote_1","model":"demo/text-2026-01-01","provider":"private","created":123,` + "\r\ndata:" +
			`"choices":[{"index":0,"private":1,"delta":{"role":"assistant","content":"X","reasoning_details":["private"]}}]}` + "\r\n\r\n",
		hubTextFinish,
		strings.Replace(hubTextUsage, `"is_byok":false`, `"is_byok":false,"cost_details":{"internal":"private"}`, 1),
		hubTextDone,
	}
	resp.Header.Set("X-Generation-Id", "remote_1")
	resp.Body = io.NopCloser(hubStreamReader(func(p []byte) (int, error) {
		// No buffering until the end and no read past the sentinel.
		require.NotEmpty(t, frames)
		require.Equal(t, 5-len(frames), dst.flushes)
		n := copy(p, frames[0])
		frames = frames[1:]
		return n, nil
	}))
	got, err := hubStream(t.Context(), task, resp, dst)
	require.NoError(t, err)
	require.Equal(t, HubReceipt{ID: "remote_1", Model: task.Model, Status: "completed", Cost: "0.0007", InputTokens: 2, OutputTokens: 3}, got)
	require.Equal(t, 5, dst.flushes)
	require.Equal(t, "false", dst.Header().Get("X-Should-Retry"))
	require.Equal(t, "no-store", dst.Header().Get("Cache-Control"))
	require.Contains(t, dst.Header().Get("Content-Type"), "text/event-stream")
	wire := dst.Body.String()
	for _, forbidden := range []string{"remote_1", "private", "cost", "byok", "provider", "2026-01-01"} {
		require.NotContains(t, wire, forbidden)
	}
	require.Equal(t, 3, strings.Count(wire, `"id":"local"`))
	require.Contains(t, wire, `"content":"X"`)
	require.Contains(t, wire, `"total_tokens":5`)
	require.True(t, strings.HasSuffix(wire, hubTextDone))
}

func TestModelHubStreamKeepsReadingAfterDisconnect(t *testing.T) {
	for _, failure := range []error{nil, io.ErrClosedPipe} {
		task, resp := hubStreamFixture(hubTextStart + hubTextFinish + hubTextUsage + hubTextDone)
		var writes int
		dst := hubStreamWriteFunc(func(p []byte) (int, error) {
			writes++
			return 0, failure
		})
		got, err := hubStream(t.Context(), task, resp, dst)
		require.NoError(t, err)
		require.Equal(t, 1, writes)
		require.Equal(t, "remote_1", got.ID)
		require.Equal(t, "0.0007", got.Cost)
		require.Equal(t, "completed", got.Status)
	}
}

type hubStreamWriteFunc func([]byte) (int, error)

func (w hubStreamWriteFunc) Write(p []byte) (int, error) { return w(p) }

func TestModelHubStreamMissingCostIsDifferentFromZero(t *testing.T) {
	for _, c := range []struct{ suffix, cost string }{
		{hubTextFinish, ""},
		{hubTextFinish + strings.Replace(hubTextUsage, "7e-4", "0", 1), "0"},
		{hubTextFinish + hubTextUsage + hubTextUsage, "0.0007"},
		{strings.Replace(hubTextFinish, `"stop"`, `"length"`, 1) + hubTextUsage, "0.0007"},
		{strings.Replace(hubTextFinish, `"choices"`, `"usage":{"cost":"7e-4"},"choices"`, 1), "0.0007"},
	} {
		task, resp := hubStreamFixture(strings.Replace(hubTextStart, `"id":"remote_1",`, "", 1) + c.suffix + hubTextDone)
		resp.Header.Set("X-Generation-Id", "remote_1")
		dst := httptest.NewRecorder()
		got, err := hubStream(t.Context(), task, resp, dst)
		require.NoError(t, err)
		require.Equal(t, c.cost, got.Cost)
		require.Equal(t, "remote_1", got.ID)
		require.True(t, strings.HasSuffix(dst.Body.String(), hubTextDone))
	}
}

func TestModelHubStreamNeedsGenerationAndModel(t *testing.T) {
	for _, body := range []string{
		strings.Replace(hubTextStart, `"id":"remote_1",`, "", 1),
		strings.Replace(hubTextStart, `"model":"demo/text-2026-01-01",`, "", 1),
	} {
		task, resp := hubStreamFixture(body + hubTextFinish + hubTextUsage + hubTextDone)
		dst := httptest.NewRecorder()
		got, err := hubStream(t.Context(), task, resp, dst)
		require.ErrorIs(t, err, errHubReceipt)
		require.Empty(t, got.Cost)
		require.Empty(t, got.Status)
		require.NotContains(t, dst.Body.String(), "[DONE]")
	}
}

func TestModelHubStreamRejectsConflictingReceipts(t *testing.T) {
	first := hubTextStart + hubTextFinish
	for name, body := range map[string]string{
		"two ids":                first + (`data: {"id":"other","usage":{"cost":0}}` + "\n\n"),
		"generation id":          first + (`data: {"generation_id":"other","usage":{"cost":0}}` + "\n\n"),
		"invalid id":             strings.Replace(first, "remote_1", "../other", 1),
		"conflicting snapshot":   hubTextStart + strings.Replace(hubTextFinish, `"choices"`, `"model":"demo/text-2026-02-01","choices"`, 1),
		"foreign model":          strings.Replace(first, "demo/text", "demo/other", 1),
		"conflicting costs":      first + hubTextUsage + strings.Replace(hubTextUsage, "7e-4", "0", 1),
		"conflicting tokens":     first + hubTextUsage + strings.Replace(hubTextUsage, `"prompt_tokens":2`, `"prompt_tokens":1`, 1),
		"conflicting total":      first + hubTextUsage + strings.Replace(hubTextUsage, `"total_tokens":5`, `"total_tokens":6`, 1),
		"byok delta":             strings.Replace(first, `"usage":null`, `"is_byok":true`, 1),
		"byok usage":             first + strings.Replace(hubTextUsage, "false", "true", 1),
		"duplicate escaped cost": first + strings.Replace(hubTextUsage, `"cost"`, `"c\u006fst":0,"cost"`, 1),
		"duplicate id":           strings.Replace(first, `"id"`, `"ID":"other","id"`, 1),
		"negative cost":          first + strings.Replace(hubTextUsage, "7e-4", "-1", 1),
		"trailing document":      first + strings.Replace(hubTextUsage, `}}`, `}} {}`, 1),
		"early cost":             hubTextStart + strings.Replace(hubTextStart, `"usage":null`, `"usage":{"cost":0}`, 1) + hubTextFinish,
	} {
		t.Run(name, func(t *testing.T) {
			task, resp := hubStreamFixture(body + hubTextDone)
			dst := httptest.NewRecorder()
			got, err := hubStream(t.Context(), task, resp, dst)
			require.ErrorIs(t, err, errHubReceipt)
			require.Empty(t, got)
			require.NotContains(t, dst.Body.String(), "[DONE]")
			require.Contains(t, dst.Body.String(), `"error"`)
		})
	}
}

func TestModelHubStreamIncompleteReturnsOnlyVerifiedID(t *testing.T) {
	for name, tail := range map[string]string{
		"missing finish":       hubTextDone,
		"missing done":         hubTextFinish + hubTextUsage,
		"uncommitted sentinel": hubTextFinish + hubTextUsage + "data: [DONE]\n",
		"uncommitted usage":    hubTextFinish + strings.TrimSuffix(hubTextUsage, "\n"),
		"error event":          "event: error\ndata: private\n\n" + hubTextFinish + hubTextDone,
		"in-band error":        `data: {"error":{"message":"private"}}` + "\n\n" + hubTextDone,
		"choice error":         strings.Replace(hubTextFinish, `"stop"`, `"error"`, 1) + hubTextDone,
		"filter":               strings.Replace(hubTextFinish, `"stop"`, `"content_filter"`, 1) + hubTextDone,
		"non-text choice":      strings.Replace(hubTextFinish, `"delta":{}`, `"delta":{"audio":{}}`, 1) + hubTextDone,
		"late content":         hubTextFinish + hubTextStart + hubTextDone,
		"oversized event":      strings.Repeat(": "+strings.Repeat("X", 1024)+"\n", 1024) + "\n" + hubTextFinish + hubTextDone,
	} {
		t.Run(name, func(t *testing.T) {
			task, resp := hubStreamFixture(hubTextStart + tail)
			dst := httptest.NewRecorder()
			got, err := hubStream(t.Context(), task, resp, dst)
			require.ErrorIs(t, err, errHubReceipt)
			require.Equal(t, HubReceipt{ID: "remote_1"}, got)
			require.NotContains(t, dst.Body.String(), "private")
			require.NotContains(t, dst.Body.String(), "[DONE]")
			require.Contains(t, dst.Body.String(), `"error"`)
		})
	}
}

func TestModelHubStreamAdmissionAndDeadline(t *testing.T) {
	for name, change := range map[string]func(*HubTask, *http.Response){
		"path":               func(task *HubTask, _ *http.Response) { task.Path = "/responses" },
		"capability":         func(task *HubTask, _ *http.Response) { task.Capability = "image" },
		"not stream":         func(task *HubTask, _ *http.Response) { task.Stream = false },
		"http status":        func(_ *HubTask, r *http.Response) { r.StatusCode = http.StatusAccepted },
		"wrong format":       func(_ *HubTask, r *http.Response) { r.Header.Set("Content-Type", "application/json") },
		"conflicting header": func(_ *HubTask, r *http.Response) { r.Header.Set("X-Generation-Id", "other") },
		"conflicting task":   func(task *HubTask, _ *http.Response) { task.UpstreamID = "other" },
		"duplicate type":     func(_ *HubTask, r *http.Response) { r.Header.Add("Content-Type", "application/json") },
	} {
		t.Run(name, func(t *testing.T) {
			task, resp := hubStreamFixture(hubTextStart + hubTextFinish + hubTextDone)
			change(task, resp)
			got, err := hubStream(t.Context(), task, resp, io.Discard)
			require.ErrorIs(t, err, errHubReceipt)
			require.Empty(t, got)
		})
	}

	task, resp := hubStreamFixture(hubTextStart + hubTextFinish + hubTextUsage + hubTextDone)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dst := hubStreamWriteFunc(func(p []byte) (int, error) { cancel(); return 0, io.ErrClosedPipe })
	got, err := hubStream(ctx, task, resp, dst)
	require.ErrorIs(t, err, errHubReceipt)
	require.Equal(t, HubReceipt{ID: "remote_1"}, got)
}
