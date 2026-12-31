//go:build unit

package service

import (
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/stretchr/testify/require"
)

func TestSourcesUsageEvidenceRepairedResponses(t *testing.T) {
	const initial = `data: {"type":"response.created","response":{"usage":{"input_tokens":7}}}` + "\n\n"
	const delta = `{"type":"response.output_text.delta","delta":"private-marker"}`
	const update = `{"type":"response.in_progress","response":{"usage":{"input_tokens":7,"output_tokens":1}}}`
	const completed = `{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":7,"output_tokens":2}}}`
	const joined = "data: " + delta + completed
	const success = "data: " + completed + "\n\n"
	for _, route := range []string{"standard", "async", "passthrough"} {
		for _, tc := range []struct {
			name, wire                            string
			tool, disconnected, initial, complete bool
		}{
			{name: "EOF after single newline", wire: joined + "\n"},
			{name: "prior valid usage", wire: initial + joined + "\n", initial: true},
			{name: "buffered blank", wire: joined + "\r\n\r\n", disconnected: true},
			{name: "terminal first", wire: chatText + "data: " + completed + delta + "\n"},
			{name: "same physical event", wire: "data: " + delta + update + "\n" + success},
			{name: "after independent repair", wire: "data: " + delta + update + "\n\n" + success, complete: true},
			{name: "unrepaired terminal", wire: initial + chatText + success, initial: true, complete: true},
			{name: "tool adapter repair", wire: joined + "\n", tool: true},
			{name: "tool adapter adds blank", wire: chatText + "data: " + completed + "\n", tool: true},
			{name: "tool adapter rewrites boundaries", wire: chatText + success, tool: true},
		} {
			t.Run(route+"/"+tc.name, func(t *testing.T) {
				account := newOpenAIRejectedFieldTestAccount()
				account.Extra["openai_passthrough"] = route == "passthrough"
				resp := evidenceSSE(tc.wire)
				if tc.tool {
					resp.Body = newResponsesClientToolStreamBody(resp.Body, apicompat.ResponsesClientToolMapping{
						CustomTools: map[string]bool{"fixture": true},
					}, defaultMaxLineSize, nil)
				}
				up := &httpUpstreamRecorder{resp: resp}
				s := newOpenAIRejectedFieldTestService(up)
				if route == "async" {
					s.cfg.Gateway.StreamDataIntervalTimeout = 5
				}
				body := []byte(`{"model":"gpt-5.1","stream":true,"input":"private-marker"}`)
				c, out := chatKeepaliveContext()
				c.Request = newOpenAIRejectedFieldTestContext(body).Request
				if tc.disconnected {
					c.Writer = &failWriteResponseWriter{ResponseWriter: c.Writer}
				}
				result, err := s.Forward(t.Context(), c, account, body)
				require.NoError(t, err)
				require.Len(t, up.requests, 1)
				require.NotNil(t, result)
				require.Equal(t, 7, result.Usage.InputTokens)
				require.Equal(t, 2, result.Usage.OutputTokens)
				if !tc.disconnected {
					require.Equal(t, 1, strings.Count(out.Body.String(), `"type":"response.output_text.delta"`))
					require.Equal(t, 1, strings.Count(out.Body.String(), `"type":"response.completed"`))
				}
				want := &StreamUsageEvidence{Protocol: "responses", InitialUsage: tc.initial, DownstreamAborted: tc.disconnected, EndReason: "eof"}
				if tc.complete {
					want.TerminalUsage, want.TerminalEvent, want.EndReason = true, "response.completed", "completed"
				}
				require.Equal(t, want, recordOpenAIStreamUsage(t, account, result))
			})
		}
	}
}
