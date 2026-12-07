package service

import (
	"context"
	"math"
	"math/big"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

var ErrWalletRowNotFound = infraerrors.NotFound("wallet_overview_row", "Upstream row not found")

// This overview is read-only. It aggregates wallet membership, the latest
// displayed balance and usage_logs into one row per upstream site so an
// operator can see which upstream runs out first. It never queries upstreams,
// never edits accounts and never touches billing.

const (
	walletOverviewWindow       = 72 * time.Hour
	walletOverviewStaleAfter   = 15 * time.Minute
	walletOverviewMeasuredMinH = 6.0
	walletOverviewMeasuredMinP = 8
	walletOverviewUsageUnit    = "USD"
)

type WalletHourlyCost struct {
	AccountID int64
	Bucket    time.Time
	Cost      float64
}

// WalletBalanceSample is one successful upstream balance read. Remaining stays a
// string so stored values are not silently rounded.
type WalletBalanceSample struct {
	AccountID        int64
	CheckedAt        time.Time
	Identity         string
	Remaining        string
	Unit             string
	BalanceAccountID int64
}

type AccountWalletSamplesRepository interface {
	Record(context.Context, WalletBalanceSample) error
	Since(context.Context, []int64, time.Time) ([]WalletBalanceSample, error)
	Prune(context.Context, time.Time) (int64, error)
}

type WalletOverviewBalance struct {
	Remaining string     `json:"remaining,omitempty"`
	Unit      string     `json:"unit,omitempty"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	Status    string     `json:"status"`
	Stale     bool       `json:"stale"`
	Error     string     `json:"error,omitempty"`
	Source    string     `json:"source"` // automatic | portal | none

	// Samples must come from the source that produced the displayed balance.
	sampleAccountID  int64
	sampleIdentity   string
	balanceAccountID int64
}

type WalletOverviewMember struct {
	AccountID      int64   `json:"account_id"`
	Name           string  `json:"name"`
	Status         string  `json:"status"`
	Platform       string  `json:"platform"`
	Type           string  `json:"type"`
	BaseHost       string  `json:"base_host,omitempty"`
	Representative bool    `json:"representative"`
	GroupIDs       []int64 `json:"group_ids,omitempty"`
	Schedulable    bool    `json:"schedulable"`
}

type WalletOverviewRow struct {
	QueryURL       string                 `json:"query_url,omitempty"`
	Key            string                 `json:"key"`
	Name           string                 `json:"name"`
	SuggestedName  string                 `json:"suggested_name,omitempty"`
	NameStale      bool                   `json:"name_stale,omitempty"`
	Kind           string                 `json:"kind"` // wallet | candidate | account
	WalletID       string                 `json:"wallet_id,omitempty"`
	Provider       string                 `json:"provider,omitempty"`
	IPOnly         bool                   `json:"ip_only"`
	GroupIDs       []int64                `json:"group_ids,omitempty"`
	Members        []WalletOverviewMember `json:"members"`
	Balance        *WalletOverviewBalance `json:"balance"`
	Cost1h         float64                `json:"cost_1h"`
	Cost6h         float64                `json:"cost_6h"`
	Cost24h        float64                `json:"cost_24h"`
	Cost72h        float64                `json:"cost_72h"`
	Requests24h    int64                  `json:"requests_24h"`
	RatePerHour    *float64               `json:"rate_per_hour,omitempty"`
	RateUnit       string                 `json:"rate_unit,omitempty"`
	RateSource     string                 `json:"rate_source"` // measured | estimated | low_sample | none
	RateWindow     string                 `json:"rate_window,omitempty"`
	SampleHours    float64                `json:"sample_hours,omitempty"`
	HoursRemaining *float64               `json:"hours_remaining,omitempty"`
	AlertThreshold string                 `json:"alert_threshold,omitempty"`
	AlertUnit      string                 `json:"alert_unit,omitempty"`
	BelowThreshold bool                   `json:"below_threshold"`
	NeedsAttention bool                   `json:"needs_attention"`
	Reasons        []string               `json:"reasons,omitempty"`
}

type WalletOverviewSummary struct {
	Total     int `json:"total"`
	Wallet    int `json:"wallet"`
	Candidate int `json:"candidate"`
	Urgent    int `json:"urgent"`
	Attention int `json:"attention"`
	Unknown   int `json:"unknown"`
}

type WalletOverview struct {
	RateHours    int                   `json:"rate_hours"`
	GeneratedAt  time.Time             `json:"generated_at"`
	RefreshEvery int                   `json:"refresh_every_seconds"`
	WindowHours  int                   `json:"window_hours"`
	Summary      WalletOverviewSummary `json:"summary"`
	Rows         []WalletOverviewRow   `json:"rows"`
}

type walletOverviewInput struct {
	RateHours int
	Now       time.Time
	Accounts  []*Account
	Registry  WalletRegistry
	Snapshots []AccountWalletSnapshot
	Samples   map[int64][]WalletBalanceSample
	Hourly    map[int64][]WalletHourlyCost
	Requests  map[int64]int64
}

func BuildWalletOverview(in walletOverviewInput) WalletOverview {
	now := in.Now.UTC()
	in.Registry.Initialize()
	snapshots := make(map[int64]AccountWalletSnapshot, len(in.Snapshots))
	for _, s := range in.Snapshots {
		snapshots[s.AccountID] = s
	}
	hourly := mergeWalletHourly(in.Hourly, walletHourlyStart(now, in.RateHours))

	byWallet := make(map[string][]*Account)
	var unassigned []*Account
	for _, a := range in.Accounts {
		if a == nil || !walletAccountSupported(a) {
			continue
		}
		if member, ok := in.Registry.Members[a.ID]; ok && member.WalletID != "" {
			if _, exists := in.Registry.Profiles[member.WalletID]; exists {
				byWallet[member.WalletID] = append(byWallet[member.WalletID], a)
				continue
			}
		}
		unassigned = append(unassigned, a)
	}
	alias, aliasLabels := walletSiteAliases(byWallet)

	var rows []WalletOverviewRow
	for walletID, profile := range in.Registry.Profiles {
		members := byWallet[walletID]
		if len(members) == 0 {
			continue
		}
		rows = append(rows, walletOverviewRow(now, "wallet", walletID, profile.Name, members, &profile, in, snapshots, hourly))
	}
	rows = append(rows, walletOverviewSites(now, unassigned, alias, aliasLabels, in, snapshots, hourly)...)
	sortOverviewRows(rows)

	summary := WalletOverviewSummary{Total: len(rows)}
	for _, row := range rows {
		switch row.Kind {
		case "wallet":
			summary.Wallet++
		case "candidate":
			summary.Candidate++
		}
		if row.Balance == nil || row.Balance.Remaining == "" || row.Balance.Status == "error" {
			summary.Unknown++
		}
		if row.HoursRemaining != nil && *row.HoursRemaining < 24 {
			summary.Urgent++
		}
		if row.NeedsAttention {
			summary.Attention++
		}
	}
	return WalletOverview{
		GeneratedAt:  now,
		RateHours:    in.RateHours,
		RefreshEvery: int(AccountWalletRefreshInterval.Seconds()),
		WindowHours:  int(walletOverviewWindow.Hours()),
		Summary:      summary,
		Rows:         rows,
	}
}

func walletOverviewRow(now time.Time, kind, key, name string, members []*Account, profile *ManagedWallet,
	in walletOverviewInput, snapshots map[int64]AccountWalletSnapshot, hourly map[int64][]float64) WalletOverviewRow {
	sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })
	row := WalletOverviewRow{
		Key:        key,
		Kind:       kind,
		Name:       name,
		Members:    walletOverviewMembers(members, profile),
		IPOnly:     walletGroupIPOnly(members),
		Balance:    walletOverviewBalance(members, profile, in, snapshots),
		RateSource: "none",
	}
	row.GroupIDs = walletOverviewGroupIDs(row.Members)
	row.QueryURL = walletOverviewQueryURL(members, profile, in.Registry)
	if profile != nil {
		row.WalletID = profile.ID
		row.Provider = profile.Provider
		row.AlertThreshold = profile.Alert.Threshold
		row.AlertUnit = profile.Alert.Unit
	}
	row.SuggestedName = suggestWalletName(members)
	row.NameStale = profile != nil && walletNameLooksLegacy(name) && row.SuggestedName != "" && row.SuggestedName != name
	if alias, ok := in.Registry.DisplayNames[key]; ok && strings.TrimSpace(alias.Name) != "" {
		// An operator-chosen label wins over the derived site name; it is not
		// stale, so the tidy-up hint disappears for that row.
		row.Name = strings.TrimSpace(alias.Name)
		row.NameStale = false
	}
	row.Cost1h, row.Cost6h, row.Cost24h, row.Cost72h = walletCosts(members, hourly)
	for _, a := range members {
		row.Requests24h += in.Requests[a.ID]
	}
	row.RatePerHour, row.RateUnit, row.RateSource, row.RateWindow, row.SampleHours = walletRate(members, row.Balance, in, hourly)
	walletDerive(&row)
	return row
}

// walletSiteAliases records hosts that are known to be the same upstream
// because an operator already put accounts from them into one wallet. Unbound
// accounts on any of those hosts stay together instead of being split into
// separate site rows.
func walletSiteAliases(byWallet map[string][]*Account) (map[string]string, map[string]string) {
	parent := map[string]string{}
	var find func(string) string
	find = func(host string) string {
		if parent[host] == "" {
			parent[host] = host
			return host
		}
		if parent[host] == host {
			return host
		}
		root := find(parent[host])
		parent[host] = root
		return root
	}
	for _, members := range byWallet {
		root := ""
		for _, a := range members {
			host, _, _ := walletSiteOf(a)
			if host == "" {
				continue
			}
			if root == "" {
				root = find(host)
				continue
			}
			other := find(host)
			if other != root {
				parent[other] = root
			}
		}
	}
	// A domain reads better than an address; prefer it even when the union root
	// happens to be the IP.
	labels := map[string]string{}
	for host := range parent {
		root := find(host)
		label, ip := walletHostLabel(host)
		if ip || label == "" {
			continue
		}
		if labels[root] == "" {
			labels[root] = label
		}
	}
	return parent, labels
}

func walletAliasRoot(alias map[string]string, host string) string {
	for i := 0; i < 32 && alias[host] != "" && alias[host] != host; i++ {
		host = alias[host]
	}
	return host
}

func walletOverviewSites(now time.Time, accounts []*Account, alias, aliasLabels map[string]string, in walletOverviewInput,
	snapshots map[int64]AccountWalletSnapshot, hourly map[int64][]float64) []WalletOverviewRow {
	type group struct {
		key     string
		label   string
		ip      bool
		members []*Account
	}
	groups := map[string]*group{}
	var order []string
	for _, a := range accounts {
		host, label, ip := walletSiteOf(a)
		key := "account:" + strconv.FormatInt(a.ID, 10)
		if host != "" {
			root := walletAliasRoot(alias, host)
			// Accounts on the same upstream commonly live on api., sub2. or a
			// bare host. The readable label (not the exact subdomain) decides
			// which ones are offered as one candidate.
			if aliasLabels[root] != "" {
				label, ip = aliasLabels[root], false
			} else if root != host {
				label, ip = walletHostLabel(root)
			}
			if label == "" || ip {
				label, key = root, "site:"+root
			} else {
				key = "site:" + label
			}
		}
		g, ok := groups[key]
		if !ok {
			g = &group{key: key, label: label, ip: ip}
			groups[key] = g
			order = append(order, key)
		}
		g.members = append(g.members, a)
	}
	var rows []WalletOverviewRow
	for _, key := range order {
		g := groups[key]
		kind := "account"
		if len(g.members) > 1 {
			kind = "candidate"
		}
		name := g.label
		if name == "" {
			name = g.members[0].Name
		}
		row := walletOverviewRow(now, kind, key, name, g.members, nil, in, snapshots, hourly)
		row.SuggestedName = name
		if kind == "candidate" {
			row.Reasons = append(row.Reasons, "same_site_not_merged")
		}
		if row.Balance == nil {
			row.Reasons = append(row.Reasons, "no_balance_source")
			row.NeedsAttention = true
		}
		rows = append(rows, row)
	}
	return rows
}

func walletOverviewMembers(members []*Account, profile *ManagedWallet) []WalletOverviewMember {
	list := make([]WalletOverviewMember, 0, len(members))
	for _, a := range members {
		host, _, _ := walletSiteOf(a)
		list = append(list, WalletOverviewMember{
			AccountID: a.ID, Name: a.Name, Status: a.Status, Platform: a.Platform, Type: a.Type,
			BaseHost: host, Representative: profile != nil && profile.RepresentativeID == a.ID,
			GroupIDs: append([]int64(nil), a.GroupIDs...), Schedulable: a.IsSchedulable(),
		})
	}
	return list
}

// walletOverviewGroupIDs is the union of every member's groups, sorted so the
// frontend can pick the earliest group order deterministically.
func walletOverviewGroupIDs(members []WalletOverviewMember) []int64 {
	seen := map[int64]bool{}
	ids := []int64{}
	for _, m := range members {
		for _, id := range m.GroupIDs {
			if id > 0 && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func walletOverviewBalance(members []*Account, profile *ManagedWallet, in walletOverviewInput,
	snapshots map[int64]AccountWalletSnapshot) *WalletOverviewBalance {
	if profile != nil && profile.Provider == "new" && profile.SourceID != "" {
		if source, ok := in.Registry.Sources[profile.SourceID]; ok {
			if source.LastBalance != nil && source.LastBalance.Remaining != "" {
				checked := source.LastBalance.CheckedAt
				balance := &WalletOverviewBalance{
					Remaining: source.LastBalance.Remaining, Unit: source.LastBalance.Unit,
					CheckedAt: &checked, Status: source.Status,
					Stale: checked.Before(in.Now.Add(-walletOverviewStaleAfter)), Error: source.Error,
					Source: "portal", balanceAccountID: source.LastBalance.AccountID,
				}
				// Members are sorted by Main account ID. Match the verified
				// channel selected by SyncPortal, including imported wallets.
				for _, account := range members {
					member := in.Registry.Members[account.ID]
					if member.WalletID == profile.ID && member.Identity == AccountWalletIdentity(account) {
						balance.sampleAccountID = account.ID
						balance.sampleIdentity = portalWalletSampleIdentity(source, member.Identity)
						break
					}
				}
				return balance
			}
		}
	}
	// The representative owns the shared snapshot; fall back to the freshest
	// valid member snapshot so a freshly created wallet is not blank.
	ordered := members
	if profile != nil && profile.RepresentativeID != 0 {
		ordered = make([]*Account, 0, len(members))
		for _, a := range members {
			if a.ID == profile.RepresentativeID {
				ordered = append(ordered, a)
			}
		}
		for _, a := range members {
			if a.ID != profile.RepresentativeID {
				ordered = append(ordered, a)
			}
		}
	}
	var best *WalletOverviewBalance
	for _, a := range ordered {
		snap, ok := snapshots[a.ID]
		if !ok {
			continue
		}
		balance := snapshotWalletOverviewBalance(a, snap, in.Now)
		if balance == nil {
			continue
		}
		if balance.Remaining == "" {
			if best == nil {
				best = balance
			}
			continue
		}
		if best == nil || best.Remaining == "" || (balance.CheckedAt != nil && best.CheckedAt != nil && balance.CheckedAt.After(*best.CheckedAt)) {
			best = balance
		}
	}
	return best
}

func snapshotWalletOverviewBalance(a *Account, snap AccountWalletSnapshot, now time.Time) *WalletOverviewBalance {
	if snap.Identity != AccountWalletIdentity(a) {
		return &WalletOverviewBalance{Status: "rebind_required", Source: "automatic"}
	}
	value := snap.Value
	status := value.Status
	if status == "" {
		status = "pending"
	}
	balance := &WalletOverviewBalance{Status: status, Source: "automatic", Error: value.Error,
		sampleAccountID: a.ID, sampleIdentity: snap.Identity}
	if value.Remaining != "" && value.CheckedAt != nil {
		balance.Remaining, balance.Unit, balance.CheckedAt = value.Remaining, value.Unit, value.CheckedAt
		balance.Stale = value.Stale || now.Sub(*value.CheckedAt) > walletOverviewStaleAfter
	}
	return balance
}

func walletCosts(members []*Account, hourly map[int64][]float64) (h1, h6, h24, h72 float64) {
	for _, a := range members {
		series := hourly[a.ID]
		for i := len(series) - 1; i >= 0 && len(series)-i <= 72; i-- {
			v := series[i]
			h72 += v
			if len(series)-i <= 24 {
				h24 += v
			}
			if len(series)-i <= 6 {
				h6 += v
			}
			if len(series)-i <= 1 {
				h1 += v
			}
		}
	}
	return
}

func walletRate(members []*Account, balance *WalletOverviewBalance, in walletOverviewInput,
	hourly map[int64][]float64) (rate *float64, unit, source, window string, sampleHours float64) {
	// Only use balance history from the account and upstream wallet whose
	// snapshot is shown. A different member or source may use another unit.
	if balance != nil && balance.sampleAccountID > 0 {
		if measured, ok := estimateMeasuredRate(in.Samples[balance.sampleAccountID], balance.sampleIdentity,
			balance.Unit, balance.balanceAccountID, in.Now, in.RateHours); ok {
			return &measured.perHour, strings.TrimSpace(balance.Unit), "measured", measured.window, measured.hours
		}
	}

	// A shared wallet includes consumption from every member.
	series := make([]float64, int(walletOverviewWindow.Hours()))
	for _, a := range members {
		values := hourly[a.ID]
		for i := 0; i < len(values) && i < len(series); i++ {
			series[len(series)-1-i] += values[len(values)-1-i]
		}
	}
	var estimate usageRateEstimate
	if in.RateHours > 0 {
		estimate = estimateWindowRate(series, in.RateHours)
	} else {
		estimate = estimateUsageRate(series)
	}
	if estimate.source == "none" {
		return nil, "", "none", "", 0
	}
	return &estimate.perHour, walletOverviewUsageUnit, estimate.source, estimate.window, estimate.hours
}

func walletDerive(row *WalletOverviewRow) {
	remaining, hasRemaining := walletRemaining(row.Balance)
	if hasRemaining && row.RatePerHour != nil && row.RateUnit != "" && row.RateUnit == strings.TrimSpace(row.Balance.Unit) {
		rate := *row.RatePerHour
		if rate > 0 {
			hours := remaining / rate
			if !math.IsNaN(hours) && !math.IsInf(hours, 0) {
				row.HoursRemaining = &hours
			}
		} else {
			row.Reasons = append(row.Reasons, "no_consumption")
		}
	}
	switch {
	case row.Balance == nil:
		row.Reasons = append(row.Reasons, "balance_unknown")
	case row.Balance.Status == "error" || row.Balance.Status == "pending" || row.Balance.Status == "rebind_required":
		row.Reasons = append(row.Reasons, "balance_unknown")
	case row.Balance.Stale:
		row.Reasons = append(row.Reasons, "balance_stale")
	}
	if row.HoursRemaining != nil && *row.HoursRemaining < 24 {
		row.Reasons = append(row.Reasons, "recharge_within_24h")
	}
	if row.IPOnly && len(row.Members) > 1 {
		row.Reasons = append(row.Reasons, "ip_linked_unverified")
	}
	if row.NameStale {
		row.Reasons = append(row.Reasons, "wallet_name_legacy")
	}
	if row.Balance != nil && row.Balance.Remaining != "" && row.AlertThreshold != "" && row.AlertUnit != "" && row.Balance.Unit == row.AlertUnit {
		if amount, ok := new(big.Rat).SetString(row.Balance.Remaining); ok {
			if threshold, ok := new(big.Rat).SetString(row.AlertThreshold); ok && threshold.Sign() >= 0 && amount.Cmp(threshold) <= 0 {
				row.BelowThreshold = true
				row.Reasons = append(row.Reasons, "below_alert_threshold")
			}
		}
	}
	row.NeedsAttention = walletContainsAny(row.Reasons,
		"balance_unknown", "balance_stale", "recharge_within_24h", "below_alert_threshold", "no_balance_source")
}

func walletContainsAny(list []string, wanted ...string) bool {
	set := make(map[string]bool, len(wanted))
	for _, v := range wanted {
		set[v] = true
	}
	for _, v := range list {
		if set[v] {
			return true
		}
	}
	return false
}

func walletRemaining(b *WalletOverviewBalance) (float64, bool) {
	if b == nil || b.Remaining == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(b.Remaining, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func sortOverviewRows(rows []WalletOverviewRow) {
	rank := func(row WalletOverviewRow) int {
		switch {
		case row.HoursRemaining != nil && *row.HoursRemaining < 24:
			return 0
		case row.BelowThreshold:
			return 1
		case row.NeedsAttention:
			return 2
		case row.HoursRemaining != nil:
			return 3
		default:
			return 4
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		ri, rj := rank(rows[i]), rank(rows[j])
		if ri != rj {
			return ri < rj
		}
		hi, hj := math.Inf(1), math.Inf(1)
		if rows[i].HoursRemaining != nil {
			hi = *rows[i].HoursRemaining
		}
		if rows[j].HoursRemaining != nil {
			hj = *rows[j].HoursRemaining
		}
		if hi != hj {
			return hi < hj
		}
		return rows[i].Name < rows[j].Name
	})
}

// The automatic estimator uses the same calendar-hour buckets as before.
// An explicit window aligns its buckets to now, so the last N buckets cover
// the entire N hours even when now is between hour boundaries.
func walletHourlyStart(now time.Time, rateHours int) time.Time {
	if rateHours > 0 {
		return now.Add(-walletOverviewWindow)
	}
	return now.UTC().Truncate(time.Hour).Add(-walletOverviewWindow + time.Hour)
}

// mergeWalletHourly zero-fills slots from the origin shared with the SQL query.
func mergeWalletHourly(rows map[int64][]WalletHourlyCost, start time.Time) map[int64][]float64 {
	result := make(map[int64][]float64, len(rows))
	for accountID, list := range rows {
		series := make([]float64, int(walletOverviewWindow.Hours()))
		for _, row := range list {
			if row.Bucket.Before(start) {
				continue
			}
			index := int(row.Bucket.Sub(start) / time.Hour)
			if index < len(series) {
				series[index] += row.Cost
			}
		}
		result[accountID] = series
	}
	return result
}

type usageRateEstimate struct {
	perHour float64
	source  string
	window  string
	hours   float64
}

// estimateUsageRate damps one-off spikes with a 3x-median cap on hourly buckets
// before averaging, and falls back to a wider window when the recent sample is
// too thin to trust.
func estimateUsageRate(series []float64) usageRateEstimate {
	if len(series) == 0 {
		return usageRateEstimate{source: "none"}
	}
	last24 := series
	if len(last24) > 24 {
		last24 = last24[len(last24)-24:]
	}
	nonZero := make([]float64, 0, len(last24))
	sum := 0.0
	for _, v := range last24 {
		if v > 0 {
			nonZero = append(nonZero, v)
		}
		sum += v
	}
	if len(nonZero) >= 8 {
		median := medianOf(nonZero)
		cap := median * 3
		capped := 0.0
		for _, v := range last24 {
			if v > cap {
				v = cap
			}
			capped += v
		}
		return usageRateEstimate{perHour: capped / 24, source: "estimated", window: "24h", hours: 24}
	}
	if len(nonZero) >= 2 {
		return usageRateEstimate{perHour: sum / 24, source: "low_sample", window: "24h", hours: 24}
	}
	total72 := 0.0
	for _, v := range series {
		total72 += v
	}
	if total72 > 0 {
		return usageRateEstimate{perHour: total72 / walletOverviewWindow.Hours(), source: "low_sample", window: "72h", hours: walletOverviewWindow.Hours()}
	}
	return usageRateEstimate{source: "none"}
}

type measuredRate struct {
	perHour float64
	window  string
	hours   float64
}

// estimateMeasuredRate sums only decreases between consecutive readings in the
// current wallet's unit. Unit or identity changes break the chain, as do gaps.
// Recharges reset the reference amount without counting as consumption.
func estimateMeasuredRate(samples []WalletBalanceSample, identity, unit string, balanceAccountID int64, now time.Time, rateHours int) (measuredRate, bool) {
	unit = strings.TrimSpace(unit)
	if unit == "" {
		return measuredRate{}, false
	}
	window := rateHours
	if window == 0 {
		window = 24
	}
	type point struct {
		at     time.Time
		amount float64
		valid  bool
	}
	start := now.Add(-time.Duration(window) * time.Hour)
	points := make([]point, 0, len(samples))
	matched := 0
	for _, s := range samples {
		if s.CheckedAt.Before(start) || s.CheckedAt.After(now) {
			continue
		}
		p := point{at: s.CheckedAt}
		if s.Identity == identity && s.BalanceAccountID == balanceAccountID && strings.TrimSpace(s.Unit) == unit {
			amount, err := strconv.ParseFloat(s.Remaining, 64)
			if err == nil && !math.IsNaN(amount) && !math.IsInf(amount, 0) {
				p.amount, p.valid = amount, true
				matched++
			}
		}
		points = append(points, p)
	}
	if matched < walletOverviewMeasuredMinP {
		return measuredRate{}, false
	}
	sort.Slice(points, func(i, j int) bool { return points[i].at.Before(points[j].at) })
	burn := 0.0
	elapsed := time.Duration(0)
	for i := 1; i < len(points); i++ {
		prev, curr := points[i-1], points[i]
		gap := curr.at.Sub(prev.at)
		if !prev.valid || !curr.valid || gap <= 0 || gap > 20*time.Minute {
			continue
		}
		if curr.amount < prev.amount {
			burn += prev.amount - curr.amount
		}
		elapsed += gap
	}
	hours := elapsed.Hours()
	if hours < walletOverviewMeasuredMinH || math.IsInf(burn, 0) {
		return measuredRate{}, false
	}
	return measuredRate{perHour: burn / hours, window: strconv.Itoa(window) + "h", hours: hours}, true
}

func medianOf(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 0 {
		return (sorted[mid-1] + sorted[mid]) / 2
	}
	return sorted[mid]
}

var walletGenericHostLabels = map[string]bool{
	"api": true, "sub": true, "sub2": true, "www": true, "direct": true, "vip": true,
	"pool": true, "tob": true, "partner": true, "console": true, "st": true, "m": true,
	"go": true, "api2": true, "api0us": true, "api0fficial": true, "web": true,
}

// walletSiteOf returns the host that identifies the upstream, plus a readable
// label. IP addresses are returned as-is and never merged by domain heuristics.
func walletSiteOf(a *Account) (host, label string, ip bool) {
	raw := accountWalletCallURL(a)
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", "", false
	}
	host = strings.ToLower(u.Hostname())
	if net.ParseIP(host) != nil {
		return host, host, true
	}
	label, _ = walletHostLabel(host)
	return host, label, false
}

// walletHostLabel reduces a host to the label an operator recognizes, and says
// whether the host is a bare address.
func walletHostLabel(host string) (string, bool) {
	if host == "" {
		return "", false
	}
	if net.ParseIP(host) != nil {
		return host, true
	}
	parts := strings.Split(host, ".")
	for _, part := range parts {
		if part == "" || walletGenericHostLabels[part] {
			continue
		}
		if _, err := strconv.Atoi(part); err == nil {
			continue
		}
		return part, false
	}
	return parts[0], false
}

func walletGroupIPOnly(members []*Account) bool {
	if len(members) == 0 {
		return false
	}
	for _, a := range members {
		if _, _, ip := walletSiteOf(a); !ip {
			return false
		}
	}
	return true
}

// suggestWalletName uses the shared prefix of member names, after stripping the
// legacy "上游 … - price - capacity - site" formatting. It is a suggestion only;
// the wallet name stays operator-owned.
func suggestWalletName(members []*Account) string {
	tokens := make([]string, 0, len(members))
	suffixes := make([]string, 0, len(members))
	for _, a := range members {
		name := strings.TrimSpace(a.Name)
		if name == "" {
			continue
		}
		suffix := name
		if index := strings.LastIndex(name, " - "); index >= 0 {
			suffix = strings.TrimSpace(name[index+3:])
		}
		if suffix == "" {
			continue
		}
		tokens = append(tokens, suffix)
		suffixes = append(suffixes, suffix)
	}
	if len(tokens) == 0 {
		return ""
	}
	// The legacy format ends with the site name; when every member agrees, that
	// suffix is the intended name even though the prefix differs.
	if len(suffixes) == len(members) && allEqual(suffixes) {
		return trimName(suffixes[0])
	}
	prefix := commonPrefix(tokens)
	if utf8.RuneCountInString(prefix) >= 2 && !walletGenericNames[trimName(prefix)] {
		return trimName(prefix)
	}
	counts := map[string]int{}
	for _, token := range tokens {
		counts[trimName(token)]++
	}
	best, bestCount := "", 0
	for token, count := range counts {
		if token == "" {
			continue
		}
		if count > bestCount || (count == bestCount && utf8.RuneCountInString(token) < utf8.RuneCountInString(best)) {
			best, bestCount = token, count
		}
	}
	// A name shared by a single member is not a consensus.
	if bestCount >= 2 && bestCount*2 >= len(tokens) {
		return best
	}
	return ""
}

var walletGenericNames = map[string]bool{
	"上游": true, "充值": true, "账号": true, "渠道": true, "供应商": true,
}

func allEqual(values []string) bool {
	for _, v := range values[1:] {
		if v != values[0] {
			return false
		}
	}
	return true
}

func commonPrefix(values []string) string {
	if len(values) == 0 {
		return ""
	}
	prefix := values[0]
	for _, v := range values[1:] {
		limit := len(prefix)
		if len(v) < limit {
			limit = len(v)
		}
		i := 0
		for i < limit && prefix[i] == v[i] {
			i++
		}
		prefix = prefix[:i]
	}
	return prefix
}

func trimName(v string) string {
	v = strings.TrimSpace(v)
	v = strings.Trim(v, "-—–_·|/\\")
	v = strings.TrimSpace(v)
	if utf8.RuneCountInString(v) > 24 {
		runes := []rune(v)
		v = string(runes[:24])
	}
	return v
}

func walletNameLooksLegacy(name string) bool {
	return strings.Contains(name, " - ") || strings.HasPrefix(strings.TrimSpace(name), "上游 ")
}

// WalletOverviewService loads inputs and delegates the calculation to the pure
// builder above.
type WalletOverviewService struct {
	accounts  AccountRepository
	registry  WalletRegistryRepository
	snapshots AccountWalletSnapshotRepository
	usage     UsageLogRepository
	samples   AccountWalletSamplesRepository
}

func NewWalletOverviewService(accounts AccountRepository, registry WalletRegistryRepository,
	snapshots AccountWalletSnapshotRepository, usage UsageLogRepository,
	samples AccountWalletSamplesRepository) *WalletOverviewService {
	return &WalletOverviewService{accounts: accounts, registry: registry, snapshots: snapshots, usage: usage, samples: samples}
}

func (s *WalletOverviewService) Get(ctx context.Context, now time.Time, selectedHours ...int) (WalletOverview, error) {
	rateHours := 0
	if len(selectedHours) > 0 {
		rateHours = selectedHours[0]
	}
	if !ValidWalletRateHours(rateHours) {
		return WalletOverview{}, infraerrors.BadRequest("invalid_rate_hours", "Unsupported rate window")
	}
	all, err := s.accounts.ListAllWithFilters(ctx, "", "", "", "", 0, "")
	if err != nil {
		return WalletOverview{}, err
	}
	accounts := make([]*Account, 0, len(all))
	ids := make([]int64, 0, len(all))
	for i := range all {
		accounts = append(accounts, &all[i])
		ids = append(ids, all[i].ID)
	}
	registry, err := s.registry.Read(ctx)
	if err != nil {
		registry = WalletRegistry{}
	}
	registry.Initialize()
	snapshots, err := s.snapshots.List(ctx)
	if err != nil {
		return WalletOverview{}, err
	}
	in := walletOverviewInput{RateHours: rateHours, Now: now, Accounts: accounts, Registry: registry, Snapshots: snapshots,
		Samples: map[int64][]WalletBalanceSample{}, Hourly: map[int64][]WalletHourlyCost{}, Requests: map[int64]int64{}}
	if len(ids) > 0 && s.samples != nil {
		samples, err := s.samples.Since(ctx, ids, now.Add(-walletOverviewWindow))
		if err == nil {
			for _, sample := range samples {
				in.Samples[sample.AccountID] = append(in.Samples[sample.AccountID], sample)
			}
		}
	}
	if len(ids) > 0 {
		if reader, ok := s.usage.(interface {
			GetAccountHourlyCosts(context.Context, []int64, time.Time, time.Time) ([]WalletHourlyCost, error)
			GetAccountWindowStatsBatch(context.Context, []int64, time.Time) (map[int64]*usagestats.AccountStats, error)
		}); ok {
			hourly, err := reader.GetAccountHourlyCosts(ctx, ids, walletHourlyStart(now, rateHours), now)
			if err == nil {
				for _, row := range hourly {
					in.Hourly[row.AccountID] = append(in.Hourly[row.AccountID], row)
				}
			}
			stats, err := reader.GetAccountWindowStatsBatch(ctx, ids, now.Add(-24*time.Hour))
			if err == nil {
				for id, stat := range stats {
					if stat != nil {
						in.Requests[id] = stat.Requests
					}
				}
			}
		}
	}
	return BuildWalletOverview(in), nil
}

// Rename changes only the display label the overview shows. A merged wallet
// updates its profile name so the accounts page agrees; an unmerged site or
// single account keeps a display-name override in the registry. Account names,
// membership, balances and alert rules are untouched, and the wallet revision
// is left as-is so queued alert mails stay eligible.
func (s *WalletOverviewService) Rename(ctx context.Context, key, name string, adminID int64) error {
	key = strings.TrimSpace(key)
	name = strings.TrimSpace(name)
	if key == "" || name == "" || utf8.RuneCountInString(name) > 160 {
		return ErrWalletSetup
	}
	overview, err := s.Get(ctx, time.Now().UTC())
	if err != nil {
		return err
	}
	var target *WalletOverviewRow
	for i := range overview.Rows {
		if overview.Rows[i].Key == key {
			target = &overview.Rows[i]
			break
		}
	}
	if target == nil {
		return ErrWalletRowNotFound
	}
	now := time.Now().UTC()
	return s.registry.Change(ctx, func(state *WalletRegistry) error {
		state.Initialize()
		if target.Kind == "wallet" && target.WalletID != "" {
			profile, ok := state.Profiles[target.WalletID]
			if !ok {
				return ErrWalletRowNotFound
			}
			profile.Name = name
			profile.UpdatedBy = adminID
			profile.UpdatedAt = now
			state.Profiles[profile.ID] = profile
			delete(state.DisplayNames, key)
			return nil
		}
		state.DisplayNames[key] = WalletDisplayName{Name: name, UpdatedBy: adminID, UpdatedAt: now}
		return nil
	})
}

// Use only a configured balance origin. Calling endpoints may be private IPs or
// API-only hosts and must not be guessed as a browser destination.
func walletOverviewQueryURL(members []*Account, profile *ManagedWallet, registry WalletRegistry) string {
	if profile != nil && profile.Provider == "new" {
		source, ok := registry.Sources[profile.SourceID]
		if !ok {
			return ""
		}
		normalized, _ := NormalizeAccountWalletURL(source.Origin)
		return normalized
	}
	for _, member := range members {
		if profile != nil && member.ID != profile.RepresentativeID {
			continue
		}
		normalized, err := NormalizeAccountWalletURL(accountWalletCustomURL(member))
		if err == nil {
			return normalized
		}
	}
	return ""
}

func ValidWalletRateHours(hours int) bool {
	return hours == 0 || hours == 1 || hours == 6 || hours == 24 || hours == 72
}

// An explicit window uses its own hourly mean, never an automatic wider fallback.
func estimateWindowRate(series []float64, hours int) usageRateEstimate {
	if !ValidWalletRateHours(hours) || hours == 0 {
		return usageRateEstimate{source: "none"}
	}
	sum, nonzero := 0.0, 0
	for i := len(series) - 1; i >= 0 && len(series)-i <= hours; i-- {
		sum += series[i]
		if series[i] > 0 {
			nonzero++
		}
	}
	if nonzero == 0 {
		return usageRateEstimate{source: "none", window: strconv.Itoa(hours) + "h"}
	}
	source := "estimated"
	if nonzero < min(hours, 8) {
		source = "low_sample"
	}
	return usageRateEstimate{perHour: sum / float64(hours), source: source, window: strconv.Itoa(hours) + "h", hours: float64(hours)}
}
