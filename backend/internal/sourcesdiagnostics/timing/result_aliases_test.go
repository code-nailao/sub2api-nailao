package timing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func TestDiagnosticResultAliasFinalOwnership(t *testing.T) {
	for _, tc := range []string{"ok", "no_owner", "wrong_user", "wrong_key", "wrong_account", "no_forward", "no_billing", "failure", "disconnect", "stream_error", "canceled", "no_boundary", "mismatch", "no_response", "no_http", "no_confirm", "overflow", "transport_retry", "failover"} {
		t.Run(tc, func(t *testing.T) {
			var s Snapshot
			defer Register(func(snapshot Snapshot) { s = snapshot })()
			ctx, r := Start(context.WithValue(t.Context(), ctxkey.ClientRequestID, "fixture"))
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil)
			begin := func(account int64) {
				r.BeginHTTP(req, time.Now())
				if tc != "no_http" {
					r.EndHTTP(http.StatusOK, "trace", 1)
				}
				if tc != "no_owner" {
					r.BindResponseOwner(1, 2, account)
				}
			}
			record := func(response, message string) {
				a := r.ResultAliases()
				if a == nil {
					return
				}
				a.ObserveMessage(ResultIDDigest(message))
				a.Terminal(ResultIDDigest(response), true, true)
				r.Terminal(Completed, false)
				if tc != "no_boundary" {
					a.Dispatch()
				}
				if tc == "mismatch" {
					response = "resp_different"
				}
				if tc != "no_confirm" && a.PendingResponseDigest() == ResultIDDigest(response) {
					a.Confirm()
				}
			}
			r.BeginForward(3, time.Now(), nil)
			if tc == "failover" || tc == "overflow" || tc == "transport_retry" {
				n := 1
				if tc == "overflow" {
					n = MaxAttempts + 1
				}
				for range n {
					begin(3)
					record("resp_earlier", "msg_earlier")
				}
				if tc == "failover" {
					r.EndForward("", false, true, false)
					r.BeginForward(3, time.Now(), nil)
				}
			}
			begin(3)
			if tc != "no_response" {
				record("resp_final", "msg_final")
			}
			billing := "client:fixture"
			if tc == "no_billing" {
				billing = ""
			}
			if tc != "no_forward" {
				r.EndForward(billing, true, tc == "failure", tc == "disconnect")
			}
			end := Final{UserID: 1, APIKeyID: 2, AccountID: 3, StatusCode: http.StatusOK, Stream: true}
			switch tc {
			case "wrong_user":
				end.UserID++
			case "wrong_key":
				end.APIKeyID++
			case "wrong_account":
				end.AccountID++
			case "stream_error":
				end.StreamError = true
			case "canceled":
				end.StatusCode = 499
			}
			detached := r.UsageMessage(ctx, end)
			require.Nil(t, r.UsageMessage(t.Context(), end))
			canceled, cancel := context.WithCancel(ctx)
			cancel()
			require.Nil(t, r.UsageMessage(canceled, end))
			r.Finish(ctx, end)
			require.Nil(t, r.UsageMessage(ctx, end))
			raw, err := json.Marshal(s)
			require.NoError(t, err)
			for _, private := range []string{"resp_earlier", "msg_earlier", "resp_final", "msg_final", ResultIDDigest("resp_earlier"), ResultIDDigest("msg_earlier"), `"response_id"`, `"message_id"`} {
				require.NotContains(t, string(raw), private)
			}
			if tc == "ok" || tc == "failover" || tc == "overflow" || tc == "transport_retry" {
				require.NotNil(t, detached)
				require.Equal(t, MessageIDDigest("msg_final"), detached.Digest(1, 2, 3, billing, "resp_final"))
				require.Empty(t, detached.Digest(2, 2, 3, billing, "resp_final"))
				require.Empty(t, detached.Digest(1, 1, 3, billing, "resp_final"))
				require.Empty(t, detached.Digest(1, 2, 4, billing, "resp_final"))
				require.Empty(t, detached.Digest(1, 2, 3, "local:fixture", "resp_final"))
				require.Empty(t, detached.Digest(1, 2, 3, billing, "resp_earlier"))
				last := s.Attempts[len(s.Attempts)-1]
				require.Equal(t, s.AttemptCount, last.Index)
				require.Equal(t, ResultIDDigest("resp_final"), last.ResponseIDDigest)
				require.Equal(t, ResultIDDigest("msg_final"), last.MessageIDDigest)
				require.Equal(t, 1, strings.Count(string(raw), `"response_id_digest"`))
				require.Equal(t, 1, strings.Count(string(raw), `"message_id_digest"`))
			} else {
				require.Nil(t, detached)
				require.NotContains(t, string(raw), `"response_id_digest"`)
				require.NotContains(t, string(raw), `"message_id_digest"`)
			}
		})
	}
}

func TestDiagnosticResultAliasStorageBoundary(t *testing.T) {
	for _, bad := range []string{"", "resp_plain", ResultIDDigest("msg_swapped"), responseTag + strings.Repeat("a", 63), responseTag + strings.Repeat("z", 64), "sk-example", "resp_", "resp_private value", "resp_sk-example", "resp_" + strings.Repeat("x", 124), "msg_swapped", "resp_foo.bar", "resp_foo:bar", "resp_foo,resp_bar"} {
		a := Attempt{AccountID: 1, Index: 2, Outcome: Completed, StatusCode: 200, ResponseIDDigest: bad, MessageIDDigest: ResultIDDigest("msg_known")}
		s := Snapshot{UserID: 1, APIKeyID: 1, AccountID: 1, UsageRequestID: "client:fixture", AttemptCount: 2, StatusCode: 200, Outcome: Completed, Attempts: []Attempt{a, a}}
		s.Attempts[0].ResponseIDDigest = ResultIDDigest("resp_old")
		s.SanitizeResultAliases()
		for _, attempt := range s.Attempts {
			require.Empty(t, attempt.ResponseIDDigest)
			require.Empty(t, attempt.MessageIDDigest)
		}
	}
}

func TestDiagnosticResultDigestOnlyAcceptsTypedWireIDs(t *testing.T) {
	response := ResultIDDigest("resp_final")
	message := ResultIDDigest("msg_final")
	require.True(t, validResultDigest(response, responseTag))
	require.True(t, validResultDigest(message, messageTag))
	require.Equal(t, message, MessageIDDigest("msg_final"))
	require.Empty(t, MessageIDDigest("resp_final"))
	require.Empty(t, MessageIDDigest(message))
	require.False(t, validResultDigest(response, messageTag))
	require.False(t, validResultDigest(message, responseTag))
	require.NotEqual(t, response, message)
	require.NotEqual(t, response, ResultIDDigest("resp_Final"))
	require.Equal(t, response, ResultIDDigest("resp_final"))
	for _, id := range []string{"", "final", "resp_", "msg_", " msg_final", "client:msg_final", "resp_secret-synthetic", "resp_a.b", "msg_a:b", "resp_" + strings.Repeat("x", 124), response, message, "resp_" + response, "msg_" + message} {
		require.Empty(t, ResultIDDigest(id))
	}
	require.Empty(t, SafeID(response))
	require.Empty(t, SafeID(message))
}

func TestDiagnosticResultAliasRedactsCorrelationEchoes(t *testing.T) {
	var s Snapshot
	defer Register(func(snapshot Snapshot) { s = snapshot })()
	parent := context.WithValue(t.Context(), ctxkey.RequestID, "resp_echo")
	ctx, r := Start(context.WithValue(parent, ctxkey.ClientRequestID, "msg_echo"))
	r.BeginForward(3, time.Now(), nil)
	r.BeginHTTP(httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil), time.Now())
	r.EndHTTP(200, "resp_echo", 1)
	r.EndForward("client:msg_echo", true, false, false)
	r.Finish(ctx, Final{UserID: 1, APIKeyID: 2, AccountID: 3, StatusCode: 200})
	require.Len(t, s.Attempts, 1)
	raw, err := json.Marshal(s)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "msg_echo")
	require.NotContains(t, string(raw), "resp_echo")
}
