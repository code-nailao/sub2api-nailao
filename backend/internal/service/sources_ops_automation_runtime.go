package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
	"github.com/lib/pq"
)

const (
	automationRuntimeMaxAge    = 90 * time.Second
	automationRankingReadLimit = 250000
	automationRankingKeyLimit  = 8192
)

type automationRankKey struct {
	groupID   int64
	accountID int64
	model     string
}

type automationRankEvidence struct {
	count       int64
	latency     *float64
	probePassed *bool
}

type automationRuntimeSnapshot struct {
	config   AutomationConfig
	expires  time.Time
	evidence map[automationRankKey]automationRankEvidence
}

// RefreshAutomationRuntime is a read-only refresh for the existing runtime
// settings loop in serving and background processes. A missing or expired
// snapshot leaves native scheduling in charge and records no completion.
func (s *AccountOperationsService) RefreshAutomationRuntime(ctx context.Context) error {
	if s == nil || s.db == nil {
		return nil
	}
	config, err := s.AutomationConfig(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	snapshot := &automationRuntimeSnapshot{config: config, expires: now.Add(automationRuntimeMaxAge)}
	if config.Ranking.Enabled || config.Ranking.FallbackEnabled {
		snapshot.evidence, err = s.readAutomationRankEvidence(ctx, config, now)
	}
	// A failed sample read may still carry a newly disabled policy.
	for previous := s.automationRuntime.Load(); previous == nil || previous.config.Revision <= config.Revision; previous = s.automationRuntime.Load() {
		if previous != nil && previous.expires.After(snapshot.expires) && previous.config.Revision == config.Revision {
			break
		}
		if s.automationRuntime.CompareAndSwap(previous, snapshot) {
			break
		}
	}
	return err
}

func (s *AccountOperationsService) currentAutomationRuntime(now time.Time) *automationRuntimeSnapshot {
	if s == nil {
		return nil
	}
	snapshot := s.automationRuntime.Load()
	if snapshot == nil || !now.Before(snapshot.expires) {
		return nil
	}
	return snapshot
}

func (s *AccountOperationsService) readAutomationRankEvidence(ctx context.Context, config AutomationConfig, now time.Time) (_ map[automationRankKey]automationRankEvidence, retErr error) {
	rows, err := s.db.QueryContext(ctx, `WITH samples AS MATERIALIZED (
		SELECT group_id,account_id,model,first_token_ms FROM sources_ops_automation_completions
		WHERE group_id=ANY($1) AND started_at>=$2 AND started_at<=$3 AND policy_revision=$4 LIMIT $5+1
	), evidence AS (
		SELECT group_id,account_id,model,count(*) AS samples,avg(first_token_ms)::float8 AS latency
		FROM samples GROUP BY group_id,account_id,model HAVING count(*) >= $6 LIMIT $7+1
	)
	SELECT e.group_id,e.account_id,e.model,e.samples,e.latency,
		(SELECT CASE r.status WHEN 'passed' THEN true WHEN 'incorrect' THEN false END
		 FROM sources_account_probe_runs r JOIN sources_probe_banks b ON b.id=r.bank_id AND b.revision=r.bank_revision
		 WHERE r.account_id=e.account_id AND lower(r.model)=e.model AND r.started_at >= $2
		 ORDER BY r.id DESC LIMIT 1)
	FROM evidence e WHERE (SELECT count(*) FROM samples)<=$5`, pq.Array(config.Ranking.GroupIDs),
		now.Add(-time.Duration(config.Ranking.WindowMinutes)*time.Minute), now, config.Revision,
		automationRankingReadLimit, config.Ranking.MinimumSamples, automationRankingKeyLimit)
	if err != nil {
		return nil, err
	}
	defer dbcleanup.Close(rows, &retErr)
	out := make(map[automationRankKey]automationRankEvidence)
	for rows.Next() {
		var key automationRankKey
		var reading automationRankEvidence
		if err = rows.Scan(&key.groupID, &key.accountID, &key.model, &reading.count, &reading.latency, &reading.probePassed); err != nil {
			return nil, err
		}
		out[key] = reading
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(out) > automationRankingKeyLimit {
		return nil, nil
	}
	return out, nil
}

// RecordAutomationCompletion is invoked only from the existing asynchronous
// usage writer, after normal usage handling. trustedTerminal must come from
// the parser of the successful upstream text response, never HTTP status or
// the absence of a forwarding error. This store is unrelated to the ledger.
func (s *AccountOperationsService) RecordAutomationCompletion(ctx context.Context, input *OpenAIRecordUsageInput, usage *UsageLog, trustedTerminal bool) error {
	now := time.Now()
	snapshot := s.currentAutomationRuntime(now)
	if snapshot == nil || !automationCompletionEligible(input, usage, trustedTerminal, now) {
		return nil
	}
	config := snapshot.config
	groupID := *usage.GroupID
	promote := config.Promotion.Enabled && slices.Contains(config.Promotion.GroupIDs, groupID)
	rank := (config.Ranking.Enabled || config.Ranking.FallbackEnabled) && slices.Contains(config.Ranking.GroupIDs, groupID)
	if !promote && !rank {
		return nil
	}
	model := strings.ToLower(strings.TrimSpace(usage.RequestedModel))
	if model == "" {
		model = strings.ToLower(strings.TrimSpace(usage.Model))
	}
	if len(model) == 0 || len(model) > 160 {
		return nil
	}
	key := sha256.Sum256(fmt.Appendf(nil, "%d:%d:%s", usage.AccountID, usage.APIKeyID, usage.RequestID))
	var latency *int
	if usage.FirstTokenMs != nil && *usage.FirstTokenMs > 0 && *usage.FirstTokenMs <= 180000 {
		latency = usage.FirstTokenMs
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO sources_ops_automation_completions
		(receipt,account_id,group_id,model,policy_revision,concurrency,first_token_ms,started_at)
		SELECT $1,$2,$3,$4,revision,$6,$7,$8 FROM sources_ops_automation_policy
		WHERE singleton AND revision=$5 AND $8>=changed_at ON CONFLICT DO NOTHING`,
		key[:], usage.AccountID, groupID, model, config.Revision, input.Account.Concurrency, latency, input.PricingAt)
	return err
}

func automationCompletionEligible(input *OpenAIRecordUsageInput, usage *UsageLog, trustedTerminal bool, now time.Time) bool {
	if input == nil || usage == nil || input.Account == nil || input.Result == nil || input.CyberBlocked || input.NativeCompactionV2 ||
		!input.Account.IsOpenAI() || input.Account.ParentAccountID != nil || input.Account.Concurrency <= 0 ||
		usage.AccountID != input.Account.ID || usage.GroupID == nil || *usage.GroupID <= 0 || usage.APIKeyID <= 0 ||
		len(strings.TrimSpace(usage.RequestID)) == 0 || len(usage.RequestID) > 512 || input.PricingAt.IsZero() || input.PricingAt.After(now) ||
		input.PricingAt.Before(now.Add(-24*time.Hour)) {
		return false
	}
	result := input.Result
	// Confirmed partial usage may be billable even when the turn failed.
	if result.HasWSBridgePartialUsage() || !result.SucceededForScheduling() ||
		(result.UpstreamTerminalEvent != "" && result.UpstreamTerminalEvent != "response.completed" && result.UpstreamTerminalEvent != "response.done") ||
		result.ClientDisconnect || result.UpstreamRejectionReservationID != "" ||
		result.Usage.OutputTokens <= 0 || result.ImageCount != 0 || result.Usage.ImageOutputTokens != 0 ||
		result.VideoCount != 0 || result.DeepSeekTools != nil {
		return false
	}
	return trustedTerminal || (result.OpenAIWSMode && result.UpstreamTerminalEvent == "response.completed")
}

func (s *AccountOperationsService) pruneAutomationCompletions(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sources_ops_automation_completions WHERE receipt IN (
		SELECT receipt FROM sources_ops_automation_completions WHERE started_at<now()-interval '26 hours' ORDER BY started_at LIMIT 5000)`)
	return err
}

// rankAutomationCandidates reorders only within existing priority and protocol
// blocks. The caller applies it after eligibility checks, keep each capacity
// tier separate, and only calls it with a positively scoped request group.
func (s *AccountOperationsService) rankAutomationCandidates(req OpenAIAccountScheduleRequest, ordered []openAIAccountCandidateScore) []openAIAccountCandidateScore {
	if req.GroupID == nil || *req.GroupID <= 0 || len(ordered) < 2 || req.StickyWeighted || req.StickyAccountID > 0 ||
		req.StickyPreviousAccountID > 0 || req.PreviousResponseID != "" || req.PreserveStickyBinding || req.UseUpstreamTokenCost {
		return ordered
	}
	now := time.Now()
	snapshot := s.currentAutomationRuntime(now)
	if snapshot == nil || (!snapshot.config.Ranking.Enabled && !snapshot.config.Ranking.FallbackEnabled) ||
		!slices.Contains(snapshot.config.Ranking.GroupIDs, *req.GroupID) {
		return ordered
	}
	return automationRankOrder(snapshot, *req.GroupID, strings.ToLower(strings.TrimSpace(req.RequestedModel)), ordered, now)
}

func automationRankOrder(snapshot *automationRuntimeSnapshot, groupID int64, model string, ordered []openAIAccountCandidateScore, now time.Time) []openAIAccountCandidateScore {
	policy := snapshot.config.Ranking
	var reordered []openAIAccountCandidateScore
	for first := 0; first < len(ordered); {
		account := ordered[first].account
		if account == nil || !account.IsOpenAI() || account.ParentAccountID != nil {
			first++
			continue
		}
		end := first + 1
		for end < len(ordered) && sameAutomationRankingTier(ordered[first], ordered[end]) {
			end++
		}
		if end-first > 1 {
			block := ordered[first:end]
			edited := sortAutomationRankingTier(snapshot.evidence, policy, groupID, model, block, now)
			if edited != nil {
				if reordered == nil {
					reordered = slices.Clone(ordered)
				}
				copy(reordered[first:end], edited)
			}
		}
		first = end
	}
	if reordered == nil {
		return ordered
	}
	return reordered
}

func sameAutomationRankingTier(left, right openAIAccountCandidateScore) bool {
	return right.account != nil && right.account.IsOpenAI() && right.account.ParentAccountID == nil && left.priority == right.priority
}

type automationScoredCandidate struct {
	candidate openAIAccountCandidateScore
	score     float64
	fallback  int
}

func sortAutomationRankingTier(evidence map[automationRankKey]automationRankEvidence, policy AutomationRankingPolicy,
	groupID int64, model string, block []openAIAccountCandidateScore, now time.Time) []openAIAccountCandidateScore {
	items := make([]automationScoredCandidate, len(block))
	ranking := policy.Enabled
	fallback := policy.FallbackEnabled
	for i, item := range block {
		observed, known := evidence[automationRankKey{groupID: groupID, accountID: item.account.ID, model: model}]
		if policy.EffectWeight != 0 && (!known || (observed.latency == nil && observed.probePassed == nil)) {
			ranking = false
		}
		fallbackTier, fallbackKnown := automationFallbackTier(policy, item, known, observed.probePassed, now)
		if !fallbackKnown {
			fallback = false
		}
		items[i] = automationScoredCandidate{candidate: item, fallback: fallbackTier, score: automationRankingScore(policy, item.account, observed)}
	}
	if !ranking && !fallback {
		return nil
	}
	slices.SortStableFunc(items, func(a, b automationScoredCandidate) int {
		if fallback && a.fallback != b.fallback {
			return b.fallback - a.fallback
		}
		if ranking && a.score != b.score {
			if a.score > b.score {
				return -1
			}
			return 1
		}
		return 0
	})
	out := make([]openAIAccountCandidateScore, len(block))
	for i, item := range items {
		out[i] = item.candidate
	}
	return out
}

func automationRankingScore(policy AutomationRankingPolicy, account *Account, sample automationRankEvidence) float64 {
	effect, quality := 0.5, 0.5
	if sample.latency != nil {
		effect = 1 / (1 + *sample.latency/1500)
	}
	if sample.probePassed != nil {
		quality = 0
		if *sample.probePassed {
			quality = 1
		}
	}
	rate := account.BillingRateMultiplier()
	if math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 0 {
		rate = 1
	}
	return float64(policy.EffectWeight)*(0.6*effect+0.4*quality) + float64(policy.RateWeight)/(1+rate)
}

func automationFallbackTier(policy AutomationRankingPolicy, item openAIAccountCandidateScore, sampleKnown bool, probePassed *bool, now time.Time) (int, bool) {
	if item.loadInfo == nil || !item.loadKnown {
		return 0, false
	}
	account := item.account
	capacity := item.loadInfo.LoadRate < policy.MaximumLoadPercent && item.loadInfo.CurrentConcurrency < account.Concurrency
	if account.IsOpenAIApiKey() {
		return 0, capacity
	}
	if !account.IsOpenAIOAuthLike() || !sampleKnown || openAIQuotaHeadroomSnapshotStale(account.Extra, now) {
		return 0, false
	}
	short, long := openAICanonicalQuotaWindows(account.Extra, now)
	if !long.hasUsed || long.reset || math.IsNaN(long.usedPercent) || long.usedPercent < 0 || long.usedPercent > 100 {
		return 0, false
	}
	minimum := float64(policy.MinimumQuotaPercent)
	quota := 100-long.usedPercent >= minimum && (!short.hasUsed || short.reset || 100-short.usedPercent >= minimum)
	if capacity && quota && (probePassed == nil || *probePassed) {
		return 1, true
	}
	return -1, true
}
