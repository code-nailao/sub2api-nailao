package service

import (
	"strconv"
	"testing"
	"time"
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
	start := now.Add(-6 * time.Hour)
	var samples []WalletBalanceSample
	balance := 100.0
	for i := 0; i <= 36; i++ { // 36 ten-minute gaps = exactly 6h
		at := start.Add(time.Duration(i) * 10 * time.Minute)
		samples = append(samples, WalletBalanceSample{AccountID: 1, CheckedAt: at, Identity: identity, Remaining: formatTestAmount(balance)})
		balance -= 0.5
	}
	// A recharge in the middle must not count as negative burn.
	samples[20].Remaining = formatTestAmount(balance + 40)
	got, ok := estimateMeasuredRate(samples, identity, now)
	if !ok {
		t.Fatal("expected a measured rate")
	}
	if got.perHour <= 0 || got.perHour > 10 {
		t.Fatalf("unexpected measured rate %.3f/hour", got.perHour)
	}
	// Wrong identity and stale points must be excluded.
	if _, ok := estimateMeasuredRate(samples, "other", now); ok {
		t.Fatal("identity mismatch must not produce a measured rate")
	}
	if _, ok := estimateMeasuredRate(samples, identity, now.Add(48*time.Hour)); ok {
		t.Fatal("samples older than 24h must not produce a measured rate")
	}
}

func TestEstimateMeasuredRateNeedsEnoughHistory(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	var samples []WalletBalanceSample
	for i := 0; i < 8; i++ {
		samples = append(samples, WalletBalanceSample{AccountID: 1, CheckedAt: now.Add(-time.Duration(i) * time.Minute), Identity: "i", Remaining: formatTestAmount(float64(100 - i))})
	}
	if _, ok := estimateMeasuredRate(samples, "i", now); ok {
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
			1: {WalletID: "w-flownode"}, 2: {WalletID: "w-flownode"},
			3: {WalletID: "new:src-seed"},
			6: {WalletID: "w-mixed"}, 7: {WalletID: "w-mixed"},
		},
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
	// One dollar per hour for the whole window; measured samples are absent so
	// the usage_logs estimate drives hours remaining.
	hourly := map[int64][]WalletHourlyCost{}
	start := now.Truncate(time.Hour).Add(-72*time.Hour + time.Hour)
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
	if flownode.RateSource != "estimated" || flownode.HoursRemaining == nil {
		t.Fatalf("expected estimated rate and hours, got %+v", flownode)
	}
	if h := *flownode.HoursRemaining; h < 29 || h > 31 {
		t.Fatalf("expected ~30h remaining, got %.2f", h)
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
