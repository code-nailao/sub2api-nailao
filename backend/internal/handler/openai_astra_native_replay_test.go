//go:build unit

package handler

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAstraNativeReplayHTTPPreservesVideoAndClockHistory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const tools = `[{"type":"video_read","execution":"client"},{"type":"clock"}]`
	const history = `[
		{"type":"message","role":"user","content":[{"type":"input_video_reference","execution":"client","video_id":"clip"}]},
		{"type":"reasoning_deadline","id":"rd_fixture","deadline":"2026-01-02T00:00:00Z","reason":"activated"},
		{"type":"video_metadata_call","id":"meta-item","call_id":"call_meta","execution":"client","video_id":"clip"},
		{"type":"video_metadata_call_output","id":"meta-result","call_id":"call_meta","execution":"client","output":{"width":16,"height":16,"duration_seconds":2,"source_fps":1,"has_audio":true}},
		{"type":"reasoning","summary":[],"encrypted_content":"fixture"},
		{"type":"current_time_reminder","id":"ctr_fixture","current_time":"2026-01-01T00:00:00Z"},
		{"type":"clock_call","id":"cc_fixture","call_id":"call_clock"},
		{"type":"clock_call_output","id":"cco_fixture","call_id":"call_clock","output":"2026-01-01T00:01:00Z"},
		{"type":"video_read_call","id":"read-item","call_id":"call_read","execution":"client","video_id":"clip","start_seconds":0,"end_seconds":1,"modalities":["frames","audio"],"frames":{"fps":1},"compression":0.05,"status":"completed"},
		{"type":"video_read_call_output","id":"read-result","call_id":"call_read","execution":"client","status":"completed","output":{"frames":[{"timestamp_seconds":0.5,"image_url":"data:image/png;base64,AA=="}],"audio":{"start_seconds":0,"audio_url":"data:audio/wav;base64,AA=="}}}
	]`
	for _, accountType := range []string{service.AccountTypeOAuth, service.AccountTypeAPIKey} {
		for _, passthrough := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/passthrough=%t", accountType, passthrough), func(t *testing.T) {
				accounts := solToolsTestAccounts(true)
				delete(accounts[0].Credentials, "model_mapping")
				accounts[0].Extra["openai_passthrough"] = passthrough
				if accountType == service.AccountTypeOAuth {
					accounts[0].Type = accountType
					accounts[0].Credentials = map[string]any{"access_token": "fixture"}
				}
				upstream := newAstraProCapturedUpstream(astra200())
				h, _ := newSolToolsFailoverHandler(t, accounts, upstream)
				// An output from an earlier turn may omit execution. It is required on replay.
				clientHistory := strings.Replace(history, `"call_id":"call_read","execution":"client"`, `"call_id":"call_read"`, 1)
				body := fmt.Sprintf(`{"model":"gpt-6.3-astra","stream":false,"store":false,"tools":%s,"input":%s}`, tools, clientHistory)
				c, rec := newAstraProFailoverContext(t, body)
				h.Responses(c)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				_, _, bodies := upstream.snapshot()
				require.Len(t, bodies, 1)
				require.JSONEq(t, tools, gjson.GetBytes(bodies[0], "tools").Raw)
				require.JSONEq(t, history, gjson.GetBytes(bodies[0], "input").Raw)
			})
		}
	}
}
