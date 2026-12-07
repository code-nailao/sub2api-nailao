package service

import (
	"math"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func walletRate(members []*Account, balance *WalletOverviewBalance, in walletOverviewInput,
	hourly map[int64][]float64) (rate *float64, unit, source, window string, sampleHours float64) {
	result := chooseWalletRate(members, balance, in, hourly)
	return result.perHour, result.unit, result.source, result.window, result.hours
}

func TestWalletRunwayPreservesExactThresholds(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	account := overviewTestAccount(1, "fixture", "https://wallet.example")
	identity := AccountWalletIdentity(account)
	for _, tc := range []struct {
		name, balance, debit, wantRate string
		coverage                       time.Duration
		wantHours                      float64
		wantUrgent                     bool
	}{
		{name: "exactly covers 24 hours", balance: "2.4", debit: "0.1", wantRate: "1/10", wantHours: 24},
		{name: "exactly covers 48 hours", balance: "4.8", debit: "0.1", wantRate: "1/10", wantHours: 48},
		{name: "true deficit below 24 hours", balance: "23.9999999999999999999999999999", debit: "1", wantRate: "1/1", wantHours: math.Nextafter(24, 0), wantUrgent: true},
		{name: "true deficit below 48 hours", balance: "47.9999999999999999999999999999", debit: "1", wantRate: "1/1", wantHours: math.Nextafter(48, 0)},
		{name: "tiny surplus above 24 hours", balance: "24.0000000000000000000000000001", debit: "1", wantRate: "1/1", wantHours: 24},
		{name: "repeating decimal rate stays exact", balance: "15", debit: "0.5", wantRate: "15/29", coverage: 58 * time.Minute, wantHours: 29},
	} {
		t.Run(tc.name, func(t *testing.T) {
			remaining, ok := new(big.Rat).SetString(tc.balance)
			require.True(t, ok)
			debit, ok := new(big.Rat).SetString(tc.debit)
			require.True(t, ok)
			coverage := tc.coverage
			if coverage == 0 {
				coverage = time.Hour
			}
			var samples []WalletBalanceSample
			for i := int64(8); i >= 0; i-- {
				offset := new(big.Rat).Mul(debit, big.NewRat(i, 8))
				amount := offset.Add(offset, remaining)
				samples = append(samples, WalletBalanceSample{AccountID: account.ID, Identity: identity, Unit: "USD",
					CheckedAt: now.Add(-time.Duration(i) * (coverage / 8)), Remaining: amount.FloatString(32)})
			}
			result := BuildWalletOverview(walletOverviewInput{Now: now, RateHours: 1, Accounts: []*Account{account},
				Snapshots: []AccountWalletSnapshot{{AccountID: account.ID, Identity: identity,
					Value: AccountWallet{Status: "ready", Remaining: tc.balance, Unit: "USD", CheckedAt: &now}}},
				Samples: map[int64][]WalletBalanceSample{account.ID: samples},
			})
			require.Len(t, result.Rows, 1)
			row := result.Rows[0]
			require.Equal(t, "measured", row.RateSource)
			require.Equal(t, tc.wantRate, row.RatePerHourFraction)
			require.NotNil(t, row.HoursRemaining)
			wantCount := 0
			if tc.wantUrgent {
				wantCount = 1
			}
			require.Equal(t, wantCount, result.Summary.Urgent)
			require.Equal(t, tc.wantUrgent, walletContainsAny(row.Reasons, "recharge_within_24h"))
			require.Equal(t, tc.wantHours, *row.HoursRemaining)
		})
	}
}
