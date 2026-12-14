//go:build unit

package service

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Exercise Forward, not only the stream writer: the caller must retain metered
// usage even when the terminal event cannot be delivered as a success.
func TestSourcesResponsesStreamID(t *testing.T) {
	const created = "event: response.created\n" + `data: {"type":"response.created","id":"evt_ignore","response":{"id":"resp_real","created_at":1700000000}}` + "\n\n"
	const delta = `data: {"type":"response.output_text.delta","item_id":"msg_item","delta":"ok"}` + "\n\n"
	const conflict = `data: {"type":"response.in_progress","response":{"id":"resp_other"}}` + "\n\n"
	const unrelated = `data: {"type":"response.output_item.done","id":"resp_wrong","item":{"type":"message","id":"msg_item"}}` + "\n\n"
	const terminal = `"created_at":1700000000,"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":11,"output_tokens":2,"total_tokens":13}`
	for _, mode := range []string{"normal", "async", "passthrough"} {
		for _, tc := range []struct {
			name, start, id, want string
		}{
			{"unchanged", created + delta, `"id":"resp_real",`, "resp_real"},
			{"repair", created + delta, "", "resp_real"},
			{"null", created, `"id":null,`, "resp_real"},
			{"blank", created, `"id":"  ",`, "resp_real"},
			{"named-only", strings.Replace(created, `"type":"response.created",`, "", 1), "", "resp_real"},
			{"done", created, "", "resp_real"},
			{"progress", strings.ReplaceAll(created, "response.created", "response.in_progress"), "", "resp_real"},
			{"terminal-only", unrelated + delta, `"id":"resp_final",`, "resp_final"},
			{"missing", unrelated + delta, "", ""},
			{"terminal-opaque", delta, `"id":"opaque-valid",`, "opaque-valid"},
			{"usage-only", "", "", ""},
			{"wrong-type", created, `"id":42,`, ""},
			{"missing-with-top-level", delta, "", ""},
			{"conflict", created + delta, `"id":"resp_other",`, ""},
			{"earlier-conflict", created + conflict + delta, "", ""},
			{"message-id", strings.Replace(created, "resp_real", "msg_item", 1) + delta, "", ""},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				wire := tc.start + "event: response.completed\n" + `data: {"type":"response.completed","sequence_number":7,"response":{` + tc.id + terminal + "}}\n\n"
				switch tc.name {
				case "named-only":
					wire = strings.Replace(wire, `"type":"response.completed",`, "", 1)
				case "done":
					wire = strings.ReplaceAll(wire, "response.completed", "response.done")
				case "missing-with-top-level":
					wire = strings.Replace(wire, `"sequence_number":7`, `"id":"resp_wrong","sequence_number":7`, 1)
				}
				upstream := &httpUpstreamRecorder{resp: &http.Response{
					StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
					Body: io.NopCloser(strings.NewReader(wire)),
				}}
				svc := newOpenAIImageGenerationControlTestService(upstream)
				if mode == "async" {
					svc.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 10
				}
				c, w := newOpenAIImageGenerationControlTestContext(true, "codex_cli_rs/0.166.0")
				acct := newOpenAIImageGenerationControlTestAccount()
				acct.Extra = map[string]any{"openai_passthrough": mode == "passthrough"}
				result, err := svc.Forward(t.Context(), c, acct, []byte(`{"model":"gpt-5.4","stream":true,"input":"test"}`))
				require.Len(t, upstream.requests, 1)
				require.NotNil(t, result)
				require.Equal(t, 11, result.Usage.InputTokens)
				require.Equal(t, 2, result.Usage.OutputTokens)
				require.Equal(t, tc.want, result.ResponseID)
				groupID := getOpenAIGroupIDFromContext(c)
				for _, id := range []string{"resp_real", "evt_ignore", "resp_wrong", "resp_other", "msg_item", "resp_final"} {
					require.Equal(t, id == tc.want, svc.HasPreviousResponseBinding(t.Context(), &groupID, id), "unexpected continuation binding for %s", id)
				}
				out := w.Body.String()
				if tc.want == "" {
					require.ErrorIs(t, err, errSourcesResponseID)
					var failover *UpstreamFailoverError
					require.NotErrorAs(t, err, &failover)
					require.True(t, IsResponseCommitted(c))
					require.NotContains(t, out, "response.completed")
					require.Equal(t, 1, strings.Count(out, "event: response.failed\n"))
					require.Contains(t, out, `"type":"response.failed"`)
					require.Contains(t, out, `"code":"invalid_upstream_response_id"`)
					_, data, ok := strings.Cut(out, "event: response.failed\ndata: ")
					require.True(t, ok)
					require.True(t, gjson.Valid(data))
					require.False(t, gjson.Get(data, "response.id").Exists())
					require.Equal(t, int64(7), gjson.Get(data, "sequence_number").Int())
					require.Contains(t, c.Keys, OpsUpstreamErrorsKey)
					return
				}
				require.NoError(t, err)
				event := "response.completed"
				if tc.name == "done" {
					event = "response.done"
				}
				require.Equal(t, 1, strings.Count(out, "event: "+event+"\n"))
				_, data, ok := strings.Cut(out, "event: "+event+"\ndata: ")
				require.True(t, ok)
				require.Equal(t, tc.want, gjson.Get(data, "response.id").String())
				require.Equal(t, int64(7), gjson.Get(data, "sequence_number").Int())
				require.Equal(t, int64(13), gjson.Get(data, "response.usage.total_tokens").Int())
				if tc.name == "unchanged" {
					require.Equal(t, wire, out)
				}
			})
		}
	}
}
