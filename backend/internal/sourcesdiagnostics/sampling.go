package sourcesdiagnostics

import (
	"math/rand/v2"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
)

// Independent pools protect slow starts, retries and failures from ordinary
// traffic. The shares apply to BOTH admission rate and stored rows. A focus
// session lasts at most an hour and can only rotate its own short-lived pool.
type lane int

const (
	ordinary lane = iota
	slowStart
	critical
	failure
	retry
	disconnect
	zero
	focus
	laneCount
)

var pools = [laneCount]struct {
	name  string
	share int
	burst int
}{
	ordinary:   {"normal", 10, 12},
	slowStart:  {"slow", 40, 32},
	critical:   {"critical", 16, 48},
	failure:    {"error", 9, 24},
	retry:      {"retry", 7, 24},
	disconnect: {"disconnect", 7, 24},
	zero:       {"zero", 5, 12},
	focus:      {"focus", 6, 32},
}

func (l lane) slots(p *policy) int { return p.Capacity * pools[l].share / 100 }

func (l lane) interval(p *policy) int64 {
	horizon := time.Duration(p.RetentionHours) * time.Hour
	if l == focus {
		horizon = time.Hour
	}
	// Even with the largest capacity and shortest retention, a single
	// lane cannot monopolize the writer.
	return int64(max(horizon/time.Duration(l.slots(p)), time.Second/64))
}

type sample struct {
	timing.Snapshot
	Reason string `json:"reason"`
	Slow   bool   `json:"slow"`
	Slot   int    `json:"slot"`
	lane   lane
}

func latency(s *timing.Snapshot) int64 {
	// Buffered output can only be observed once the entire body has been
	// read. Do not classify long non-streaming completions as slow starts.
	if !s.Stream {
		return 0
	}
	var ms int64
	observe := func(observations ...*int64) {
		for _, n := range observations {
			if n != nil && *n > ms {
				ms = *n
			}
		}
	}
	observe(s.SemanticMs, s.FirstTokenMs, s.FirstVisibleMs)
	for i := range s.Attempts {
		a := &s.Attempts[i]
		observe(a.SemanticMs, a.FirstTokenMs, a.FirstVisibleMs)
	}
	return ms
}

func (p *policy) focused(s *timing.Snapshot, now time.Time) bool {
	if p.FocusAccount == nil || p.FocusUntil == nil || !now.Before(*p.FocusUntil) {
		return false
	}
	if s.AccountID == *p.FocusAccount {
		return true
	}
	for i := range s.Attempts {
		if s.Attempts[i].AccountID == *p.FocusAccount {
			return true
		}
	}
	return false
}

func classify(s *timing.Snapshot, p *policy) (lane, bool) {
	elapsed := latency(s)
	slow := elapsed >= int64(p.SlowSeconds)*1000
	switch {
	case elapsed >= int64(p.CriticalSeconds)*1000:
		return critical, true
	case s.ZeroOutput != nil && *s.ZeroOutput:
		return zero, slow
	case s.StatusCode == 499 || s.Outcome == timing.Canceled:
		return disconnect, slow
	case s.StatusCode >= 400 || s.Outcome == timing.Failed || s.Outcome == timing.Incomplete:
		return failure, slow
	case s.AttemptCount > 1:
		return retry, slow
	case slow:
		return slowStart, true
	default:
		return ordinary, false
	}
}

// The hot path is strictly local. A separate database budget bounds the total
// across processes, restarts and overlapping serving generations.
type sampler [laneCount]atomic.Int64

func (b *sampler) allow(l lane, p *policy, now int64) bool {
	bucket := &b[l]
	prev := bucket.Load()
	interval := l.interval(p)
	next := max(now, prev) + interval
	return next <= now+int64(pools[l].burst)*interval && bucket.CompareAndSwap(prev, next)
}

func (h *Handler) enqueue(s timing.Snapshot) {
	p := h.config.Load()
	if p == nil || s.APIKeyID <= 0 || len(s.Attempts) > timing.MaxAttempts {
		h.metrics.limited.Add(1)
		return
	}
	now := time.Now()
	selected, slow := classify(&s, p)
	// Prefer the normal priority lane for anomalous traffic. Focus adds
	// capacity but must never divert these samples into a shorter-lived
	// pool or cause them to lose their emergency queue reserve.
	focused := p.focused(&s, now)
	switch {
	case selected != ordinary && h.samples.allow(selected, p, now.UnixNano()):
	case focused && h.samples.allow(focus, p, now.UnixNano()):
		selected = focus
	case selected == ordinary && rand.IntN(100) >= p.NormalPercent:
		h.metrics.filtered.Add(1)
		return
	case selected == ordinary && h.samples.allow(ordinary, p, now.UnixNano()):
	default:
		h.metrics.limited.Add(1)
		return
	}
	h.offer(sample{Snapshot: s, lane: selected, Reason: pools[selected].name, Slow: slow})
}

// A cursor only advances on admission. The writer serializes these small
// reservations once per batch, under the same transaction as the inserts.
type cursor struct {
	Next int64 `json:"next"`
	Slot int   `json:"slot"`
}

type budgets map[string]cursor

func (b budgets) reserve(batch []sample, p *policy, now time.Time) []sample {
	n := 0
	ns := now.UnixNano()
	for i := range batch {
		s := &batch[i]
		c := b[s.Reason]
		interval := s.lane.interval(p)
		next := max(ns, c.Next) + interval
		// Leave room for batching jitter when the serving bucket was full.
		if next > ns+int64(pools[s.lane].burst+batchSize)*interval {
			continue
		}
		size := s.lane.slots(p)
		s.Slot = c.Slot % size
		b[s.Reason] = cursor{Next: next, Slot: (s.Slot + 1) % size}
		batch[n] = *s
		n++
	}
	return batch[:n]
}
