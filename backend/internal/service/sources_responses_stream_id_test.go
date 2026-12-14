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

const (
	codexIDUA      = "codex_exec/0.177.4"
	codexIDMessage = `{"type":"message","id":"msg_done","status":"completed","role":"assistant","content":[{"type":"output_text","text":"ok"}]}`
	codexIDTool    = `{"type":"function_call","id":"fc_done","status":"completed","name":"read_time","arguments":"{}","call_id":"call_done"}`
)

func codexIDEvents(item string) (string, string) {
	return `{"type":"response.output_item.done","item":` + item + `}`, strings.Replace(wsIDEnd, `"usage":`, `"output":[`+item+`],"usage":`, 1)
}

func TestSourcesResponsesStatelessCodex(t *testing.T) {
	done, end := codexIDEvents(codexIDMessage)
	call, toolEnd := codexIDEvents(codexIDTool)
	custom, customEnd := codexIDEvents(`{"type":"custom_tool_call","id":"ctc_done","namespace":"functions","name":"exec","input":"sample","call_id":"call_done"}`)
	const base = `"store":false`
	const ok = "response.completed"
	const fail = "response.failed"
	const incomplete = "response.incomplete"
	for _, tc := range []struct{ name, ua, fields, start, end, event, id string }{
		{"message", codexIDUA, base, done, end, ok, ""},
		{"tool", codexIDUA, base, call, toolEnd, ok, ""},
		{"custom", codexIDUA, base, custom, customEnd, ok, ""},
		{"custom-input-conflict", codexIDUA, base, custom, strings.Replace(customEnd, "sample", "different", 1), incomplete, ""},
		{"custom-namespace-conflict", codexIDUA, base, custom, strings.Replace(customEnd, "functions", "other", 1), incomplete, ""},
		{"custom-incomplete", codexIDUA, base, strings.Replace(custom, `"input"`, `"status":"in_progress","input"`, 1), customEnd, incomplete, ""},
		{"custom-empty", codexIDUA, base, strings.Replace(custom, "sample", "", 1), strings.Replace(customEnd, "sample", "", 1), incomplete, ""},
		{"repair", codexIDUA, base, wsIDStart, end, ok, "resp_real"},
		{"conflict", codexIDUA, base, wsIDStart + "\n" + done, strings.Replace(end, `"status"`, `"id":"resp_other","status"`, 1), incomplete, ""},
		{"wrong-type", codexIDUA, base, done, strings.Replace(end, `"status"`, `"id":42,"status"`, 1), incomplete, ""},
		{"earlier-wrong-type", codexIDUA, base, strings.Replace(wsIDStart, `"resp_real"`, "42", 1) + "\n" + done, end, incomplete, ""},
		{"no-delivery", codexIDUA, base, "", end, incomplete, ""},
		{"no-output", codexIDUA, base, "", wsIDEnd, incomplete, ""},
		{"partial", codexIDUA, base, done, strings.Replace(end, `"status":"completed"`, `"status":"incomplete"`, 1), incomplete, ""},
		{"error", codexIDUA, base, done, strings.Replace(end, `"usage"`, `"error":{"message":"failed"},"usage"`, 1), incomplete, ""},
		{"details", codexIDUA, base, done, strings.Replace(end, `"usage"`, `"incomplete_details":{"reason":"limit"},"usage"`, 1), incomplete, ""},
		{"no-usage", codexIDUA, base, done, strings.Replace(end, `"usage"`, `"ignored"`, 1), incomplete, ""},
		{"missing-tool", codexIDUA, base, call, end, incomplete, ""},
		{"wrong-call", codexIDUA, base, call, strings.Replace(toolEnd, "call_done", "call_other", 1), incomplete, ""},
		{"partial-tool", codexIDUA, base, strings.Replace(call, "completed", "in_progress", 1), toolEnd, incomplete, ""},
		{"stored", codexIDUA, `"store":true`, done, end, fail, ""},
		{"prewarm", codexIDUA, base + `,"generate":false`, done, end, fail, ""},
		{"background", codexIDUA, base + `,"background":true`, done, end, fail, ""},
		{"sdk-text", "test-client/1.0", base, done, end, ok, ""},
		{"sdk-tool", "OpenAI/Python", base, call, toolEnd, ok, ""},
		{"sdk-without-ua", "", base, done, end, ok, ""},
		{"sdk-conflict", "test-client/1.0", base, wsIDStart + "\n" + done, strings.Replace(end, `"status"`, `"id":"resp_other","status"`, 1), fail, ""},
		{"sdk-stored", "OpenAI/Python", `"store":true`, done, end, fail, ""},
		{"sdk-response-stored", "OpenAI/Python", base, done, strings.Replace(end, `"usage":`, `"store":true,"usage":`, 1), fail, ""},
		{"sdk-store-omitted", "OpenAI/Python", `"background":false`, done, end, fail, ""},
		{"sdk-background", "OpenAI/Python", base + `,"background":true`, done, end, fail, ""},
		{"sdk-default-confirmed", "OpenAI/Python", `"background":false`, done, strings.Replace(end, `"usage":`, `"store":false,"usage":`, 1), ok, ""},
		{"sdk-explicit-storage", "OpenAI/Python", `"store":true`, done, strings.Replace(end, `"usage":`, `"store":false,"usage":`, 1), fail, ""},
		{"sdk-content-conflict", "OpenAI/Python", base, done, strings.Replace(end, `"text":"ok"`, `"text":"edited"`, 1), fail, ""},
		{"sdk-no-done", "OpenAI/Python", base, "", end, fail, ""},
		{"sdk-no-usage", "OpenAI/Python", base, done, strings.Replace(end, `"usage"`, `"ignored"`, 1), fail, ""},
		{"sdk-conversation", "OpenAI/Python", base + `,"conversation":"conv_known"`, done, end, fail, ""},
		{"sdk-previous", "OpenAI/Python", base + `,"previous_response_id":"resp_known"`, done, end, fail, ""},
		{"sdk-prewarm", "OpenAI/Python", base + `,"generate":false`, done, end, fail, ""},
	} {
		for _, pass := range []bool{false, true} {
			mode := "normal"
			if pass {
				mode = "passthrough"
			}
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				wire := ""
				for _, ev := range strings.Split(tc.start+"\n"+tc.end, "\n") {
					if ev != "" {
						wire += "event: " + gjson.Get(ev, "type").Str + "\ndata: " + ev + "\n\n"
					}
				}
				up := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(wire))}}
				svc := newOpenAIImageGenerationControlTestService(up)
				c, w := newOpenAIImageGenerationControlTestContext(true, tc.ua)
				a := newOpenAIImageGenerationControlTestAccount()
				a.Extra = map[string]any{"openai_passthrough": pass}
				result, err := svc.Forward(t.Context(), c, a, []byte(`{"model":"gpt-5.1","input":"hello","stream":true,`+tc.fields+`}`))
				require.Len(t, up.requests, 1)
				require.NotNil(t, result)
				require.Equal(t, tc.id, result.ResponseID)
				require.Equal(t, int(gjson.Get(tc.end, "response.usage.input_tokens").Int()), result.Usage.InputTokens)
				out := w.Body.String()
				_, data, found := strings.Cut(out, "event: "+tc.event+"\ndata: ")
				require.True(t, found, out)
				require.Equal(t, tc.event, gjson.Get(data, "type").Str)
				if tc.event == ok {
					require.NoError(t, err)
					id := gjson.Get(data, "response.id")
					require.Equal(t, gjson.String, id.Type)
					require.Equal(t, tc.id, id.Str)
					require.JSONEq(t, gjson.Get(tc.end, "response.output").Raw, gjson.Get(data, "response.output").Raw)
					require.Equal(t, 2, result.Usage.OutputTokens)
				} else {
					require.ErrorIs(t, err, errSourcesResponseID)
					require.NotContains(t, out, ok)
					if tc.event == incomplete {
						require.Equal(t, sourcesInvalidResponseIDCode, gjson.Get(data, "response.incomplete_details.reason").Str)
					}
				}
				groupID := getOpenAIGroupIDFromContext(c)
				require.False(t, svc.HasPreviousResponseBinding(t.Context(), &groupID, "msg_done"))
				require.False(t, svc.HasPreviousResponseBinding(t.Context(), &groupID, "call_done"))
			})
		}
	}
}
