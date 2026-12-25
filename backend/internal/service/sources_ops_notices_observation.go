package service

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"time"

	"github.com/lib/pq"
)

const noticeSampleAge = 12 * time.Minute

type noticeObservation struct {
	key, metric, unit, value, fingerprint string
	accountIDs, groupIDs                  []int64
	sampledAt, failedAt                   time.Time
	wallet                                *ManagedWallet
}

func noticeTime(raw any) time.Time {
	s, _ := raw.(string)
	t, _ := parseTime(s)
	return t.UTC()
}

func noticeObservedNumber(v any) (float64, bool) {
	n, err := strconv.ParseFloat(fmt.Sprint(v), 64)
	return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) && n >= 0 && n <= 10000
}

func noticeFresh(at, now time.Time) bool {
	return !at.IsZero() && !at.After(now) && now.Sub(at) <= noticeSampleAge
}

// These derive only from persisted OAuth quota data. An elapsed reset timer
// or a missing field is never evidence of a healthy replacement observation.
func noticeQuotaSample(a *Account, metric string, now time.Time) (string, time.Time) {
	var n float64
	var ok bool
	var sampled, reset time.Time
	window := "5h"
	if metric == noticeQuota7d {
		window = "7d"
	}
	switch a.Platform {
	case PlatformOpenAI:
		sampled = noticeTime(a.Extra["codex_usage_updated_at"])
		n, ok = noticeObservedNumber(a.Extra["codex_"+window+"_used_percent"])
		if progress := buildCodexUsageProgressFromExtra(a.Extra, window, now); progress != nil && progress.ResetsAt != nil {
			reset = *progress.ResetsAt
		}
	case PlatformAnthropic:
		sampled = noticeTime(a.Extra["passive_usage_sampled_at"])
		if metric == noticeQuota5h {
			n, ok = noticeObservedNumber(a.Extra["session_window_utilization"])
			if a.SessionWindowEnd != nil {
				reset = *a.SessionWindowEnd
			}
		} else {
			n, ok = noticeObservedNumber(a.Extra["passive_usage_7d_utilization"])
			if seconds := parseExtraFloat64(a.Extra["passive_usage_7d_reset"]); seconds > 0 && seconds < 253402300800 {
				reset = time.Unix(int64(seconds), 0)
			}
		}
		n *= 100
	case PlatformGrok:
		if metric != noticeQuota7d {
			break
		}
		billing, err := grokBillingSnapshotFromExtra(a.Extra)
		if err == nil && billing != nil && billing.UsagePercent != nil && billing.WeeklyStatusCode >= 200 && billing.WeeklyStatusCode < 300 {
			sampled = noticeTime(billing.WeeklyUpdatedAt)
			reset = noticeTime(billing.PeriodEnd)
			n, ok = noticeObservedNumber(*billing.UsagePercent)
		}
	}
	if !ok || !noticeFresh(sampled, now) || !reset.After(now) {
		return "", time.Time{}
	}
	return strconv.FormatFloat(n, 'f', 6, 64), sampled
}

type noticeFailureTimes struct{ balance, weekly time.Time }

// Inspect bounded, already sanitized upstream evidence inside PostgreSQL.
// Only account IDs and classified event times leave the ops table.
func (s *AccountOperationsService) noticeFailures(ctx context.Context, ids []int64, minTime, now time.Time) (map[int64]noticeFailureTimes, error) {
	out := make(map[int64]noticeFailureTimes)
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT a.id,
		max(created_at) FILTER (WHERE code=ANY($4::text[]) OR message LIKE ANY($6::text[])),
		max(created_at) FILTER (WHERE code=ANY($5::text[]) OR message LIKE ANY($7::text[]))
		FROM unnest($1::bigint[]) a(id) CROSS JOIN LATERAL (
			SELECT o.created_at, lower(signals.value) AS code, lower(left(o.upstream_error_message,512)) AS message
			FROM (
				SELECT created_at,provider_error_code,provider_error_type,upstream_error_message FROM ops_error_logs
				WHERE account_id=a.id AND created_at>=$2 AND created_at<=$3
				AND error_owner='provider' AND error_phase IN ('upstream','account_auth')
				AND NOT is_count_tokens AND status_code BETWEEN 400 AND 599
				AND upstream_status_code BETWEEN 400 AND 599
				ORDER BY created_at DESC LIMIT 1000
			) o CROSS JOIN LATERAL unnest(ARRAY[o.provider_error_code,o.provider_error_type]) signals(value)
		) signal GROUP BY a.id`,
		pq.Array(ids), minTime, now,
		pq.Array([]string{"insufficient_balance", "balance_not_enough", "insufficient_credit", "credit_balance_too_low", "account_balance_insufficient", "balance_exhausted"}),
		pq.Array([]string{"weekly_limit_exceeded", "weekly_quota_exceeded", "weekly_quota_exhausted", "weekly_usage_limit_reached"}),
		pq.Array([]string{"%insufficient balance%", "%insufficient credit balance%", "%balance has been exhausted%", "%balance depleted%", "%余额不足%", "%余额耗尽%"}),
		pq.Array([]string{"%weekly quota%exhaust%", "%weekly limit%exceed%", "%weekly usage limit%reached%", "%周额度%耗尽%", "%周限额%超出%"}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var balance, weekly *time.Time
		if err := rows.Scan(&id, &balance, &weekly); err != nil {
			return nil, err
		}
		var f noticeFailureTimes
		if balance != nil {
			f.balance = *balance
		}
		if weekly != nil {
			f.weekly = *weekly
		}
		out[id] = f
	}
	return out, rows.Err()
}

type noticeRuleIndex map[string]map[int64][]NoticeRule

func (i noticeRuleIndex) forObservation(obs noticeObservation) []NoticeRule {
	var out []NoticeRule
	for _, accountID := range obs.accountIDs {
		out = append(out, i["account"][accountID]...)
	}
	for _, groupID := range obs.groupIDs {
		out = append(out, i["group"][groupID]...)
	}
	return out
}

func noticeObservationScope(obs *noticeObservation, accounts []*Account) {
	groups := map[int64]bool{}
	for _, a := range accounts {
		obs.accountIDs = append(obs.accountIDs, a.ID)
		for _, group := range a.GroupIDs {
			if group > 0 && !groups[group] {
				groups[group] = true
				obs.groupIDs = append(obs.groupIDs, group)
			}
		}
	}
	slices.Sort(obs.accountIDs)
	slices.Sort(obs.groupIDs)
}

func (s *AccountOperationsService) noticeObservations(ctx context.Context, index noticeRuleIndex, metrics map[string]bool, cfg NoticeConfig, now time.Time) ([]noticeObservation, error) {
	if s.accounts == nil {
		return nil, ErrNoticeUnavailable
	}
	all, err := s.accounts.ListAllWithFilters(ctx, "", "", "", "", 0, "")
	if err != nil {
		return nil, err
	}
	var activeIDs []int64
	accounts := make([]*Account, 0, len(all))
	for i := range all {
		a := &all[i]
		accounts = append(accounts, a)
		rules := slices.Clone(index["account"][a.ID])
		for _, groupID := range a.GroupIDs {
			rules = append(rules, index["group"][groupID]...)
		}
		for _, r := range rules {
			if r.NotifyFailure && (r.Metric == noticeWallet && walletAccountSupported(a) ||
				r.Metric == noticeQuota7d && a.IsOAuth() && a.ParentAccountID == nil) {
				activeIDs = append(activeIDs, a.ID)
				break
			}
		}
	}
	since := now.Add(-noticeSampleAge)
	if cfg.EnabledAt.After(since) {
		since = *cfg.EnabledAt
	}
	failures, err := s.noticeFailures(ctx, activeIDs, since, now)
	if err != nil {
		return nil, err
	}
	var observations []noticeObservation
	if metrics[noticeWallet] {
		if s.noticeWalletRegistry == nil || s.noticeWalletSnapshots == nil {
			return nil, ErrNoticeUnavailable
		}
		registry, err := s.noticeWalletRegistry.Read(ctx)
		if err != nil {
			return nil, err
		}
		snapshots, err := s.noticeWalletSnapshots.List(ctx)
		if err != nil {
			return nil, err
		}
		observations = noticeWalletObservations(accounts, registry, snapshots, failures, now)
	}
	for _, a := range accounts {
		if !a.IsOAuth() || a.ParentAccountID != nil {
			continue
		}
		for _, metric := range []string{noticeQuota5h, noticeQuota7d} {
			if !metrics[metric] {
				continue
			}
			obs := noticeObservation{
				key: "account:" + strconv.FormatInt(a.ID, 10), metric: metric,
				fingerprint: a.Type + ":" + a.Platform,
			}
			noticeObservationScope(&obs, []*Account{a})
			if len(index.forObservation(obs)) == 0 {
				continue
			}
			obs.value, obs.sampledAt = noticeQuotaSample(a, metric, now)
			if metric == noticeQuota7d {
				obs.failedAt = failures[a.ID].weekly
			}
			observations = append(observations, obs)
		}
	}
	return observations, nil
}

func noticeWalletObservations(accounts []*Account, registry WalletRegistry, latest []AccountWalletSnapshot,
	failures map[int64]noticeFailureTimes, now time.Time) []noticeObservation {
	input := walletOverviewInput{Now: now, Registry: registry}
	snapshots := make(map[int64]AccountWalletSnapshot, len(latest))
	for _, snap := range latest {
		snapshots[snap.AccountID] = snap
	}
	byWallet, independent := walletOverviewMembership(accounts, registry)
	result := make([]noticeObservation, 0, len(byWallet)+len(independent))
	for id, members := range byWallet {
		if !noticeWalletID.MatchString(id) {
			continue
		}
		wallet := registry.Profiles[id]
		slices.SortFunc(members, func(a, b *Account) int { return compareNoticeID(a.ID, b.ID) })
		balance := walletOverviewBalance(members, &wallet, input, snapshots)
		obs := noticeWalletObservation("wallet:"+id, balance, members, failures, now)
		obs.wallet = &wallet
		if wallet.SourceID != "" && obs.fingerprint != "" {
			obs.fingerprint += ":" + wallet.SourceID
		}
		result = append(result, obs)
	}
	for _, a := range independent {
		// A dangling/revoked shared binding must not fall back to an old
		// per-account balance. The wallet owner can repair it in the original UI.
		if registry.Members[a.ID].WalletID != "" {
			continue
		}
		snapshot, ok := snapshots[a.ID]
		if !ok {
			continue
		}
		balance := snapshotWalletOverviewBalance(a, snapshot, now)
		obs := noticeWalletObservation("account:"+strconv.FormatInt(a.ID, 10), balance, []*Account{a}, failures, now)
		result = append(result, obs)
	}
	return result
}

func compareNoticeID(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func noticeWalletObservation(key string, balance *WalletOverviewBalance, members []*Account,
	failures map[int64]noticeFailureTimes, now time.Time) noticeObservation {
	obs := noticeObservation{key: key, metric: noticeWallet}
	noticeObservationScope(&obs, members)
	if balance == nil || balance.Status == "rebind_required" || !noticeBalanceUnit.MatchString(balance.Unit) {
		return obs
	}
	obs.unit = balance.Unit
	obs.fingerprint = balance.sampleIdentity + ":" + strconv.FormatInt(balance.balanceAccountID, 10)
	for _, id := range obs.accountIDs {
		if t := failures[id].balance; t.After(obs.failedAt) {
			obs.failedAt = t
		}
	}
	ready := balance.Status == "ready" || (balance.Source == "portal" && (balance.Status == "ok" || balance.Status == "low"))
	if !ready || balance.Stale || balance.CheckedAt == nil || !noticeFresh(*balance.CheckedAt, now) {
		return obs
	}
	value := balance.Remaining
	negative := len(value) > 1 && value[0] == '-' && noticeDecimal.MatchString(value[1:])
	if !noticeDecimal.MatchString(value) && !negative {
		return obs
	}
	obs.value, obs.sampledAt = value, *balance.CheckedAt
	return obs
}

func (obs noticeObservation) breached(rule NoticeRule) bool {
	value, ok := new(big.Rat).SetString(obs.value)
	threshold, valid := new(big.Rat).SetString(rule.Threshold)
	if !ok || !valid {
		return false
	}
	if obs.metric == noticeWallet {
		return value.Cmp(threshold) <= 0
	}
	return value.Cmp(threshold) >= 0
}
