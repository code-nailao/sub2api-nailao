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
				a.ObserveMessage(message)
				a.Terminal(response, true, true)
				r.Terminal(Completed, false)
				if tc != "no_boundary" {
					a.Dispatch()
				}
				if tc == "mismatch" {
					response = "resp_different"
				}
				if tc != "no_confirm" && a.PendingResponseID() == response {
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
			r.Finish(ctx, end)
			raw, err := json.Marshal(s.Attempts)
			require.NoError(t, err)
			require.NotContains(t, string(raw), "earlier")
			if tc == "ok" || tc == "failover" || tc == "overflow" || tc == "transport_retry" {
				last := s.Attempts[len(s.Attempts)-1]
				require.Equal(t, s.AttemptCount, last.Index)
				require.Equal(t, "resp_final", last.ResponseID)
				require.Equal(t, "msg_final", last.MessageID)
				require.Equal(t, 1, strings.Count(string(raw), `"response_id"`))
				require.Equal(t, 1, strings.Count(string(raw), `"message_id"`))
			} else {
				require.NotContains(t, string(raw), `"response_id"`)
				require.NotContains(t, string(raw), `"message_id"`)
			}
		})
	}
}

func TestDiagnosticResultAliasStorageBoundary(t *testing.T) {
	for _, bad := range []string{"", "sk-example", "resp_", "resp_private value", "resp_sk-example", "resp_" + strings.Repeat("x", 124), "msg_swapped", "resp_foo.bar", "resp_foo:bar", "resp_foo,resp_bar"} {
		a := Attempt{AccountID: 1, Index: 2, Outcome: Completed, StatusCode: 200, ResponseID: bad, MessageID: "msg_known"}
		s := Snapshot{UserID: 1, APIKeyID: 1, AccountID: 1, UsageRequestID: "client:fixture", AttemptCount: 2, StatusCode: 200, Outcome: Completed, Attempts: []Attempt{a, a}}
		s.Attempts[0].ResponseID = "resp_old"
		s.SanitizeResultAliases()
		for _, attempt := range s.Attempts {
			require.Empty(t, attempt.ResponseID)
			require.Empty(t, attempt.MessageID)
		}
	}
}
