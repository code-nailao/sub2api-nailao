//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The real repository claims (key, request ID) and compares the fingerprint on
// repeats. Capture those inputs rather than treating two Apply calls as bills.
type requestIDClaims struct {
	UsageBillingRepository
	seen  map[string]string
	last  *UsageBillingCommand
	calls int
}

func (r *requestIDClaims) Apply(_ context.Context, cmd *UsageBillingCommand) (*UsageBillingApplyResult, error) {
	r.calls++
	r.last = cmd
	cmd.Normalize()
	if r.seen == nil {
		r.seen = make(map[string]string)
	}
	// Each test uses a single API key.
	previous, exists := r.seen[cmd.RequestID]
	if exists && previous != cmd.RequestFingerprint {
		return nil, ErrUsageBillingRequestConflict
	}
	r.seen[cmd.RequestID] = cmd.RequestFingerprint
	return &UsageBillingApplyResult{Applied: !exists}, nil
}

func TestRequestIDBillingEchoIsolation(t *testing.T) {
	for _, gateway := range []string{"generic", "openai"} {
		t.Run(gateway, func(t *testing.T) {
			account := &Account{ID: 8, Credentials: map[string]any{"api_key": "fixture"},
				Extra: map[string]any{AccountExtraUpstreamRequestIDHeader: "X-Request-ID"}}
			key := &APIKey{ID: 1, UserID: 2}
			user := &User{ID: key.UserID}
			logs, bills := &openAIRecordUsageLogRepoStub{inserted: true}, &requestIDClaims{}
			users, subs := &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}
			ordinary := newGatewayRecordUsageServiceWithBillingRepoForTest(logs, bills, users, subs)
			other := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, bills, users, subs, nil)
			prices := &PricingService{pricingData: map[string]*LiteLLMModelPricing{
				"model-a": {InputCostPerToken: 1e-6},
				"model-b": {InputCostPerToken: 1e-6},
			}}
			ordinary.billingService = NewBillingService(ordinary.cfg, prices)
			other.billingService = NewBillingService(other.cfg, prices)
			// Each call to makeRecord creates a distinct result. Recalling the
			// returned function submits the exact same result to RecordUsage.
			makeRecord := func(id string, h http.Header) func(context.Context) error {
				if gateway == "generic" {
					in := &RecordUsageInput{Account: account, User: user, APIKey: key, RequestPayloadHash: "same-body",
						Result: &ForwardResult{RequestID: id, UpstreamHeaders: h, Model: "model-a", Usage: ClaudeUsage{InputTokens: 8}}}
					return func(ctx context.Context) error { return ordinary.RecordUsage(ctx, in) }
				}
				in := &OpenAIRecordUsageInput{Account: account, User: user, APIKey: key, RequestPayloadHash: "same-body",
					Result: &OpenAIForwardResult{RequestID: id, UpstreamHeaders: h, Model: "model-b", Usage: OpenAIUsage{InputTokens: 8}}}
				return func(ctx context.Context) error { return other.RecordUsage(ctx, in) }
			}
			bg := context.Background()
			for _, field := range []struct {
				name string
				key  ctxkey.Key
			}{{"client", ctxkey.ClientRequestID}, {"local", ctxkey.RequestID}} {
				for _, headers := range []struct {
					name string
					h    http.Header
				}{
					{"nil", nil},
					{"empty", http.Header{}},
					{"unrelated", http.Header{"Content-Type": {"application/json"}}},
				} {
					t.Run("filtered_"+field.name+"_"+headers.name, func(t *testing.T) {
						ctx := context.WithValue(bg, field.key, "fixture")
						record := makeRecord("", headers.h)
						claims, writes, charges, ids := bills.calls, logs.calls, users.deductCalls, len(bills.seen)
						for range 2 {
							assert.ErrorIs(t, record(ctx), ErrUsageBillingRequestIDRequired)
						}
						assert.Zero(t, len(bills.seen)-ids, "distinct claims")
						assert.Zero(t, bills.calls-claims, "billing calls")
						assert.Zero(t, logs.calls-writes, "usage writes")
						assert.Zero(t, users.deductCalls-charges, "legacy deductions")
					})
				}
			}
			h := http.Header{"X-Request-Id": {"req-fixture"}}
			scrubbed := accountSafeIDResponse(account, nil, &http.Response{Header: h}).Header.Clone()
			for _, record := range []func(context.Context) error{
				makeRecord("req-fixture", h), makeRecord("", scrubbed), makeRecord("", h),
				makeRecord("grok_audio:req-fixture", h),
			} {
				for range 2 {
					require.ErrorIs(t, record(bg), ErrUsageBillingRequestIDRequired)
				}
			}
			require.Zero(t, bills.calls)
			require.Zero(t, logs.calls)
			require.Zero(t, users.deductCalls)

			for _, tc := range []struct {
				ctx  context.Context
				want string
			}{
				{context.WithValue(bg, ctxkey.RequestID, "one"), "local:one"},
				{context.WithValue(bg, ctxkey.RequestID, "two"), "local:two"},
				{context.WithValue(context.WithValue(bg, ctxkey.RequestID, "one"), ctxkey.ClientRequestID, "client-a"), "client:client-a"},
				{context.WithValue(context.WithValue(bg, ctxkey.RequestID, "three"), ctxkey.ClientRequestID, "req-fixture"), "local:three"},
			} {
				record := makeRecord("req-fixture", h)
				for range 2 {
					require.NoError(t, record(tc.ctx))
					require.Equal(t, tc.want, bills.last.RequestID)
					require.Equal(t, tc.want, logs.lastLog.RequestID)
					require.Positive(t, bills.last.BalanceCost)
					require.Nil(t, logs.lastLog.UpstreamRequestID)
					require.Empty(t, bills.last.Evidence.UpstreamRequestID)
				}
				require.NoError(t, makeRecord("", scrubbed)(tc.ctx))
				require.Equal(t, tc.want, bills.last.RequestID)
			}
			require.Len(t, bills.seen, 4)
			require.Equal(t, "req-fixture", h.Get("X-Request-ID"))

			// An unrelated echoed header never displaces a durable task ID.
			for _, id := range []string{"web_search:one", "deepseek-tools:two", "grok_audio:one", "grok_realtime:one", GeminiCachedContentCreateUsageRequestID("one")} {
				require.NoError(t, makeRecord(id, h)(context.WithValue(bg, ctxkey.ClientRequestID, "shared")))
				require.Equal(t, id, bills.last.RequestID)
			}

			filtered := context.WithValue(bg, ctxkey.ClientRequestID, "fixture")
			for _, tc := range []struct {
				ctx      context.Context
				id, want string
			}{
				{context.WithValue(filtered, ctxkey.RequestID, "trusted"), "", "local:trusted"},
				{context.WithValue(context.WithValue(bg, ctxkey.RequestID, "fixture"), ctxkey.ClientRequestID, "trusted"), "", "client:trusted"},
				{filtered, "upstream", "upstream"},
				{filtered, "web_search:task", "web_search:task"},
			} {
				record := makeRecord(tc.id, nil)
				for range 2 {
					require.NoError(t, record(tc.ctx))
					require.Equal(t, tc.want, bills.last.RequestID)
					require.Equal(t, tc.want, logs.lastLog.RequestID)
					require.Positive(t, bills.last.BalanceCost)
				}
			}
			if gateway == "openai" {
				in := &OpenAIRecordUsageInput{Account: account, User: user, APIKey: key,
					Result: &OpenAIForwardResult{OpenAIWSMode: true, wsFallbackBillingID: "turn-id",
						Model: "model-b", Usage: OpenAIUsage{InputTokens: 8}}}
				for range 2 {
					require.NoError(t, other.RecordUsage(filtered, in))
					require.Equal(t, "turn-id", bills.last.RequestID)
					require.Equal(t, "turn-id", logs.lastLog.RequestID)
				}
			}

			group := &Group{ID: 3, RateMultiplier: 1, SubscriptionType: SubscriptionTypeStandard}
			user.Role = "team_wallet"
			key.Group, key.GroupID = group, &group.ID
			key.team = &teamRequest{reserved: true, hold: TeamHold{ID: "reserved", RequestID: "team:one",
				TeamKeyBinding: TeamKeyBinding{KeyID: key.ID, WalletID: user.ID, GroupID: group.ID}}}
			before := logs.calls
			teamWithoutHeader := makeRecord("", nil)
			for range 2 {
				require.NoError(t, teamWithoutHeader(filtered))
				require.Equal(t, "team:one", bills.last.RequestID)
				require.Equal(t, "team:one", bills.last.TeamUsage.RequestID)
			}
			teamRecord := makeRecord("req-fixture", h)
			for range 2 {
				require.NoError(t, teamRecord(bg))
				require.Equal(t, "team:one", bills.last.RequestID)
				require.Equal(t, "team:one", bills.last.TeamHold.RequestID)
				require.Equal(t, "team:one", bills.last.TeamUsage.RequestID)
			}
			require.Equal(t, before, logs.calls)
			key.team.hold.RequestID = ""
			previous := bills.calls
			require.ErrorIs(t, teamRecord(bg), ErrUsageBillingRequestIDRequired)
			require.Equal(t, previous, bills.calls)
		})
	}
}

func TestRequestIDBillingSpecialTaskIdentity(t *testing.T) {
	a := &Account{Credentials: map[string]any{"access_token": "fixture"}}
	k := &APIKey{}
	h := http.Header{"X-Request-Id": {"req-fixture"}}
	ctx := context.WithValue(context.Background(), ctxkey.ClientRequestID, "poll")
	for _, tc := range []struct {
		name   string
		result OpenAIForwardResult
		want   string
	}{
		{"video task", OpenAIForwardResult{RequestID: "req-fixture", VideoCount: 1, ResponseID: "task"}, "grok-video:task"},
		{"video without task", OpenAIForwardResult{RequestID: "req-fixture", VideoCount: 1}, ""},
		{"video echo", OpenAIForwardResult{RequestID: "req-fixture", VideoCount: 1, ResponseID: "req-fixture"}, ""},
		{"stable video", OpenAIForwardResult{RequestID: "grok-video:other", VideoCount: 1, ResponseID: "task"}, "grok-video:other"},
		{"turn", OpenAIForwardResult{OpenAIWSMode: true, RequestID: "turn", wsFallbackBillingID: "fallback"}, "turn"},
		{"turn fallback", OpenAIForwardResult{OpenAIWSMode: true, wsFallbackBillingID: "fallback"}, "fallback"},
		{"redacted turn", OpenAIForwardResult{OpenAIWSMode: true, RequestID: "req-fixture", wsFallbackBillingID: "turn-b"}, "turn-b"},
		{"no turn identity", OpenAIForwardResult{OpenAIWSMode: true, RequestID: "req-fixture"}, ""},
		{"unsafe turn identity", OpenAIForwardResult{OpenAIWSMode: true, RequestID: "req-fixture", wsFallbackBillingID: "fixture"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.result.UpstreamHeaders = h
			got, err := openAIUsageBillingID(ctx, a, k, &tc.result)
			if tc.want == "" {
				require.ErrorIs(t, err, ErrUsageBillingRequestIDRequired)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.want, got)
		})
	}
}
