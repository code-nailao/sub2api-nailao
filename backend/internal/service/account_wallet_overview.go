package service

import (
	"context"
	"math"
	"math/big"
	"net"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/sourcesforecast"
	"golang.org/x/net/publicsuffix"
)

var ErrWalletRowNotFound = infraerrors.NotFound("wallet_overview_row", "Upstream row not found")

// This overview is read-only. It aggregates wallet membership, the latest
// displayed balance and usage_logs into one row per upstream site so an
// operator can see which upstream runs out first. It never queries upstreams,
// never edits accounts and never touches billing.

const (
	walletOverviewWindow          = 72 * time.Hour
	walletOverviewStaleAfter      = 15 * time.Minute
	walletOverviewMaxSampleGap    = 20 * time.Minute
	walletOverviewSampleTolerance = time.Microsecond
	walletOverviewMeasuredMinP    = 8
	walletOverviewUsageUnit       = "USD"
)

type WalletHourlyCost struct {
	AccountID int64
	Bucket    time.Time
	Cost      float64
	Requests  int64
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
	RetestModel    string  `json:"retest_model,omitempty"`
	AccountID      int64   `json:"account_id"`
	Name           string  `json:"name"`
	Status         string  `json:"status"`
	Platform       string  `json:"platform"`
	Type           string  `json:"type"`
	BaseHost       string  `json:"base_host,omitempty"`
	Representative bool    `json:"representative"`
	GroupIDs       []int64 `json:"group_ids,omitempty"`
	// SchedulingEnabled is the account's manual switch; Schedulable includes
	// account state, rate limits, cooldowns and other runtime restrictions.
	SchedulingEnabled bool `json:"scheduling_enabled"`
	Schedulable       bool `json:"schedulable"`
}

// WalletRateDiagnostic reports only the observations admitted by the estimator.
// An available automatic window is a suggestion, never a replacement forecast.
type WalletRateDiagnostic struct {
	Reason          string  `json:"reason"`
	SampleCount     int     `json:"sample_count"`
	RequiredSamples int     `json:"required_samples"`
	SampleHours     float64 `json:"sample_hours"`
	RequiredHours   float64 `json:"required_hours"`
	WindowHours     int     `json:"window_hours"`
	AutoWindowHours int     `json:"auto_window_hours,omitempty"`
	BreakReason     string  `json:"break_reason,omitempty"`
}

type WalletOverviewRow struct {
	RunwayTier     int                    `json:"runway_tier,omitempty"`
	Observation    string                 `json:"observation,omitempty"`
	DailyUsage     *WalletDailyUsage      `json:"daily_usage,omitempty"`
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
	RateDiagnostic *WalletRateDiagnostic  `json:"rate_diagnostic,omitempty"`
	SampleHours    float64                `json:"sample_hours,omitempty"`
	HoursRemaining *float64               `json:"hours_remaining,omitempty"`
	AlertThreshold string                 `json:"alert_threshold,omitempty"`
	AlertUnit      string                 `json:"alert_unit,omitempty"`
	BelowThreshold bool                   `json:"below_threshold"`
	NeedsAttention bool                   `json:"needs_attention"`
	Reasons        []string               `json:"reasons,omitempty"`

	// The exact observed rate as numerator/denominator, for custom targets.
	RatePerHourFraction string `json:"rate_per_hour_fraction,omitempty"`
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
	RateHours             int                   `json:"rate_hours"`
	GeneratedAt           time.Time             `json:"generated_at"`
	RefreshEvery          int                   `json:"refresh_every_seconds"`
	WindowHours           int                   `json:"window_hours"`
	CostReferenceIncluded bool                  `json:"cost_reference_included"`
	Summary               WalletOverviewSummary `json:"summary"`
	Rows                  []WalletOverviewRow   `json:"rows"`
}

type walletOverviewInput struct {
	daily              *walletDailyCoverage
	RateHours          int
	Now                time.Time
	Accounts           []*Account
	Registry           WalletRegistry
	Snapshots          []AccountWalletSnapshot
	Samples            map[int64][]WalletBalanceSample
	HistoryUnavailable bool
	Hourly             map[int64][]WalletHourlyCost // nil unless the legacy cost reference loaded successfully
	Requests           map[int64]int64
}

func BuildWalletOverview(in walletOverviewInput) WalletOverview {
	now := in.Now.UTC()
	in.Registry.Initialize()
	snapshots := make(map[int64]AccountWalletSnapshot, len(in.Snapshots))
	for _, s := range in.Snapshots {
		snapshots[s.AccountID] = s
	}
	hourly := mergeWalletHourly(in.Hourly, walletHourlyStart(now))

	byWallet, unassigned := walletOverviewMembership(in.Accounts, in.Registry)
	aliases := walletSiteAliases(byWallet)

	var rows []WalletOverviewRow
	for walletID, profile := range in.Registry.Profiles {
		members := byWallet[walletID]
		if len(members) == 0 {
			continue
		}
		rows = append(rows, walletOverviewRow(now, "wallet", walletID, profile.Name, members, &profile, in, snapshots, hourly))
	}
	rows = append(rows, walletOverviewSites(now, unassigned, aliases, in, snapshots, hourly)...)
	sortOverviewRows(rows)

	summary := WalletOverviewSummary{Total: len(rows)}
	for _, row := range rows {
		switch row.Kind {
		case "wallet":
			summary.Wallet++
		case "candidate":
			summary.Candidate++
		}
		if walletContainsAny(row.Reasons, "balance_unknown", "balance_stale") {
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
		GeneratedAt:           now,
		RateHours:             in.RateHours,
		RefreshEvery:          int(AccountWalletRefreshInterval.Seconds()),
		WindowHours:           int(walletOverviewWindow.Hours()),
		CostReferenceIncluded: in.Hourly != nil,
		Summary:               summary,
		Rows:                  rows,
	}
}

// walletOverviewMembership defines which accounts identify a visible row,
// independently of whether balances or usage could be loaded.
func walletOverviewMembership(accounts []*Account, registry WalletRegistry) (map[string][]*Account, []*Account) {
	byWallet := make(map[string][]*Account)
	var unassigned []*Account
	for _, account := range accounts {
		if !walletAccountSupported(account) {
			continue
		}
		if member := registry.Members[account.ID]; member.WalletID != "" {
			if _, exists := registry.Profiles[member.WalletID]; exists {
				byWallet[member.WalletID] = append(byWallet[member.WalletID], account)
				continue
			}
		}
		unassigned = append(unassigned, account)
	}
	return byWallet, unassigned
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
	if in.daily != nil {
		row.DailyUsage = in.daily.project(&row, members, in, snapshots)
	}
	row.SuggestedName = suggestWalletName(members)
	row.NameStale = profile != nil && walletNameLooksLegacy(name) && row.SuggestedName != "" && row.SuggestedName != name
	if alias, ok := in.Registry.DisplayNames[key]; ok && strings.TrimSpace(alias.Name) != "" {
		// The overview label takes precedence over a configured or derived name.
		row.Name = strings.TrimSpace(alias.Name)
		row.NameStale = false
	}
	if in.Hourly != nil {
		row.Cost1h, row.Cost6h, row.Cost24h, row.Cost72h = walletCosts(members, hourly)
		for _, a := range members {
			row.Requests24h += in.Requests[a.ID]
		}
	}
	rateBalance := row.Balance
	if kind == "candidate" {
		// A single channel's samples cannot represent an unconfirmed shared wallet.
		rateBalance = nil
	}
	rate := chooseWalletRate(members, rateBalance, in, hourly)
	if rateBalance != nil && rateBalance.Status == "querying" {
		row.Observation = "querying"
	}
	if rate.diagnostic != nil && (rate.diagnostic.Reason == "sudden_drop" || rate.diagnostic.Reason == "recharged") {
		row.Observation = rate.diagnostic.Reason
	}
	row.RatePerHour, row.RateUnit = rate.perHour, rate.unit
	row.RateSource, row.RateWindow, row.SampleHours = rate.source, rate.window, rate.hours
	row.RateDiagnostic = rate.diagnostic
	if rate.exact != nil {
		row.RatePerHourFraction = rate.exact.String()
	}
	walletDerive(&row, now, rate.exact)
	return row
}

type walletSiteAliasIndex struct {
	canonical map[string]string
	// The old overview could use the short name of any domain in an alias
	// component. Consider them all when reading old display-name overrides.
	legacyKeys map[string][]string
}

// walletSiteIdentity strips only known endpoint prefixes, without discarding
// the public suffix or any other (possibly tenant-specific) subdomain.
func walletSiteIdentity(host string) string {
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	domain, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return host
	}
	for host != domain {
		prefix, rest, _ := strings.Cut(host, ".")
		if !walletGenericHostLabels[prefix] {
			break
		}
		host = rest
	}
	return host
}

// walletSiteAliases connects sites only through wallets already grouped in the
// registry. The canonical name is the first domain in lexical order (or the
// first IP for an IP-only component), independent of map and member order.
func walletSiteAliases(byWallet map[string][]*Account) walletSiteAliasIndex {
	parent := map[string]string{}
	find := func(site string) string {
		root := site
		for parent[root] != root {
			root = parent[root]
		}
		for site != root {
			site, parent[site] = parent[site], root
		}
		return root
	}
	for _, members := range byWallet {
		first := ""
		for _, a := range members {
			host, _, _ := walletSiteOf(a)
			if host == "" {
				continue
			}
			site := walletSiteIdentity(host)
			if parent[site] == "" {
				parent[site] = site
			}
			if first == "" {
				first = site
				continue
			}
			root, other := find(first), find(site)
			if other != root {
				parent[other] = root
			}
		}
	}
	byRoot := map[string][]string{}
	for site := range parent {
		root := find(site)
		byRoot[root] = append(byRoot[root], site)
	}
	aliases := walletSiteAliasIndex{canonical: make(map[string]string, len(parent)), legacyKeys: map[string][]string{}}
	for _, sites := range byRoot {
		slices.SortFunc(sites, func(a, b string) int {
			aIP, bIP := net.ParseIP(a) != nil, net.ParseIP(b) != nil
			if aIP != bIP {
				if aIP {
					return 1
				}
				return -1
			}
			return strings.Compare(a, b)
		})
		canonical := sites[0]
		var keys []string
		for _, site := range sites {
			aliases.canonical[site] = canonical
			label, ip := walletHostLabel(site)
			// Even an older IP-only group had a host-shaped key. It may have
			// acquired a domain alias since its display name was saved.
			keys = append(keys, "site:"+site)
			if !ip && label != site {
				keys = append(keys, "site:"+label)
			}
		}
		aliases.legacyKeys[canonical] = keys
	}
	return aliases
}

func (aliases walletSiteAliasIndex) siteForHost(host string) string {
	site := walletSiteIdentity(host)
	if canonical := aliases.canonical[site]; canonical != "" {
		return canonical
	}
	return site
}

func walletStableSiteKey(site string) string {
	// Single-label hosts must not share a namespace with old short labels.
	if !strings.ContainsAny(site, ".:") {
		return "site-host:" + site
	}
	return "site:" + site
}

func walletOverviewSiteKey(account *Account, aliases walletSiteAliasIndex) (key, label string) {
	host, _, _ := walletSiteOf(account)
	if host == "" {
		return "account:" + strconv.FormatInt(account.ID, 10), ""
	}
	site := aliases.siteForHost(host)
	label, _ = walletHostLabel(site)
	return walletStableSiteKey(site), label
}

// walletOverviewLegacySiteKeys maps historical keys only when all their
// current claimants identify one row. An empty entry means ambiguous.
func walletOverviewLegacySiteKeys(accounts []*Account, aliases walletSiteAliasIndex) map[string]string {
	owners := map[string]string{}
	claim := func(oldKey, key string) {
		if owner, exists := owners[oldKey]; !exists {
			owners[oldKey] = key
		} else if owner != key {
			owners[oldKey] = ""
		}
	}
	visited := map[string]bool{}
	for _, account := range accounts {
		if !walletAccountSupported(account) {
			continue
		}
		host, label, _ := walletSiteOf(account)
		if host == "" {
			continue
		}
		site := aliases.siteForHost(host)
		key := walletStableSiteKey(site)
		claim("site:"+label, key)
		if visited[key] {
			continue
		}
		visited[key] = true
		for _, oldKey := range aliases.legacyKeys[site] {
			claim(oldKey, key)
		}
	}
	return owners
}

func walletOverviewSites(now time.Time, accounts []*Account, aliases walletSiteAliasIndex, in walletOverviewInput,
	snapshots map[int64]AccountWalletSnapshot, hourly map[int64][]float64) []WalletOverviewRow {
	type group struct {
		label   string
		members []*Account
	}
	groups := map[string]*group{}
	var order []string
	for _, a := range accounts {
		key, label := walletOverviewSiteKey(a, aliases)
		g, ok := groups[key]
		if !ok {
			g = &group{label: label}
			groups[key] = g
			order = append(order, key)
		}
		g.members = append(g.members, a)
	}
	legacyNames := map[string]WalletDisplayName{}
	if len(groups) > 0 && len(in.Registry.DisplayNames) > 0 {
		legacySource := map[string]string{}
		for oldKey, key := range walletOverviewLegacySiteKeys(in.Accounts, aliases) {
			if groups[key] == nil || groups[oldKey] != nil {
				continue
			}
			name, exists := in.Registry.DisplayNames[oldKey]
			if !exists || strings.TrimSpace(name.Name) == "" {
				continue
			}
			if current, exists := legacyNames[key]; !exists || name.UpdatedAt.After(current.UpdatedAt) ||
				name.UpdatedAt.Equal(current.UpdatedAt) && oldKey < legacySource[key] {
				legacyNames[key], legacySource[key] = name, oldKey
			}
		}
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
		if alias, ok := legacyNames[key]; ok && strings.TrimSpace(in.Registry.DisplayNames[key].Name) == "" {
			row.Name = strings.TrimSpace(alias.Name)
			row.NameStale = false
		}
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
		host, _, ip := walletSiteOf(a)
		if ip {
			// Keep the displayed address consistent with walletSiteIdentity, even
			// when members use different equivalent representations of an IPv6.
			host = net.ParseIP(host).String()
		}
		list = append(list, WalletOverviewMember{
			RetestModel: healthRetestModel(a), AccountID: a.ID, Name: a.Name, Status: a.Status, Platform: a.Platform, Type: a.Type,
			BaseHost: host, Representative: profile != nil && profile.RepresentativeID == a.ID,
			GroupIDs: append([]int64(nil), a.GroupIDs...), SchedulingEnabled: a.Schedulable, Schedulable: a.IsSchedulable(),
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
	if profile != nil {
		sourceKind := "automatic"
		if profile.Provider == "new" {
			sourceKind = "portal"
		}
		// Keep the row grouped, but don't claim a shared balance if a channel has
		// changed identity since the binding was confirmed.
		for _, a := range members {
			member := in.Registry.Members[a.ID]
			if member.WalletID != profile.ID || member.Identity != AccountWalletIdentity(a) {
				return &WalletOverviewBalance{Status: "rebind_required", Source: sourceKind}
			}
		}
		switch profile.Provider {
		case "new":
			return portalWalletOverviewBalance(members, profile.SourceID, in.Registry, in.Now)
		case "sub":
			for _, a := range members {
				if a.ID == profile.RepresentativeID {
					if snap, ok := snapshots[a.ID]; ok {
						return snapshotWalletOverviewBalance(a, snap, in.Now)
					}
					return &WalletOverviewBalance{Status: "pending", Source: sourceKind}
				}
			}
		}
		return &WalletOverviewBalance{Status: "rebind_required", Source: sourceKind}
	}

	// An unbound row may show a channel's last balance. In a candidate row
	// that reading isn't a shared balance and won't be used to forecast runway.
	var best *WalletOverviewBalance
	for _, a := range members {
		snap, ok := snapshots[a.ID]
		if !ok {
			continue
		}
		balance := snapshotWalletOverviewBalance(a, snap, in.Now)
		if best == nil || (balance.CheckedAt != nil && (best.CheckedAt == nil || balance.CheckedAt.After(*best.CheckedAt))) {
			best = balance
		}
	}
	return best
}

func portalWalletOverviewBalance(members []*Account, sourceID string, registry WalletRegistry, now time.Time) *WalletOverviewBalance {
	source, ok := registry.Sources[sourceID]
	balance := &WalletOverviewBalance{Status: "pending", Source: "portal"}
	if sourceID == "" || !ok || source.ID != sourceID {
		balance.Status, balance.Error = "error", "source_not_found"
		return balance
	}
	if source.DeletionRevision > 0 {
		balance.Status, balance.Error = "error", "wallet_source_delete_reserved"
		return balance
	}
	if source.Status != "" {
		balance.Status = source.Status
	}
	balance.Error = source.Error
	if now.Sub(registry.PortalSeenAt) > 2*time.Minute {
		balance.Status, balance.Error, balance.Stale = "error", "wallet_bridge_unavailable", true
	}
	last := source.LastBalance
	if last == nil {
		return balance
	}
	if last.AccountID <= 0 || last.AccountID != source.AccountID {
		return &WalletOverviewBalance{Status: "rebind_required", Source: "portal"}
	}
	balance.Remaining, balance.Unit, balance.CheckedAt = last.Remaining, last.Unit, &last.CheckedAt
	balance.Stale = balance.Stale || last.CheckedAt.IsZero() || last.CheckedAt.After(now) || now.Sub(last.CheckedAt) > walletOverviewStaleAfter
	// Members are already sorted by Main account ID and identity-verified. The
	// sample owner is the same lowest verified channel selected by SyncPortal.
	if len(members) > 0 {
		owner := members[0].ID
		balance.sampleAccountID = owner
		balance.sampleIdentity = portalWalletSampleIdentity(source, registry.Members[owner].Identity)
		balance.balanceAccountID = last.AccountID
	}
	return balance
}

func snapshotWalletOverviewBalance(a *Account, snap AccountWalletSnapshot, now time.Time) *WalletOverviewBalance {
	if snap.Identity != AccountWalletIdentity(a) {
		return &WalletOverviewBalance{Status: "rebind_required", Source: "automatic"}
	}
	value := snap.Value
	status := value.Status
	if snap.InFlight {
		status = "querying"
	} else if status == "" {
		status = "pending"
	}
	balance := &WalletOverviewBalance{Status: status, Source: "automatic", Error: value.Error,
		sampleAccountID: a.ID, sampleIdentity: snap.Identity}
	if value.Remaining != "" && value.CheckedAt != nil {
		balance.Remaining, balance.Unit, balance.CheckedAt = value.Remaining, value.Unit, value.CheckedAt
		balance.Stale = value.Stale || value.CheckedAt.IsZero() || value.CheckedAt.After(now) || now.Sub(*value.CheckedAt) > walletOverviewStaleAfter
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

type walletRateChoice struct {
	perHour              *float64
	exact                *big.Rat
	unit, source, window string
	hours                float64
	diagnostic           *WalletRateDiagnostic
}

func chooseWalletRate(members []*Account, balance *WalletOverviewBalance, in walletOverviewInput, hourly map[int64][]float64) walletRateChoice {
	measured, diagnostic := assessWalletRate(balance, in)
	if measured.exact != nil {
		return walletRateChoice{perHour: &measured.perHour, exact: measured.exact, unit: strings.TrimSpace(balance.Unit),
			source: "measured", window: measured.window, hours: measured.hours}
	}

	// Account statistics across members are a cost reference, not a wallet debit.
	if len(hourly) == 0 {
		return walletRateChoice{source: "none", diagnostic: diagnostic}
	}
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
	if estimate.source == "none" || estimate.perHour <= 0 || math.IsNaN(estimate.perHour) || math.IsInf(estimate.perHour, 0) {
		return walletRateChoice{source: "none", diagnostic: diagnostic}
	}
	return walletRateChoice{perHour: &estimate.perHour, unit: walletOverviewUsageUnit, source: estimate.source,
		window: estimate.window, hours: estimate.hours, diagnostic: diagnostic}
}

func walletDerive(row *WalletOverviewRow, now time.Time, measured *big.Rat) {
	amount, fresh := walletFreshAmount(row.Balance, now)
	if row.Kind != "candidate" && fresh && row.RateSource == "measured" && measured != nil &&
		row.RateUnit != "" && row.RateUnit == strings.TrimSpace(row.Balance.Unit) {
		if measured.Sign() > 0 {
			hours := walletProjectedHours(amount, measured)
			if !math.IsInf(hours, 0) {
				row.HoursRemaining = &hours
				if amount.Sign() > 0 {
					row.RunwayTier = sourcesforecast.RunwayTier(amount, measured)
				}
			}
		} else if measured.Sign() == 0 {
			row.Reasons = append(row.Reasons, "no_consumption")
		}
	}
	switch {
	case row.Balance != nil && row.Balance.Stale:
		row.Reasons = append(row.Reasons, "balance_stale")
	case !fresh:
		row.Reasons = append(row.Reasons, "balance_unknown")
	}
	if row.HoursRemaining != nil && *row.HoursRemaining < 24 {
		row.Reasons = append(row.Reasons, "recharge_within_24h")
	}
	if row.Kind == "candidate" && row.IPOnly && sameWalletMemberIP(row.Members) {
		row.Reasons = append(row.Reasons, "ip_linked_unverified")
	}
	if row.NameStale {
		row.Reasons = append(row.Reasons, "wallet_name_legacy")
	}
	if fresh && row.AlertThreshold != "" && row.AlertUnit != "" && row.Balance.Unit == row.AlertUnit {
		if threshold, ok := boundedWalletDecimal(row.AlertThreshold); ok && threshold.Sign() >= 0 && amount.Cmp(threshold) <= 0 {
			row.BelowThreshold = true
			row.Reasons = append(row.Reasons, "below_alert_threshold")
		}
	}
	if fresh && row.Kind != "candidate" && amount.Sign() == 0 {
		row.Reasons = append(row.Reasons, "balance_exhausted")
	}
	row.NeedsAttention = row.HoursRemaining == nil || walletContainsAny(row.Reasons,
		"balance_unknown", "balance_stale", "recharge_within_24h", "below_alert_threshold", "no_balance_source", "balance_exhausted") || row.Observation == "sudden_drop"
}

// A confirmed wallet may connect several IP aliases. Unassigned members in
// that component are not necessarily candidates by virtue of a shared IP.
func sameWalletMemberIP(members []WalletOverviewMember) bool {
	if len(members) < 2 {
		return false
	}
	first := members[0].BaseHost
	for _, member := range members[1:] {
		if first != member.BaseHost {
			return false
		}
	}
	return true
}

func walletProjectedHours(amount, rate *big.Rat) float64 {
	if amount.Sign() <= 0 {
		return 0
	}
	projected := new(big.Rat).Quo(amount, rate)
	hours, exact := projected.Float64()
	// The existing JSON number drives the 24h and 48h severity cutoffs. Keep
	// it below the cutoff when rounding a genuine deficit up to the boundary.
	if !exact && (hours == 24 || hours == 48) && projected.Cmp(big.NewRat(int64(hours), 1)) < 0 {
		return math.Nextafter(hours, 0)
	}
	return hours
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

func walletFreshAmount(b *WalletOverviewBalance, now time.Time) (*big.Rat, bool) {
	if b == nil || b.Stale || b.CheckedAt == nil || b.CheckedAt.IsZero() ||
		b.CheckedAt.After(now) || now.Sub(*b.CheckedAt) > walletOverviewStaleAfter ||
		b.Error != "" || strings.TrimSpace(b.Unit) == "" ||
		(b.Status != "ready" && b.Status != "ok" && b.Status != "low") {
		return nil, false
	}
	return boundedWalletDecimal(b.Remaining)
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

// Align the final bucket to now for automatic and explicit rolling windows.
func walletHourlyStart(now time.Time) time.Time {
	return now.Add(-walletOverviewWindow)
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
	exact   *big.Rat
	window  string
	hours   float64
}

type walletRateObservation struct {
	at     time.Time
	amount *big.Rat
}

func walletMinimumCoverage(window int) time.Duration {
	return min(6*time.Hour, time.Duration(window)*time.Hour*3/4)
}

func newWalletRateDiagnostic(window int, reason string) *WalletRateDiagnostic {
	return &WalletRateDiagnostic{Reason: reason, WindowHours: window, RequiredSamples: walletOverviewMeasuredMinP,
		RequiredHours: walletMinimumCoverage(window).Hours()}
}

// Start with the latest observation, and only use the uninterrupted history of
// the wallet and channel that produced the displayed balance.
func assessWalletRate(balance *WalletOverviewBalance, in walletOverviewInput) (measuredRate, *WalletRateDiagnostic) {
	now, selected := in.Now, in.RateHours
	amount, fresh := walletFreshAmount(balance, now)
	if !fresh || !ValidWalletRateHours(selected) {
		return measuredRate{}, nil
	}
	// When automatic selection fails, show progress toward its shortest window.
	progressWindow := max(1, selected)
	if balance.sampleAccountID <= 0 || balance.sampleIdentity == "" {
		return measuredRate{}, newWalletRateDiagnostic(progressWindow, "missing_identity")
	}
	if in.HistoryUnavailable {
		return measuredRate{}, newWalletRateDiagnostic(progressWindow, "history_unavailable")
	}
	samples := in.Samples[balance.sampleAccountID]
	if len(samples) == 0 {
		return measuredRate{}, newWalletRateDiagnostic(progressWindow, "insufficient_samples")
	}
	before := func(a, b WalletBalanceSample) int { return a.CheckedAt.Compare(b.CheckedAt) }
	if !slices.IsSortedFunc(samples, before) {
		samples = slices.Clone(samples)
		slices.SortFunc(samples, before)
	}
	latest := samples[len(samples)-1]
	// The snapshot may carry nanoseconds; PostgreSQL samples have microsecond
	// precision. Do not fall back to an older reading if this one differs.
	if latest.CheckedAt.After(now) || latest.CheckedAt.Sub(*balance.CheckedAt).Abs() > walletOverviewSampleTolerance {
		return measuredRate{}, newWalletRateDiagnostic(progressWindow, "snapshot_mismatch")
	}

	// A failed 6h selection can still have a valid 24h automatic window. Check
	// the real automatic order before suggesting a switch to a shorter window.
	widest := max(24, selected)
	if selected == 1 {
		widest = 1
	}
	start := now.Add(-time.Duration(widest) * time.Hour)
	progressStart := now.Add(-time.Duration(progressWindow) * time.Hour)
	segment := make([]walletRateObservation, 0, len(samples))
	var breakReason string
	for i := len(samples) - 1; i >= 0; i-- {
		s := samples[i]
		if s.CheckedAt.Before(start) {
			break
		}
		switch {
		case i > 0 && s.CheckedAt.Equal(samples[i-1].CheckedAt):
			breakReason = "invalid_sample"
		case s.AccountID != balance.sampleAccountID || s.Identity != balance.sampleIdentity || s.BalanceAccountID != balance.balanceAccountID:
			breakReason = "identity_changed"
		case s.Unit != balance.Unit:
			breakReason = "unit_changed"
		case len(segment) > 0 && segment[len(segment)-1].at.Sub(s.CheckedAt) > walletOverviewMaxSampleGap:
			breakReason = "gap"
		default:
			v, valid := boundedWalletDecimal(s.Remaining)
			if !valid {
				breakReason = "invalid_sample"
			} else if len(segment) == 0 && v.Cmp(amount) != 0 {
				return measuredRate{}, newWalletRateDiagnostic(progressWindow, "snapshot_mismatch")
			} else {
				segment = append(segment, walletRateObservation{at: s.CheckedAt, amount: v})
				continue
			}
		}
		if s.CheckedAt.Before(progressStart) {
			breakReason = ""
		}
		break
	}
	if len(segment) == 0 {
		d := newWalletRateDiagnostic(progressWindow, "snapshot_mismatch")
		d.BreakReason = breakReason
		return measuredRate{}, d
	}

	for i := 0; i+5 < len(segment); i++ {
		if walletSuddenDrop(segment[i : i+6]) {
			segment = segment[:i+1]
			breakReason = "sudden_drop"
			break
		}
	}
	rate, progress := selectWalletWindow(segment, now, selected)
	// A rising latest balance never reuses a pre-refill forecast.
	if len(segment) > 1 && segment[0].amount.Cmp(segment[1].amount) > 0 && (progress == nil || progress.Reason != "stale_interval") {
		return measuredRate{}, newWalletRateDiagnostic(progressWindow, "recharged")
	}
	if progress != nil && breakReason == "sudden_drop" {
		progress.Reason = "sudden_drop"
	}
	if progress != nil {
		progress.BreakReason = breakReason
	}
	return rate, progress
}

// A fixed window always retains its own measurement or progress. Only suggest
// automatic selection if its first eligible window really is shorter.
func selectWalletWindow(segment []walletRateObservation, now time.Time, selected int) (measuredRate, *WalletRateDiagnostic) {
	var progress *WalletRateDiagnostic
	if selected != 0 {
		rate, d := measureWalletSegment(segment, now, selected)
		if d == nil || selected == 1 {
			return rate, d
		}
		progress = d
	}
	for _, window := range [...]int{24, 6, 1} {
		if selected == window {
			continue
		}
		rate, d := measureWalletSegment(segment, now, window)
		if selected == 0 {
			if d == nil {
				return rate, nil
			}
			progress = d
		} else if d == nil {
			if window < selected {
				progress.AutoWindowHours = window
			}
			break
		}
	}
	return measuredRate{}, progress
}

// Recharges hide any debit in that interval, so exclude its time as well as its
// amount. An unchanged balance is a valid interval with no observed debit.
func measureWalletSegment(segment []walletRateObservation, now time.Time, window int) (measuredRate, *WalletRateDiagnostic) {
	var burn, debit big.Rat
	var elapsed time.Duration
	var newestIncluded time.Time
	adjacent := false
	included := 0
	start := now.Add(-time.Duration(window) * time.Hour)
	for i := 1; i < len(segment); i++ {
		curr, prev := segment[i-1], segment[i]
		if prev.at.Before(start) {
			break
		}
		cmp := curr.amount.Cmp(prev.amount)
		if cmp > 0 {
			adjacent = false
			continue
		}
		if cmp < 0 {
			burn.Add(&burn, debit.Sub(prev.amount, curr.amount))
		}
		elapsed += curr.at.Sub(prev.at)
		if newestIncluded.IsZero() {
			newestIncluded = curr.at
		}
		if !adjacent {
			included++
		}
		included++
		adjacent = true
	}
	var reason string
	switch {
	case included < walletOverviewMeasuredMinP:
		reason = "insufficient_samples"
	case elapsed < walletMinimumCoverage(window):
		reason = "insufficient_coverage"
	case now.Sub(newestIncluded) > walletOverviewStaleAfter:
		reason = "stale_interval"
	}
	if reason != "" {
		d := newWalletRateDiagnostic(window, reason)
		d.SampleCount, d.SampleHours = included, elapsed.Hours()
		return measuredRate{}, d
	}
	exact := new(big.Rat).Quo(&burn, debit.SetFrac64(int64(elapsed), int64(time.Hour)))
	rate, _ := exact.Float64()
	return measuredRate{perHour: rate, exact: exact, window: strconv.Itoa(window) + "h", hours: elapsed.Hours()}, nil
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
	host = strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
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
	return s.getOverview(ctx, now, rateHours, true, false)
}

// GetBalances omits the legacy 72-hour local cost reference and request counts.
// Observed wallet balances and their measured rates are unchanged.
func (s *WalletOverviewService) GetBalances(ctx context.Context, now time.Time, rateHours int) (WalletOverview, error) {
	return s.getOverview(ctx, now, rateHours, false, false)
}

// GetBalancesWithDailyUsage is reserved for the authenticated full-admin overview.
func (s *WalletOverviewService) GetBalancesWithDailyUsage(ctx context.Context, now time.Time, rateHours int) (WalletOverview, error) {
	return s.getOverview(ctx, now, rateHours, false, true)
}

func (s *WalletOverviewService) getOverview(ctx context.Context, now time.Time, rateHours int, includeCostReference, includeDaily bool) (WalletOverview, error) {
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
		if walletAccountSupported(&all[i]) {
			accounts = append(accounts, &all[i])
			ids = append(ids, all[i].ID)
		}
	}
	registry, err := s.registry.Read(ctx)
	if err != nil {
		return WalletOverview{}, err
	}
	registry.Initialize()
	snapshots, err := s.snapshots.List(ctx)
	if err != nil {
		return WalletOverview{}, err
	}
	in := walletOverviewInput{RateHours: rateHours, Now: now, Accounts: accounts, Registry: registry, Snapshots: snapshots,
		Samples: map[int64][]WalletBalanceSample{}, HistoryUnavailable: s.samples == nil}
	if includeDaily {
		in.daily = dailyCoverage(all, registry)
	}
	if len(ids) > 0 && s.samples != nil {
		samples, err := s.samples.Since(ctx, ids, now.Add(-walletOverviewWindow))
		if err != nil {
			in.HistoryUnavailable = true
		} else {
			for _, sample := range samples {
				in.Samples[sample.AccountID] = append(in.Samples[sample.AccountID], sample)
			}
		}
	}
	if includeCostReference && len(ids) > 0 {
		if reader, ok := s.usage.(interface {
			GetAccountHourlyCosts(context.Context, []int64, time.Time, time.Time) ([]WalletHourlyCost, error)
		}); ok {
			hourly, err := reader.GetAccountHourlyCosts(ctx, ids, walletHourlyStart(now), now)
			if err == nil {
				in.Hourly = make(map[int64][]WalletHourlyCost)
				in.Requests = make(map[int64]int64)
				last24 := now.Add(-24 * time.Hour)
				for _, row := range hourly {
					in.Hourly[row.AccountID] = append(in.Hourly[row.AccountID], row)
					if !row.Bucket.Before(last24) {
						in.Requests[row.AccountID] += row.Requests
					}
				}
			}
		}
	}
	return BuildWalletOverview(in), nil
}

// Rename changes only the overview label. Store it separately for every row so
// a wallet settings save cannot overwrite it, and queued alerts keep the same
// wallet revision and configuration.
func (s *WalletOverviewService) Rename(ctx context.Context, key, name string, adminID int64) error {
	key = strings.TrimSpace(key)
	name = strings.TrimSpace(name)
	if key == "" || name == "" || utf8.RuneCountInString(name) > 160 {
		return ErrWalletSetup
	}
	all, err := s.accounts.ListAllWithFilters(ctx, "", "", "", "", 0, "")
	if err != nil {
		return err
	}
	accounts := make([]*Account, 0, len(all))
	for i := range all {
		accounts = append(accounts, &all[i])
	}
	now := time.Now().UTC()
	return s.registry.ChangeMetadata(ctx, func(state *WalletRegistry) error {
		state.Initialize()
		// Check identity against the locked registry. A stale unmerged row
		// must not receive a new alias after all its accounts were merged.
		byWallet, unassigned := walletOverviewMembership(accounts, *state)
		if len(byWallet[key]) > 0 {
			state.DisplayNames[key] = WalletDisplayName{Name: name, UpdatedBy: adminID, UpdatedAt: now}
			return nil
		}
		aliases := walletSiteAliases(byWallet)
		for _, account := range unassigned {
			if rowKey, _ := walletOverviewSiteKey(account, aliases); rowKey == key {
				state.DisplayNames[key] = WalletDisplayName{Name: name, UpdatedBy: adminID, UpdatedAt: now}
				return nil
			}
		}
		return ErrWalletRowNotFound
	})
}

// Prefer the configured balance site. Automatic Sub queries use the calling
// origin; expose that exact HTTPS domain without guessing a website for an IP.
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
		raw := accountWalletCustomURL(member)
		if raw == "" {
			raw = accountWalletCallURL(member)
			parsed, err := url.Parse(raw)
			if err != nil || net.ParseIP(parsed.Hostname()) != nil {
				continue
			}
		}
		normalized, err := NormalizeAccountWalletURL(raw)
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
