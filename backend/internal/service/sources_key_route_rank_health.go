package service

import (
	"container/list"
	"time"
)

const (
	smartRouteHealthLimit = 5000
	smartRouteWindow      = time.Minute
	smartRouteMaxEvents   = 64
	smartRouteMinDelay    = 15 * time.Second
	smartRouteMaxDelay    = 5 * time.Minute
)

type smartRouteEvent struct {
	at      time.Time
	success bool
}

type smartRouteHealth struct {
	position             *list.Element
	events               []smartRouteEvent
	delay                time.Duration
	until, reservedUntil time.Time
}

func (h *smartRouteHealth) readyAt(now time.Time) time.Time {
	if h == nil || h.delay == 0 {
		return time.Time{}
	}
	if now.Before(h.until) {
		return h.until
	}
	if now.Before(h.reservedUntil) {
		return h.reservedUntil
	}
	return time.Time{}
}

// An idle route should not carry an old incident into a new burst.
func (h *smartRouteHealth) recovering(now time.Time) bool {
	return h != nil && h.delay > 0 && now.Sub(h.until) < 2*smartRouteMaxDelay
}

// Only throttle first-choice traffic during recovery. Selection may still
// skip this group, so an unobserved reservation must expire on its own.
func (h *smartRouteHealth) reserveRecovery(now time.Time) {
	if h.recovering(now) && h.readyAt(now).IsZero() {
		h.reservedUntil = now.Add(time.Minute)
	}
}

// Observe accepts one trusted outcome of actual traffic. Callers omit ambiguous
// results, client errors and local admission failures.
func (r *SmartRouteRanker) Observe(groupID int64, model string, success bool) {
	if r == nil || groupID <= 0 {
		return
	}
	key := smartRouteKey{groupID: groupID, model: smartRouteModel(model)}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	h := r.healthEntry(key, now)
	if h == nil || now.Before(h.until) {
		// Late results cannot shorten or keep extending an active cooldown.
		return
	}
	if !h.recovering(now) {
		h.delay = 0
	}
	h.reservedUntil = time.Time{}
	events := h.events
	for len(events) > 0 && now.Sub(events[0].at) >= smartRouteWindow {
		events = events[1:]
	}
	if len(events) == smartRouteMaxEvents {
		events = events[1:]
	}
	// Keep the slice's backing storage bounded even under continuous traffic.
	if len(events) != len(h.events) {
		copy(h.events, events)
		h.events = h.events[:len(events)]
	}
	h.events = append(h.events, smartRouteEvent{now, success})

	if h.delay > 0 {
		// Require two recent successes before forgiving the previous backoff.
		// A failed recovery immediately starts the next, longer cooldown.
		if success {
			if len(h.events) >= 2 {
				h.delay = 0
			}
			return
		}
	} else {
		failed, consecutive := 0, 0
		for _, event := range h.events {
			if event.success {
				consecutive = 0
			} else {
				failed++
				consecutive++
			}
		}
		if consecutive < 3 && (len(h.events) < 6 || failed*2 < len(h.events)) {
			return
		}
	}
	if h.delay == 0 {
		h.delay = smartRouteMinDelay
	} else {
		h.delay = min(smartRouteMaxDelay, 2*h.delay)
	}
	h.until = now.Add(h.delay)
	h.events = h.events[:0]
}

// Called with r.mu held. Evict in observation order, protecting live cooldowns
// and reservations. Bound the work even when the table is saturated with them.
func (r *SmartRouteRanker) healthEntry(key smartRouteKey, now time.Time) *smartRouteHealth {
	if h := r.health[key]; h != nil {
		r.order.MoveToBack(h.position)
		return h
	}
	if r.health == nil {
		r.health = make(map[smartRouteKey]*smartRouteHealth)
	}
	if len(r.health) >= smartRouteHealthLimit {
		for range 16 {
			oldest := r.order.Front()
			victim, _ := oldest.Value.(smartRouteKey)
			if !r.health[victim].readyAt(now).IsZero() {
				r.order.MoveToBack(oldest)
				continue
			}
			r.order.Remove(oldest)
			delete(r.health, victim)
			break
		}
		if len(r.health) >= smartRouteHealthLimit {
			return nil
		}
	}
	h := &smartRouteHealth{position: r.order.PushBack(key)}
	r.health[key] = h
	return h
}
