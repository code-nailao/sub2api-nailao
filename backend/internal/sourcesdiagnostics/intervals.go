package sourcesdiagnostics

import "github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"

type interval struct {
	Phase string `json:"phase"`
	MS    int64  `json:"ms"`
}

// Only observations on the same clock can delimit a segment. In particular,
// the usage writer times the service call; the gateway also times admission
// and handler work. TTFT can follow either configured mode.
func (g group) intervals() []interval {
	t := g.records[trace]
	if t != nil {
		if parts := t.gatewayIntervals(); len(parts) > 0 {
			return parts
		}
	}
	u := g.records[usage]
	if u != nil && duration(u.FirstTokenMs) != nil && duration(u.TotalMs) != nil && *u.FirstTokenMs <= *u.TotalMs {
		return []interval{{"wait_first", *u.FirstTokenMs}, {"after_first", *u.TotalMs - *u.FirstTokenMs}}
	}
	return []interval{}
}

func (r *record) finalAttempt() *timing.Attempt {
	n := len(r.Attempts)
	if n == 0 || r.AttemptCount <= 0 || r.Attempts[n-1].Index != r.AttemptCount {
		return nil
	}
	return &r.Attempts[n-1]
}

func (g group) coverage() string {
	if len(g.records) == 1 && g.records[usage] != nil {
		return "usage"
	}
	r := g.records[trace]
	if r == nil || r.StartedAt.IsZero() || !r.Stream || status(r.StatusCode) == nil ||
		outcome(r.Outcome) == timing.Unknown || len(r.Attempts) != r.AttemptCount {
		return "partial"
	}
	a := r.finalAttempt()
	if a == nil || status(a.StatusCode) == nil {
		return "partial"
	}
	for _, v := range []*int64{r.AuthMs, r.ReadBodyMs, r.RoutingMs, r.TotalMs, r.ForwardMs,
		r.ConnectMs, r.FirstByteMs, r.UpstreamMs, r.SemanticMs, r.FirstVisibleMs,
		a.ForwardStartMs, a.StartMs, a.DispatchMs, a.ConnectStartMs, a.FirstByteAtMs} {
		if duration(v) == nil {
			return "partial"
		}
	}
	if *a.ForwardStartMs > *a.StartMs || *a.StartMs > *a.DispatchMs ||
		*a.DispatchMs > *a.ConnectStartMs || *a.ConnectStartMs+*r.ConnectMs > *a.FirstByteAtMs ||
		*a.FirstByteAtMs > *a.ForwardStartMs+*r.SemanticMs+1 || *r.SemanticMs > *r.FirstVisibleMs ||
		*r.FirstVisibleMs > *r.ForwardMs || *a.ForwardStartMs+*r.ForwardMs > *r.TotalMs {
		return "partial"
	}
	return "full"
}

// The two independent millisecond floors in start+duration can differ from
// an absolute timestamp by one millisecond. Never turn that into a negative
// stage, or use missing network points as zero-duration observations.
func (r *record) gatewayIntervals() []interval {
	a := r.finalAttempt()
	if a == nil || duration(a.ForwardStartMs) == nil || duration(r.ForwardMs) == nil || duration(r.TotalMs) == nil {
		return nil
	}
	start := *a.ForwardStartMs
	end := start + *r.ForwardMs
	if end > *r.TotalMs {
		return nil
	}
	var parts []interval
	add := func(phase string, ms int64) {
		if ms > 0 {
			parts = append(parts, interval{phase, ms})
		}
	}
	// Routing is measured once, inside the pre-forward window. Differences
	// between later attempts include rescheduling, not just network time.
	first := r.Attempts[0]
	origin := start
	if first.Index == 1 && duration(first.ForwardStartMs) != nil && *first.ForwardStartMs <= start {
		origin = *first.ForwardStartMs
	}
	if duration(r.RoutingMs) != nil && *r.RoutingMs <= origin {
		add("before_routing", origin-*r.RoutingMs)
		add("routing", *r.RoutingMs)
	} else {
		add("before_forward", origin)
	}
	cursor := start
	if duration(a.StartMs) != nil && *a.StartMs >= start && *a.StartMs <= end {
		cursor = *a.StartMs
	}
	add("prior", cursor-origin)

	// Work backward from the last reliably observed output boundary.
	cutoff := end
	tail := ""
	var visible, semantic *int64
	if duration(r.FirstVisibleMs) != nil && *r.FirstVisibleMs <= *r.ForwardMs {
		visible = new(start + *r.FirstVisibleMs)
		cutoff = *visible
	}
	if duration(r.SemanticMs) != nil && start+*r.SemanticMs <= cutoff {
		semantic = new(start + *r.SemanticMs)
		cutoff = *semantic
	}
	if cursor > cutoff {
		return nil
	}
	if duration(a.DispatchMs) != nil && duration(a.FirstByteAtMs) != nil &&
		*a.DispatchMs >= cursor && *a.DispatchMs <= *a.FirstByteAtMs && *a.FirstByteAtMs <= cutoff+1 {
		// Clamp only sub-millisecond boundary rounding. The raw stage values
		// remain unchanged in the independent readings.
		firstByte := min(*a.FirstByteAtMs, cutoff)
		dispatch := min(*a.DispatchMs, firstByte)
		add("before_dispatch", dispatch-cursor)
		network := firstByte - dispatch
		if duration(a.ConnectStartMs) != nil && duration(a.ConnectMs) != nil &&
			*a.ConnectStartMs >= dispatch && *a.ConnectStartMs+*a.ConnectMs <= firstByte {
			add("connection", *a.ConnectMs)
			network -= *a.ConnectMs
		}
		add("wait_byte", network)
		cursor, tail = firstByte, "after_byte"
	}
	if semantic != nil {
		add("wait_semantic", *semantic-cursor)
		cursor, tail = *semantic, "after_semantic"
	}
	if visible != nil {
		add("wait_visible", *visible-cursor)
		cursor, tail = *visible, "after_visible"
	}
	if tail == "" {
		return nil
	}
	add(tail, end-cursor)
	add("after_forward", *r.TotalMs-end)
	return parts
}
