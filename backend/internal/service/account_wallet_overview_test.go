package service

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

func overviewTestAccount(id int64, name, baseURL string) *Account {
	return &Account{
		ID: id, Name: name, Platform: "openai", Type: AccountTypeAPIKey, Status: "active",
		Credentials: map[string]any{"api_key": "test-key", "base_url": baseURL},
	}
}

func overviewTestSeries(n int, value float64) []float64 {
	series := make([]float64, n)
	for i := range series {
		series[i] = value
	}
	return series
}

func TestEstimateUsageRateDampsSingleSpike(t *testing.T) {
	series := overviewTestSeries(24, 1)
	series[10] = 1000
	got := estimateUsageRate(series)
	if got.source != "estimated" || got.window != "24h" {
		t.Fatalf("unexpected source/window: %+v", got)
	}
	if got.perHour <= 1 || got.perHour > 2 {
		t.Fatalf("spike should be capped near the median, got %.3f/hour", got.perHour)
	}
}

func TestEstimateUsageRateThinSampleFallsBack(t *testing.T) {
	series := make([]float64, 24)
	series[2], series[9] = 6, 6
	got := estimateUsageRate(series)
	if got.source != "low_sample" {
		t.Fatalf("two active hours must not be treated as a confident estimate: %+v", got)
	}
	if diff := got.perHour - 0.5; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("expected 12/24 per hour, got %.4f", got.perHour)
	}
}

func TestEstimateUsageRateEmpty(t *testing.T) {
	if got := estimateUsageRate(make([]float64, 72)); got.source != "none" || got.perHour != 0 {
		t.Fatalf("expected no usage, got %+v", got)
	}
	if got := estimateUsageRate(nil); got.source != "none" {
		t.Fatalf("expected none for empty series, got %+v", got)
	}
}

func TestEstimateMeasuredRateIgnoresRechargeAndGaps(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	identity := "ident"
	start := now.Add(-370 * time.Minute)
	var samples []WalletBalanceSample
	samples = append(samples, WalletBalanceSample{AccountID: 1, CheckedAt: start.Add(-30 * time.Minute), Identity: identity, Unit: "CNY", Remaining: "200"})
	for i := 0; i <= 37; i++ { // 6 hours of eligible data plus one recharge interval.
		at := start.Add(time.Duration(i) * 10 * time.Minute)
		balance := 100.0 - float64(i)*0.5
		if i >= 20 {
			balance += 40
		}
		samples = append(samples, WalletBalanceSample{AccountID: 1, CheckedAt: at, Identity: identity, Unit: "CNY", Remaining: formatTestAmount(balance)})
	}
	balance := measuredFixtureBalance(samples[len(samples)-1])
	got, ok := estimateMeasuredRate(samples, balance, now, 0)
	if !ok || got.perHour != 3 || got.hours != 6 || got.window != "24h" {
		t.Fatalf("expected only six uninterrupted, non-recharge hours at 3 per hour, got %+v", got)
	}
	// Wrong identity and stale points must be excluded.
	foreign := *balance
	foreign.sampleIdentity = "other"
	if _, ok := estimateMeasuredRate(samples, &foreign, now, 0); ok {
		t.Fatal("identity mismatch must not produce a measured rate")
	}
	if _, ok := estimateMeasuredRate(samples, balance, now.Add(48*time.Hour), 0); ok {
		t.Fatal("stale balances must not produce a measured rate")
	}
}

func TestEstimateMeasuredRateNeedsEnoughHistory(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	var samples []WalletBalanceSample
	for i := 0; i < 8; i++ {
		samples = append(samples, WalletBalanceSample{AccountID: 1, CheckedAt: now.Add(-time.Duration(i) * time.Minute), Identity: "i", Unit: "CNY", Remaining: formatTestAmount(float64(100 - i))})
	}
	if _, ok := estimateMeasuredRate(samples, measuredFixtureBalance(samples[0]), now, 0); ok {
		t.Fatal("a few minutes of samples cannot establish a rate")
	}
}

func formatTestAmount(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func TestSuggestWalletNameLegacySuffix(t *testing.T) {
	members := []*Account{
		{Name: "上游 Codex Pro - 0.045 - 100 - flownode"},
		{Name: "上游 Codex Pro - 0.05 - 200 - flownode"},
	}
	if got := suggestWalletName(members); got != "flownode" {
		t.Fatalf("expected flownode, got %q", got)
	}
}

func TestSuggestWalletNameAvoidsGenericWords(t *testing.T) {
	members := []*Account{{Name: "上游 Alpha"}, {Name: "上游 Beta"}}
	if got := suggestWalletName(members); got != "" {
		t.Fatalf("generic shared words are not a site name, got %q", got)
	}
}

func TestWalletSiteOf(t *testing.T) {
	a := overviewTestAccount(1, "x", "https://sub2.example-owner.test/v1")
	host, label, ip := walletSiteOf(a)
	if host != "sub2.example-owner.test" || label != "example-owner" || ip {
		t.Fatalf("unexpected site split: %q %q %v", host, label, ip)
	}
	b := overviewTestAccount(2, "y", "http://203.0.113.10:3000")
	host, label, ip = walletSiteOf(b)
	if !ip || host != "203.0.113.10" || label != host {
		t.Fatalf("IP hosts must be recognized: %q %q %v", host, label, ip)
	}
}

func TestBuildWalletOverviewRowsAndUrgency(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	rep := overviewTestAccount(1, "上游 Codex Pro - 0.045 - 100 - flownode", "https://api.flownode.example/v1")
	friend := overviewTestAccount(2, "上游 Codex Pro - 0.045 - 200 - flownode", "https://api.flownode.example/v1")
	portalRep := overviewTestAccount(3, "上游 Gemini - 0.45 - 100 - 种豆", "https://api.seed.example/v1")
	siteA := overviewTestAccount(4, "site-a one", "https://api.same-site.example/v1")
	siteB := overviewTestAccount(5, "site-a two", "https://sub.same-site.example/v1")
	ipMember := overviewTestAccount(6, "ip one", "http://198.51.100.7:8080")
	domainMember := overviewTestAccount(7, "domain one", "https://api.mixed.example/v1")
	checked := now.Add(-time.Minute)
	registry := WalletRegistry{
		Profiles: map[string]ManagedWallet{
			"w-flownode": {ID: "w-flownode", Name: "上游 Codex Pro - 0.045 - 100 - flownode", Provider: "sub", RepresentativeID: 1,
				Alert: WalletAlertRule{Enabled: true, Threshold: "40", Unit: "USD"}},
			"new:src-seed": {ID: "new:src-seed", Name: "种豆", Provider: "new", SourceID: "src-seed", RepresentativeID: 3,
				Alert: WalletAlertRule{Enabled: true, Threshold: "20", Unit: "USD"}},
			"w-mixed": {ID: "w-mixed", Name: "mixed", Provider: "sub", RepresentativeID: 6},
		},
		Members: map[int64]WalletMember{
			1: {WalletID: "w-flownode", Identity: AccountWalletIdentity(rep)},
			2: {WalletID: "w-flownode", Identity: AccountWalletIdentity(friend)},
			3: {WalletID: "new:src-seed", Identity: AccountWalletIdentity(portalRep)},
			6: {WalletID: "w-mixed"}, 7: {WalletID: "w-mixed"},
		},
		PortalSeenAt: now,
		Sources: map[string]PortalWalletSource{
			"src-seed": {ID: "src-seed", Name: "种豆", AccountID: 3, Status: "ready",
				LastBalance: &struct {
					AccountID int64     `json:"account_id"`
					Remaining string    `json:"remaining"`
					Unit      string    `json:"unit"`
					CheckedAt time.Time `json:"checked_at"`
				}{AccountID: 3, Remaining: "12.5", Unit: "USD", CheckedAt: checked}},
		},
	}
	snapshots := []AccountWalletSnapshot{{
		AccountID: 1, Identity: AccountWalletIdentity(rep),
		Value: AccountWallet{Status: "ready", Remaining: "30", Unit: "USD", CheckedAt: &checked},
	}}
	// Account costs are a reference even when a wallet balance is available.
	hourly := map[int64][]WalletHourlyCost{}
	start := now.Add(-72 * time.Hour)
	for i := 0; i < 72; i++ {
		hourly[1] = append(hourly[1], WalletHourlyCost{AccountID: 1, Bucket: start.Add(time.Duration(i) * time.Hour), Cost: 1})
	}

	overview := BuildWalletOverview(walletOverviewInput{
		Now: now, Accounts: []*Account{rep, friend, portalRep, siteA, siteB, ipMember, domainMember},
		Registry: registry, Snapshots: snapshots, Hourly: hourly,
		Requests: map[int64]int64{1: 10, 2: 5},
	})

	if overview.Summary.Total != 4 { // flownode, seed, mixed, same-site
		t.Fatalf("expected 4 rows, got %d: %+v", overview.Summary.Total, overview.Summary)
	}
	byName := map[string]WalletOverviewRow{}
	for _, row := range overview.Rows {
		byName[row.Name] = row
	}

	flownode, ok := byName["上游 Codex Pro - 0.045 - 100 - flownode"]
	if !ok {
		t.Fatalf("missing flownode row: %+v", overview.Rows)
	}
	if flownode.Kind != "wallet" || flownode.Balance == nil || flownode.Balance.Remaining != "30" {
		t.Fatalf("unexpected representative balance: %+v", flownode.Balance)
	}
	if flownode.RateSource != "estimated" || flownode.RatePerHour == nil || *flownode.RatePerHour != 1 || flownode.HoursRemaining != nil {
		t.Fatalf("expected account cost reference without runway, got %+v", flownode)
	}
	if !flownode.BelowThreshold {
		t.Fatal("30 USD is at or below the 40 USD alert threshold")
	}
	if !flownode.NameStale || flownode.SuggestedName != "flownode" {
		t.Fatalf("legacy wallet name should be flagged with a suggestion: %q %v", flownode.SuggestedName, flownode.NameStale)
	}
	if flownode.Requests24h != 15 {
		t.Fatalf("requests should sum members, got %d", flownode.Requests24h)
	}

	seed, ok := byName["种豆"]
	if !ok {
		t.Fatalf("missing portal wallet row: %+v", overview.Rows)
	}
	if seed.Balance == nil || seed.Balance.Source != "portal" || seed.Balance.Remaining != "12.5" {
		t.Fatalf("portal balance should come from the sync source: %+v", seed.Balance)
	}
	if !seed.BelowThreshold {
		t.Fatal("12.5 is at or below the 20 USD threshold")
	}

	sameSite, ok := byName["same-site"]
	if !ok {
		t.Fatalf("missing candidate row: %+v", overview.Rows)
	}
	if sameSite.Kind != "candidate" || len(sameSite.Members) != 2 {
		t.Fatalf("same-host unbound accounts should be one candidate: %+v", sameSite)
	}
	if !containsString(sameSite.Reasons, "same_site_not_merged") {
		t.Fatalf("candidate should explain why it is not merged: %v", sameSite.Reasons)
	}

	mixed, ok := byName["mixed"]
	if !ok {
		t.Fatalf("missing mixed wallet row: %+v", overview.Rows)
	}
	if mixed.Kind != "wallet" || len(mixed.Members) != 2 {
		t.Fatalf("unexpected mixed wallet: %+v", mixed)
	}

	// A row known to run out inside 24h outranks rows whose status is merely
	// unknown; both categories outrank comfortable rows.
	if overview.Rows[len(overview.Rows)-1].Kind == "wallet" && overview.Rows[len(overview.Rows)-1].HoursRemaining != nil &&
		*overview.Rows[len(overview.Rows)-1].HoursRemaining < 24 {
		t.Fatalf("urgent wallet sorted last: %+v", overview.Rows)
	}
}

func TestBuildWalletOverviewIPAliasGroupsLooseAccounts(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	ipMember := overviewTestAccount(6, "ip one", "http://198.51.100.7:8080")
	domainMember := overviewTestAccount(7, "domain one", "https://api.mixed.example/v1")
	ipLoose := overviewTestAccount(8, "loose ip", "http://198.51.100.7:8080")
	domainLoose := overviewTestAccount(9, "loose domain", "https://api.mixed.example/v1")
	registry := WalletRegistry{
		Profiles: map[string]ManagedWallet{"w-mixed": {ID: "w-mixed", Name: "mixed", Provider: "sub", RepresentativeID: 6}},
		Members:  map[int64]WalletMember{6: {WalletID: "w-mixed"}, 7: {WalletID: "w-mixed"}},
	}
	overview := BuildWalletOverview(walletOverviewInput{Now: now, Accounts: []*Account{ipMember, domainMember, ipLoose, domainLoose}, Registry: registry})
	if len(overview.Rows) != 2 {
		t.Fatalf("verified wallet hosts should keep loose accounts together: %+v", overview.Rows)
	}
	var candidate *WalletOverviewRow
	for i := range overview.Rows {
		if overview.Rows[i].Kind == "candidate" {
			candidate = &overview.Rows[i]
		}
	}
	if candidate == nil || len(candidate.Members) != 2 {
		t.Fatalf("expected a two-member candidate, got %+v", overview.Rows)
	}
	if candidate.Name != "mixed" || candidate.IPOnly {
		t.Fatalf("alias group should use the domain label, got %q ip_only=%v", candidate.Name, candidate.IPOnly)
	}
}

func containsString(list []string, wanted string) bool {
	for _, v := range list {
		if v == wanted {
			return true
		}
	}
	return false
}

func TestBuildWalletOverviewExposesGroupsAndDisplayName(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	first := overviewTestAccount(1, "first", "https://api.grouped.example/v1")
	first.GroupIDs = []int64{9, 3}
	first.Schedulable = true
	second := overviewTestAccount(2, "second", "https://sub.grouped.example/v1")
	second.GroupIDs = []int64{3}
	second.Schedulable = false
	registry := WalletRegistry{
		DisplayNames: map[string]WalletDisplayName{"site:grouped": {Name: "自建上游"}},
	}
	overview := BuildWalletOverview(walletOverviewInput{Now: now, Accounts: []*Account{second, first}, Registry: registry})
	if len(overview.Rows) != 1 {
		t.Fatalf("expected one candidate row, got %+v", overview.Rows)
	}
	row := overview.Rows[0]
	if row.Name != "自建上游" || row.NameStale {
		t.Fatalf("display name should win and stay tidy: %q stale=%v", row.Name, row.NameStale)
	}
	if len(row.GroupIDs) != 2 || row.GroupIDs[0] != 3 || row.GroupIDs[1] != 9 {
		t.Fatalf("row groups must be a sorted union, got %v", row.GroupIDs)
	}
	if len(row.Members) != 2 || row.Members[0].AccountID != 1 {
		t.Fatalf("members should be sorted by account id: %+v", row.Members)
	}
	if len(row.Members[0].GroupIDs) != 2 || !row.Members[0].Schedulable {
		t.Fatalf("member groups and schedulable flag missing: %+v", row.Members[0])
	}
	if row.Members[1].Schedulable || len(row.Members[1].GroupIDs) != 1 {
		t.Fatalf("disabled member must stay unschedulable: %+v", row.Members[1])
	}
}

func TestWalletOverviewMemberSeparatesSchedulingSwitchFromEligibility(t *testing.T) {
	resetAt := time.Now().Add(time.Hour)
	for _, tc := range []struct {
		name        string
		enabled     bool
		resetAt     *time.Time
		schedulable bool
	}{
		{name: "manually suspended"},
		{name: "enabled but rate limited", enabled: true, resetAt: &resetAt},
		{name: "eligible for scheduling", enabled: true, schedulable: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := overviewTestAccount(1, "Channel fixture", "https://upstream.example/v1")
			a.Schedulable = tc.enabled
			a.RateLimitResetAt = tc.resetAt
			members := walletOverviewMembers([]*Account{a}, nil)
			payload, err := json.Marshal(members[0])
			if err != nil {
				t.Fatal(err)
			}
			var member struct {
				Status            string `json:"status"`
				SchedulingEnabled *bool  `json:"scheduling_enabled"`
				Schedulable       *bool  `json:"schedulable"`
			}
			if err := json.Unmarshal(payload, &member); err != nil {
				t.Fatal(err)
			}
			if member.Status != StatusActive || member.SchedulingEnabled == nil || *member.SchedulingEnabled != tc.enabled ||
				member.Schedulable == nil || *member.Schedulable != tc.schedulable {
				t.Fatalf("expected active channel with scheduling_enabled=%t and schedulable=%t, got %s", tc.enabled, tc.schedulable, payload)
			}
		})
	}
}

type overviewRenameAccounts struct {
	AccountRepository
	accounts []Account
}

func (s *overviewRenameAccounts) ListAllWithFilters(context.Context, string, string, string, string, int64, string) ([]Account, error) {
	return s.accounts, nil
}

type overviewRenameRegistry struct {
	state WalletRegistry
}

func (s *overviewRenameRegistry) Read(context.Context) (WalletRegistry, error) {
	return s.state, nil
}

func (s *overviewRenameRegistry) Change(_ context.Context, change func(*WalletRegistry) error) error {
	return change(&s.state)
}

func (s *overviewRenameRegistry) ChangeMetadata(ctx context.Context, change func(*WalletRegistry) error) error {
	return s.Change(ctx, change)
}

type overviewRenameSnapshots struct {
	AccountWalletSnapshotRepository
	listed bool
}

func (s *overviewRenameSnapshots) List(context.Context) ([]AccountWalletSnapshot, error) {
	s.listed = true
	return nil, nil
}

type overviewRenameStatistics struct {
	UsageLogRepository
	AccountWalletSamplesRepository
	queried bool
}

func (s *overviewRenameStatistics) Since(context.Context, []int64, time.Time) ([]WalletBalanceSample, error) {
	s.queried = true
	return nil, nil
}

func (s *overviewRenameStatistics) GetAccountHourlyCosts(context.Context, []int64, time.Time, time.Time) ([]WalletHourlyCost, error) {
	s.queried = true
	return nil, nil
}

func (s *overviewRenameStatistics) GetAccountWindowStatsBatch(context.Context, []int64, time.Time) (map[int64]*usagestats.AccountStats, error) {
	s.queried = true
	return nil, nil
}

func TestWalletOverviewRenameWalletAndUnmergedRow(t *testing.T) {
	member := overviewTestAccount(1, "wallet member", "https://api.renamed.example/v1")
	loose := overviewTestAccount(2, "loose", "https://api.loose.example/v1")
	original := ManagedWallet{ID: "w-1", Revision: 4, Name: "Old - format", Provider: "sub", RepresentativeID: 1,
		Alert: WalletAlertRule{Enabled: true, Threshold: "10", Unit: "USD"}, Alarm: WalletAlarm{Low: true}, UpdatedBy: 1}
	memberBefore := WalletMember{WalletID: original.ID, Identity: AccountWalletIdentity(member), Revision: 2}
	delivery := WalletDelivery{ID: "queued", WalletID: original.ID, WalletRevision: original.Revision, Status: "pending"}
	registry := &overviewRenameRegistry{state: WalletRegistry{
		Profiles:   map[string]ManagedWallet{original.ID: original},
		Members:    map[int64]WalletMember{member.ID: memberBefore},
		Deliveries: map[string]WalletDelivery{delivery.ID: delivery},
	}}
	svc := NewWalletOverviewService(&overviewRenameAccounts{accounts: []Account{*member, *loose}}, registry, &overviewRenameSnapshots{}, nil, nil)
	ctx := context.Background()

	if err := svc.Rename(ctx, "w-1", "新钱包", 42); err != nil {
		t.Fatalf("rename wallet: %v", err)
	}
	profile := registry.state.Profiles["w-1"]
	if !reflect.DeepEqual(profile, original) || registry.state.Members[member.ID] != memberBefore || registry.state.Deliveries[delivery.ID] != delivery {
		t.Fatal("wallet rename must leave the profile, members and queued notifications unchanged")
	}
	if alias := registry.state.DisplayNames[original.ID]; alias.Name != "新钱包" || alias.UpdatedBy != 42 || alias.UpdatedAt.IsZero() {
		t.Fatalf("shared wallet alias not recorded: %+v", alias)
	}

	overview, err := svc.Get(ctx, time.Now().UTC())
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	var looseKey string
	for _, row := range overview.Rows {
		if row.Kind == "wallet" {
			if row.Name != "新钱包" || row.NameStale {
				t.Fatalf("shared wallet alias should be visible without a stale-name hint: %q, stale=%v", row.Name, row.NameStale)
			}
		} else {
			looseKey = row.Key
		}
	}
	if looseKey == "" {
		t.Fatalf("missing unmerged row: %+v", overview.Rows)
	}
	if err := svc.Rename(ctx, looseKey, "散号", 42); err != nil {
		t.Fatalf("rename unmerged row: %v", err)
	}
	overview, err = svc.Get(ctx, time.Now().UTC())
	if err != nil {
		t.Fatalf("overview after alias: %v", err)
	}
	found := false
	for _, row := range overview.Rows {
		if row.Key == looseKey {
			found = true
			if row.Name != "散号" {
				t.Fatalf("display name override not applied: %q", row.Name)
			}
		}
	}
	if !found {
		t.Fatalf("aliased row disappeared: %+v", overview.Rows)
	}
	if err := svc.Rename(ctx, looseKey, "  ", 42); !errors.Is(err, ErrWalletSetup) {
		t.Fatalf("blank names must be rejected, got %v", err)
	}
	if err := svc.Rename(ctx, "site:missing", "x", 42); !errors.Is(err, ErrWalletRowNotFound) {
		t.Fatalf("unknown keys must be rejected, got %v", err)
	}
}

func TestWalletOverviewRenameSurvivesSavingWalletSettings(t *testing.T) {
	manager, registry, _, _ := managedWalletFixture(t)
	ctx := context.Background()
	// Model an operator with a settings form opened before the rename.
	draft := WalletSettingsInput{Name: "Configured wallet", Provider: "sub", RepresentativeID: 1, Members: []int64{1, 2}, ConfirmShared: true}
	profile, err := manager.Save(ctx, 1, 1, draft)
	if err != nil {
		t.Fatalf("create wallet: %v", err)
	}
	draft.ID, draft.Revision = profile.ID, profile.Revision
	accounts, err := manager.Accounts.GetByIDs(ctx, draft.Members)
	if err != nil {
		t.Fatalf("load wallet members: %v", err)
	}
	serviceAccounts := &overviewRenameAccounts{accounts: []Account{*accounts[0], *accounts[1]}}
	svc := NewWalletOverviewService(serviceAccounts, registry, &overviewRenameSnapshots{}, nil, nil)
	// This display label is valid in characters but exceeds the settings field's old byte limit.
	name := strings.Repeat("名称", 80)
	if err := svc.Rename(ctx, profile.ID, name, 2); err != nil {
		t.Fatalf("rename: %v", err)
	}
	view, err := manager.View(ctx, 1)
	if err != nil {
		t.Fatalf("load settings after a long display label: %v", err)
	}
	if view.Wallet.Name != draft.Name {
		t.Error("a long display label must not leak into the separately validated settings name")
	}
	// The already open form uses its original revision and name.
	saved, err := manager.Save(ctx, 1, 1, draft)
	if err != nil {
		t.Fatalf("save the existing settings draft: %v", err)
	}
	if saved.Name != draft.Name {
		t.Fatal("saving a settings draft must retain its configured name")
	}
	overview, err := svc.Get(ctx, time.Now().UTC())
	if err != nil || len(overview.Rows) != 1 || overview.Rows[0].Name != name {
		t.Fatal("saving wallet settings must not replace the separately saved overview label")
	}
}

func TestWalletOverviewRenameDoesNotReadSnapshotsOrStatistics(t *testing.T) {
	member := overviewTestAccount(1, "wallet member", "https://api.grouped.example/v1")
	ip := overviewTestAccount(2, "wallet alias member", "http://192.0.2.9")
	loose := overviewTestAccount(3, "loose", "http://192.0.2.9")
	registry := &overviewRenameRegistry{state: WalletRegistry{
		Profiles: map[string]ManagedWallet{"w-1": {ID: "w-1", Revision: 4, Name: "original"}},
		Members:  map[int64]WalletMember{1: {WalletID: "w-1"}, 2: {WalletID: "w-1"}},
	}}
	snapshots := &overviewRenameSnapshots{}
	stats := &overviewRenameStatistics{}
	svc := NewWalletOverviewService(&overviewRenameAccounts{accounts: []Account{*member, *ip, *loose}}, registry, snapshots, stats, stats)
	ctx := context.Background()

	if err := svc.Rename(ctx, "w-1", "Renamed wallet", 1); err != nil {
		t.Fatalf("rename wallet: %v", err)
	}
	const siteKey = "site:grouped.example"
	if err := svc.Rename(ctx, siteKey, "Renamed candidate", 1); err != nil {
		t.Fatalf("rename unmerged row by its visible alias key: %v", err)
	}
	if got := registry.state.DisplayNames[siteKey].Name; got != "Renamed candidate" {
		t.Fatalf("unexpected saved name: %q", got)
	}
	registry.state.Members[3] = WalletMember{WalletID: "w-1"}
	if err := svc.Rename(ctx, siteKey, "Obsolete candidate", 1); !errors.Is(err, ErrWalletRowNotFound) {
		t.Fatalf("a now-merged row must not be renamed: %v", err)
	}
	if snapshots.listed || stats.queried {
		t.Fatal("changing a name must not depend on snapshots or usage statistics")
	}
}

func TestWalletOverviewUsesEffectiveQuerySite(t *testing.T) {
	member := func(id int64, raw string) *Account {
		return &Account{ID: id, Credentials: map[string]any{"base_url": "https://api.example/v1"},
			Extra: map[string]any{AccountWalletConfigExtraKey: map[string]any{"url": raw}}}
	}
	accounts := []*Account{member(1, "https://first.example/v1"), member(2, "https://wallet.example/v1")}
	profile := &ManagedWallet{Provider: "sub", RepresentativeID: 2}
	if got := walletOverviewQueryURL(accounts, profile, WalletRegistry{}); got != "https://wallet.example" {
		t.Fatalf("wrong representative site: %q", got)
	}
	accounts[1] = member(2, "")
	if got := walletOverviewQueryURL(accounts, profile, WalletRegistry{}); got != "https://api.example" {
		t.Fatalf("automatic queries must link the representative's effective origin: %q", got)
	}
	for _, raw := range []string{"https://192.0.2.1/v1", "https://[2001:db8::1]/v1", "http://wallet.example/v1", "https://user:secret@wallet.example", "https://wallet.example?token=secret", "https://wallet.example/api/v2"} {
		account := member(2, "")
		account.Credentials["base_url"] = raw
		if got := walletOverviewQueryURL([]*Account{accounts[0], account}, profile, WalletRegistry{}); got != "" {
			t.Fatalf("must not guess another member's site or expose an unsafe automatic URL: %q", got)
		}
	}
	for _, unsafe := range []string{"https://user:secret@wallet.example", "https://wallet.example?token=secret", "javascript:alert(1)", "http://127.0.0.1"} {
		if got := walletOverviewQueryURL([]*Account{member(1, unsafe)}, nil, WalletRegistry{}); got != "" {
			t.Fatalf("unsafe link escaped: %q", got)
		}
	}
	external := &ManagedWallet{Provider: "new", SourceID: "source"}
	registry := WalletRegistry{Sources: map[string]PortalWalletSource{"source": {Origin: "https://portal.example"}}}
	if got := walletOverviewQueryURL(accounts, external, registry); got != "https://portal.example" {
		t.Fatalf("wrong source site: %q", got)
	}
	site := walletTestHTTPOrigin
	registry.Sources["source"] = PortalWalletSource{Origin: site}
	if got := walletOverviewQueryURL(accounts, external, registry); got != site {
		t.Fatalf("lost the New API source origin: %q", got)
	}
	accounts[1] = member(2, site+"/v1")
	if got := walletOverviewQueryURL(accounts, profile, registry); got != site {
		t.Fatalf("lost the custom Sub origin: %q", got)
	}
}

func TestWalletExplicitRateWindowAndMemberSum(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	a := overviewTestAccount(1, "a", "https://site.example")
	b := overviewTestAccount(2, "b", "https://site.example")
	series := make([]float64, 72)
	for i := range series {
		series[i] = 1
	}
	for i := 66; i < 72; i++ {
		series[i] = 4
	}
	hourly := map[int64][]float64{1: series, 2: overviewTestSeries(72, 2)}
	for _, tc := range []struct {
		hours int
		want  float64
	}{{1, 6}, {6, 6}, {24, 3.75}, {72, 3.25}} {
		rate, unit, _, window, _ := walletRate([]*Account{a, b}, nil, walletOverviewInput{Now: now, RateHours: tc.hours}, hourly)
		if rate == nil || *rate != tc.want || unit != "USD" || window != strconv.Itoa(tc.hours)+"h" {
			t.Fatalf("window %d: rate=%v window=%s", tc.hours, rate, window)
		}
	}
	if result := estimateWindowRate([]float64{10, 0}, 1); result.source != "none" {
		t.Fatal("explicit window must not fall back to older usage")
	}
	if ValidWalletRateHours(2) || ValidWalletRateHours(-1) || ValidWalletRateHours(1000) {
		t.Fatal("unsupported window accepted")
	}
}

func TestWalletMeasuredRateRespectsSelectedWindow(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	samples := []WalletBalanceSample{}
	for i := 0; i <= 48; i++ {
		samples = append(samples, WalletBalanceSample{AccountID: 1, Identity: "fixture", Unit: "CNY", Remaining: strconv.Itoa(100 - i), CheckedAt: now.Add(-time.Duration(48-i) * 15 * time.Minute)})
	}
	balance := measuredFixtureBalance(samples[len(samples)-1])
	wide, ok := estimateMeasuredRate(samples, balance, now, 24)
	if !ok || wide.hours != 12 {
		t.Fatal("24h window should retain all available samples")
	}
	narrow, ok := estimateMeasuredRate(samples, balance, now, 6)
	if !ok || narrow.hours != 6 || narrow.window != "6h" {
		t.Fatal("6h window includes out-of-window samples")
	}
}

func TestWalletUsageRateIsReferenceRegardlessOfBalanceUnit(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 5, 0, 0, time.UTC)
	account := overviewTestAccount(1, "fixture", "https://wallet.example")
	identity := AccountWalletIdentity(account)
	for _, unit := range []string{"USD", "CNY", "TOKENS", ""} {
		snapshot := AccountWalletSnapshot{AccountID: account.ID, Identity: identity,
			Value: AccountWallet{Status: "ready", Remaining: "12", Unit: unit, CheckedAt: &now}}
		overview := BuildWalletOverview(walletOverviewInput{Now: now, RateHours: 1, Accounts: []*Account{account},
			Snapshots: []AccountWalletSnapshot{snapshot},
			Hourly:    map[int64][]WalletHourlyCost{account.ID: {{AccountID: account.ID, Bucket: now.Add(-time.Hour), Cost: 2}}},
		})
		row := overview.Rows[0]
		if row.RateUnit != "USD" || row.RatePerHour == nil || *row.RatePerHour != 2 || row.Cost1h != 2 {
			t.Fatalf("wallet unit %q must retain USD usage: %+v", unit, row)
		}
		if row.HoursRemaining != nil || overview.Summary.Urgent != 0 {
			t.Fatalf("the cost reference must not produce runway or urgency, even when the units match: %+v", row)
		}
	}
}

func TestWalletMeasuredRateDoesNotBridgeChangedUnitsOrWallets(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 5, 0, 0, time.UTC)
	var samples []WalletBalanceSample
	for i := 0; i <= 72; i++ {
		samples = append(samples, WalletBalanceSample{AccountID: 1, Identity: "fixture", Unit: "CNY", BalanceAccountID: 5,
			Remaining: strconv.Itoa(500 - i), CheckedAt: now.Add(-time.Duration(72-i) * 5 * time.Minute)})
	}
	balance := measuredFixtureBalance(samples[len(samples)-1])
	if rate, ok := estimateMeasuredRate(samples, balance, now, 24); !ok || rate.perHour != 12 {
		t.Fatalf("consistent samples must estimate CNY usage: %+v", rate)
	}
	otherUnit := *balance
	otherUnit.Unit = "USD"
	if _, ok := estimateMeasuredRate(samples, &otherUnit, now, 24); ok {
		t.Fatal("samples must match the displayed balance unit")
	}
	otherWallet := *balance
	otherWallet.balanceAccountID = 8
	if _, ok := estimateMeasuredRate(samples, &otherWallet, now, 24); ok {
		t.Fatal("samples from a different upstream wallet must not be used")
	}
	for _, tc := range []struct {
		name   string
		change func(*WalletBalanceSample)
	}{
		{"changed unit", func(s *WalletBalanceSample) { s.Unit = "USD" }},
		{"changed upstream wallet", func(s *WalletBalanceSample) { s.BalanceAccountID = 8 }},
		{"invalid amount", func(s *WalletBalanceSample) { s.Remaining = "NaN" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := append([]WalletBalanceSample(nil), samples...)
			tc.change(&changed[35])
			if _, ok := estimateMeasuredRate(changed, balance, now, 24); ok {
				t.Fatal("a mismatched reading must break the chain, leaving less than six valid measured hours")
			}
		})
	}
}
