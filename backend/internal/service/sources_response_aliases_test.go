//go:build unit

package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/stretchr/testify/require"
)

func TestSourcesDiagnosticAliasRequiresCompletedUpstreamResult(t *testing.T) {
	const message = `{"type":"message","role":"assistant","id":"msg_final","status":"completed"}`
	const reply = `{"object":"response","status":"completed","id":"resp_final","output":[` + message + `]}`
	const sse = `data: {"type":"response.completed","response":` + reply + "}\r\n\r\n"
	for _, tc := range []struct {
		name, body, response, message string
	}{
		{"complete", reply, "resp_final", "msg_final"},
		{"complete CRLF", sse, "resp_final", "msg_final"},
		{"prior history only", `{"status":"completed","id":"resp_final","input":[` + message + `],"metadata":{"id":"msg_fake"}}`, "resp_final", ""},
		{"wrong role", strings.Replace(reply, "assistant", "user", 1), "resp_final", ""},
		{"tool", strings.Replace(reply, `"message"`, `"function_call"`, 1), "resp_final", ""},
		{"partial item", strings.Replace(reply, `"msg_final","status":"completed"`, `"msg_final","status":"incomplete"`, 1), "resp_final", ""},
		{"credential item", strings.Replace(reply, "msg_final", "msg_sk-fixture", 1), "resp_final", ""},
		{"multi value", strings.Replace(reply, `"msg_final"`, `["msg_final","msg_other"]`, 1), "resp_final", ""},
		{"duplicate message field", strings.Replace(reply, `"msg_final"`, `"msg_final","\u0069d":"msg_other"`, 1), "resp_final", ""},
		{"partial response", strings.Replace(reply, "completed", "incomplete", 1), "", ""},
		{"reported error", strings.Replace(reply, `"output":`, `"error":{"code":"failure"},"output":`, 1), "", ""},
		{"incomplete details", strings.Replace(reply, `"output":`, `"incomplete_details":{},"output":`, 1), "", ""},
		{"duplicate response field", strings.Replace(reply, `"resp_final"`, `"resp_final","id":"resp_other"`, 1), "", ""},
		{"mismatched event type", "event: response.failed\r\n" + sse, "", ""},
		{"two terminals", sse + sse, "", ""},
		{"open event", strings.TrimSuffix(sse, "\r\n"), "", ""},
		{"metadata only", `data: {"type":"response.created","response":{"id":"resp_final"}}` + "\n\n" + strings.Replace(sse, `"id":"resp_final",`, "", 1), "", ""},
		{"not a response", strings.Replace(reply, `"object":"response"`, `"object":"message"`, 1), "", ""},
		{"oversized", strings.Replace(reply, `"output":`, `"padding":"`+strings.Repeat("a", maxTimingFrameBytes)+`","output":`, 1), "", ""},
		{"prewarm", reply, "", ""},
		{"websocket", reply, "", ""},
		{"forward failed", reply, "", ""},
		{"no owner", reply, "", ""},
		{"missing result", reply, "", ""},
		{"result mismatch", reply, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var snap timing.Snapshot
			defer timing.Register(func(s timing.Snapshot) { snap = s })()
			ctx, r := timing.Start(context.WithValue(t.Context(), ctxkey.ClientRequestID, "fixture"))
			if tc.name == "prewarm" {
				ctx = context.WithValue(ctx, openAICachePrewarmKey{}, true)
			}
			r.BeginForward(3, time.Now(), nil)
			r.BeginHTTP(httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil), time.Now())
			r.EndHTTP(200, "trace", 1)
			if tc.name != "no owner" {
				r.BindResponseOwner(1, 2, 3)
			}
			raw := []byte(tc.body)
			observeBufferedResponses(ctx, &upstreamResponseModelObserver{}, raw)
			clear(raw)
			forward := &OpenAIForwardResult{ResponseID: "resp_final", OpenAIWSMode: tc.name == "websocket"}
			var err error
			switch tc.name {
			case "result mismatch":
				forward.ResponseID = "resp_other"
			case "missing result":
				forward = nil
			case "forward failed":
				err = errors.New("fixture failure")
			}
			ObserveResponsesForward(ctx, r, forward, err)
			r.Finish(ctx, timing.Final{UserID: 1, APIKeyID: 2, AccountID: 3, StatusCode: 200})
			require.Len(t, snap.Attempts, 1)
			require.Equal(t, tc.response, snap.Attempts[0].ResponseID)
			require.Equal(t, tc.message, snap.Attempts[0].MessageID)
		})
	}
}
