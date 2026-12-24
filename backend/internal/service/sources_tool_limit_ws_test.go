//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const bridgeLimitedTurn = `{"type":"response.create","model":"gpt-5.1","input":"test","max_tool_calls":1}`

func TestSourcesToolLimitBridgeInterruptedUsage(t *testing.T) {
	const progress = "data: " + `{"type":"response.in_progress","response":{"usage":{"input_tokens":7,"output_tokens":3}}}` + "\n\n"
	const tail = "data: " + `{"type":"response.failed","response":{"status":"failed","usage":{"input_tokens":81,"output_tokens":35}}}`
	const tool = "data: " + `{"type":"response.web_search_call.completed","cost":1}` + "\n\n"
	const done = "data: " + `{"type":"response.completed","response":{"id":"resp_local","status":"completed","usage":{"input_tokens":9,"output_tokens":2}}}` + "\n\n"
	const keepalive = "data: " + `{"type":"keepalive"}` + "\n\n"
	const diagnostic = "data: " + `{"type":"response.in_progress","error":{"usage":{"input_tokens":81,"output_tokens":35}},"cost":12}` + "\n\n"
	pad := "data: " + `{"type":"response.in_progress","padding":"` + strings.Repeat("x", 512<<10) + `"}` + "\n\n"
	priorIDs := map[string]bool{}
	for _, tc := range []struct {
		name, wire string
		in, out    int
	}{
		{"stage", progress + strings.Repeat(pad, 17) + done, 7, 3},
		{"stage_unknown", strings.Repeat(pad, 17) + done, 0, 0},
		{"event", progress + pad + done, 7, 3},
		{"event_unknown", pad + done, 0, 0},
		{"line", progress + pad + done, 7, 3},
		{"lines", progress + "data: {\ndata: \"type\":\"response.in_progress\"\ndata: }\n\n", 7, 3},
		{"partial_only", tail + "\n", 0, 0},
		{"tool_execution", tool + tail, 0, 0},
		{"diagnostic_only", diagnostic + tail, 0, 0},
		{"truncated", progress + progress + tail + "\n", 7, 3},
		{"crlf", strings.ReplaceAll(progress+tail+"\n", "\n", "\r\n"), 7, 3},
		{"eof", progress, 7, 3},
		{"sentinel", progress + "data: [DONE]\n\n", 7, 3},
		{"write", progress + keepalive + done, 7, 3},
		{"later_turn", progress + tail, 7, 3},
		{"bare_error", progress + "data: " + `{"type":"error","error":{"code":"server_error"}}` + "\n\n", 7, 3},
		{"failed", progress + tail + "\n\n", 81, 35},
		{"success", progress + done, 9, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(bridgeLimitedTurn)
			second := newOpenAIRejectedFieldTestResponse(http.StatusOK, tc.wire)
			second.Header.Set("Content-Type", "text/event-stream")
			upstream := &httpUpstreamRecorder{responses: []*http.Response{
				newOpenAIRejectedFieldTestResponse(400, toolLimitRejectedJSON), second, toolLimitResponse(true),
			}}
			svc := newOpenAIRejectedFieldTestService(upstream)
			account := newOpenAIRejectedFieldTestAccount()
			turn := 1
			switch tc.name {
			case "event", "event_unknown":
				svc.cfg.Gateway.SSEEventMaxBytes = 1024
			case "line":
				svc.cfg.Gateway.MaxLineSize = 1024
			case "lines":
				svc.cfg.Gateway.SSEEventMaxLines = 2
			case "later_turn":
				turn = 2
			}
			var events []string
			result, err := svc.proxyOpenAIWSHTTPBridgeTurn(t.Context(), newOpenAIRejectedFieldTestContext(body), account, "fixture", body, len(body), "gpt-5.1", "", "", "", "", turn, nil, func(b []byte) error {
				events = append(events, gjson.GetBytes(b, "type").Str)
				if tc.name == "write" {
					return errors.New("downstream write failed")
				}
				return nil
			})
			require.Len(t, upstream.bodies, 2)
			require.True(t, hasResponsesToolLimit(upstream.bodies[0]))
			require.False(t, hasResponsesToolLimit(upstream.bodies[1]))
			complete := tc.name == "failed" || tc.name == "success"
			if complete {
				require.NoError(t, err)
			} else {
				requireToolLimitStopped(t, err)
				var fo *UpstreamFailoverError
				require.False(t, errors.As(err, &fo))
			}
			if strings.HasPrefix(tc.name, "stage") {
				require.ErrorIs(t, err, errOpenAIFirstOutputStageLimit)
				require.Equal(t, []string{"response.failed"}, events)
			}
			if tc.name != "success" {
				require.NotContains(t, events, "response.completed")
			}
			logs := &openAIRecordUsageLogRepoStub{inserted: true}
			bills := &openAIRecordUsageBillingRepoStub{}
			users := &openAIRecordUsageUserRepoStub{}
			recorder := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, bills, users, &openAIRecordUsageSubRepoStub{}, nil)
			if result != nil {
				require.Equal(t, tc.name == "success", result.SucceededForScheduling())
				require.Equal(t, !complete, result.HasWSBridgePartialUsage())
				require.NoError(t, recorder.RecordUsage(t.Context(), &OpenAIRecordUsageInput{Result: result, APIKey: &APIKey{ID: 1}, User: &User{ID: 1}, Account: account}))
			}
			require.Zero(t, users.deductCalls)
			if tc.in == 0 {
				require.Nil(t, result)
				require.Zero(t, bills.calls)
				require.Zero(t, logs.calls)
				return
			}
			require.NotNil(t, result)
			require.Equal(t, 1, bills.calls)
			require.Equal(t, 1, logs.calls)
			require.Equal(t, account.ID, bills.lastCmd.AccountID)
			require.Equal(t, tc.in, bills.lastCmd.InputTokens)
			require.Equal(t, tc.out, bills.lastCmd.OutputTokens)
			if !complete && result.RequestID == "" {
				require.NotEmpty(t, result.wsFallbackBillingID)
				require.Equal(t, result.wsFallbackBillingID, bills.lastCmd.RequestID)
				require.False(t, priorIDs[bills.lastCmd.RequestID])
				priorIDs[bills.lastCmd.RequestID] = true
			}
			want := expectedOpenAICost(t, recorder, result.Model, OpenAIUsage{InputTokens: tc.in, OutputTokens: tc.out}, recorder.cfg.Default.RateMultiplier)
			require.Positive(t, want.ActualCost)
			require.InDelta(t, want.ActualCost, bills.lastCmd.BalanceCost, 1e-9)
		})
	}
}

func TestSourcesToolLimitBridgeDelivery(t *testing.T) {
	for _, sent := range []bool{false, true} {
		t.Run(fmt.Sprintf("sent=%t", sent), func(t *testing.T) {
			body := []byte(bridgeLimitedTurn)
			up := &httpUpstreamRecorder{err: &PluginTransportError{Code: "fixture", RequestSent: sent}}
			result, err := newOpenAIRejectedFieldTestService(up).proxyOpenAIWSHTTPBridgeTurn(t.Context(), newOpenAIRejectedFieldTestContext(body), newOpenAIRejectedFieldTestAccount(), "fixture", body, len(body), "gpt-5.1", "", "", "", "", 1, nil, func([]byte) error { return io.EOF })
			require.Len(t, up.bodies, 1)
			require.Nil(t, result)
			if sent {
				requireToolLimitStopped(t, err)
				return
			}
			var fo *UpstreamFailoverError
			require.ErrorAs(t, err, &fo)
			require.True(t, fo.ShouldRetryNextAccount())
		})
	}
}

// The client may have specified a limit that was removed for the account,
// or the bridge may have actually received a meter without a client limit.
func TestSourcesToolLimitBridgePriorEvidence(t *testing.T) {
	const progress = "data: " + `{"type":"response.in_progress","response":{"usage":{"input_tokens":7,"output_tokens":3}}}` + "\n\n"
	const partial = "data: " + `{"type":"response.in_progress","response":{"usage":{"input_tokens":81,"output_tokens":35}}}` + "\n"
	const tail = "data: " + `{"type":"response.failed","response":{"status":"failed","usage":{"input_tokens":81,"output_tokens":35}}}` + "\n"
	const bodyText = `{"type":"response.create","model":"gpt-5.1","input":"test"}`
	pad := "data: " + `{"type":"response.in_progress","padding":"` + strings.Repeat("x", 512<<10) + `"}` + "\n\n"
	for _, tc := range []struct {
		name, wire          string
		seenLimit, hasUsage bool
	}{
		{"removed_at_ingress", progress + tail, true, true},
		{"removed_no_usage", tail, true, false},
		{"ordinary_progress", progress + partial, false, true},
		{"ordinary_terminal_tail", progress + tail, false, true},
		{"ordinary_stage", progress + strings.Repeat(pad, 17), false, true},
		{"ordinary_stage_unknown", strings.Repeat(pad, 17), false, false},
		{"ordinary_event", progress + pad, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			if tc.seenLimit {
				ctx = context.WithValue(ctx, wsBridgeToolLimitKey{}, true)
			}
			body := []byte(bodyText)
			second := newOpenAIRejectedFieldTestResponse(200, tc.wire)
			second.Header.Set("Content-Type", "text/event-stream")
			up := &httpUpstreamRecorder{responses: []*http.Response{second, toolLimitResponse(true)}}
			svc := newOpenAIRejectedFieldTestService(up)
			if tc.name == "ordinary_event" {
				svc.cfg.Gateway.SSEEventMaxBytes = 1024
			}
			var writes []string
			res, err := svc.proxyOpenAIWSHTTPBridgeTurn(ctx, newOpenAIRejectedFieldTestContext(body), newOpenAIRejectedFieldTestAccount(), "fixture", body, len(body), "gpt-5.1", "", "", "", "", 1, nil, func(msg []byte) error {
				writes = append(writes, gjson.GetBytes(msg, "type").Str)
				return nil
			})
			requireToolLimitStopped(t, err)
			require.Len(t, up.bodies, 1)
			require.NotContains(t, writes, "response.completed")
			if strings.Contains(tc.name, "stage") {
				require.Equal(t, []string{"response.failed"}, writes)
			} else {
				require.Empty(t, writes)
			}
			if !tc.hasUsage {
				require.Nil(t, res)
				return
			}
			require.True(t, res.HasWSBridgePartialUsage())
			require.False(t, res.SucceededForScheduling())
			require.Equal(t, 7, res.Usage.InputTokens)
			require.Equal(t, 3, res.Usage.OutputTokens)
		})
	}
}

type bridgeCorrectionTransport struct{ httpUpstreamRecorder }

func (u *bridgeCorrectionTransport) Do(r *http.Request, proxy string, id int64, concurrency int) (*http.Response, error) {
	if len(u.bodies) > 0 {
		u.err = &PluginTransportError{Code: "fixture", RequestSent: false}
	}
	return u.httpUpstreamRecorder.Do(r, proxy, id, concurrency)
}

func TestSourcesToolLimitBridgeCorrectionBudget(t *testing.T) {
	up := &bridgeCorrectionTransport{}
	up.responses = []*http.Response{newOpenAIRejectedFieldTestResponse(400, toolLimitRejectedJSON)}
	svc := newOpenAIRejectedFieldTestService(&up.httpUpstreamRecorder)
	svc.httpUpstream = up
	body := []byte(bridgeLimitedTurn)
	result, err := svc.proxyOpenAIWSHTTPBridgeTurn(t.Context(), newOpenAIRejectedFieldTestContext(body), newOpenAIRejectedFieldTestAccount(), "fixture", body, len(body), "gpt-5.1", "", "", "", "", 1, nil, func([]byte) error { return nil })
	requireToolLimitStopped(t, err)
	require.Nil(t, result)
	require.Len(t, up.bodies, 2)
	require.True(t, hasResponsesToolLimit(up.bodies[0]))
	require.False(t, hasResponsesToolLimit(up.bodies[1]))
}
