//go:build unit

package service

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"sources.local/mediaengine"
)

func TestSourcesUsageEvidenceGateways(t *testing.T) {
	at := time.Date(2025, 2, 1, 11, 14, 59, 0, time.FixedZone("fixture", 3600))
	header := http.Header{"X-Request-Id": {"direct-id"}, "Unrelated": {"private-marker"}}
	key := &APIKey{ID: 1}
	account := &Account{ID: 2, Extra: map[string]any{AccountExtraUpstreamRequestIDHeader: "X-Request-ID"}}
	user := &User{ID: 3}
	logs := &openAIRecordUsageLogRepoStub{inserted: true}
	billing := &openAIRecordUsageBillingRepoStub{}
	svc := newGatewayRecordUsageServiceWithBillingRepoForTest(logs, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})
	err := svc.RecordUsage(context.Background(), &RecordUsageInput{
		User: user, Account: account, APIKey: key, ForceCacheBilling: true, PricingAt: at,
		UserAgent: "private-marker", IPAddress: "private-marker", SessionID: "private-marker",
		Result: &ForwardResult{RequestID: "local-a", Model: "model-a", UpstreamModel: "sent-a",
			UpstreamHeaders: header, Usage: ClaudeUsage{InputTokens: 8, CacheReadInputTokens: 2}},
	})
	require.NoError(t, err)
	cmd := billing.lastCmd
	require.NotNil(t, cmd)
	e := cmd.Evidence
	require.NotNil(t, e)
	require.Equal(t, 8, e.InputTokens)
	require.Equal(t, 2, e.CacheReadTokens)
	require.Equal(t, 10, cmd.CacheReadTokens)
	require.Equal(t, "sent-a", e.SentModel)
	require.Equal(t, "direct-id", e.UpstreamRequestID)
	require.Equal(t, at.UTC(), e.PricingAt)
	require.Equal(t, "request", e.PricingSource)
	require.NotContains(t, e.JSON(), "private-marker")
	require.NotContains(t, e.JSON(), "user_id")
	require.NotContains(t, e.JSON(), "api_key")
	before, err := json.Marshal(cmd)
	require.NoError(t, err)
	cmd.Evidence = nil
	after, err := json.Marshal(cmd)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Equal(t, cmd.RequestFingerprint, buildUsageBillingFingerprint(cmd))

	other := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	err = other.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
		User: user, Account: account, APIKey: key,
		Result: &OpenAIForwardResult{RequestID: "local-b", Model: "model-b", UpstreamHeaders: header,
			Usage: OpenAIUsage{InputTokens: 12, CacheReadInputTokens: 3, CacheCreationInputTokens: 1}},
	})
	require.NoError(t, err)
	require.Equal(t, 2, billing.calls)
	e = billing.lastCmd.Evidence
	require.NotNil(t, e)
	require.Equal(t, 8, e.InputTokens)
	require.Equal(t, "direct-id", e.UpstreamRequestID)
	require.Equal(t, "record", e.PricingSource)
	require.False(t, e.PricingAt.IsZero())
	require.False(t, e.UsageCreatedAt.IsZero())
}

func TestSourcesUsageEvidenceConfiguredOneAPIRequestID(t *testing.T) {
	account := &Account{Extra: map[string]any{AccountExtraUpstreamRequestIDHeader: " x-ONEAPI-request-ID "}}
	headers := make(http.Header)
	headers.Set("X-Oneapi-Request-Id", "independent-id")
	headers.Set("X-Request-Id", "unselected-id")
	log := &UsageLog{Model: "model-a"}
	evidence := func(aggregate bool) *UsageEvidence {
		return gatewayUsageEvidence(log, account, headers, UsageTokens{}, ServiceTierBillingResolution{}, time.Now(), false, aggregate)
	}
	logged := usageUpstreamRequestIDPtr(account, headers, false)
	require.NotNil(t, logged)
	got := evidence(false)
	require.Equal(t, "independent-id", got.UpstreamRequestID)
	require.Equal(t, *logged, got.UpstreamRequestID)
	require.Contains(t, got.JSON(), `"upstream_request_id":"independent-id"`)
	require.NotContains(t, got.JSON(), "unselected-id")
	require.Empty(t, evidence(true).UpstreamRequestID)
	log.OpenAIWSMode = true
	require.Empty(t, evidence(false).UpstreamRequestID)
	log.OpenAIWSMode = false

	headers.Add("X-Oneapi-Request-Id", "duplicate-id")
	require.Empty(t, evidence(false).UpstreamRequestID)
	for _, invalid := range []string{"", "sk-fixture", "two words", "a,b", strings.Repeat("x", 129)} {
		headers.Set("X-Oneapi-Request-Id", invalid)
		require.Empty(t, evidence(false).UpstreamRequestID)
	}
	headers.Del("X-Oneapi-Request-Id")
	require.Empty(t, evidence(false).UpstreamRequestID)
	headers.Set("X-Oneapi-Request-Id", "independent-id")
	account.Extra = nil
	require.Empty(t, evidence(false).UpstreamRequestID)
}

func TestSourcesUsageEvidenceRejectsEchoedAuthorizationAndAmbiguousNames(t *testing.T) {
	const name = "X-Oneapi-Request-Id"
	account := &Account{Extra: map[string]any{AccountExtraUpstreamRequestIDHeader: name}}
	require.Empty(t, evidenceRequestID(account, http.Header{name: {"one"}, "x-oneapi-request-id": {"alias"}}))
	require.Empty(t, evidenceRequestID(account, http.Header{name: {"one"}, "x-oneapi-request-id": nil}))
	require.Equal(t, "one", evidenceRequestID(account, http.Header{"x-oneapi-request-id": {"one"}}))
	for _, key := range []string{"api_key", "access_token", "refresh_token", "id_token", "client_secret"} {
		t.Run(key, func(t *testing.T) {
			a := &Account{Extra: account.Extra, Credentials: map[string]any{key: " fixture-echo "}}
			for _, id := range []string{"fixture-echo", "req-fixture-echo"} {
				h := http.Header{name: {id}}
				require.Empty(t, evidenceRequestID(a, h))
				e := gatewayUsageEvidence(&UsageLog{Model: "example"}, a, h, UsageTokens{}, ServiceTierBillingResolution{}, time.Now(), false, false)
				require.NotContains(t, e.JSON(), "fixture-echo")
			}
			require.Equal(t, "safe-value", evidenceRequestID(a, http.Header{name: {"safe-value"}}))
		})
	}
}

func TestSourcesUsageEvidencePrivacyAndMissingValues(t *testing.T) {
	a := &Account{}
	h := http.Header{"Authorization": {"private-marker"}, "X-Request-Id": {"direct-id"}}
	require.Empty(t, evidenceRequestID(a, h))
	a.Extra = map[string]any{AccountExtraUpstreamRequestIDHeader: "Authorization"}
	require.Empty(t, evidenceRequestID(a, h))
	a.Extra[AccountExtraUpstreamRequestIDHeader] = "X-Request-ID"
	for _, values := range [][]string{{"a", "b"}, {"bad\x00id"}, {"sk-fixture"}, {"two words"}, {strings.Repeat("x", 129)}} {
		require.Empty(t, evidenceRequestID(a, http.Header{"X-Request-Id": values}))
	}
	for _, ws := range []bool{true, false} {
		log := &UsageLog{OpenAIWSMode: ws, Model: "invalid model", UpstreamResponseModel: optionalTrimmedStringPtr("invalid?query"), RateMultiplier: 0}
		e := gatewayUsageEvidence(log, a, h, UsageTokens{}, ServiceTierBillingResolution{}, time.Now(), false, !ws)
		require.Empty(t, e.UpstreamRequestID)
		require.NotContains(t, e.JSON(), "invalid")
		require.Contains(t, e.JSON(), `"rate_multiplier":0`)
		require.NotContains(t, e.JSON(), "account_rate_multiplier")
	}
	require.Empty(t, (*UsageEvidence)(nil).JSON())
	require.Empty(t, (&UsageEvidence{SentModel: "bad\x00model"}).JSON())
	require.Empty(t, (&UsageEvidence{ActualCost: math.NaN()}).JSON())
	require.Empty(t, (&UsageEvidence{SentModel: strings.Repeat("x", 4097)}).JSON())
}

type evidenceImageLedger struct {
	UsageBillingRepository
	SourcesImageLedger
	bill *UsageBillingCommand
}

func (l *evidenceImageLedger) SettleSourcesImage(_ context.Context, _ *BatchImageBalanceHoldCommand, bill *UsageBillingCommand) (*UsageBillingApplyResult, error) {
	l.bill = bill
	return &UsageBillingApplyResult{}, nil
}

func TestSourcesUsageEvidenceLegacyImageTicket(t *testing.T) {
	ledger := &evidenceImageLedger{}
	s := &SourcesMediaEngine{gateway: &OpenAIGatewayService{usageBillingRepo: ledger, usageLogRepo: &openAIRecordUsageLogRepoStub{inserted: true}}}
	owner := mediaengine.Owner{UserID: 1, KeyID: 2, GroupID: 3}
	at := time.Now().UTC().Add(-time.Hour)
	ticket := sourcesMediaEngineTicket{Version: 1, Owner: owner, Platform: PlatformOpenAI, AccountID: 4, Amount: 1,
		Billing: UsageBillingCommand{UserID: 1, APIKeyID: 2, AccountID: 4, AccountType: AccountTypeAPIKey, Model: "gpt-image-2", ImageCount: 1, BillingType: BillingTypeBalance, RequestPayloadHash: "fixture"},
		Log: UsageLog{UserID: 1, APIKeyID: 2, AccountID: 4, GroupID: &owner.GroupID, Model: "gpt-image-2", ImageCount: 1, BillingType: BillingTypeBalance,
			ActualCost: 1, TotalCost: 1, RateMultiplier: 1, CreatedAt: at, UserAgent: optionalTrimmedStringPtr("private-marker")}}
	ticket.Billing.Normalize()
	raw, err := json.Marshal(ticket)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "Evidence")
	task := &mediaengine.Task{ID: "mediatask_fixture", Owner: owner, AccountID: 4, PayloadHash: "fixture", Ticket: raw, UpstreamID: "image-id"}
	require.NoError(t, s.Settle(context.Background(), task))
	require.NotNil(t, ledger.bill)
	require.Zero(t, ledger.bill.BalanceCost)
	require.Equal(t, ticket.Billing.RequestFingerprint, ledger.bill.RequestFingerprint)
	e := ledger.bill.Evidence
	require.NotNil(t, e)
	require.Equal(t, "image", e.Kind)
	require.Equal(t, "image-id", e.UpstreamRequestID)
	require.Equal(t, at, e.PricingAt)
	require.Equal(t, ticket.Amount, e.ActualCost)
	require.NotContains(t, e.JSON(), "private-marker")
}

func TestSourcesUsageEvidenceRateSources(t *testing.T) {
	at := time.Now().UTC()
	received, until := at.Add(-time.Minute), at.Add(time.Minute)
	account := &Account{Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Extra: map[string]any{
		UpstreamBillingProbeEnabledExtraKey: true,
		UpstreamBillingProbeExtraKey: UpstreamBillingProbeSnapshot{
			Status: UpstreamBillingProbeStatusOK, ReceivedAt: &received, FreshUntil: &until,
			Data: map[string]any{"billing_scope": "token", "resolved_rate_multiplier": 2, "peak_rate_enabled": false, "unrelated": "private-marker"},
		},
	}}
	rate := account.BillingRateMultiplier()
	log := &UsageLog{AccountRateMultiplier: &rate, RateMultiplier: 1, BillingMode: optionalTrimmedStringPtr("token"), InputCost: 1}
	build := func(when time.Time) *UsageEvidence {
		return gatewayUsageEvidence(log, account, nil, UsageTokens{}, ServiceTierBillingResolution{}, when, false, false)
	}
	e := build(at)
	require.Equal(t, "default", e.AccountRateSource)
	require.Equal(t, 2.0, *e.ProbeRateAtPricing)
	require.NotContains(t, e.JSON(), "private-marker")
	account.RateMultiplier = &rate
	require.Equal(t, "account", build(at).AccountRateSource)
	rate = 0
	log.InputCost = 0
	require.Equal(t, 1.0, *e.AccountRateMultiplier)
	require.Equal(t, 1.0, e.InputCost)
	require.Nil(t, build(until.Add(time.Second)).ProbeRateAtPricing)
	require.Nil(t, build(received.Add(-time.Second)).ProbeRateAtPricing)
	log.BillingMode = optionalTrimmedStringPtr("image")
	require.Nil(t, build(at).ProbeRateAtPricing)
}
