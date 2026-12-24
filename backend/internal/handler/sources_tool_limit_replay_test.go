//go:build unit

package handler

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Keep the account sequence and the posted payload separate from the usage
// repository. A successful result from a different account would otherwise
// conceal the duplicate submission.
type toolLimitUpstream struct {
	service.HTTPUpstream
	ids       []int64
	limits    []bool
	responses []*http.Response
}

func (u *toolLimitUpstream) Do(req *http.Request, _ string, id int64, _ int) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	u.ids = append(u.ids, id)
	u.limits = append(u.limits, gjson.GetBytes(body, "max_tool_calls").Exists())
	if len(u.responses) == 0 {
		return nil, io.ErrUnexpectedEOF
	}
	r := u.responses[0]
	u.responses = u.responses[1:]
	return r, nil
}

type interruptedToolStream struct{ io.Reader }

func (r interruptedToolStream) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err == io.EOF {
		return n, io.ErrUnexpectedEOF
	}
	return n, err
}

func toolLimitReply(status int, payload string) *http.Response {
	mime := "application/json"
	if strings.HasPrefix(payload, "data:") {
		mime = "text/event-stream"
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {mime}}, Body: io.NopCloser(strings.NewReader(payload))}
}

func TestResponsesToolLimitLifecycle(t *testing.T) {
	const clean = `{"error":{"code":"unknown_parameter","message":"Unsupported parameter: max_tool_calls","param":"max_tool_calls"}}`
	const created = "data: " + `{"type":"response.created","response":{"id":"resp_local","status":"in_progress"}}` + "\n\n"
	const metered = "data: " + `{"type":"response.in_progress","response":{"usage":{"input_tokens":7,"output_tokens":3}}}` + "\n\n"
	const search = "data: " + `{"type":"response.output_item.done","item":{"type":"web_search_call","status":"completed","id":"ws_test"}}` + "\n\n"
	const failed = "data: " + `{"type":"response.failed","response":{"id":"resp_local","status":"failed","error":{"code":"server_error","message":"Overloaded"}}}` + "\n\n"
	const billed = "data: " + `{"type":"response.failed","response":{"id":"resp_local","status":"failed","error":{"code":"server_error","message":"Overloaded"},"usage":{"input_tokens":7,"output_tokens":3}}}` + "\n\n"
	const completed = "data: " + `{"type":"response.completed","response":{"id":"resp_local","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":7,"output_tokens":3}}}` + "\n\n"
	for _, pass := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			for _, tc := range []struct {
				name            string
				status          int
				payload         string
				billed, success bool
			}{
				{"metered", 200, created + billed, true, false},
				{"progressive", 200, created + metered + failed, true, false},
				{"duplicate_snapshot", 200, created + metered + billed, true, false},
				{"tool_done", 200, created + search + failed, false, false},
				{"tool_then_usage", 200, created + search + billed, true, false},
				{"unknown", 200, created + failed, false, false},
				{"stream_eof", 200, created + metered, true, false},
				{"done_without_terminal", 200, created + metered + "data: [DONE]\n\n", true, false},
				{"failed_status", 200, created + metered + "data: " + `{"type":"response.done","response":{"status":"failed"}}` + "\n\n", true, false},
				{"truncated_sse", 200, created + metered + "data: {", true, false},
				{"nested", 502, `{"error":{"message":"Unavailable","usage":{"input_tokens":7}}}`, false, false},
				{"cost", 502, `{"error":{"message":"Unavailable"},"cost":1}`, false, false},
				{"veto", 502, `{"error":{"message":"Unavailable"}}`, false, false},
				{"truncated", 502, `{"error":{"message":"Unavailable"}}`, false, false},
				{"bad_gateway", 502, `{"error":{"message":"Unavailable"}}`, false, false},
				{"second_validation", 400, `{"error":{"message":"Unsupported parameter: truncation"}}`, false, false},
				{"success", 200, created + completed, true, true},
			} {
				t.Run(fmt.Sprintf("%s/pass=%v/stream=%v", tc.name, pass, stream), func(t *testing.T) {
					final := toolLimitReply(tc.status, tc.payload)
					if tc.name == "veto" {
						final.Header.Set("X-Should-Retry", "false")
					}
					if tc.name == "truncated_sse" {
						final.Body = io.NopCloser(interruptedToolStream{strings.NewReader(tc.payload)})
					}
					if tc.name == "truncated" {
						final.ContentLength = int64(len(tc.payload) + 5)
					}
					up := &toolLimitUpstream{responses: []*http.Response{toolLimitReply(400, clean), final, toolLimitReply(200, completed)}}
					h, usage := newResponsesPoolHandler(t, up, toolLimitAccounts(pass))
					c, rec, _ := newOpenAIPassthroughKeepaliveContext(t)
					body := fmt.Sprintf(`{"model":"gpt-5.1","stream":%t,"max_tool_calls":1,"truncation":"auto","tools":[{"type":"web_search"}],"input":"test"}`, stream)
					c.Request = httptest.NewRequest(http.MethodPost, "/openai/v1/responses", strings.NewReader(body))
					c.Request.Header.Set("Content-Type", "application/json")
					h.Responses(c)
					require.Equal(t, []int64{1, 1}, up.ids)
					require.Equal(t, []bool{true, false}, up.limits)
					logs := usage.snapshot()
					if tc.billed {
						require.Len(t, logs, 1)
						require.EqualValues(t, 1, logs[0].AccountID)
						require.Equal(t, 7, logs[0].InputTokens)
						require.Equal(t, 3, logs[0].OutputTokens)
					} else {
						require.Empty(t, logs)
					}
					if tc.success {
						require.Equal(t, http.StatusOK, rec.Code)
						require.Contains(t, rec.Body.String(), "completed")
					} else {
						require.NotContains(t, rec.Body.String(), "response.completed")
						if tc.status == 200 && tc.name != "stream_eof" && tc.name != "truncated_sse" {
							if stream {
								require.Contains(t, rec.Body.String(), "response.failed")
							} else {
								require.Equal(t, http.StatusBadGateway, rec.Code)
							}
						}
					}
				})
			}
		}
	}
}

func toolLimitAccounts(pass bool) []service.Account {
	var accounts []service.Account
	for i := 1; i <= 2; i++ {
		accounts = append(accounts, service.Account{
			ID: int64(i), Name: "local", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
			Status: service.StatusActive, Schedulable: true, Priority: i, Concurrency: 1,
			Credentials: map[string]any{"api_key": "fixture", "pool_mode": true, "pool_mode_retry_status_codes": []any{400, 502}},
			Extra:       map[string]any{"openai_passthrough": pass},
		})
	}
	return accounts
}

func TestResponsesToolLimitCleanAdmissionFailure(t *testing.T) {
	for _, pass := range []bool{false, true} {
		accounts := toolLimitAccounts(pass)
		accounts[0].Credentials["pool_mode"] = false
		up := &toolLimitUpstream{responses: []*http.Response{
			toolLimitReply(429, `{"error":{"code":"rate_limit_exceeded","message":"Rate limit exceeded"}}`),
			toolLimitReply(200, openAIPassthroughKeepaliveSuccessSSE),
		}}
		h, usage := newResponsesPoolHandler(t, up, accounts)
		c, rec, _ := newOpenAIPassthroughKeepaliveContext(t)
		c.Request = httptest.NewRequest(http.MethodPost, "/openai/v1/responses", strings.NewReader(`{"model":"gpt-5.1","stream":true,"max_tool_calls":1,"input":"test"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h.Responses(c)
		require.Equal(t, []int64{1, 2}, up.ids)
		require.Equal(t, []bool{true, true}, up.limits)
		require.Equal(t, http.StatusOK, rec.Code)
		logs := usage.snapshot()
		require.Len(t, logs, 1)
		require.EqualValues(t, 2, logs[0].AccountID)
	}
}

// Feed individual bytes through both API Key paths. Check what an SSE
// subscriber actually receives, including the event name before the JSON.
func TestResponsesToolLimitCommittedEventOrder(t *testing.T) {
	const reject = `{"error":{"code":"unknown_parameter","param":"max_tool_calls"}}`
	const start = "event: response.created\ndata: " + `{"type":"response.created","response":{"id":"resp_local","status":"in_progress"}}` + "\n\n"
	const multi = "event: response.in_progress\ndata: " + `{"type":"response.in_progress",` + "\ndata: " + `"response":{"usage":{"input_tokens":7,"output_tokens":3}}}` + "\n\n"
	const delta = "event: response.output_text.delta\ndata: " + `{"type":"response.output_text.delta","delta":"hello"}` + "\n\n"
	const done = "event: response.completed\ndata: " + `{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]}]}}` + "\n\n"
	const failure = "event: response.completed\ndata: " + `{"type":"response.completed",` + "\ndata: " + `"response":{"status":"failed","error":{"code":"server_error"}}}` + "\n\n"
	for _, pass := range []bool{false, true} {
		for _, tc := range []struct{ name, end, terminal string }{
			{"complete", done, "response.completed"},
			{"failed", failure, "response.failed"},
			{"partial", strings.TrimSuffix(done, "\n"), ""},
		} {
			t.Run(fmt.Sprintf("%s/pass=%t", tc.name, pass), func(t *testing.T) {
				wire := strings.ReplaceAll(start+multi+delta+tc.end, "\n", "\r\n")
				final := toolLimitReply(http.StatusOK, wire)
				final.Header.Set("Content-Type", "text/event-stream")
				var src io.Reader = iotest.OneByteReader(strings.NewReader(wire))
				if tc.terminal == "" {
					src = interruptedToolStream{src}
				}
				final.Body = io.NopCloser(src)
				up := &toolLimitUpstream{responses: []*http.Response{toolLimitReply(http.StatusBadRequest, reject), final}}
				h, usage := newResponsesPoolHandler(t, up, toolLimitAccounts(pass))
				c, rec, _ := newOpenAIPassthroughKeepaliveContext(t)
				c.Request = httptest.NewRequest(http.MethodPost, "/openai/v1/responses", strings.NewReader(`{"model":"gpt-5.1","stream":true,"max_tool_calls":1,"input":"test"}`))
				c.Request.Header.Set("Content-Type", "application/json")
				h.Responses(c)
				require.Equal(t, []int64{1, 1}, up.ids)
				require.Equal(t, []bool{true, false}, up.limits)
				logs := usage.snapshot()
				require.Len(t, logs, 1)
				require.Equal(t, 7, logs[0].InputTokens)
				require.Equal(t, 3, logs[0].OutputTokens)
				var seen []string
				for _, frame := range strings.Split(rec.Body.String(), "\n\n") {
					var event, data string
					for _, line := range strings.Split(frame, "\n") {
						if name, ok := strings.CutPrefix(line, "event:"); ok {
							event = strings.TrimSpace(name)
						}
						if value, ok := strings.CutPrefix(line, "data:"); ok {
							data = strings.TrimSpace(value)
						}
					}
					if data == "" {
						continue
					}
					require.True(t, gjson.Valid(data), data)
					kind := gjson.Get(data, "type").Str
					require.Equal(t, event, kind, frame)
					if kind == "response.failed" {
						require.Equal(t, "failed", gjson.Get(data, "response.status").Str)
						require.True(t, gjson.Get(data, "response.error.code").Exists())
					}
					seen = append(seen, kind)
				}
				terminal := tc.terminal
				if terminal == "" {
					// Each route reports the interruption using its existing
					// error frame, never the unterminated completion.
					terminal = "error"
					if pass {
						terminal = "response.failed"
					}
				}
				want := []string{"response.created", "response.in_progress", "response.output_text.delta", terminal}
				require.Equal(t, want, seen, rec.Body.String())
				if tc.terminal != "response.completed" {
					require.NotContains(t, rec.Body.String(), "response.completed")
				}
			})
		}
	}
}
