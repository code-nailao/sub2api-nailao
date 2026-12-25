//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Wait for the socket handler to exit before checking both the attempt
// sequence and usage. A staged failure can reach the client before AfterTurn.
func TestResponsesToolLimitWSBridgeAccounting(t *testing.T) {
	const reject = `{"error":{"code":"unknown_parameter","param":"max_tool_calls"}}`
	const progress = "data: " + `{"type":"response.in_progress","response":{"usage":{"input_tokens":7,"output_tokens":3}}}` + "\n\n"
	const tail = "data: " + `{"type":"response.failed","response":{"status":"failed","usage":{"input_tokens":81,"output_tokens":35}}}` + "\n"
	const complete = "data: " + `{"type":"response.completed","response":{"id":"resp_local","status":"completed","usage":{"input_tokens":9,"output_tokens":2}}}` + "\n\n"
	pad := "data: " + `{"type":"response.in_progress","padding":"` + strings.Repeat("x", 512<<10) + `"}` + "\n\n"
	for _, tc := range []struct {
		name, wire, terminal string
		in, out              int
	}{
		{"stage", progress + strings.Repeat(pad, 17) + complete, "response.failed", 7, 3},
		{"stage_unknown", strings.Repeat(pad, 17) + complete, "response.failed", 0, 0},
		{"direct", progress + tail, "", 7, 3},
		{"event", progress + pad + complete, "", 7, 3},
		{"partial", progress + tail, "", 7, 3},
		{"unconfirmed", tail, "", 0, 0},
		{"unknown", "data: " + `{"type":"response.created"}` + "\n\n", "", 0, 0},
		{"tool_only", "data: " + `{"type":"response.web_search_call.completed","cost":2}` + "\n\n", "", 0, 0},
		{"full_failure", progress + tail + "\n", "response.failed", 81, 35},
		{"success", progress + complete, "response.completed", 9, 2},
		{"admission", complete, "response.completed", 9, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			accounts := toolLimitAccounts(false)
			for i := range accounts {
				accounts[i].Extra["openai_apikey_responses_websockets_v2_enabled"] = true
				accounts[i].Extra["openai_apikey_responses_websockets_v2_mode"] = service.OpenAIWSIngressModeHTTPBridge
			}
			first := toolLimitReply(400, reject)
			ids, limits := []int64{1, 1}, []bool{true, false}
			if tc.name == "admission" {
				first = toolLimitReply(429, `{"error":{"code":"rate_limit_exceeded","message":"Rate limit exceeded"}}`)
				accounts[0].Credentials["pool_mode"] = false
				ids[1], limits[1] = 2, true
			}
			up := &toolLimitUpstream{responses: []*http.Response{first, toolLimitReply(200, tc.wire), toolLimitReply(200, complete)}}
			if tc.name == "direct" {
				up.responses = up.responses[1:]
				ids, limits = ids[:1], limits[:1]
			}
			h, usage := newResponsesPoolHandler(t, up, accounts)
			h.cfg.Default.RateMultiplier = 1
			ws := &h.cfg.Gateway.OpenAIWS
			ws.Enabled, ws.APIKeyEnabled, ws.ResponsesWebsocketsV2, ws.ModeRouterV2Enabled = true, true, true, true
			ws.DialTimeoutSeconds, ws.ReadTimeoutSeconds, ws.WriteTimeoutSeconds = 3, 3, 3
			if tc.name == "event" {
				h.cfg.Gateway.SSEEventMaxBytes = 1024
			}
			slots := &concurrencyCacheMock{
				acquireUserSlotFn:    func(context.Context, int64, int, string) (bool, error) { return true, nil },
				acquireAccountSlotFn: func(context.Context, int64, int, string) (bool, error) { return true, nil },
			}
			h.concurrencyHelper = NewConcurrencyHelper(service.NewConcurrencyService(slots), SSEPingFormatNone, time.Second)
			done := make(chan struct{})
			router := gin.New()
			router.GET("/openai/v1/responses", func(c *gin.Context) {
				defer close(done)
				groupID := int64(1)
				c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 1, GroupID: &groupID,
					User:  &service.User{ID: 1, Status: service.StatusActive},
					Group: &service.Group{ID: groupID, Platform: service.PlatformOpenAI, Status: service.StatusActive}})
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1, Concurrency: 1})
				h.ResponsesWebSocket(c)
			})
			server := httptest.NewServer(router)
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			client, _, err := coderws.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/openai/v1/responses", nil)
			require.NoError(t, err)
			defer client.CloseNow()
			require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.1","input":"test","max_tool_calls":1}`)))
			var seen []string
			for {
				_, msg, readErr := client.Read(ctx)
				if readErr != nil {
					require.NoError(t, ctx.Err())
					require.Empty(t, tc.terminal, readErr)
					break
				}
				kind := gjson.GetBytes(msg, "type").Str
				seen = append(seen, kind)
				if kind != "response.in_progress" && kind != "response.web_search_call.completed" {
					require.Equal(t, tc.terminal, kind)
					if strings.HasPrefix(tc.name, "stage") {
						require.Equal(t, "failed", gjson.GetBytes(msg, "response.status").Str)
					}
					break
				}
			}
			if strings.HasPrefix(tc.name, "stage") {
				require.Equal(t, []string{"response.failed"}, seen)
			}
			if tc.name == "tool_only" {
				require.Equal(t, []string{"response.web_search_call.completed"}, seen)
			} else if tc.terminal == "" {
				require.Empty(t, seen)
			}
			_ = client.CloseNow()
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal("socket handler did not finish")
			}
			require.Equal(t, ids, up.ids)
			require.Equal(t, limits, up.limits)
			logs := usage.snapshot()
			if tc.in == 0 {
				require.Empty(t, logs)
				return
			}
			require.Len(t, logs, 1)
			require.Equal(t, ids[len(ids)-1], logs[0].AccountID)
			require.Equal(t, tc.in, logs[0].InputTokens)
			require.Equal(t, tc.out, logs[0].OutputTokens)
		})
	}
}
