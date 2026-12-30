//go:build unit

package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func closeInflightSocket(t *testing.T, conn *coderws.Conn) {
	t.Helper()
	if err := conn.CloseNow(); err != nil && !errors.Is(err, net.ErrClosed) {
		t.Errorf("close local test socket: %v", err)
	}
}

// Real local client and handler. Bridge reads synthetic SSE pipes, both
// native modes connect only to the loopback fixture below.
func TestInflightWebSocketModes(t *testing.T) {
	for _, mode := range []string{service.OpenAIWSIngressModeCtxPool, service.OpenAIWSIngressModePassthrough, service.OpenAIWSIngressModeHTTPBridge} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			r, s := inflightTestRouter(t)
			accounts := inflightTestAccounts(false)[:1]
			accounts[0].Extra["openai_apikey_responses_websockets_v2_enabled"] = true
			accounts[0].Extra["openai_apikey_responses_websockets_v2_mode"] = mode
			frames := make(chan string)
			stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				conn, err := coderws.Accept(w, req, nil)
				if err != nil {
					return
				}
				defer closeInflightSocket(t, conn)
				for range 2 {
					if _, _, err := conn.Read(ctx); err != nil {
						return
					}
					for range 4 {
						select {
						case frame := <-frames:
							if conn.Write(ctx, coderws.MessageText, []byte(frame)) != nil {
								return
							}
						case <-ctx.Done():
							return
						}
					}
				}
			}))
			defer stub.Close()
			accounts[0].Credentials["base_url"] = stub.URL
			up := &openAIPassthroughKeepaliveUpstream{}
			var pipes []*io.PipeWriter
			for range 2 {
				in, out := io.Pipe()
				defer func() { require.NoError(t, out.Close()) }()
				up.responses = append(up.responses, &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: in})
				pipes = append(pipes, out)
			}
			h, usage := newResponsesPoolHandler(t, up, accounts)
			h.concurrencyHelper = inflightSlots()
			h.cfg.Default.RateMultiplier = 1
			h.cfg.Security.URLAllowlist.AllowInsecureHTTP = true
			ws := &h.cfg.Gateway.OpenAIWS
			ws.Enabled, ws.APIKeyEnabled, ws.ResponsesWebsocketsV2, ws.ModeRouterV2Enabled = true, true, true, true
			ws.DialTimeoutSeconds, ws.ReadTimeoutSeconds, ws.WriteTimeoutSeconds = 5, 5, 5
			defer h.gatewayService.CloseOpenAIWSPool()
			done := make(chan struct{})
			r.GET("/v1/responses", func(c *gin.Context) { defer close(done); h.ResponsesWebSocket(c) })
			server := httptest.NewServer(r)
			defer server.Close()
			client, _, err := coderws.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/v1/responses", nil)
			require.NoError(t, err)
			defer closeInflightSocket(t, client)
			var prior string
			for i := range 2 {
				err = client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.1","input":"fixture"}`))
				require.NoError(t, err)
				waiting := inflightWait(t, s, 1, "waiting", 1)[0]
				require.Equal(t, i+1, waiting.Turn)
				require.Equal(t, accounts[0].Name, waiting.AccountName)
				require.NotEqual(t, prior, waiting.LiveID)
				require.Empty(t, waiting.RequestID)
				prior = waiting.LiveID
				write := func(frame string) {
					if mode == service.OpenAIWSIngressModeHTTPBridge {
						_, err := fmt.Fprint(pipes[i], "data: "+frame+"\n\n")
						require.NoError(t, err)
					} else {
						select {
						case frames <- frame:
						case <-ctx.Done():
							t.Fatal("local upstream unavailable")
						}
					}
				}
				responseID := fmt.Sprintf("resp_fixture_%d", i)
				write(fmt.Sprintf(`{"type":"response.created","id":"evt_transport","response":{"id":%q}}`, responseID))
				write(`{"type":"response.output_text.delta","delta":""}`)
				f, ok := sourcesinflight.Parse("request_id="+responseID, 7, true)
				require.True(t, ok)
				require.Eventually(t, func() bool {
					out := s.List(ctx, f)
					return out.Available && len(out.Items) == 1 && out.Items[0].Stage == "waiting" &&
						out.Items[0].FirstTokenMS == nil && out.Items[0].LiveID == prior
				}, 2*time.Second, 10*time.Millisecond)
				write(inflightDelta)
				active := inflightWait(t, s, 1, "streaming", 1)[0]
				require.Equal(t, prior, active.LiveID)
				require.Equal(t, responseID, active.RequestID)
				write(strings.Replace(inflightCompleted, "resp_fixture", responseID, 1))
				require.NoError(t, pipes[i].Close())
				for _, kind := range []string{"response.created", "response.output_text.delta", "response.output_text.delta", "response.completed"} {
					_, msg, err := client.Read(ctx)
					require.NoError(t, err)
					require.Equal(t, kind, gjson.GetBytes(msg, "type").String())
				}
				inflightWait(t, s, 0, "", 0)
			}
			closeInflightSocket(t, client)
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal("socket handler did not stop")
			}
			records := usage.snapshot()
			require.Len(t, records, 2)
			require.NotEqual(t, records[0].RequestID, records[1].RequestID)
			for i, r := range records {
				require.Equal(t, fmt.Sprintf("resp_fixture_%d", i), r.RequestID)
				require.Equal(t, 3, r.OutputTokens)
			}
		})
	}
}
