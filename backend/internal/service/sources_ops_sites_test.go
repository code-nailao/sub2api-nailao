package service

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSourcesOpsSiteOriginAndMutationValidation(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{"HTTPS://Tenant.Site.Example:0443/", "https://tenant.site.example"},
		{"https://tenant.site.example:9443", "https://tenant.site.example:9443"},
		{"https://其他.site.example", "https://xn--8mqu7d.site.example"},
	} {
		origin, err := normalizeSourcesOpsSiteOrigin(test.input, false)
		require.NoError(t, err, test.input)
		require.Equal(t, test.want, origin)
	}
	for _, raw := range []string{
		"//site.example", "mailto:person@site.example", "https://person@site.example", "https://site.example:",
		"https://site.example:0", "https://site.example:65536", "https://site.example/other", "https://site.example/v1",
		"https://site.example/\x00", "https://site.example/%2fv1", "https://site.example/?",
		"https://site.example/#fragment", "https://site.example\\@different.example",
		"https://127.0.0.1", "https://127.1", "https://0x7f.0.0.1", "https://127.0.0.0x1",
		"https://[::1]", "https://auth.localhost", "http://site.example",
	} {
		_, err := normalizeSourcesOpsSiteOrigin(raw, false)
		require.ErrorIs(t, err, ErrSourcesOpsSiteOrigin, raw)
	}
	fromQuery, err := normalizeSourcesOpsSiteOrigin("https://tenant.site.example/v1/", true)
	require.NoError(t, err)
	require.Equal(t, "https://tenant.site.example", fromQuery)

	normalized, err := normalizeSourcesOpsSiteFields(SourcesOpsSiteFields{
		Name: "  示例  ", Origin: "https://fixture.example/", Category: "  分类 ", Notes: " 一行\n二行 ",
	})
	require.NoError(t, err)
	require.Equal(t, SourcesOpsSiteFields{Name: "示例", Origin: "https://fixture.example", Category: "分类", Notes: "一行\n二行"}, normalized)
	_, err = normalizeSourcesOpsSiteFields(SourcesOpsSiteFields{Name: "bad\x00", Origin: "https://fixture.example"})
	require.ErrorIs(t, err, ErrSourcesOpsSiteInvalid)

	require.True(t, (SourcesOpsSiteAssetKey{Kind: "wallet", Key: "sub:fixture-a"}).valid())
	require.True(t, (SourcesOpsSiteAssetKey{Kind: "wallet", Key: "new:fixture-b"}).valid())
	require.False(t, (SourcesOpsSiteAssetKey{Kind: "account", Key: "01"}).valid())
	require.False(t, (SourcesOpsSiteAssetKey{Kind: "account", Key: "-1"}).valid())
	require.False(t, (SourcesOpsSiteAssetKey{Kind: "wallet", Key: "sub:bad/path"}).valid())
	require.False(t, SourcesOpsSitePagination{Page: 1, Size: 51}.valid())
	require.False(t, SourcesOpsSitePagination{Page: 100_001, Size: 20}.valid())
}

func TestSourcesOpsSiteProjectionKeepsWalletsAndChannelsIndependentlyClassified(t *testing.T) {
	now := time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC)
	member := func(id int64, name string, available bool) WalletOverviewMember {
		return WalletOverviewMember{AccountID: id, Name: name, Schedulable: available}
	}
	balance := func(id int64, unit, amount string) *WalletOverviewBalance {
		return &WalletOverviewBalance{Remaining: amount, Unit: unit, Status: "ready", Source: "automatic", CheckedAt: &now,
			sampleAccountID: id, sampleIdentity: "internal-sample-marker"}
	}
	measured := func(id, origin, unit, window string, value float64, ratio string, balance *WalletOverviewBalance, members ...WalletOverviewMember) WalletOverviewRow {
		return WalletOverviewRow{Kind: "wallet", WalletID: id, Key: id, Name: id, QueryURL: origin, Members: members,
			Balance: balance, RateSource: "measured", RatePerHour: &value, RatePerHourFraction: ratio, RateUnit: unit, RateWindow: window}
	}
	lastSuccess := now.Add(-time.Hour)
	failure := balance(5, "USD", "22")
	failure.Status, failure.Error, failure.CheckedAt = "error", "raw-upstream-error-marker", &lastSuccess
	rows := []WalletOverviewRow{
		measured("sub:first", "https://primary.site.example", "USD", "6h", 0.1, "1/10", balance(1, "USD", "0"), member(1, "first", true), member(2, "explicit override", true)),
		measured("sub:second", "https://primary.site.example:443", "USD", "6h", 0.2, "1/5", balance(3, "USD", "12.34000001"), member(3, "second", true)),
		measured("sub:third", "https://primary.site.example", "credits", "24h", 0.3, "3/10", balance(4, "credits", "5"), member(4, "third", true)),
		measured("sub:stale", "https://primary.site.example", "USD", "6h", 100, "100/1", failure, member(5, "stale", false)),
		measured("sub:different", "https://tenant.site.example:9443", "USD", "6h", 12, "12/1", balance(6, "USD", "1"), member(6, "different", true)),
		{Kind: "candidate", Key: "candidate", QueryURL: "https://primary.site.example", Members: []WalletOverviewMember{member(7, "candidate owner", true), member(8, "other candidate", true)}, Balance: balance(7, "USD", "999")},
		{Kind: "wallet", WalletID: "sub:changed", Key: "sub:changed", QueryURL: "https://primary.site.example", Members: []WalletOverviewMember{member(9, "identity changed", true)},
			Balance: &WalletOverviewBalance{Status: "rebind_required", Source: "automatic"}},
	}
	catalog := sourcesOpsSiteCatalog{
		sites: []SourcesOpsSite{
			{ID: 1, State: "active", SourcesOpsSiteFields: SourcesOpsSiteFields{Name: "Primary", Origin: "https://primary.site.example"}},
			{ID: 2, State: "active", SourcesOpsSiteFields: SourcesOpsSiteFields{Name: "Manual", Origin: "https://manual.site.example"}},
		},
		owners: map[SourcesOpsSiteAssetKey]int64{
			{Kind: "wallet", Key: "sub:first"}: 1,
			{Kind: "account", Key: "2"}:        2,
			{Kind: "account", Key: "10"}:       2,
		},
	}
	extra := &Account{ID: 10, Name: "non-wallet account", Status: StatusActive, Schedulable: true}
	projections := projectSourcesOpsSites(catalog, WalletOverview{GeneratedAt: now, Rows: rows}, []*Account{extra})
	primary := projections["site:1"]
	require.Equal(t, 4, primary.summary.WalletCount)
	require.Equal(t, 4, primary.summary.ChannelCount)
	require.Equal(t, "attention", primary.summary.Risk)
	require.Equal(t, 1, primary.summary.UnknownWallets)
	require.Equal(t, 1, primary.summary.UnavailableChannels)
	require.Len(t, primary.summary.Rates, 2)
	require.Equal(t, SourcesOpsSiteRate{PerHour: 0.3, Unit: "USD", Window: "6h", WalletCount: 2}, primary.summary.Rates[0])
	require.Equal(t, "credits", primary.summary.Rates[1].Unit)
	require.Equal(t, "0", primary.wallets[0].Balance.Remaining)
	require.Len(t, primary.wallets[0].Members, 2)
	require.True(t, primary.wallets[0].Explicit)
	require.True(t, primary.matches("second"))

	manual := projections["site:2"]
	require.Zero(t, manual.summary.WalletCount)
	require.Equal(t, 2, manual.summary.ChannelCount)
	require.Equal(t, "sub:first", manual.channels[0].WalletID)
	require.True(t, manual.channels[0].Explicit)
	require.False(t, manual.channels[1].WalletSupported)
	require.Equal(t, 1, projections["origin:https://tenant.site.example:9443"].summary.WalletCount)
	pending := projections[sourcesOpsSiteUnassigned]
	require.Equal(t, 1, pending.summary.WalletCount)
	require.Equal(t, 3, pending.summary.ChannelCount)
	require.Empty(t, pending.summary.Rates)
	require.Equal(t, "999", pending.channels[0].ReferenceBalance.Remaining)
	require.Nil(t, pending.channels[2].ReferenceBalance)
	require.Empty(t, pending.history)

	payload, err := json.Marshal(primary.wallets)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "raw-upstream-error-marker")
	require.NotContains(t, string(payload), "internal-sample-marker")
	require.Contains(t, string(payload), "12.34000001")
}

func TestSourcesOpsSiteSampleSegmentStopsAtChangedIdentityOrUnit(t *testing.T) {
	now := time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC)
	current := &WalletOverviewBalance{Remaining: "0", Unit: "CRED", CheckedAt: &now, sampleAccountID: 1,
		sampleIdentity: "current", balanceAccountID: 55}
	makeSample := func(minute int, identity, unit, amount string) WalletBalanceSample {
		return WalletBalanceSample{AccountID: 1, CheckedAt: now.Add(time.Duration(minute) * time.Minute), Identity: identity,
			Unit: unit, Remaining: amount, BalanceAccountID: 55}
	}
	samples := []WalletBalanceSample{
		makeSample(-60, "current", "CRED", "4"), makeSample(-45, "previous", "CRED", "3"),
		makeSample(-30, "current", "USD", "2"), makeSample(-15, "current", "CRED", "1.000009"),
		makeSample(0, "current", "CRED", "0"), makeSample(15, "future", "USD", "9"),
	}
	history := sourcesOpsSiteSampleSegment(samples, current, now)
	require.Len(t, history, 2)
	require.Equal(t, "0", history[0].Remaining)
	require.Equal(t, "1.000009", history[1].Remaining)
	require.Equal(t, []SourcesOpsSiteSample{history[1]}, sourcesOpsSitePage(history, SourcesOpsSitePagination{Page: 2, Size: 1}).Items)
	samples[1].BalanceAccountID = 56
	require.Empty(t, sourcesOpsSiteSampleSegment(samples, current, now))
}

func TestSourcesOpsSiteImportRejectsAmbiguousOriginsAndLinks(t *testing.T) {
	a := SourcesOpsSiteImportEntry{SourcesOpsSiteFields: SourcesOpsSiteFields{Origin: "https://site.example", Name: "A"}}
	b := SourcesOpsSiteImportEntry{SourcesOpsSiteFields: SourcesOpsSiteFields{Origin: "https://SITE.example:443/", Name: "B"}}
	c := SourcesOpsSiteImportEntry{SourcesOpsSiteFields: SourcesOpsSiteFields{Origin: "https://other.example", Name: "C"}, AccountIDs: []int64{12, 12}}
	plans, err := sourcesOpsSiteImportInput(SourcesOpsSiteImport{Sites: []SourcesOpsSiteImportEntry{a, b, c}})
	require.NoError(t, err)
	require.Equal(t, "duplicate_origin", plans[0].result.Status)
	require.Equal(t, "duplicate_origin", plans[1].result.Status)
	require.Equal(t, "invalid_asset", plans[2].result.Status)
	_, err = sourcesOpsSiteImportInput(SourcesOpsSiteImport{Sites: make([]SourcesOpsSiteImportEntry, 51)})
	require.ErrorIs(t, err, ErrSourcesOpsSiteInvalid)
}
