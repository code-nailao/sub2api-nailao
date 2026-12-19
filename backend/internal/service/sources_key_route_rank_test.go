//go:build unit

package service

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func smartRankIDs(groups []*Group) []int64 {
	ids := make([]int64, len(groups))
	for i, g := range groups {
		ids[i] = g.ID
	}
	return ids
}

func TestSmartRouteRankPricesAndBinding(t *testing.T) {
	groups := []*Group{
		{ID: 3, Platform: "a", RateMultiplier: 0.1},
		{ID: 2, Platform: "b", RateMultiplier: 2},
		{ID: 1, Platform: "a", RateMultiplier: 1},
	}
	original := slices.Clone(groups)
	r := NewSmartRouteRanker(nil)
	require.Nil(t, r.Rank(t.Context(), nil, "m", nil, 2))
	require.Same(t, groups[0], r.Rank(t.Context(), groups[:1], "m", nil, 2)[0])
	for _, tc := range []struct {
		name  string
		rates map[int64]float64
		bound int64
		want  []int64
	}{
		{"no signal", nil, 0, []int64{3, 2, 1}},
		{"effective rates override defaults", map[int64]float64{3: 3, 2: 0.75, 1: 1.5}, 0, []int64{2, 1, 3}},
		{"explicit free", map[int64]float64{3: 1, 2: 0, 1: 2}, 0, []int64{2, 3, 1}},
		{"one comparable", map[int64]float64{1: 0}, 0, []int64{3, 2, 1}},
		{"invalid", map[int64]float64{3: math.Inf(1), 2: math.NaN(), 1: -1}, 0, []int64{3, 2, 1}},
		{"healthy binding", map[int64]float64{3: 1, 2: 0, 1: 2}, 1, []int64{1, 2, 3}},
		{"binding outside candidates", map[int64]float64{3: 1, 2: 0, 1: 2}, 9, []int64{2, 3, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := r.Rank(t.Context(), groups, "m", tc.rates, tc.bound)
			require.Equal(t, tc.want, smartRankIDs(got))
			require.ElementsMatch(t, original, got)
			require.Equal(t, original, groups)
		})
	}
	require.Equal(t, 0.1, groups[0].RateMultiplier)
	require.Nil(t, r.health)
	require.Nil(t, r.quality)
}

func TestSmartRouteRankNearTies(t *testing.T) {
	groups := []*Group{{ID: 1}, {ID: 2}}
	r := NewSmartRouteRanker(nil)
	first := func(rate float64) int64 {
		return r.Rank(t.Context(), groups, "m", map[int64]float64{1: 1, 2: rate}, 0)[0].ID
	}
	require.Equal(t, int64(1), first(0.95))
	require.Equal(t, int64(2), first(0.90))
	// Compare against the best, not a chain of pairwise near ties.
	require.Equal(t, 1, smartRouteBest([]smartRouteCandidate{{score: 0.50}, {score: 0.515}, {score: 0.53}}))
}

func smartRankRow(id int64, model string, n int64, success, cache float64, p50 int64) ChannelMonitorV2MatrixRow {
	m := ChannelMonitorV2Metric{RequestCount: n, SuccessRate: success}
	if cache >= 0 {
		m.HasCacheInput, m.CacheRate, m.CacheRateDenominator = true, cache, 10*n
	}
	if p50 > 0 {
		m.TTFT = ChannelMonitorV2Latency{SampleCount: n, P50Ms: &p50}
	}
	return ChannelMonitorV2MatrixRow{GroupID: &id, Model: model, Metrics: m}
}

func TestSmartRouteRankQualityAndBinding(t *testing.T) {
	groups := []*Group{{ID: 1}, {ID: 2}}
	for _, tc := range []struct {
		name           string
		n              int64
		success, cache float64
		p50            int64
		rate           float64
		bound, want    int64
	}{
		{"priority", 20, 1, 1, 100, 1, 0, 1},
		{"success", 20, 0.80, 1, 100, 1, 0, 2},
		{"cache", 20, 1, 0, 100, 1, 0, 2},
		{"first token", 20, 1, 1, 6000, 1, 0, 2},
		{"cost beats latency", 20, 1, 1, 6000, 0.5, 0, 1},
		{"soft penalty beats low price", 20, 0.35, 1, 100, 0.01, 0, 2},
		{"low success releases binding", 20, 0.49, 0, 100, 1, 1, 2},
		{"half success retains binding", 20, 0.50, 0, 100, 3, 1, 1},
		{"small sample retains binding", 19, 0, 0, 6000, 3, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := NewSmartRouteRanker(nil)
			r.quality = smartRouteSnapshot([]ChannelMonitorV2MatrixRow{
				smartRankRow(1, "m", tc.n, tc.success, tc.cache, tc.p50),
				smartRankRow(2, "m", 20, 1, 1, 100),
			})
			r.expiresAt = time.Now().Add(time.Minute)
			got := r.Rank(t.Context(), groups, "M", map[int64]float64{1: tc.rate, 2: 1}, tc.bound)
			require.Equal(t, tc.want, got[0].ID)
		})
	}
}

func TestSmartRouteRankExcludesBrokenPriceBaseline(t *testing.T) {
	groups := []*Group{{ID: 1}, {ID: 2}, {ID: 3}}
	rates := map[int64]float64{1: 0.01, 2: 4, 3: 1}
	r := NewSmartRouteRanker(nil)
	r.quality = smartRouteSnapshot([]ChannelMonitorV2MatrixRow{smartRankRow(1, "m", 20, 0.1, 0, 0)})
	r.expiresAt = time.Now().Add(time.Minute)
	require.Equal(t, []int64{3, 2, 1}, smartRankIDs(r.Rank(t.Context(), groups, "m", rates, 1)))
	r.quality = nil
	for range 3 {
		r.Observe(1, "m", false)
	}
	require.Equal(t, []int64{3, 2, 1}, smartRankIDs(r.Rank(t.Context(), groups, "m", rates, 1)))
}

func TestSmartRouteRankFullCandidateList(t *testing.T) {
	r := NewSmartRouteRanker(nil)
	groups := make([]*Group, MaxAPIKeyRouteGroups)
	rates := make(map[int64]float64)
	for i := range groups {
		id := int64(i + 1)
		groups[i] = &Group{ID: id}
		rates[id] = 1
	}
	rates[MaxAPIKeyRouteGroups] = 0
	got := r.Rank(t.Context(), groups, "m", rates, 0)
	require.Same(t, groups[len(groups)-1], got[0])
	require.Equal(t, groups[:len(groups)-1], got[1:])
	require.Equal(t, 0.0, rates[MaxAPIKeyRouteGroups])
}
