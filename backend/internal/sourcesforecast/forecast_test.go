package sourcesforecast

import (
	"context"
	"math"
	"math/big"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

const scale = 100_000_000

func TestThresholdAndRunway(t *testing.T) {
	for _, tc := range []struct {
		kind  string
		n     float64
		valid bool
	}{
		{"percentage", 0, false}, {"percentage", 100, true}, {"percentage", 101, false}, {"fixed", 0, true},
		{"fixed", -1, false}, {"fixed", math.NaN(), false}, {"fixed", math.Inf(1), false}, {"ratio", 1, false},
	} {
		require.Equal(t, tc.valid, Preferences{Type: tc.kind, Threshold: tc.n}.Valid())
	}
	for _, tc := range []struct {
		mins float64
		tier int
	}{{60.01, 0}, {60, 60}, {30, 30}, {20, 20}, {10, 10}, {5, 5}, {1, 5}, {-1, 0}} {
		require.Equal(t, tc.tier, RunwayTier(decimal.NewFromFloat(tc.mins).Rat(), big.NewRat(60, 1)))
	}
	var samples [60]int64
	f := Forecast{Balance: 1, Preferences: Preferences{Type: "percentage", Threshold: 10}}
	f.Coverage = 60
	f.project(reading{balance: decimal.NewFromInt(1), total: decimal.NewFromFloat(f.Total), threshold: decimal.NewFromInt(10)}, samples, true)
	require.Nil(t, f.Effective)
	require.Equal(t, "idle", f.Status)
	samples[0] = scale
	f.Total = 10
	f.Coverage = 60
	f.project(reading{balance: decimal.NewFromInt(1), total: decimal.NewFromFloat(f.Total), threshold: decimal.NewFromInt(10)}, samples, true)
	require.Equal(t, "insufficient", f.Status)
	require.Equal(t, 1.0, *f.Effective)
	for i := range samples {
		samples[i] = scale
	}
	fresh := Forecast{Balance: 5}
	fresh.Coverage = 60
	fresh.project(reading{balance: decimal.NewFromInt(5)}, samples, true)
	require.Equal(t, 5, fresh.Tier)
	require.Equal(t, 1.0, fresh.Short)
	require.Equal(t, 1.0, fresh.Long)
	require.Equal(t, 5.0, *fresh.Minutes)
	spiky := Forecast{Balance: 1}
	spiky.Coverage = 60
	spiky.project(reading{balance: decimal.NewFromInt(1)}, [60]int64{18 * scale, scale, scale}, true)
	require.InDelta(t, 2, *spiky.Minutes, 1e-6)
}

func TestAlarmIndependentCooldownRechargeAndJump(t *testing.T) {
	now := time.Now().UTC()
	var a alarm
	threshold := 1.0
	f := Forecast{Balance: 2, Total: 10, Effective: &threshold, AsOf: now, Tier: 60}
	check := func(minutes int, tier, want int, send bool) {
		f.AsOf = now.Add(time.Duration(minutes) * time.Minute)
		f.Tier = tier
		got, sent := a.evaluate(f)
		require.Equal(t, want, got)
		require.Equal(t, send, sent)
	}
	check(0, 60, 60, true)
	check(0, 20, 20, true)
	check(1, 5, 5, true)
	check(2, 30, 0, false)
	check(3, 5, 0, false)
	f.Balance = threshold
	f.low = true
	check(4, 5, 0, true)
	check(5, 5, 0, false)
	f.Total++
	a.Tier = 0
	check(6, 30, 30, true)
	check(33, 30, 0, false)
	check(34, 30, 0, true)
}

func TestMinuteBucketsNoReplayIsolationAndExpiry(t *testing.T) {
	mock := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: mock.Addr()})
	defer func() { _ = cache.Close() }()
	e := New(nil, cache)
	now := time.Now()
	for _, i := range []int{0, 9, 10, 59, 60} {
		for range 2 {
			require.NoError(t, e.Record(t.Context(), 1, time.Duration(i).String(), 1, now.Add(-time.Duration(i)*time.Minute)))
		}
	}
	require.NoError(t, e.Record(t.Context(), 2, "other", 2, now))
	samples, coverage, err := e.window(t.Context(), 1, &reading{}, now)
	require.NoError(t, err)
	require.Zero(t, coverage)
	for _, offset := range []int64{9, 59} {
		got, err := mock.Get(bucket(1, now.Unix()/60-offset))
		require.NoError(t, err)
		require.Equal(t, "100000000", got)
	}
	require.Zero(t, samples[1])
	mock.FastForward(64 * time.Minute)
	require.Empty(t, mock.Keys())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, err = e.window(ctx, 1, &reading{}, now)
	require.Error(t, err)
}
func TestExactTierBoundaries(t *testing.T) {
	var samples [60]int64
	for i := range samples {
		samples[i] = 3_000_000
	}
	for _, tier := range []int{5, 10, 20, 30, 60} {
		for _, delta := range []int64{-1, 0, 1} {
			f := Forecast{Coverage: 60}
			f.project(reading{balance: decimal.New(int64(tier)*3_000_000+delta, -8)}, samples, true)
			if delta <= 0 {
				require.Equal(t, tier, f.Tier)
			} else {
				require.NotEqual(t, tier, f.Tier)
			}
			if delta == 0 {
				require.Equal(t, float64(tier), *f.Minutes)
			}
		}
	}
}
