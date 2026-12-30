//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

// Compare the observer with the native billing command and usage log, not
// with another invocation of an ID resolver that might generate a new ID.
func TestInflightBillingIdentity(t *testing.T) {
	base := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	defer base.Close()
	store := sourcesinflight.New(base)
	defer store.Close()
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
