//go:build unit

package handler

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestResponsesSizeLimitStopsWithoutSwitching(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, mode := range []string{"uncommitted", "keepalive", "after_output"} {
		t.Run(mode, func(t *testing.T) {
			first := ""
			if mode == "after_output" {
				first = "data: " + `{"type":"response.output_text.delta","delta":"ready"}` + "\n\n"
			}
			wire := first + "event: response.output_text.delta\ndata: " + `{"type":"response.output_text.delta","delta":"private-` + strings.Repeat("x", 4096) + `"}` + "\n\n"
			up := newAstraProCapturedUpstream(&http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(wire))}, astra200())
			h := newOpenAIResponsesFailoverTestHandler(t, up)
			h.cfg.Gateway.MaxLineSize = 1024
			c, rec := newAstraProFailoverContext(t, `{"model":"gpt-5.1","stream":true,"input":"ok"}`)
			if mode == "keepalive" {
				c.Header("Content-Type", "text/event-stream")
				_, err := c.Writer.WriteString(": ping\n\n")
				require.NoError(t, err)
				c.Writer.Flush()
			}
			h.Responses(c)
			_, attempts, _ := up.snapshot()
			require.Len(t, attempts, 1)
			out := rec.Body.String()
			require.NotContains(t, out, "private-")
			require.NotContains(t, out, "temporarily unavailable")
			if mode == "uncommitted" {
				require.Equal(t, http.StatusBadGateway, rec.Code)
				require.Contains(t, rec.Result().Header.Get("Content-Type"), "application/json")
				require.Equal(t, "false", rec.Result().Header.Get("X-Should-Retry"))
				require.Equal(t, service.OpenAIResponseTooLargeCode, gjson.Get(out, "error.code").String())
				return
			}
			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, 1, strings.Count(out, "event: response.failed\n"))
			require.Equal(t, mode == "after_output", strings.Contains(out, "ready"))
			require.NotContains(t, out, "event: error\n")
			_, errObj := parseResponsesFailedSSE(t, out[strings.Index(out, "event: response.failed\n"):])
			require.Equal(t, service.OpenAIResponseTooLargeCode, errObj["code"])
			require.NotEmpty(t, errObj["message"])
		})
	}
}

func TestDelegatedResponsesSizeLimitKeepsConfirmedUsageOnce(t *testing.T) {
	for _, preview := range []bool{false, true} {
		name := "json"
		if preview {
			name = "heartbeat"
		}
		t.Run(name, func(t *testing.T) {
			account := poolOpenAIAccount(41402, 41011, 0)
			account.Credentials["pool_mode"] = true
			account.Credentials["pool_mode_retry_status_codes"] = []any{float64(http.StatusBadGateway)}
			h := newCompositePoolMessagesHarness(t, []*service.Account{account, poolOpenAIAccount(41403, 41011, 1)})
			h.handler.cfg.Gateway.MaxLineSize = 1024
			h.openAIUpstream.respond = func(compositePoolUpstreamCall, int) *http.Response {
				wire := `data: {"type":"response.in_progress","response":{"id":"resp_staged","usage":{"input_tokens":7}}}` + "\n\n" + "data: " + strings.Repeat("x", 4096) + "\n\n"
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(wire))}
			}
			c, rec := h.newRequest(t, "/v1/responses", `{"model":"my-model","stream":true,"input":"ok"}`, service.PlatformAnthropic, service.PlatformOpenAI)
			if preview {
				c.Header("Content-Type", "text/event-stream")
				_, err := c.Writer.WriteString(": ping\n\n")
				require.NoError(t, err)
				c.Writer.Flush()
			}
			h.handler.Responses(c)
			require.Len(t, h.openAIUpstream.snapshot(), 1)
			require.Empty(t, h.gwUpstream.snapshot())
			logs := h.usageRepo.snapshot()
			require.Len(t, logs, 1)
			require.Equal(t, 7, logs[0].InputTokens)
			require.NotContains(t, rec.Body.String(), "resp_staged")
			if preview {
				_, e := parseResponsesFailedSSE(t, strings.TrimPrefix(rec.Body.String(), ": ping\n\n"))
				require.Equal(t, service.OpenAIResponseTooLargeCode, e["code"])
			} else {
				require.Equal(t, http.StatusBadGateway, rec.Code)
				require.Contains(t, rec.Result().Header.Get("Content-Type"), "application/json")
				require.Equal(t, service.OpenAIResponseTooLargeCode, gjson.GetBytes(rec.Body.Bytes(), "error.code").String())
			}
		})
	}
}
