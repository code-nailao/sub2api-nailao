package service

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func runwaySamples(accountID int64, identity string, end time.Time, intervals int) []WalletBalanceSample {
	result := make([]WalletBalanceSample, 0, intervals+1)
	for i := intervals; i >= 0; i-- {
		result = append(result, WalletBalanceSample{AccountID: accountID, Identity: identity, Unit: "USD",
			CheckedAt: end.Add(-time.Duration(i) * 5 * time.Minute), Remaining: strconv.Itoa(12 + i)})
	}
	return result
}

func TestWalletRunwayRequiresFreshMeasuredBalance(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 2, 0, 0, time.UTC)
	a := overviewTestAccount(1, "fixture", "https://wallet.example")
	identity := AccountWalletIdentity(a)
	last := now.Add(-2 * time.Minute)
	for _, tc := range []struct {
		name        string
		status      string
		balance     string
		checkedAt   time.Time
		samples     []WalletBalanceSample
		other       *Account
		wantRunway  bool
		wantRate    string
		wantUnknown int
	}{
		{name: "measured within one hour", status: "ready", balance: "12", checkedAt: last,
			samples: runwaySamples(a.ID, identity, last, 11), wantRunway: true, wantRate: "measured"},
		{name: "no wallet samples", status: "ready", balance: "12", checkedAt: last, wantRate: "estimated"},
		{name: "stale snapshot", status: "ready", balance: "12", checkedAt: now.Add(-16 * time.Minute),
			samples: runwaySamples(a.ID, identity, last, 11), wantRate: "estimated", wantUnknown: 1},
		{name: "failed refresh retains historical balance", status: "error", balance: "12", checkedAt: last,
			samples: runwaySamples(a.ID, identity, last, 11), wantRate: "estimated", wantUnknown: 1},
		{name: "missing snapshot time", status: "ready", balance: "12",
			samples: runwaySamples(a.ID, identity, last, 11), wantRate: "estimated", wantUnknown: 1},
		{name: "future snapshot", status: "ready", balance: "12", checkedAt: now.Add(time.Minute),
			samples: runwaySamples(a.ID, identity, last, 11), wantRate: "estimated", wantUnknown: 1},
		{name: "invalid balance", status: "ready", balance: "Inf", checkedAt: last,
			samples: runwaySamples(a.ID, identity, last, 11), wantRate: "estimated", wantUnknown: 1},
		{name: "unconfirmed same site", status: "ready", balance: "12", checkedAt: last,
			samples: runwaySamples(a.ID, identity, last, 11), other: overviewTestAccount(2, "fixture other", "https://wallet.example"), wantRate: "estimated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			accounts := []*Account{a}
			if tc.other != nil {
				accounts = append(accounts, tc.other)
			}
			result := BuildWalletOverview(walletOverviewInput{Now: now, RateHours: 1, Accounts: accounts,
				Snapshots: []AccountWalletSnapshot{{AccountID: a.ID, Identity: identity, Value: AccountWallet{
					Status: tc.status, Remaining: tc.balance, Unit: "USD", CheckedAt: &tc.checkedAt,
				}}}, Samples: map[int64][]WalletBalanceSample{a.ID: tc.samples},
				Hourly: map[int64][]WalletHourlyCost{a.ID: {{AccountID: a.ID, Bucket: now.Add(-time.Hour), Cost: 1000}}},
			})
			require.Len(t, result.Rows, 1)
			row := result.Rows[0]
			require.Equal(t, tc.wantRate, row.RateSource)
			require.Equal(t, tc.wantUnknown, result.Summary.Unknown)
			if tc.wantRunway {
				require.NotNil(t, row.HoursRemaining)
				require.InDelta(t, 1.0, *row.HoursRemaining, 1e-9)
				require.Contains(t, row.Reasons, "recharge_within_24h")
				require.Equal(t, 1, result.Summary.Urgent)
			} else {
				require.Nil(t, row.HoursRemaining)
				require.NotContains(t, row.Reasons, "recharge_within_24h")
				require.Zero(t, result.Summary.Urgent)
			}
		})
	}
}

func TestWalletRunwayUsesOnlyVerifiedRepresentativeSnapshot(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 2, 0, 0, time.UTC)
	a := overviewTestAccount(1, "representative", "https://wallet.example")
	b := overviewTestAccount(2, "member", "https://wallet.example")
	checked := now.Add(-4 * time.Minute)
	profile := ManagedWallet{ID: "wallet", Provider: "sub", RepresentativeID: a.ID}
	for _, tc := range []struct {
		name                    string
		omitRepresentative      bool
		changeRepresentative    bool
		changeMember            bool
		wantStatus, wantBalance string
	}{
		{name: "representative beats newer member", wantStatus: "ready", wantBalance: "12"},
		{name: "no fallback to member", omitRepresentative: true, wantStatus: "pending"},
		{name: "representative binding changed", changeRepresentative: true, wantStatus: "rebind_required"},
		{name: "member binding changed", changeMember: true, wantStatus: "rebind_required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			aIdentity, bIdentity := AccountWalletIdentity(a), AccountWalletIdentity(b)
			registry := WalletRegistry{Profiles: map[string]ManagedWallet{profile.ID: profile}, Members: map[int64]WalletMember{
				a.ID: {WalletID: profile.ID, Identity: aIdentity}, b.ID: {WalletID: profile.ID, Identity: bIdentity},
			}}
			if tc.changeRepresentative {
				registry.Members[a.ID] = WalletMember{WalletID: profile.ID, Identity: "changed"}
			}
			if tc.changeMember {
				registry.Members[b.ID] = WalletMember{WalletID: profile.ID, Identity: "changed"}
			}
			snapshots := []AccountWalletSnapshot{{AccountID: b.ID, Identity: bIdentity,
				Value: AccountWallet{Status: "ready", Remaining: "90", Unit: "USD", CheckedAt: &now}}}
			if !tc.omitRepresentative {
				snapshots = append(snapshots, AccountWalletSnapshot{AccountID: a.ID, Identity: aIdentity,
					Value: AccountWallet{Status: "ready", Remaining: "12", Unit: "USD", CheckedAt: &checked}})
			}
			result := BuildWalletOverview(walletOverviewInput{Now: now, RateHours: 1, Registry: registry,
				Accounts: []*Account{a, b}, Snapshots: snapshots})
			require.Len(t, result.Rows, 1, "changed identity must not ungroup the wallet")
			row := result.Rows[0]
			require.Equal(t, tc.wantStatus, row.Balance.Status)
			require.Equal(t, tc.wantBalance, row.Balance.Remaining)
		})
	}
}

func TestWalletRunwayUsesOnlyCurrentPortalSource(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 2, 0, 0, time.UTC)
	a := overviewTestAccount(1, "fixture", "https://wallet.example")
	aIdentity := AccountWalletIdentity(a)
	profile := ManagedWallet{ID: "new:wallet", Provider: "new", SourceID: "wallet"}
	for _, tc := range []struct {
		name                        string
		missing, deleting, mismatch bool
		bridgeOffline               bool
		wantStatus, wantBalance     string
	}{
		{name: "authoritative portal snapshot", wantStatus: "ok", wantBalance: "12"},
		{name: "missing portal source", missing: true, wantStatus: "error"},
		{name: "deleting portal source", deleting: true, wantStatus: "error"},
		{name: "upstream identity mismatch", mismatch: true, wantStatus: "rebind_required"},
		{name: "portal bridge offline", bridgeOffline: true, wantStatus: "error", wantBalance: "12"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := PortalWalletSource{ID: profile.SourceID, AccountID: 10, Status: "ok"}
			if !tc.missing {
				source.LastBalance = &struct {
					AccountID int64     `json:"account_id"`
					Remaining string    `json:"remaining"`
					Unit      string    `json:"unit"`
					CheckedAt time.Time `json:"checked_at"`
				}{AccountID: source.AccountID, Remaining: "12", Unit: "USD", CheckedAt: now}
			}
			if tc.deleting {
				source.DeletionRevision = 1
			}
			if tc.mismatch {
				source.AccountID++
			}
			registry := WalletRegistry{Profiles: map[string]ManagedWallet{profile.ID: profile}, Members: map[int64]WalletMember{
				a.ID: {WalletID: profile.ID, Identity: aIdentity},
			}, Sources: map[string]PortalWalletSource{source.ID: source}, PortalSeenAt: now}
			if tc.missing {
				delete(registry.Sources, source.ID)
			}
			if tc.bridgeOffline {
				registry.PortalSeenAt = now.Add(-3 * time.Minute)
			}
			result := BuildWalletOverview(walletOverviewInput{Now: now, Accounts: []*Account{a}, Registry: registry,
				Snapshots: []AccountWalletSnapshot{{AccountID: a.ID, Identity: aIdentity,
					Value: AccountWallet{Status: "ready", Remaining: "90", Unit: "USD", CheckedAt: &now}}}})
			require.Len(t, result.Rows, 1)
			balance := result.Rows[0].Balance
			require.Equal(t, "portal", balance.Source)
			require.Equal(t, tc.wantStatus, balance.Status)
			require.Equal(t, tc.wantBalance, balance.Remaining)
			if tc.bridgeOffline {
				require.True(t, balance.Stale)
				require.Equal(t, 1, result.Summary.Unknown)
			}
		})
	}
}

func TestWalletRunwayShortWindowsUseCoverageAndRecentSamples(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 7, 0, 0, time.UTC)
	const identity = "fixture"
	for _, tc := range []struct {
		name      string
		hours     int
		intervals int
		endAge    time.Duration
		want      bool
	}{
		{name: "rolling hour has coverage", hours: 1, intervals: 10, endAge: 3 * time.Minute, want: true},
		{name: "rolling hour has too little coverage", hours: 1, intervals: 8, endAge: 3 * time.Minute},
		{name: "rolling six hours has coverage", hours: 6, intervals: 55, endAge: 3 * time.Minute, want: true},
		{name: "automatic still requires six hours", hours: 0, intervals: 55, endAge: 3 * time.Minute},
		{name: "completed history does not substitute for recent data", hours: 24, intervals: 72, endAge: 16 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			samples := runwaySamples(1, identity, now.Add(-tc.endAge), tc.intervals)
			rate, ok := estimateMeasuredRate(samples, identity, "USD", 0, now, tc.hours)
			require.Equal(t, tc.want, ok)
			if ok {
				require.InDelta(t, 12.0, rate.perHour, 1e-9)
			}
		})
	}
}

type runwayRegistryReadFailure struct {
	WalletRegistryRepository
	err error
}

func (r runwayRegistryReadFailure) Read(context.Context) (WalletRegistry, error) {
	return WalletRegistry{}, r.err
}

func TestWalletOverviewRegistryFailureDoesNotSplitWallets(t *testing.T) {
	account := overviewTestAccount(1, "fixture", "https://wallet.example")
	failure := errors.New("fixture registry unavailable")
	svc := NewWalletOverviewService(&overviewRenameAccounts{accounts: []Account{*account}},
		runwayRegistryReadFailure{err: failure}, nil, nil, nil)
	result, err := svc.Get(t.Context(), time.Now().UTC())
	require.ErrorIs(t, err, failure)
	require.Empty(t, result.Rows)
}
