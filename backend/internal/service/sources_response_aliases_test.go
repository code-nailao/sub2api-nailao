//go:build unit

package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/stretchr/testify/require"
)

func TestSourcesDiagnosticAliasRequiresCompletedUpstreamResult(t *testing.T) {
	const message = `{"type":"message","role":"assistant","id":"msg_final","status":"completed"}`
	const reply = `{"object":"response","status":"completed","id":"resp_final","output":[` + message + `]}`
	const sse = `data: {"type":"response.completed","response":` + reply + "}\r\n\r\n"
	withDelta := func(fields string) string {
		return `data: {"type":"response.output_text.delta","delta":"fixture",` + fields + "}\n\n" + sse
	}
	for _, tc := range []struct {
		name, body, response, message string
	}{
		{"complete", reply, "resp_final", "msg_final"},
		{"complete CRLF", sse, "resp_final", "msg_final"},
		{"same delta IDs", withDelta(`"response_id":"resp_final","item_id":"msg_final"`), "resp_final", "msg_final"},
		{"other response in delta", withDelta(`"response_id":"resp_earlier","item_id":"msg_final"`), "", ""},
		{"other message in delta", withDelta(`"item_id":"msg_earlier"`), "resp_final", ""},
		{"escaped field", withDelta(`"item_\u0069d":"msg_earlier"`), "resp_final", ""},
		{"null empty fields", withDelta(`"response_id":null,"item_id":""`), "resp_final", "msg_final"},
		{"absent fields", withDelta(`"output_index":0`), "resp_final", "msg_final"},
		{"reasoning delta", `data: {"type":"response.reasoning_text.delta","item_id":"rs_other"}` + "\n\n" + sse, "resp_final", "msg_final"},
		{"tool delta", `data: {"type":"response.function_call_arguments.delta","item_id":"fc_other"}` + "\n\n" + sse, "resp_final", "msg_final"},
		{"conflicting response on tool delta", `data: {"type":"response.function_call_arguments.delta","item_id":"fc_other","response_id":"resp_other"}` + "\n\n" + sse, "", ""},
		{"assistant content", `data: {"type":"response.content_part.added","item_id":"msg_other","part":{"type":"output_text"}}` + "\n\n" + sse, "resp_final", ""},
		{"reasoning content", `data: {"type":"response.content_part.added","item_id":"rs_other","part":{"type":"reasoning_text"}}` + "\n\n" + sse, "resp_final", "msg_final"},
		{"refusal delta", `data: {"type":"response.refusal.delta","item_id":"msg_other"}` + "\n\n" + sse, "resp_final", ""},
		{"malformed item value", withDelta(`"item_id":["msg_final"]`), "resp_final", ""},
		{"prior history only", `{"status":"completed","id":"resp_final","input":[` + message + `],"metadata":{"id":"msg_fake"}}`, "resp_final", ""},
		{"repeated assistant", strings.Replace(reply, message, message+","+message, 1), "resp_final", ""},
		{"wrong role", strings.Replace(reply, "assistant", "user", 1), "resp_final", ""},
		{"tool", strings.Replace(reply, `"message"`, `"function_call"`, 1), "resp_final", ""},
		{"partial item", strings.Replace(reply, `"msg_final","status":"completed"`, `"msg_final","status":"incomplete"`, 1), "resp_final", ""},
		{"credential item", strings.Replace(reply, "msg_final", "msg_sk-fixture", 1), "resp_final", ""},
		{"multi value", strings.Replace(reply, `"msg_final"`, `["msg_final","msg_other"]`, 1), "resp_final", ""},
		{"duplicate message field", strings.Replace(reply, `"msg_final"`, `"msg_final","\u0069d":"msg_other"`, 1), "resp_final", ""},
		{"partial response", strings.Replace(reply, "completed", "incomplete", 1), "", ""},
		{"reported error", strings.Replace(reply, `"output":`, `"error":{"code":"failure"},"output":`, 1), "", ""},
		{"incomplete details", strings.Replace(reply, `"output":`, `"incomplete_details":{},"output":`, 1), "", ""},
		{"duplicate response field", strings.Replace(reply, `"resp_final"`, `"resp_final","id":"resp_other"`, 1), "", ""},
		{"mismatched event type", "event: response.failed\r\n" + sse, "", ""},
		{"two terminals", sse + sse, "", ""},
		{"open event", strings.TrimSuffix(sse, "\r\n"), "", ""},
		{"metadata only", `data: {"type":"response.created","response":{"id":"resp_final"}}` + "\n\n" + strings.Replace(sse, `"id":"resp_final",`, "", 1), "", ""},
		{"not a response", strings.Replace(reply, `"object":"response"`, `"object":"message"`, 1), "", ""},
		{"oversized", strings.Replace(reply, `"output":`, `"padding":"`+strings.Repeat("a", maxTimingFrameBytes)+`","output":`, 1), "", ""},
		{"prewarm", reply, "", ""},
		{"websocket", reply, "", ""},
		{"forward failed", reply, "", ""},
		{"no owner", reply, "", ""},
		{"missing result", reply, "", ""},
		{"result mismatch", reply, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var snap timing.Snapshot
			defer timing.Register(func(s timing.Snapshot) { snap = s })()
			ctx, r := timing.Start(context.WithValue(t.Context(), ctxkey.ClientRequestID, "fixture"))
			if tc.name == "prewarm" {
				ctx = context.WithValue(ctx, openAICachePrewarmKey{}, true)
			}
			r.BeginForward(3, time.Now(), nil)
			r.BeginHTTP(httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil), time.Now())
			r.EndHTTP(200, "trace", 1)
			if tc.name != "no owner" {
				r.BindResponseOwner(1, 2, 3)
			}
			account := &Account{ID: 3, Credentials: map[string]any{"api_key": "fixture"}}
			raw := []byte(tc.body)
			observeBufferedResponses(ctx, &responseAliasScope{account: account}, &upstreamResponseModelObserver{}, nil, raw)
			clear(raw)
			forward := &OpenAIForwardResult{ResponseID: "resp_final", OpenAIWSMode: tc.name == "websocket"}
			var err error
			switch tc.name {
			case "result mismatch":
				forward.ResponseID = "resp_other"
			case "missing result":
				forward = nil
			case "forward failed":
				err = errors.New("fixture failure")
			}
			ObserveResponsesForward(ctx, r, forward, err)
			r.Finish(ctx, timing.Final{UserID: 1, APIKeyID: 2, AccountID: 3, StatusCode: 200})
			require.Len(t, snap.Attempts, 1)
			require.Equal(t, timing.ResultIDDigest(tc.response), snap.Attempts[0].ResponseIDDigest)
			require.Equal(t, timing.ResultIDDigest(tc.message), snap.Attempts[0].MessageIDDigest)
		})
	}
}

func TestSourcesDiagnosticAliasRejectsAccountCredentialEcho(t *testing.T) {
	opaque := strings.Repeat("d7Q", 8)
	for _, name := range []string{"api_key", "access_token", "refresh_token", "id_token", "client_secret"} {
		account := &Account{ID: 1, Credentials: map[string]any{name: " " + opaque + " "}}
		for _, id := range []string{opaque, "resp_" + opaque, "msg_" + opaque, "msg_before_" + opaque + "_after"} {
			require.Empty(t, checkedResultDigest(account, id))
		}
		require.Equal(t, timing.ResultIDDigest("resp_independent"), checkedResultDigest(account, "resp_independent"))
	}
	require.Empty(t, checkedResultDigest(nil, "resp_independent"))
}

func TestSourcesUsageMessageSettlement(t *testing.T) {
	defer timing.Register(func(timing.Snapshot) {})()
	worker := context.WithValue(t.Context(), ctxkey.ClientRequestID, "fixture")
	ctx, r := timing.Start(worker)
	r.BeginForward(3, time.Now(), nil)
	r.BeginHTTP(httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil), time.Now())
	r.EndHTTP(200, "upstream", 1)
	r.BindResponseOwner(1, 2, 3)
	account := &Account{ID: 3, Type: AccountTypeAPIKey}
	body := []byte(`{"object":"response","status":"completed","id":"resp_confirmed","output":[{"type":"message","role":"assistant","id":"msg_verified"}]}`)
	observeBufferedResponses(ctx, &responseAliasScope{account: account}, &upstreamResponseModelObserver{}, nil, body)
	result := OpenAIForwardResult{ResponseID: "resp_confirmed", Model: "gpt-5.1", Usage: OpenAIUsage{InputTokens: 8, OutputTokens: 4}}
	ObserveResponsesForward(ctx, r, &result, nil)
	end := timing.Final{UserID: 1, APIKeyID: 2, AccountID: 3, StatusCode: 200}
	proof := r.UsageMessage(ctx, end)
	require.NotNil(t, proof)
	r.Finish(ctx, end)
	// A complete personal proof passed to a team task cannot be used,
	// even if all numeric IDs and the billing string coincide.
	member := &User{ID: 1}
	team := &APIKey{ID: 2, UserID: 1, User: member, Key: strings.Repeat("Z8", 12), team: &teamRequest{}}
	row := &UsageLog{UserID: 1, APIKeyID: 2, AccountID: 3, RequestID: "client:fixture"}
	(&OpenAIRecordUsageInput{User: member, APIKey: team, Account: account, Result: &result, Message: proof}).attachUsageMessage(row)
	require.Nil(t, row.MessageIDDigest())

	// Run after the request and its recorder have gone out of scope.
	var fingerprint string
	var price float64
	for _, tc := range []string{"applied", "no proof", "other result", "wrong user", "other key", "other account", "empty key", "duplicate", "billing error", "other request", "blocked", "multiple turns", "legacy"} {
		t.Run(tc, func(t *testing.T) {
			usage := &openAIRecordUsageLogRepoStub{inserted: true}
			billing := &openAIRecordUsageBillingRepoStub{}
			svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(usage, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
			defer svc.CloseOpenAIWSPool()
			user := &User{ID: 1}
			key := &APIKey{ID: 2, UserID: 1, User: user, Key: strings.Repeat("R7", 14)}
			res := result
			in := &OpenAIRecordUsageInput{User: user, APIKey: key, Account: account, Result: &res, Message: proof}
			task := worker
			switch tc {
			case "legacy":
				svc.usageBillingRepo = nil
				svc.billingCacheService = nil
			case "no proof":
				in.Message = nil
			case "other result":
				res.ResponseID = "resp_different"
			case "wrong user":
				key.UserID++
			case "other key":
				key.ID++
			case "other account":
				in.Account = &Account{ID: 4, Type: AccountTypeAPIKey}
			case "empty key":
				key.Key = ""
			case "duplicate":
				billing.result = &UsageBillingApplyResult{Applied: false}
			case "billing error":
				billing.err = errors.New("fixture")
			case "other request":
				task = context.WithValue(worker, ctxkey.ClientRequestID, "second")
			case "blocked":
				in.CyberBlocked = true
			case "multiple turns":
				res.TurnUsages = []OpenAIUsage{res.Usage, res.Usage}
			}
			err := svc.RecordUsage(task, in)
			require.ErrorIs(t, err, billing.err)
			if tc == "legacy" {
				require.Zero(t, billing.calls)
			} else {
				require.Equal(t, 1, billing.calls)
			}
			require.Equal(t, 1, usage.calls)
			require.NotNil(t, usage.lastLog)
			if tc == "applied" {
				require.Equal(t, new(timing.MessageIDDigest("msg_verified")), usage.lastLog.MessageIDDigest())
				fingerprint = billing.lastCmd.RequestFingerprint
				price = usage.lastLog.ActualCost
				require.NotEmpty(t, fingerprint)
				require.Positive(t, price)
			} else {
				require.Nil(t, usage.lastLog.MessageIDDigest())
			}
			if tc == "no proof" || tc == "duplicate" {
				require.Equal(t, fingerprint, billing.lastCmd.RequestFingerprint)
				require.Equal(t, price, usage.lastLog.ActualCost)
			}
		})
	}
}

func TestSourcesUsageMessageRefreshedCredential(t *testing.T) {
	opaque := strings.Repeat("a8Q", 10)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("Authorization", "Bearer "+opaque)
	defer timing.Register(func(timing.Snapshot) {})()
	_, r := timing.Start(t.Context())
	r.BeginForward(3, time.Now(), nil)
	r.BeginHTTP(req, time.Now())
	r.EndHTTP(200, "trace", 1)
	r.BindResponseOwner(1, 2, 3)
	resp := &http.Response{Request: req}
	require.Nil(t, newResponseAliasScope(nil, nil, &Account{ID: 3}, resp))
	require.Nil(t, newResponseAliasScope(r.ResultAliases(), nil, &Account{ID: 4}, resp))
	scope := newResponseAliasScope(r.ResultAliases(), nil, &Account{ID: 3}, resp)
	require.Empty(t, scope.digest("msg_before_"+opaque+"_after"))
	require.NotEmpty(t, scope.digest("msg_unrelated"))
}
