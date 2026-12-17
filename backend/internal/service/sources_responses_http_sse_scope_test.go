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

type sourcesHTTPIDRequest struct {
	name, model, fields string
	mapped, ceiling     string
	strict              bool
}

func TestSourcesResponsesStreamIDHTTPScope(t *testing.T) {
	const (
		astra      = "gpt-6.3-astra"
		sol        = "gpt-6.2-sol"
		text       = `"input":"test"`
		fixed      = `"reasoning":{"effort":"high"}`
		disabled   = `"reasoning":{"effort":"disabled"}`
		persistent = `"reasoning":{"experimental":{"persistent":{"deadline":"24h"}}}`
		switchOn   = `{"type":"configuration_update",` + disabled + `}`
		switchOff  = `{"type":"configuration_update",` + fixed + `}`
		user       = `{"role":"user","content":"test"}`
	)

	for _, mode := range []string{"normal", "async", "passthrough"} {
		for _, req := range []sourcesHTTPIDRequest{
			{"sol", sol, text, "", "", false},
			{"sol-disabled", sol, text + "," + disabled, "", "", false},
			{"other", "gpt-5.4", text + "," + persistent, "", "", false},
			{"earlier-astra", "gpt-6.2-astra", text + "," + disabled, "", "", false},
			{"astra-default", astra, text, "", "", false},
			{"astra-fixed", astra, text + "," + fixed, "", "", false},
			{"astra-switch-off", astra, persistent + `,"input":[` + switchOn + "," + switchOff + "," + user + "]", "", "", false},
			{"astra-downgraded", astra, text + "," + disabled, "", "high", false},
			// Passthrough sends the requested model unchanged despite the account mapping.
			{"mapped-away", astra, text + "," + disabled, sol, "", mode == "passthrough"},
			{"mapped-to-astra", "public", text + "," + disabled, astra, "", mode != "passthrough"},
			{"astra-disabled", astra, text + "," + disabled, "", "", true},
			{"astra-persistent", astra, text + "," + persistent, "", "", true},
			{"astra-switch-on", astra, fixed + `,"input":[` + switchOff + "," + switchOn + "," + user + "]", "", "", true},
			{"astra-update-persistent", astra, fixed + `,"input":[{"type":"configuration_update",` + persistent + `},` + user + "]", "", "", true},
		} {
			t.Run(mode+"/"+req.name, func(t *testing.T) {
				testSourcesHTTPIDTerminals(t, mode, req)
			})
		}
	}
}

func testSourcesHTTPIDTerminals(t *testing.T, mode string, req sourcesHTTPIDRequest) {
	t.Helper()
	// A progressive usage snapshot and the terminal describe one billable turn.
	const usage = `"usage":{"input_tokens":11,"output_tokens":2,"total_tokens":13,"input_tokens_details":{"cached_tokens":4}}`
	const progress = `data: {"type":"response.in_progress","response":{"usage":{"input_tokens":11,"output_tokens":1,"total_tokens":12}}}` + "\n\n"
	const created = `data: {"type":"response.created","id":"evt_ignore","response":{"id":"resp_first"}}` + "\n\n"
	const delta = progress + `data: {"type":"response.output_text.delta","item_id":"msg_done","delta":"ok"}` + "\n\n"
	const completed = "response.completed"
	const failed = "response.failed"
	const conflict = `data: {"type":"response.in_progress","response":{"id":"resp_other"}}` + "\n\n"
	tool := progress + sourcesToolDoneEvent("0", codexIDTool)
	for _, tc := range []struct {
		name, start, event, id, output, binding string
		rejectPersistent                        bool
	}{
		{"conflict", created + delta, completed, `"resp_last"`, codexIDMessage, "", true},
		{"early-only", created + delta, completed, "", codexIDMessage, "", false},
		{"conflict-before-matching-terminal", created + conflict + delta, completed, `"resp_first"`, codexIDMessage, "", true},
		{"earlier-conflict", created + conflict + delta, completed, "", codexIDMessage, "", true},
		{"missing", delta, completed, "", codexIDMessage, "", true},
		{"numeric", delta, "response.done", "42", codexIDMessage, "", true},
		{"message-id", delta, completed, `"msg_done"`, codexIDMessage, "", true},
		{"tool-conflict", tool, completed, "", strings.Replace(codexIDTool, "call_done", "call_other", 1), "", true},
		{"tool-output", tool, completed, "", "", "", mode == "passthrough"},
		{"terminal-only", delta, completed, `"resp_last"`, codexIDMessage, "resp_last", false},
		{"valid", created + delta, completed, `"resp_first"`, codexIDMessage, "resp_first", false},
		{"native-error", created + conflict + delta, failed, "", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Exercise the other storage policies on non-target requests as well.
			ua, storage := "test-client/1.0", `"store":false,`
			switch req.name {
			case "sol":
				ua = codexIDUA
			case "astra-default":
				storage = ""
			case "astra-fixed":
				storage = `"store":true,`
			}
			body := []byte(`{"model":"` + req.model + `","stream":true,` + storage + req.fields + `}`)
			ctx := t.Context()
			if req.ceiling != "" {
				ctx = WithOpenAIReasoningEffortPolicy(ctx, req.ceiling, nil, ReasoningEffortOverLimitDowngrade)
			}
			account := newOpenAIImageGenerationControlTestAccount()
			account.Extra = map[string]any{"openai_passthrough": mode == "passthrough"}
			model := req.model
			if req.mapped != "" {
				account.Credentials["model_mapping"] = map[string]any{req.model: req.mapped}
				if mode != "passthrough" {
					model = req.mapped
				}
			}

			response := `"created_at":1700000000,"status":"completed","output":[` + tc.output + `],` + usage
			if tc.id != "" {
				response = `"id":` + tc.id + "," + response
			}
			if tc.event == failed {
				response = `"status":"failed","error":{"type":"invalid_request_error","code":"native_error","message":"synthetic failure"},` + usage
			}
			end := "event: " + tc.event + "\ndata: " + `{"type":"` + tc.event + `","sequence_number":7,"id":"resp_event","response":{` + response + "}}\n\n"
			wire := tc.start + end
			up := &httpUpstreamRecorder{resp: &http.Response{
				StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
				Body: io.NopCloser(strings.NewReader(wire)),
			}}
			svc := newOpenAIImageGenerationControlTestService(up)
			if mode == "async" {
				svc.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 10
			}
			c, w := newOpenAIImageGenerationControlTestContext(true, ua)
			result, err := svc.Forward(ctx, c, account, body)
			require.Len(t, up.requests, 1)
			require.Equal(t, model, gjson.GetBytes(up.lastBody, "model").Str)
			if req.ceiling != "" {
				require.Equal(t, req.ceiling, gjson.GetBytes(up.lastBody, "reasoning.effort").Str)
			}
			require.Equal(t, http.StatusOK, w.Code)
			var failover *UpstreamFailoverError
			require.NotErrorAs(t, err, &failover)
			// Non-target streams never repair IDs or bind conflicting candidates.
			// Only persistent Astra can restore an omitted ID from an earlier frame.
			binding, wantID := tc.binding, tc.id
			if req.strict && tc.name == "early-only" {
				binding, wantID = "resp_first", `"resp_first"`
			}
			groupID := getOpenAIGroupIDFromContext(c)
			for _, id := range []string{"evt_ignore", "resp_event", "resp_first", "resp_last", "resp_other", "msg_done", "42", "fc_done", "call_done", "call_other"} {
				require.Equal(t, id == binding, svc.HasPreviousResponseBinding(ctx, &groupID, id), "binding for %s", id)
			}
			out := w.Body.String()
			events := compatResponsesSSEEvents(t, out)
			require.Len(t, events, strings.Count(wire, "data: "))
			if tc.start == tool {
				require.JSONEq(t, codexIDTool, events[len(events)-2].Get("item").Raw)
			}
			last := events[len(events)-1]
			require.Equal(t, int64(7), last.Get("sequence_number").Int())
			if tc.event == failed {
				require.ErrorContains(t, err, "synthetic failure")
				require.NotErrorIs(t, err, errSourcesResponseID)
				require.Equal(t, failed, last.Get("type").Str)
				require.Equal(t, "native_error", last.Get("response.error.code").Str)
				require.False(t, last.Get("response.id").Exists())
				require.NotContains(t, out, sourcesInvalidResponseIDCode)
				return
			}
			require.NotNil(t, result)
			require.Equal(t, 11, result.Usage.InputTokens)
			require.Equal(t, 2, result.Usage.OutputTokens)
			require.Equal(t, 4, result.Usage.CacheReadInputTokens)
			require.Equal(t, binding, result.ResponseID)
			if req.strict && tc.rejectPersistent {
				require.ErrorIs(t, err, errSourcesResponseID)
				require.True(t, IsResponseCommitted(c))
				require.Equal(t, http.StatusBadGateway, c.GetInt(OpsUpstreamStatusCodeKey))
				require.NotContains(t, out, tc.event)
				require.Equal(t, failed, last.Get("type").Str)
				require.Equal(t, sourcesInvalidResponseIDCode, last.Get("response.error.code").Str)
				require.False(t, last.Get("response.id").Exists())
				return
			}
			require.NoError(t, err)
			require.NotEqual(t, http.StatusBadGateway, c.GetInt(OpsUpstreamStatusCodeKey))
			require.NotContains(t, c.Keys, OpsUpstreamErrorsKey)
			require.NotContains(t, out, sourcesInvalidResponseIDCode)
			require.Equal(t, 1, strings.Count(out, "event: "+tc.event+"\n"))
			require.Equal(t, tc.event, last.Get("type").Str)
			if !req.strict && tc.name == "early-only" {
				require.True(t, strings.HasSuffix(out, end), "terminal changed: %s", out)
			}
			output := tc.output
			if tc.name == "tool-output" && mode != "passthrough" {
				// The ordinary writer restores omitted items from output_item.done.
				output = codexIDTool
				if req.strict {
					wantID = `""`
				}
			}
			require.Equal(t, wantID, last.Get("response.id").Raw)
			require.JSONEq(t, "["+output+"]", last.Get("response.output").Raw)
			require.Equal(t, int64(13), last.Get("response.usage.total_tokens").Int())
			if mode == "passthrough" && wantID == tc.id {
				require.Equal(t, wire, out)
			}
		})
	}
}
