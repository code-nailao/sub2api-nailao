//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight/inflighttest"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Compare the observer with the native billing command and usage log, not
// with another invocation of an ID resolver that might generate a new ID.
func TestInflightBillingIdentity(t *testing.T) {
	store, _ := inflighttest.New(t)
	shared := context.WithValue(t.Context(), ctxkey.ClientRequestID, "shared-channel")
	for _, tc := range []struct {
		name               string
		socket             bool
		id, fallback, want string
	}{
		{"http", false, "upstream-ignored", "", "client:shared-channel"},
		{"forced", false, "web_search:fixture-event", "", "web_search:fixture-event"},
		{"turn", true, "resp_fixture_turn", "", "resp_fixture_turn"},
		{"missing_response_id", true, "", "generated:fixture-turn", "generated:fixture-turn"},
		{"unproven_turn", true, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			usage := &openAIRecordUsageLogRepoStub{inserted: true}
			billing := &openAIRecordUsageBillingRepoStub{}
			svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(usage, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
			in := sourcesinflight.Start{UserID: 7, APIKeyID: 11, Model: "gpt-5.1", Stream: tc.socket, RequestID: "client:shared-channel"}
			if tc.socket {
				in.Turn = 1
				in.RequestID = ""
			}
			l := store.Begin(in)
			l.Attempt(31, "fixture-slot")
			release := l.Settle()
			l.End() // the request has already returned when this task runs
			defer release()
			ctx := sourcesinflight.WithSettlement(shared, l)
			result := &OpenAIForwardResult{RequestID: tc.id, wsFallbackBillingID: tc.fallback, OpenAIWSMode: tc.socket,
				Model: in.Model, Usage: OpenAIUsage{InputTokens: 2, OutputTokens: 1}}
			require.NoError(t, svc.RecordUsage(ctx, &OpenAIRecordUsageInput{
				Result: result, APIKey: &APIKey{ID: in.APIKeyID, UserID: in.UserID}, User: &User{ID: in.UserID}, Account: &Account{ID: 31},
			}))
			require.Equal(t, 1, billing.calls)
			require.Equal(t, 1, usage.calls)
			require.Equal(t, billing.lastCmd.RequestID, usage.lastLog.RequestID)
			require.Equal(t, tc.id, result.RequestID)
			if tc.want != "" {
				require.Equal(t, tc.want, billing.lastCmd.RequestID)
			}
			f, ok := sourcesinflight.Parse("", in.UserID, false)
			require.True(t, ok)
			require.Eventually(t, func() bool {
				out := store.List(t.Context(), f)
				return out.Available && len(out.Items) == 1 && out.Items[0].Stage == "settling" &&
					out.Items[0].RequestID == tc.want && out.Items[0].LiveID != ""
			}, 2*time.Second, 10*time.Millisecond)
		})
	}
}

func TestInflightCredentialEchoIsNeverPublished(t *testing.T) {
	for _, tc := range []struct{ name, field, credential, id string }{
		{"entire-id", "api_key", "resp_artificialAlpha", "resp_artificialAlpha"},
		{"embedded", "api_key", "opaqueSampleBeta", "resp_opaqueSampleBeta_1"},
		{"access", "access_token", "opaqueSampleGamma", "resp_opaqueSampleGamma"},
		{"refresh", "refresh_token", "opaqueSampleDelta", "resp_opaqueSampleDelta"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, _ := inflighttest.New(t)
			account := &Account{ID: 31, Credentials: map[string]any{tc.field: tc.credential}}
			lease := store.Begin(sourcesinflight.Start{UserID: 7, APIKeyID: 11, Model: "model-a", Turn: 1, Stream: true})
			defer lease.End()
			lease.Attempt(account.ID, "display-name")
			observed := false
			ctx := sourcesinflight.WithTurns(t.Context(), nil, func(_ int, id string) {
				observed = true
				lease.ResponseID(id)
			})
			// All cases look like valid response IDs, even to the generic
			// safety filter. No unsafe candidate may reach a turn callback.
			require.True(t, openAIResponseIDPattern.MatchString(tc.id))
			for _, event := range []string{"response.created", "response.queued", "response.in_progress"} {
				observeInflightResponseID(ctx, account, 1, event, gjson.Parse(`{"id":"`+tc.id+`"}`))
			}
			require.False(t, observed)
			read := func(admin bool, stage, want string) {
				t.Helper()
				f, ok := sourcesinflight.Parse("", 7, admin)
				require.True(t, ok)
				require.Eventually(t, func() bool {
					out := store.List(t.Context(), f)
					return out.Available && len(out.Items) == 1 && out.Items[0].Stage == stage && out.Items[0].RequestID == want
				}, 2*time.Second, 10*time.Millisecond)
			}
			read(false, "waiting", "")
			// A legitimate progress ID is visible. A later tainted billing
			// ID must clear that provisional link, never replace it verbatim.
			observeInflightResponseID(ctx, account, 1, "response.created", gjson.Parse(`{"id":"resp_clean_event"}`))
			read(false, "waiting", "resp_clean_event")
			release := lease.Settle()
			defer release()
			billing := sourcesinflight.WithSettlement(t.Context(), lease)
			usage := &UsageLog{UserID: 7, APIKeyID: 11, AccountID: 31, RequestID: tc.id}
			observeInflightBillingID(billing, account, usage, usage.RequestID)
			require.True(t, usage.RequestID == tc.id)
			read(false, "settling", "")
			read(true, "settling", "")
		})
	}
}
