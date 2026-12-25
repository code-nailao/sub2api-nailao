package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAutomationDefaultAndValidation(t *testing.T) {
	config := defaultAutomationConfig()
	require.False(t, config.TimerEnabled)
	require.False(t, config.Promotion.Enabled)
	require.False(t, config.Ranking.Enabled)
	require.False(t, config.Ranking.FallbackEnabled)
	require.False(t, config.Admission.Enabled)
	require.Empty(t, config.Templates)
	require.NoError(t, validateAutomationConfig(config))
	for _, change := range []func(*AutomationConfig){
		func(c *AutomationConfig) { c.Promotion.Enabled = true },
		func(c *AutomationConfig) { c.Promotion.GroupIDs = []int64{1, 1} },
		func(c *AutomationConfig) { c.Promotion.Step = c.Promotion.Maximum },
		func(c *AutomationConfig) { c.Ranking.GroupIDs = []int64{0} },
		func(c *AutomationConfig) { c.Ranking.FallbackEnabled = true },
		func(c *AutomationConfig) { c.Admission.Enabled = true; c.Admission.GroupIDs = []int64{1} },
		func(c *AutomationConfig) {
			c.Templates = []AutomationTemplate{{Enabled: true, AuthType: AccountTypeOAuth, Concurrency: 101, Priority: 50, LoadFactor: 1}}
		},
	} {
		invalid := defaultAutomationConfig()
		change(&invalid)
		require.ErrorIs(t, validateAutomationConfig(invalid), errAutomationInvalid)
	}
	policy := AutomationAdmissionPolicy{GroupIDs: []int64{1, 2}}
	require.True(t, automationAdmissionScope(policy, []int64{2, 1}))
	require.False(t, automationAdmissionScope(policy, []int64{1, 3}))
	require.False(t, automationAdmissionScope(policy, nil))
}

func TestAutomationCompletionRequiresVerifiedTextTerminal(t *testing.T) {
	now := time.Now()
	input := &OpenAIRecordUsageInput{
		Account: &Account{ID: 5, Platform: PlatformOpenAI, Concurrency: 3},
		Result:  &OpenAIForwardResult{Usage: OpenAIUsage{OutputTokens: 10}}, PricingAt: now.Add(-time.Second),
	}
	usage := &UsageLog{AccountID: 5, APIKeyID: 4, GroupID: new(int64(1)), RequestID: "fixture-request"}
	require.False(t, automationCompletionEligible(input, usage, false, now))
	require.True(t, automationCompletionEligible(input, usage, true, now))
	for _, terminal := range []string{"response.failed", "stream_incomplete", "error", "response.incomplete", "response.canceled"} {
		input.Result.UpstreamTerminalEvent = terminal
		require.False(t, automationCompletionEligible(input, usage, true, now), terminal)
	}
	input.Result.UpstreamTerminalEvent = "response.completed"
	input.Result.wsBridgePartialUsage = true
	require.False(t, automationCompletionEligible(input, usage, true, now))
	input.Result.wsBridgePartialUsage = false
	input.Result.OpenAIWSMode = true
	for _, terminal := range []string{"[DONE]", "response.failed", "response.incomplete", "response.canceled", ""} {
		input.Result.UpstreamTerminalEvent = terminal
		require.False(t, automationCompletionEligible(input, usage, false, now))
	}
	input.Result.UpstreamTerminalEvent = "response.completed"
	require.True(t, automationCompletionEligible(input, usage, false, now))
	input.Result.ClientDisconnect = true
	require.False(t, automationCompletionEligible(input, usage, true, now))
	input.Result.ClientDisconnect = false
	input.Result.ImageCount = 1
	require.False(t, automationCompletionEligible(input, usage, true, now))
}

func TestAutomationRankingPreservesPriorityScopeAndColdOrder(t *testing.T) {
	now := time.Now()
	const groupID int64 = 4
	requested := "fixture-text"
	account := func(id int64, priority int, rate float64, platform string) openAIAccountCandidateScore {
		return openAIAccountCandidateScore{priority: priority, account: &Account{ID: id, Platform: platform, Type: AccountTypeAPIKey, RateMultiplier: &rate}}
	}
	first := account(1, 5, 2, PlatformOpenAI)
	second := account(2, 5, 1, PlatformOpenAI)
	current := []openAIAccountCandidateScore{first, second, account(3, 6, 0, PlatformOpenAI), account(4, 5, 0, PlatformAnthropic)}
	config := defaultAutomationConfig()
	config.Ranking.Enabled, config.Ranking.GroupIDs = true, []int64{groupID}
	s := &AccountOperationsService{}
	snapshot := &automationRuntimeSnapshot{config: config, expires: now.Add(time.Minute), evidence: map[automationRankKey]automationRankEvidence{
		{groupID, second.account.ID, requested}: {count: 10, latency: new(350.0)},
	}}
	s.automationRuntime.Store(snapshot)
	req := OpenAIAccountScheduleRequest{GroupID: new(groupID), RequestedModel: requested}
	require.Equal(t, current, s.rankAutomationCandidates(req, current))
	snapshot.evidence[automationRankKey{groupID, first.account.ID, requested}] = automationRankEvidence{count: 10, latency: new(2500.0)}
	ranked := s.rankAutomationCandidates(req, current)
	require.Equal(t, []openAIAccountCandidateScore{second, first, current[2], current[3]}, ranked)
	require.EqualValues(t, 1, current[0].account.ID)
	req.StickyAccountID = 1
	require.Equal(t, current, s.rankAutomationCandidates(req, current))
	req.StickyAccountID, req.GroupID = 0, new(int64(99))
	require.Equal(t, current, s.rankAutomationCandidates(req, current))
}

func TestAutomationParserTerminal(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"usage":{"output_tokens":1}}`:                                       false,
		`{"type":"response.failed","response":{"usage":{"output_tokens":1}}}`: false,
		`{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"sample"}]}],"usage":{"output_tokens":1}}}`: true,
		`{"object":"chat.completion","choices":[{"finish_reason":"stop","message":{"content":"sample"}}],"usage":{"completion_tokens":1}}`:                                             true,
		`{"object":"chat.completion","choices":[{"finish_reason":"length","message":{"content":"partial"}}],"usage":{"completion_tokens":1}}`:                                          false,
	} {
		got, ok := extractOpenAIUsageFromJSONBytes([]byte(raw))
		if !ok || got.automationCompleted != want {
			t.Errorf("terminal mismatch for %s", raw)
		}
	}
}
