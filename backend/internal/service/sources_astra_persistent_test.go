//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const (
	astraPersistentModel  = "gpt-6.3-astra"
	astraPersistentCreate = `{"type":"response.create","model":"gpt-6.3-astra","reasoning":{"effort":"disabled","summary":"auto"},"input":"test"}`
	astraPersistentUpdate = `{"type":"response.create","model":"gpt-6.3-astra","reasoning":{"effort":"low"},"input":[{"type":"configuration_update","reasoning":{"effort":"disabled"}},{"role":"user","content":"test"}]}`
	astraDisabledErr      = `{"type":"error","status":400,"error":{"type":"invalid_request_error","message":"invalid requested reasoning effort: request.reasoning.effort has invalid value \"disabled\""}}`
	astraClockErr         = `{"type":"error","status":400,"error":{"type":"invalid_request_error","message":"Unsupported tool type: clock"}}`
)

func assertAstraPersistentWire(t *testing.T, wire []byte, path string) {
	t.Helper()
	require.True(t, gjson.ValidBytes(wire))
	require.False(t, gjson.GetBytes(wire, path+".effort").Exists())
	require.Equal(t, "24h", gjson.GetBytes(wire, path+".experimental.persistent.deadline").String())
	require.Len(t, gjson.GetBytes(wire, `tools.#(type=="clock")#`).Array(), 1)
}

func TestSourcesAstraPersistent(t *testing.T) {
	a := rawChatCompletionsTestAccount()
	for _, tc := range []struct {
		body, model string
		want        bool
	}{
		{astraPersistentCreate, astraPersistentModel, true},
		{astraPersistentUpdate, astraPersistentModel, true},
		{astraPersistentCreate, "gpt-6.3-astra-2026-12-11", true},
		{astraPersistentCreate, "gpt-6.2-astra", false},
		{astraPersistentCreate, "gpt-6.3-astra-other", false},
		{strings.Replace(astraPersistentCreate, "disabled", "max", 1), astraPersistentModel, false},
		{`{"input":[{"role":"user","content":"disabled","reasoning":{"effort":"disabled"}}]}`, astraPersistentModel, false},
		{`{"reasoning":{"experimental":{"persistent":{"deadline":"24h"}}},"tools":[{"type":"clock"}]}`, astraPersistentModel, false},
	} {
		raw := []byte(tc.body)
		wire, changed, err := prepareAstraPersistent(a, tc.model, raw)
		require.NoError(t, err)
		require.Equal(t, tc.want, changed)
		if !changed {
			require.Equal(t, raw, wire)
			continue
		}
		if tc.body == astraPersistentUpdate {
			assertAstraPersistentWire(t, wire, "input.0.reasoning")
			require.Equal(t, "low", gjson.GetBytes(wire, "reasoning.effort").String())
		} else {
			assertAstraPersistentWire(t, wire, "reasoning")
			require.Equal(t, "auto", gjson.GetBytes(wire, "reasoning.summary").String())
		}
		second, again, err := prepareAstraPersistent(a, tc.model, wire)
		require.NoError(t, err)
		require.False(t, again)
		require.Equal(t, wire, second)
	}
	body := []byte(`{"reasoning":{"effort":"low"},"tools":[{"type":"function","name":"lookup"},{"type":"clock"}],"input":[{"type":"configuration_update","reasoning":{"effort":"disabled"}},{"type":"configuration_update","reasoning":{"effort":"high"}},{"type":"configuration_update","reasoning":{"effort":"dis\u0061bled","experimental":{"other":true}}}]}`)
	wire, _, err := prepareAstraPersistent(a, astraPersistentModel, body)
	require.NoError(t, err)
	assertAstraPersistentWire(t, wire, "input.0.reasoning")
	assertAstraPersistentWire(t, wire, "input.2.reasoning")
	require.True(t, gjson.GetBytes(wire, "input.2.reasoning.experimental.other").Bool())
	require.Equal(t, "high", gjson.GetBytes(wire, "input.1.reasoning.effort").Str)
	require.Equal(t, "lookup", gjson.GetBytes(wire, "tools.0.name").Str)
	a.Type = AccountTypeOAuth
	unchanged, changed, err := prepareAstraPersistent(a, astraPersistentModel, body)
	require.NoError(t, err)
	require.False(t, changed)
	require.Equal(t, body, unchanged)
}

func TestSourcesAstraPersistentSafety(t *testing.T) {
	c, _ := newOpenAIImageGenerationControlTestContext(true, "codex_cli_rs/0.166.0")
	a := rawChatCompletionsTestAccount()
	wire := []byte(astraPersistentCreate)
	for _, v := range []string{astraPersistentCreate, astraPersistentUpdate} {
		denied := astraPersistentRejection(c, a, astraPersistentModel, []byte(v), []byte(v), 400, []byte(astraDisabledErr), true)
		require.NotNil(t, denied)
		require.True(t, denied.ShouldRetryNextAccount())
		require.False(t, denied.ShouldReportAccountScheduleFailure())
		require.False(t, denied.RetryableOnSameAccount)
		require.True(t, astraPersistentRetryMismatch(c, a, "gpt-6.2-astra"))
		require.False(t, astraPersistentRetryMismatch(c, a, astraPersistentModel))
	}
	for _, v := range []string{
		`{"previous_response_id":"resp_parent","input":"test"}`,
		`{"conversation":"conv","input":"test"}`,
		`{"input":[{"type":"function_call_output","call_id":"call_tool","output":"result"}]}`,
		`{"input":[{"role":"user","content":[{"type":"input_file","file_id":"file_test"}]}]}`,
		`{"input":[{"type":"reasoning","encrypted_content":"opaque"}]}`,
		`{"input":"test","tools":[{"type":"file_search"}]}`,
		`{"input":"test","client_metadata":{"task_id":"fixture"}}`,
		`{"input":[{"type":"configuration_update","response_id":"resp_parent"}]}`,
		`{"input":"test","prompt_cache_options":{"prewarm":true}}`,
	} {
		denied := astraPersistentRejection(c, a, astraPersistentModel, wire, []byte(v), 400, []byte(astraDisabledErr), true)
		require.NotNil(t, denied)
		require.False(t, denied.ShouldRetryNextAccount())
	}
	require.False(t, astraPersistentRejection(c, a, astraPersistentModel, wire, wire, 400, []byte(astraDisabledErr), false).ShouldRetryNextAccount())
	for _, v := range []string{
		astraClockErr,
		strings.Replace(astraDisabledErr, `"message"`, `"param":"tools[0].type","message"`, 1),
		strings.Replace(astraDisabledErr, `"message"`, `"output":[],"message"`, 1),
		strings.Replace(astraDisabledErr, `"status":400`, `"status":500`, 1),
		strings.Replace(astraDisabledErr, `"message"`, `"code":"content_policy_violation","message"`, 1),
		strings.Replace(astraDisabledErr, "invalid requested", "example: invalid requested", 1), strings.Replace(astraDisabledErr, `"status"`, `"usage":{},"status"`, 1), strings.Replace(astraDisabledErr, "invalid_request_error", "server_error", 1)} {
		require.Nil(t, astraPersistentRejection(c, a, astraPersistentModel, wire, wire, 400, []byte(v), true))
	}
	superseded := []byte(strings.Replace(astraPersistentUpdate, `{"role":"user"`, `{"type":"configuration_update","reasoning":{"effort":"low"}},{"role":"user"`, 1))
	require.Nil(t, astraPersistentRejection(c, a, astraPersistentModel, superseded, superseded, 400, []byte(astraDisabledErr), true))
	require.Nil(t, astraPersistentRejection(c, a, astraPersistentModel, wire, wire, 408, []byte(astraDisabledErr), true))
	require.Nil(t, astraPersistentRejection(c, a, "gpt-6.2-astra", wire, wire, 400, []byte(astraDisabledErr), true))
}

func TestSourcesAstraPersistentWS(t *testing.T) {
	for _, pt := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		up := newStagedPassthroughConn()
		capture := &openAIWSCaptureConn{}
		svc, a := sourcesIDPoolService(capture)
		if pt {
			svc = newPassthroughLifecycleService(passthroughLifecycleConfig(), up)
			a = passthroughLifecycleAccount()
		}
		end := []string{`{"type":"response.completed","response":{"id":"resp_first"}}`, `{"type":"response.completed","response":{"id":"resp_second"}}`}
		capture.events = [][]byte{[]byte(end[0]), []byte(end[1])}
		server, finished := startPassthroughLifecycleServer(t, ctx, svc, a)
		defer server.Close()
		conn := dialPassthroughLifecycleClientWithPayload(t, server, astraPersistentCreate)
		defer func() { _ = conn.CloseNow() }()
		var writes [][]byte
		for i, evt := range end {
			if i > 0 {
				require.NoError(t, conn.Write(ctx, coderws.MessageText, []byte(astraPersistentUpdate)))
			}
			if pt {
				writes = append(writes, requirePassthroughUpstreamWrite(t, up, 2*time.Second))
				up.Send(evt)
			}
			_, err := readPassthroughLifecycleFrame(t, conn, 2*time.Second)
			require.NoError(t, err)
		}
		_ = conn.Close(coderws.StatusNormalClosure, "done")
		select {
		case err := <-finished:
			require.NoError(t, err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if !pt {
			for _, w := range capture.writes {
				writes = append(writes, []byte(requestToJSONString(w)))
			}
		}
		require.Len(t, writes, 2)
		assertAstraPersistentWire(t, writes[0], "reasoning")
		assertAstraPersistentWire(t, writes[1], "input.0.reasoning")
	}
}

func TestSourcesAstraPersistentWSRejection(t *testing.T) {
	for _, mode := range []string{"bridge", "ctx-pool", "passthrough", "ws-to-sse"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			staged := newStagedPassthroughConn()
			capture := &openAIWSCaptureConn{events: [][]byte{[]byte(astraClockErr)}}
			svc, a := sourcesIDPoolService(capture)
			recorder := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 400, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(astraClockErr))}}
			var err error
			switch mode {
			case "bridge":
				svc.cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = true
				a.Extra = map[string]any{"openai_apikey_responses_websockets_v2_mode": OpenAIWSIngressModeHTTPBridge}
				svc.httpUpstream = recorder
			case "passthrough":
				svc = newPassthroughLifecycleService(passthroughLifecycleConfig(), staged)
				a = passthroughLifecycleAccount()
			}
			var wire []byte
			if mode == "ws-to-sse" {
				c, w := newOpenAIImageGenerationControlTestContext(true, "codex_cli_rs/0.166.0")
				_, err = svc.Forward(ctx, c, a, []byte(`{"model":"gpt-6.3-astra","input":"test","stream":true,"reasoning":{"effort":"disabled"}}`))
				require.Empty(t, w.Body.String())
			} else {
				server, finished := startPassthroughLifecycleServer(t, ctx, svc, a)
				defer server.Close()
				conn := dialPassthroughLifecycleClientWithPayload(t, server, astraPersistentCreate)
				defer func() { _ = conn.CloseNow() }()
				if mode == "passthrough" {
					wire = requirePassthroughUpstreamWrite(t, staged, 2*time.Second)
					staged.Send(astraClockErr)
				}
				select {
				case err = <-finished:
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
			var failover *UpstreamFailoverError
			require.ErrorAs(t, err, &failover)
			require.Equal(t, astraPersistentUnsupported, failover.Reason)
			require.True(t, failover.ShouldRetryNextAccount())
			if mode == "bridge" {
				require.Len(t, recorder.requests, 1)
				wire = recorder.lastBody
			} else if mode != "passthrough" {
				require.Len(t, capture.writes, 1)
				wire = []byte(requestToJSONString(capture.writes[0]))
			}
			assertAstraPersistentWire(t, wire, "reasoning")
		})
	}
}
