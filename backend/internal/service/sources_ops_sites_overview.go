package service

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
)

const sourcesOpsSiteUnassigned = "unassigned"

type SourcesOpsSiteBalance struct {
	Remaining string     `json:"remaining,omitempty"`
	Unit      string     `json:"unit,omitempty"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	Source    string     `json:"source"`
	Status    string     `json:"status"`
}

type SourcesOpsSiteRate struct {
	PerHour     float64 `json:"per_hour"`
	Unit        string  `json:"unit"`
	Window      string  `json:"window"`
	WalletCount int     `json:"wallet_count"`
}

type SourcesOpsSiteWallet struct {
	ID               string                 `json:"id"`
	Name             string                 `json:"name"`
	QueryOrigin      string                 `json:"query_origin,omitempty"`
	Explicit         bool                   `json:"explicit"`
	Members          []WalletOverviewMember `json:"members"`
	Balance          *SourcesOpsSiteBalance `json:"balance,omitempty"`
	Rate             *SourcesOpsSiteRate    `json:"rate,omitempty"`
	HoursRemaining   *float64               `json:"hours_remaining,omitempty"`
	BelowThreshold   bool                   `json:"below_threshold"`
	HistoryAvailable bool                   `json:"history_available"`
}

type SourcesOpsSiteChannel struct {
	WalletOverviewMember
	Explicit         bool                   `json:"explicit"`
	WalletID         string                 `json:"wallet_id,omitempty"`
	WalletName       string                 `json:"wallet_name,omitempty"`
	Candidate        bool                   `json:"candidate"`
	WalletSupported  bool                   `json:"wallet_supported"`
	ReferenceBalance *SourcesOpsSiteBalance `json:"reference_balance,omitempty"`
	HistoryAvailable bool                   `json:"history_available"`
}

type SourcesOpsSiteSummary struct {
	SourcesOpsSite
	Key                 string               `json:"key"`
	Risk                string               `json:"risk"`
	WalletCount         int                  `json:"wallet_count"`
	UnknownWallets      int                  `json:"unknown_wallets"`
	AttentionWallets    int                  `json:"attention_wallets"`
	ChannelCount        int                  `json:"channel_count"`
	UnavailableChannels int                  `json:"unavailable_channels"`
	UnverifiedChannels  int                  `json:"unverified_channels"`
	Rates               []SourcesOpsSiteRate `json:"rates"`
}

type SourcesOpsSiteList struct {
	SourcesOpsSitePage[SourcesOpsSiteSummary]
	GeneratedAt time.Time `json:"generated_at"`
	Categories  []string  `json:"categories"`
}

type SourcesOpsSiteFilters struct {
	SourcesOpsSitePagination
	Query     string
	Category  string
	State     string
	Risk      string
	RateHours int
}

type SourcesOpsSiteDetail struct {
	Site        SourcesOpsSiteSummary                     `json:"site"`
	Wallets     SourcesOpsSitePage[SourcesOpsSiteWallet]  `json:"wallets"`
	Channels    SourcesOpsSitePage[SourcesOpsSiteChannel] `json:"channels"`
	GeneratedAt time.Time                                 `json:"generated_at"`
}

type sourcesOpsSiteProjection struct {
	summary  SourcesOpsSiteSummary
	wallets  []SourcesOpsSiteWallet
	channels []SourcesOpsSiteChannel
	history  map[SourcesOpsSiteAssetKey]*WalletOverviewBalance
	rates    map[[2]string]*big.Rat
}

type sourcesOpsSiteCatalog struct {
	sites  []SourcesOpsSite
	owners map[SourcesOpsSiteAssetKey]int64
}

func (s *AccountOperationsService) readSourcesOpsSiteCatalog(ctx context.Context) (sourcesOpsSiteCatalog, error) {
	db, err := s.sourcesOpsSitesDB()
	if err != nil {
		return sourcesOpsSiteCatalog{}, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return sourcesOpsSiteCatalog{}, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, "SELECT "+sourcesOpsSiteColumns+" FROM sources_ops_sites")
	if err != nil {
		return sourcesOpsSiteCatalog{}, err
	}
	var catalog sourcesOpsSiteCatalog
	for rows.Next() {
		site, err := scanSourcesOpsSite(rows)
		if err != nil {
			_ = rows.Close()
			return sourcesOpsSiteCatalog{}, err
		}
		catalog.sites = append(catalog.sites, site)
	}
	if err := rows.Err(); err != nil {
		return sourcesOpsSiteCatalog{}, err
	}
	catalog.owners, err = readSourcesOpsSiteOwners(ctx, tx, "", 0)
	if err != nil {
		return sourcesOpsSiteCatalog{}, err
	}
	return catalog, tx.Commit()
}

type sourcesOpsSiteQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readSourcesOpsSiteOwners(ctx context.Context, db sourcesOpsSiteQueryer, kind string, siteID int64) (map[SourcesOpsSiteAssetKey]int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT kind, asset_key, site_id FROM sources_ops_site_assets
		WHERE ($1='' OR kind=$1) AND ($2::bigint=0 OR site_id=$2)`, kind, siteID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	owners := make(map[SourcesOpsSiteAssetKey]int64)
	for rows.Next() {
		var key SourcesOpsSiteAssetKey
		var id int64
		if err := rows.Scan(&key.Kind, &key.Key, &id); err != nil {
			return nil, err
		}
		owners[key] = id
	}
	return owners, rows.Err()
}

func sourcesOpsSiteKey(id int64) string {
	return "site:" + strconv.FormatInt(id, 10)
}

func validSourcesOpsSiteKey(key string) bool {
	if key == sourcesOpsSiteUnassigned {
		return true
	}
	if raw, ok := strings.CutPrefix(key, "site:"); ok {
		return (SourcesOpsSiteAssetKey{Kind: "account", Key: raw}).valid()
	}
	if raw, ok := strings.CutPrefix(key, "origin:"); ok {
		normalized, err := normalizeSourcesOpsSiteOrigin(raw, false)
		return err == nil && normalized == raw
	}
	return false
}

func (s *AccountOperationsService) sourcesOpsSiteProjections(ctx context.Context, wallets *WalletOverviewService, rateHours int) (map[string]*sourcesOpsSiteProjection, time.Time, error) {
	if s == nil || wallets == nil {
		return nil, time.Time{}, ErrSourcesOpsSiteUnavailable
	}
	catalog, err := s.readSourcesOpsSiteCatalog(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	overview, err := wallets.GetBalances(ctx, time.Now().UTC(), rateHours)
	if err != nil {
		return nil, time.Time{}, err
	}

	// The wallet overview already includes every wallet-capable account. Fetch
	// additional rows only for manual classifications outside that overview.
	known := make(map[int64]bool)
	for _, row := range overview.Rows {
		for _, member := range row.Members {
			known[member.AccountID] = true
		}
	}
	var ids []int64
	for key := range catalog.owners {
		if key.Kind == "account" && key.valid() {
			id, _ := strconv.ParseInt(key.Key, 10, 64)
			if !known[id] {
				ids = append(ids, id)
			}
		}
	}
	var extra []*Account
	if len(ids) > 0 {
		if s.accounts == nil {
			return nil, time.Time{}, ErrSourcesOpsSiteUnavailable
		}
		for batch := range slices.Chunk(ids, 500) {
			accounts, err := s.accounts.GetByIDs(ctx, batch)
			if err != nil {
				return nil, time.Time{}, err
			}
			extra = append(extra, accounts...)
		}
	}
	return projectSourcesOpsSites(catalog, overview, extra), overview.GeneratedAt, nil
}

func projectSourcesOpsSites(catalog sourcesOpsSiteCatalog, overview WalletOverview, extra []*Account) map[string]*sourcesOpsSiteProjection {
	byKey := make(map[string]*sourcesOpsSiteProjection)
	byOrigin := make(map[string]*sourcesOpsSiteProjection)
	byID := make(map[int64]*sourcesOpsSiteProjection)
	add := func(key string, site SourcesOpsSite) *sourcesOpsSiteProjection {
		projection := &sourcesOpsSiteProjection{
			summary: SourcesOpsSiteSummary{SourcesOpsSite: site, Key: key},
			history: make(map[SourcesOpsSiteAssetKey]*WalletOverviewBalance), rates: make(map[[2]string]*big.Rat),
		}
		byKey[key] = projection
		if site.Origin != "" {
			byOrigin[site.Origin] = projection
		}
		return projection
	}
	for _, site := range catalog.sites {
		byID[site.ID] = add(sourcesOpsSiteKey(site.ID), site)
	}
	findOrigin := func(origin string) *sourcesOpsSiteProjection {
		if origin == "" {
			if pending := byKey[sourcesOpsSiteUnassigned]; pending != nil {
				return pending
			}
			return add(sourcesOpsSiteUnassigned, SourcesOpsSite{State: "unassigned"})
		}
		if found := byOrigin[origin]; found != nil {
			return found
		}
		return add("origin:"+origin, SourcesOpsSite{SourcesOpsSiteFields: SourcesOpsSiteFields{Origin: origin}, State: "discovered"})
	}

	seenWallet := make(map[string]bool)
	seenAccount := make(map[int64]bool)
	for _, row := range overview.Rows {
		var origin string
		hasHistory := sourcesOpsSiteHasHistory(row.Balance, overview.GeneratedAt)
		if hasHistory {
			origin, _ = normalizeSourcesOpsSiteOrigin(row.QueryURL, true)
			// An unverified candidate's displayed sample can be owned by a
			// different member than the overview's suggested query URL.
			if row.Kind == "candidate" {
				origin = ""
			}
		}
		var walletSite *sourcesOpsSiteProjection
		if row.Kind == "wallet" && row.WalletID != "" && !seenWallet[row.WalletID] {
			seenWallet[row.WalletID] = true
			key := SourcesOpsSiteAssetKey{Kind: "wallet", Key: row.WalletID}
			walletSite = byID[catalog.owners[key]]
			explicit := walletSite != nil
			if !explicit {
				walletSite = findOrigin(origin)
			}
			wallet := SourcesOpsSiteWallet{
				ID: row.WalletID, Name: row.Name, Explicit: explicit, QueryOrigin: origin,
				Members: row.Members, Balance: sourcesOpsSiteBalance(row.Balance, overview.GeneratedAt),
				HistoryAvailable: hasHistory,
			}
			_, fresh := walletFreshAmount(row.Balance, overview.GeneratedAt)
			if fresh {
				wallet.BelowThreshold = row.BelowThreshold
				if rate, exact := sourcesOpsSiteObservedRate(row); rate != nil {
					wallet.Rate = rate
					walletSite.addRate(*rate, exact)
					if hours := row.HoursRemaining; hours != nil && *hours >= 0 && !math.IsInf(*hours, 0) {
						wallet.HoursRemaining = hours
					}
				}
			} else {
				walletSite.summary.UnknownWallets++
			}
			if !fresh || row.NeedsAttention || wallet.BelowThreshold || wallet.HoursRemaining != nil && *wallet.HoursRemaining < 48 {
				walletSite.summary.AttentionWallets++
			}
			if hasHistory {
				walletSite.history[key] = row.Balance
			}
			walletSite.wallets = append(walletSite.wallets, wallet)
		}

		for _, member := range row.Members {
			if seenAccount[member.AccountID] {
				continue
			}
			seenAccount[member.AccountID] = true
			key := SourcesOpsSiteAssetKey{Kind: "account", Key: strconv.FormatInt(member.AccountID, 10)}
			site := byID[catalog.owners[key]]
			channel := SourcesOpsSiteChannel{
				WalletOverviewMember: member, Explicit: site != nil, WalletID: row.WalletID, WalletSupported: true,
				Candidate: row.Kind == "candidate",
			}
			if site == nil {
				site = walletSite
				if site == nil {
					site = findOrigin(origin)
				}
			}
			if row.Kind == "wallet" {
				channel.WalletName = row.Name
			} else if row.Balance != nil && (row.Kind == "account" || row.Balance.sampleAccountID == member.AccountID) {
				channel.ReferenceBalance = sourcesOpsSiteBalance(row.Balance, overview.GeneratedAt)
				channel.HistoryAvailable = hasHistory && row.Kind == "account"
				if channel.HistoryAvailable {
					site.history[key] = row.Balance
				}
			}
			site.channels = append(site.channels, channel)
		}
	}
	for _, account := range extra {
		if account == nil || seenAccount[account.ID] {
			continue
		}
		key := SourcesOpsSiteAssetKey{Kind: "account", Key: strconv.FormatInt(account.ID, 10)}
		if site := byID[catalog.owners[key]]; site != nil {
			seenAccount[account.ID] = true
			site.channels = append(site.channels, SourcesOpsSiteChannel{
				WalletOverviewMember: WalletOverviewMember{
					AccountID: account.ID, Name: account.Name, Platform: account.Platform, Type: account.Type, Status: account.Status,
					SchedulingEnabled: account.Schedulable, Schedulable: account.IsSchedulable(),
				},
				Explicit: true, WalletSupported: walletAccountSupported(account),
			})
		}
	}
	for _, site := range byKey {
		site.finish()
	}
	return byKey
}

func sourcesOpsSiteHasHistory(balance *WalletOverviewBalance, now time.Time) bool {
	if balance == nil || balance.sampleAccountID <= 0 || balance.sampleIdentity == "" ||
		balance.CheckedAt == nil || balance.CheckedAt.IsZero() || balance.CheckedAt.After(now) ||
		balance.Status == "rebind_required" || balance.Status == "unit_unconfirmed" {
		return false
	}
	_, amountOK := boundedWalletDecimal(balance.Remaining)
	_, unitOK := sourcesOpsSiteText(balance.Unit, 64, true, false)
	return amountOK && unitOK
}

func sourcesOpsSiteBalance(value *WalletOverviewBalance, now time.Time) *SourcesOpsSiteBalance {
	if value == nil {
		return nil
	}
	source := "none"
	if value.Source == "portal" || value.Source == "automatic" {
		source = value.Source
	}
	result := &SourcesOpsSiteBalance{Source: source, Status: "pending"}
	switch value.Status {
	case "rebind_required", "unit_unconfirmed":
		result.Status = value.Status
		return result
	case "error":
		result.Status = "error"
	}
	if value.Error != "" {
		result.Status = "error"
	}
	if sourcesOpsSiteHasHistory(value, now) {
		result.Remaining, result.Unit, result.CheckedAt = value.Remaining, value.Unit, value.CheckedAt
		if _, fresh := walletFreshAmount(value, now); fresh {
			result.Status = "ready"
			if value.Status == "low" {
				result.Status = "low"
			}
		} else if result.Status != "error" {
			result.Status = "stale"
		}
	}
	return result
}

func sourcesOpsSiteObservedRate(row WalletOverviewRow) (*SourcesOpsSiteRate, *big.Rat) {
	if row.RateSource != "measured" || row.RatePerHour == nil || row.Balance == nil ||
		row.RateUnit != row.Balance.Unit || row.RateWindow == "" ||
		math.IsNaN(*row.RatePerHour) || math.IsInf(*row.RatePerHour, 0) || *row.RatePerHour < 0 {
		return nil, nil
	}
	exact, ok := new(big.Rat).SetString(row.RatePerHourFraction)
	_, unitOK := sourcesOpsSiteText(row.RateUnit, 64, true, false)
	if !ok || !unitOK || exact.Sign() < 0 {
		return nil, nil
	}
	return &SourcesOpsSiteRate{PerHour: *row.RatePerHour, Unit: row.RateUnit, Window: row.RateWindow, WalletCount: 1}, exact
}

func (p *sourcesOpsSiteProjection) addRate(rate SourcesOpsSiteRate, exact *big.Rat) {
	key := [2]string{rate.Unit, rate.Window}
	sum, found := p.rates[key]
	if !found {
		p.rates[key] = new(big.Rat).Set(exact)
		p.summary.Rates = append(p.summary.Rates, rate)
		return
	}
	sum.Add(sum, exact)
	for i := range p.summary.Rates {
		group := &p.summary.Rates[i]
		if group.Unit == rate.Unit && group.Window == rate.Window {
			group.PerHour, _ = sum.Float64()
			group.WalletCount++
			break
		}
	}
}

func (p *sourcesOpsSiteProjection) finish() {
	p.summary.WalletCount = len(p.wallets)
	p.summary.ChannelCount = len(p.channels)
	for _, channel := range p.channels {
		if !channel.Schedulable {
			p.summary.UnavailableChannels++
		}
		if channel.WalletID == "" {
			p.summary.UnverifiedChannels++
		}
	}
	p.summary.Risk = "clear"
	switch {
	case p.summary.AttentionWallets > 0 || p.summary.UnavailableChannels > 0:
		p.summary.Risk = "attention"
	case p.summary.WalletCount == 0 && p.summary.ChannelCount == 0:
		p.summary.Risk = "empty"
	case p.summary.UnverifiedChannels > 0 || p.summary.State == "unassigned":
		p.summary.Risk = "unverified"
	}
	p.summary.Rates = slices.DeleteFunc(p.summary.Rates, func(rate SourcesOpsSiteRate) bool {
		return math.IsInf(rate.PerHour, 0)
	})
	if p.summary.Rates == nil {
		p.summary.Rates = []SourcesOpsSiteRate{}
	}
	slices.SortFunc(p.summary.Rates, func(a, b SourcesOpsSiteRate) int {
		return cmp.Or(cmp.Compare(a.Unit, b.Unit), cmp.Compare(a.Window, b.Window))
	})
	slices.SortFunc(p.wallets, func(a, b SourcesOpsSiteWallet) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	slices.SortFunc(p.channels, func(a, b SourcesOpsSiteChannel) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.AccountID, b.AccountID))
	})
}

func (s *AccountOperationsService) ListSourcesOpsSites(ctx context.Context, overview *WalletOverviewService, filter SourcesOpsSiteFilters) (SourcesOpsSiteList, error) {
	query, queryOK := sourcesOpsSiteText(filter.Query, sourcesOpsSiteSearchLimit, false, false)
	category, categoryOK := sourcesOpsSiteText(filter.Category, 64, false, false)
	if !filter.valid() || !queryOK || !categoryOK || !ValidWalletRateHours(filter.RateHours) ||
		!slices.Contains([]string{"", "active", "archived", "discovered", "unassigned"}, filter.State) ||
		!slices.Contains([]string{"", "attention", "unverified", "clear", "empty"}, filter.Risk) {
		return SourcesOpsSiteList{}, ErrSourcesOpsSiteInvalid
	}
	projections, generated, err := s.sourcesOpsSiteProjections(ctx, overview, filter.RateHours)
	if err != nil {
		return SourcesOpsSiteList{}, err
	}
	items := make([]SourcesOpsSiteSummary, 0, len(projections))
	categories := make(map[string]bool)
	for _, projection := range projections {
		item := projection.summary
		if item.Category != "" {
			categories[item.Category] = true
		}
		if category != "" && item.Category != category || filter.State != "" && item.State != filter.State ||
			filter.Risk != "" && item.Risk != filter.Risk || !projection.matches(strings.ToLower(query)) {
			continue
		}
		item.Notes = ""
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b SourcesOpsSiteSummary) int {
		return cmp.Or(cmp.Compare(sourcesOpsSiteSortRank(a), sourcesOpsSiteSortRank(b)),
			cmp.Compare(strings.ToLower(a.Name+a.Origin), strings.ToLower(b.Name+b.Origin)), cmp.Compare(a.Key, b.Key))
	})
	categoryList := make([]string, 0, len(categories))
	for category := range categories {
		categoryList = append(categoryList, category)
	}
	slices.Sort(categoryList)
	return SourcesOpsSiteList{SourcesOpsSitePage: sourcesOpsSitePage(items, filter.SourcesOpsSitePagination),
		GeneratedAt: generated, Categories: categoryList}, nil
}

func (p *sourcesOpsSiteProjection) matches(query string) bool {
	if query == "" {
		return true
	}
	matches := func(value string) bool { return strings.Contains(strings.ToLower(value), query) }
	if matches(p.summary.Name) || matches(p.summary.Origin) || matches(p.summary.Category) {
		return true
	}
	for _, channel := range p.channels {
		if matches(channel.Name) || matches(channel.BaseHost) || strconv.FormatInt(channel.AccountID, 10) == query {
			return true
		}
	}
	for _, wallet := range p.wallets {
		if matches(wallet.Name) || matches(wallet.QueryOrigin) || wallet.ID == query {
			return true
		}
	}
	return false
}

func sourcesOpsSiteSortRank(site SourcesOpsSiteSummary) int {
	if site.State == "archived" {
		return 4
	}
	switch site.Risk {
	case "attention":
		return 0
	case "unverified":
		return 1
	case "clear":
		return 2
	default:
		return 3
	}
}

func (s *AccountOperationsService) GetSourcesOpsSite(ctx context.Context, overview *WalletOverviewService, key string, wallets, channels SourcesOpsSitePagination, rateHours int) (SourcesOpsSiteDetail, error) {
	if !validSourcesOpsSiteKey(key) || !wallets.valid() || !channels.valid() || !ValidWalletRateHours(rateHours) {
		return SourcesOpsSiteDetail{}, ErrSourcesOpsSiteInvalid
	}
	projections, generated, err := s.sourcesOpsSiteProjections(ctx, overview, rateHours)
	if err != nil {
		return SourcesOpsSiteDetail{}, err
	}
	if site := projections[key]; site != nil {
		return SourcesOpsSiteDetail{Site: site.summary, Wallets: sourcesOpsSitePage(site.wallets, wallets),
			Channels: sourcesOpsSitePage(site.channels, channels), GeneratedAt: generated}, nil
	}
	return SourcesOpsSiteDetail{}, ErrSourcesOpsSiteNotFound
}

type SourcesOpsSiteSample struct {
	CheckedAt time.Time `json:"checked_at"`
	Remaining string    `json:"remaining"`
	Unit      string    `json:"unit"`
}

func (s *AccountOperationsService) SourcesOpsSiteHistory(ctx context.Context, overview *WalletOverviewService, key string, asset SourcesOpsSiteAssetKey, page SourcesOpsSitePagination) (SourcesOpsSitePage[SourcesOpsSiteSample], error) {
	if !validSourcesOpsSiteKey(key) || !asset.valid() || !page.valid() {
		return SourcesOpsSitePage[SourcesOpsSiteSample]{}, ErrSourcesOpsSiteInvalid
	}
	projections, now, err := s.sourcesOpsSiteProjections(ctx, overview, 0)
	if err != nil {
		return SourcesOpsSitePage[SourcesOpsSiteSample]{}, err
	}
	site := projections[key]
	if site == nil {
		return SourcesOpsSitePage[SourcesOpsSiteSample]{}, ErrSourcesOpsSiteNotFound
	}
	balance := site.history[asset]
	if balance == nil {
		return sourcesOpsSitePage([]SourcesOpsSiteSample{}, page), nil
	}
	if overview.samples == nil {
		return SourcesOpsSitePage[SourcesOpsSiteSample]{}, ErrSourcesOpsSiteUnavailable
	}
	samples, err := overview.samples.Since(ctx, []int64{balance.sampleAccountID}, now.Add(-walletOverviewWindow))
	if err != nil {
		return SourcesOpsSitePage[SourcesOpsSiteSample]{}, err
	}
	return sourcesOpsSitePage(sourcesOpsSiteSampleSegment(samples, balance, now), page), nil
}

func sourcesOpsSiteSampleSegment(samples []WalletBalanceSample, balance *WalletOverviewBalance, now time.Time) []SourcesOpsSiteSample {
	slices.SortFunc(samples, func(a, b WalletBalanceSample) int { return b.CheckedAt.Compare(a.CheckedAt) })
	result := make([]SourcesOpsSiteSample, 0, len(samples))
	for _, sample := range samples {
		if sample.CheckedAt.After(now) || sample.CheckedAt.Sub(*balance.CheckedAt) > walletOverviewSampleTolerance {
			continue
		}
		if sample.CheckedAt.Before(now.Add(-walletOverviewWindow)) ||
			sample.AccountID != balance.sampleAccountID || sample.Identity != balance.sampleIdentity ||
			sample.BalanceAccountID != balance.balanceAccountID || sample.Unit != balance.Unit ||
			len(result) > 0 && sample.CheckedAt.Equal(result[len(result)-1].CheckedAt) {
			break
		}
		amount, valid := boundedWalletDecimal(sample.Remaining)
		if !valid {
			break
		}
		if len(result) == 0 {
			latest, _ := boundedWalletDecimal(balance.Remaining)
			if sample.CheckedAt.Sub(*balance.CheckedAt).Abs() > walletOverviewSampleTolerance || latest == nil || amount.Cmp(latest) != 0 {
				break
			}
		}
		result = append(result, SourcesOpsSiteSample{CheckedAt: sample.CheckedAt, Remaining: sample.Remaining, Unit: sample.Unit})
	}
	return result
}

func (s *AccountOperationsService) sourcesOpsSiteRequireID(ctx context.Context, id int64) error {
	db, err := s.sourcesOpsSitesDB()
	if err != nil {
		return err
	}
	var exists bool
	err = db.QueryRowContext(ctx, "SELECT true FROM sources_ops_sites WHERE id=$1", id).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSourcesOpsSiteNotFound
	}
	return err
}
