package service

import (
	"slices"
	"testing"
	"time"
)

func TestWalletOverviewSiteIdentitySeparatesSameDisplayLabel(t *testing.T) {
	accounts := []*Account{
		overviewTestAccount(1, "Endpoint A", "https://api.fixture.example/v1"),
		overviewTestAccount(2, "Endpoint B", "https://sub.fixture.example/v1"),
		overviewTestAccount(3, "Independent site", "https://api.fixture.test/v1"),
	}
	overview := BuildWalletOverview(walletOverviewInput{
		Now: time.Now(), Accounts: accounts,
		Registry: WalletRegistry{DisplayNames: map[string]WalletDisplayName{
			"site:fixture":         {Name: "Ambiguous old label"},
			"site:fixture.example": {Name: "Renamed example site"},
		}},
	})
	if len(overview.Rows) != 2 {
		t.Fatalf("separate sites with the same short label must stay separate; received %d rows", len(overview.Rows))
	}
	for _, row := range overview.Rows {
		switch row.Key {
		case "site:fixture.example":
			if row.Kind != "candidate" || len(row.Members) != 2 || row.Name != "Renamed example site" {
				t.Fatalf("known aliases of the same site must share one candidate and its own edited name: %+v", row)
			}
		case "site:fixture.test":
			if row.Kind != "account" || len(row.Members) != 1 || row.Name != "fixture" {
				t.Fatalf("a colliding historical name must not be inherited by the other site: %+v", row)
			}
		default:
			t.Fatalf("unexpected candidate key %q", row.Key)
		}
	}
}

func TestWalletOverviewSiteIdentityDoesNotApplyOldShortNameToBareHost(t *testing.T) {
	accounts := []*Account{
		overviewTestAccount(1, "External endpoint", "https://api.fixture.example/v1"),
		overviewTestAccount(2, "Internal endpoint", "https://fixture/v1"),
	}
	rows := BuildWalletOverview(walletOverviewInput{
		Now: time.Now(), Accounts: accounts,
		Registry: WalletRegistry{DisplayNames: map[string]WalletDisplayName{"site:fixture": {Name: "Ambiguous old label"}}},
	}).Rows
	if len(rows) != 2 {
		t.Fatalf("the bare host and a different domain must stay separate; received %d rows", len(rows))
	}
	for _, row := range rows {
		if row.Name != "fixture" {
			t.Fatal("an ambiguous old display-name key must not label either of the current sites")
		}
	}
}

func TestWalletOverviewSiteIdentityPreservesIndependentSubdomains(t *testing.T) {
	accounts := []*Account{
		overviewTestAccount(1, "First tenant", "https://API.first.hosted.example./v1"),
		overviewTestAccount(2, "First tenant alternative", "https://sub.first.hosted.example/v1"),
		overviewTestAccount(3, "Second tenant", "https://api.second.hosted.example/v1"),
	}
	rows := BuildWalletOverview(walletOverviewInput{Now: time.Now(), Accounts: accounts}).Rows
	if len(rows) != 2 {
		t.Fatalf("distinct tenant subdomains must remain separate; received %d rows", len(rows))
	}
	for _, row := range rows {
		if row.Key == "site:first.hosted.example" && row.Kind == "candidate" && len(row.Members) == 2 {
			return
		}
	}
	t.Fatal("known endpoint prefixes, case and a trailing dot should all preserve the first tenant's site identity")
}

func TestWalletOverviewSiteIdentityKeepsAliasAndLegacyNameStable(t *testing.T) {
	accounts := []*Account{
		overviewTestAccount(1, "Zeta query channel", "https://api.zeta.example/v1"),
		overviewTestAccount(2, "Alpha channel", "https://api.alpha.example/v1"),
		overviewTestAccount(3, "Zeta unbound", "https://sub.zeta.example/v1"),
		overviewTestAccount(4, "Alpha unbound", "https://sub.alpha.example/v1"),
	}
	now := time.Now()
	registry := WalletRegistry{
		Profiles: map[string]ManagedWallet{"wallet-fixture": {ID: "wallet-fixture", Name: "Shared wallet", Provider: "sub", RepresentativeID: 1}},
		Members: map[int64]WalletMember{
			1: {WalletID: "wallet-fixture", Identity: AccountWalletIdentity(accounts[0])},
			2: {WalletID: "wallet-fixture", Identity: AccountWalletIdentity(accounts[1])},
		},
		DisplayNames: map[string]WalletDisplayName{
			"site:alpha": {Name: "Older edited label", UpdatedAt: now.Add(-time.Hour)},
			"site:zeta":  {Name: "Newer edited label", UpdatedAt: now},
		},
	}
	for pass := 0; pass < 2; pass++ {
		rows := BuildWalletOverview(walletOverviewInput{Now: now, Accounts: accounts, Registry: registry}).Rows
		if len(rows) != 2 {
			t.Fatalf("an explicit shared wallet should join its aliases without absorbing unbound accounts; received %d rows", len(rows))
		}
		found := false
		for _, row := range rows {
			if row.Kind == "candidate" {
				if row.Key != "site:alpha.example" || row.Name != "Newer edited label" || len(row.Members) != 2 {
					t.Fatalf("stable alias identity must preserve the newest unambiguous historic name: %+v", row)
				}
				found = true
			}
		}
		if !found {
			t.Fatal("missing candidate after joining aliases")
		}
		slices.Reverse(accounts)
	}
}
