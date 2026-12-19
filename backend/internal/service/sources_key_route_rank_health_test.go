//go:build unit

package service

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func smartRankTrip(r *SmartRouteRanker, id int64, model string) {
	for range 3 {
		r.Observe(id, model, false)
	}
}

func TestSmartRouteRankHealthWindow(t *testing.T) {
	for _, tc := range []struct {
		events  string
		cooling bool
	}{
		{"ff", false}, {"fff", true}, {"fsfsf", false},
		{"sfsfsf", true}, {"fsfsfs", true}, {"sssffsff", true},
		{"sssssssffsff", false}, {"sssssssfff", true},
	} {
		t.Run(tc.events, func(t *testing.T) {
			r := NewSmartRouteRanker(nil)
			for _, event := range tc.events {
				r.Observe(1, "m", event == 's')
			}
			groups := []*Group{{ID: 1}, {ID: 2}}
			got := r.Rank(t.Context(), groups, "m", nil, 1)
			require.Equal(t, tc.cooling, got[0].ID == 2)
		})
	}
	synctest.Test(t, func(t *testing.T) {
		r := NewSmartRouteRanker(nil)
		r.Observe(1, "m", false)
		time.Sleep(30 * time.Second)
		r.Observe(1, "m", false)
		time.Sleep(30 * time.Second)
		r.Observe(1, "m", false)
		groups := []*Group{{ID: 1}, {ID: 2}}
		require.Same(t, groups[0], r.Rank(t.Context(), groups, "m", nil, 1)[0])
		r.Observe(1, "m", false)
		require.Same(t, groups[1], r.Rank(t.Context(), groups, "m", nil, 1)[0])
	})
}

func TestSmartRouteRankIsolationAndCoolingOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := NewSmartRouteRanker(nil)
		groups := []*Group{{ID: 1}, {ID: 2}, {ID: 3}}
		prefix := strings.Repeat("a", 4096)
		model := prefix + "x"
		smartRankTrip(r, 2, "  "+strings.ToUpper(model)+" ")
		time.Sleep(time.Second)
		smartRankTrip(r, 1, model)
		require.Equal(t, []int64{3, 2, 1}, smartRankIDs(r.Rank(t.Context(), groups, model, nil, 1)))
		require.Equal(t, []int64{1, 2, 3}, smartRankIDs(r.Rank(t.Context(), groups, prefix+"y", nil, 1)))
		time.Sleep(time.Second)
		smartRankTrip(r, 3, model)
		require.Equal(t, []int64{2, 1, 3}, smartRankIDs(r.Rank(t.Context(), groups, model, nil, 3)))
		require.Same(t, groups[0], r.Rank(t.Context(), groups[:1], model, nil, 1)[0])
	})
}

func TestSmartRouteRankBackoffAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := NewSmartRouteRanker(nil)
		groups := []*Group{{ID: 1}, {ID: 2}}
		first := func() int64 { return r.Rank(t.Context(), groups, "m", nil, 1)[0].ID }
		smartRankTrip(r, 1, "m")
		for _, seconds := range []int{15, 30, 60, 120, 240, 300, 300} {
			time.Sleep(time.Duration(seconds)*time.Second - time.Nanosecond)
			// Late completions cannot shorten or extend a running cooldown.
			r.Observe(1, "m", true)
			r.Observe(1, "m", false)
			require.Equal(t, int64(2), first())
			time.Sleep(time.Nanosecond)
			require.Equal(t, int64(1), first())
			require.Equal(t, int64(2), first())
			r.Observe(1, "m", false)
		}
		time.Sleep(5 * time.Minute)
		require.Equal(t, int64(1), first())
		r.Observe(1, "m", true)
		require.Equal(t, int64(1), first())
		r.Observe(1, "m", false)
		time.Sleep(time.Minute)
		require.Equal(t, int64(2), first(), "one success must not reset backoff")
		time.Sleep(4 * time.Minute)
		for range 2 {
			require.Equal(t, int64(1), first())
			r.Observe(1, "m", true)
		}
		require.Equal(t, int64(1), first())
		require.Equal(t, int64(1), first())
		smartRankTrip(r, 1, "m")
		require.Equal(t, int64(2), first())
		time.Sleep(15 * time.Second)
		require.Equal(t, int64(1), first(), "recovered route restarts at minimum delay")
	})
}

func TestSmartRouteRankRecoveryReservation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := NewSmartRouteRanker(nil)
		groups := []*Group{{ID: 1}, {ID: 2}}
		smartRankTrip(r, 1, "m")
		time.Sleep(15 * time.Second)
		// Neither a different winner nor a cancelled ranking reserves recovery.
		require.Same(t, groups[1], r.Rank(t.Context(), groups, "m", nil, 2)[0])
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		r.Rank(ctx, groups, "m", nil, 1)
		var wg sync.WaitGroup
		var wins atomic.Int64
		for range 32 {
			wg.Go(func() {
				if r.Rank(t.Context(), groups, "m", nil, 1)[0].ID == 1 {
					wins.Add(1)
				}
			})
		}
		wg.Wait()
		require.Equal(t, int64(1), wins.Load())
		time.Sleep(time.Minute)
		require.Same(t, groups[0], r.Rank(t.Context(), groups, "m", nil, 1)[0], "unobserved choice expires")
		time.Sleep(10 * time.Minute)
		r.Observe(1, "m", false)
		require.Same(t, groups[0], r.Rank(t.Context(), groups, "m", nil, 1)[0], "stale incident is forgotten")
	})
}

func TestSmartRouteRankHealthBounded(t *testing.T) {
	r := NewSmartRouteRanker(nil)
	r.Observe(-1, "m", false)
	r.Observe(0, "m", true)
	require.Nil(t, r.health)
	smartRankTrip(r, 1, "m")
	for id := int64(2); id <= smartRouteHealthLimit+1; id++ {
		r.Observe(id, "m", true)
	}
	require.Len(t, r.health, smartRouteHealthLimit)
	require.Equal(t, smartRouteHealthLimit, r.order.Len())
	key := smartRouteKey{groupID: 1, model: smartRouteModel("m")}
	require.Contains(t, r.health, key)
	key.groupID = 2
	require.NotContains(t, r.health, key)
	key.groupID = smartRouteHealthLimit + 1
	for range 2 * smartRouteMaxEvents {
		r.Observe(key.groupID, "m", true)
	}
	require.Len(t, r.health[key].events, smartRouteMaxEvents)
}

func TestSmartRouteRankConcurrent(t *testing.T) {
	r := NewSmartRouteRanker(nil)
	groups := []*Group{{ID: 1}, {ID: 2}}
	rates := map[int64]float64{1: 0.1, 2: 1}
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			for j := range 100 {
				id := int64(1 + i%2)
				r.Observe(id, "m", j%3 == 0)
				got := r.Rank(t.Context(), groups, "m", rates, id)
				if len(got) != 2 || got[0] == got[1] {
					t.Error("lost a candidate")
					return
				}
			}
		})
	}
	wg.Wait()
	require.Equal(t, []int64{1, 2}, smartRankIDs(groups))
}

func TestSmartRouteRankBusyRecoveryAfterOtherCooldowns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := NewSmartRouteRanker(nil)
		groups := []*Group{{ID: 1}, {ID: 2}}
		smartRankTrip(r, 2, "m")
		for _, seconds := range []int{15, 30, 60} {
			time.Sleep(time.Duration(seconds) * time.Second)
			r.Observe(2, "m", false)
		}
		smartRankTrip(r, 1, "m")
		time.Sleep(15 * time.Second)
		require.Same(t, groups[0], r.Rank(t.Context(), groups, "m", nil, 1)[0])
		require.Same(t, groups[1], r.Rank(t.Context(), groups, "m", nil, 1)[0])
	})
}
