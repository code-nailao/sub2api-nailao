package sourcesdiagnostics

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/stretchr/testify/require"
)

func ms(n int64) *int64 { return &n }

func exampleTiming() *record {
	return &record{source: trace, Reason: "slow", Slow: true, Snapshot: timing.Snapshot{
		StartedAt: time.Unix(12345, 0), Stream: true, StatusCode: 200, Outcome: timing.Completed, APIKeyID: 1, AccountID: 1,
		AuthMs: ms(4), ReadBodyMs: ms(6), RoutingMs: ms(20), ConnectMs: ms(5), FirstByteMs: ms(55), UpstreamMs: ms(58),
		FirstTokenMs: ms(12010), SemanticMs: ms(12015), FirstVisibleMs: ms(18000), ForwardMs: ms(19000), TotalMs: ms(19050),
		AttemptCount: 1, Attempts: []timing.Attempt{{
			Index: 1, AccountID: 1, StatusCode: 200, Outcome: timing.Completed,
			ForwardStartMs: ms(35), StartMs: ms(35), DispatchMs: ms(40), ConnectStartMs: ms(40), FirstByteAtMs: ms(95),
			ConnectMs: ms(5), FirstByteMs: ms(55), UpstreamMs: ms(58), FirstTokenMs: ms(12010), SemanticMs: ms(12015), FirstVisibleMs: ms(18000), ForwardMs: ms(19000),
		}},
	}}
}

func TestOnlyUsageIntervalsAndUnobservedStates(t *testing.T) {
	bill := &record{source: usage, Snapshot: timing.Snapshot{Stream: true, FirstTokenMs: ms(45000), TotalMs: ms(45025)}}
	g := group{records: map[string]*record{usage: bill}}
	d := g.view(true)
	require.Equal(t, "usage", d.Coverage)
	require.Nil(t, d.Status)
	require.Nil(t, d.StartedAt)
	require.Nil(t, d.Gateway)
	require.Nil(t, d.Semantic)
	require.Nil(t, d.Visible)
	require.Nil(t, d.Zero)
	require.Nil(t, d.Count)
	require.False(t, d.HasError)
	require.Equal(t, timing.Unknown, d.Outcome)
	require.Equal(t, ms(45025), d.Forward)
	require.Equal(t, []interval{{"wait_first", 45000}, {"after_first", 25}}, d.Intervals)
	require.Len(t, d.Timeline, 2)
	require.Equal(t, "first_token", d.Timeline[0].Name)
	require.Equal(t, "forward", d.Timeline[1].Name)
	bill.TotalMs = ms(200)
	require.Empty(t, g.view(true).Intervals)
	bill.TotalMs = nil
	g.records[ops] = &record{source: ops, Snapshot: timing.Snapshot{TotalMs: ms(50000)}}
	d = g.view(true)
	require.Empty(t, d.Intervals, "different data sources must not be subtracted")
	require.Equal(t, "partial", d.Coverage)
	require.True(t, d.HasError)
	bill.TotalMs, bill.FirstTokenMs = ms(0), ms(0)
	require.Equal(t, ms(0), g.view(true).Forward)
}

func TestGatewayMilestonesPartitionExactlyOnce(t *testing.T) {
	r := exampleTiming()
	g := group{records: map[string]*record{trace: r}}
	d := g.view(true)
	require.Equal(t, "full", d.Coverage)
	require.Equal(t, ms(19050), d.Gateway)
	require.Equal(t, ms(19000), d.Forward)
	require.Equal(t, ms(12015), d.Semantic)
	require.Equal(t, ms(12015), d.Attempts[0].Semantic)
	require.Equal(t, []interval{
		{"before_routing", 15}, {"routing", 20}, {"before_dispatch", 5}, {"connection", 5}, {"wait_byte", 50},
		{"wait_semantic", 11955}, {"wait_visible", 5985}, {"after_visible", 1000}, {"after_forward", 15},
	}, d.Intervals)
	// Changing TTFT mode or the estimated, overlapping response time cannot
	// move the independent semantic, visible or transport boundaries.
	r.FirstTokenMs = ms(17995)
	r.ResponseMs = ms(18942)
	require.Equal(t, d.Intervals, g.view(true).Intervals)
	r.Attempts[0].DispatchMs = nil
	d = g.view(true)
	require.Equal(t, "partial", d.Coverage)
	require.Equal(t, interval{"wait_semantic", 12015}, d.Intervals[2])
	require.NotContains(t, d.Intervals, interval{"connection", 5})
	r.SemanticMs = nil
	r.FirstVisibleMs = nil
	require.Empty(t, g.view(true).Intervals, "the legacy TTFT has no gateway offset")
}

func TestRetriesAndBoundaryRounding(t *testing.T) {
	r := exampleTiming()
	r.AttemptCount = 2
	r.Attempts[0].Index = 2
	r.Attempts = append([]timing.Attempt{{Index: 1, ForwardStartMs: ms(22), Outcome: timing.Failed, StatusCode: 503}}, r.Attempts...)
	g := group{records: map[string]*record{trace: r}}
	d := g.view(true)
	require.Equal(t, interval{"prior", 13}, d.Intervals[2])
	require.Equal(t, 200, *d.UpstreamStatus)
	require.True(t, d.HasError)
	require.Equal(t, timing.Completed, d.Outcome)
	r.Attempts[1].ForwardStartMs = ms(22)
	for _, n := range []int64{0, 12, 71, 72, 73, 74, 12000, 18000, 19000, 20000} {
		r.SemanticMs = ms(n)
		r.FirstVisibleMs = ms(n)
		d = g.view(true)
		if len(d.Intervals) == 0 {
			continue
		}
		var sum int64
		for _, seg := range d.Intervals {
			require.Positive(t, seg.MS)
			sum += seg.MS
		}
		require.Equal(t, *r.TotalMs, sum)
	}
	r.TotalMs = ms(1)
	require.Equal(t, "partial", g.coverage())
	require.Empty(t, g.intervals())
}
