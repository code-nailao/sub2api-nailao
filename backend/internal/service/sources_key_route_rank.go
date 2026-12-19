package service

import (
	"container/list"
	"context"
	"crypto/sha256"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

// SmartRouteRanker is shared by all smart keys in a process. It retains neither
// user-specific rates nor bindings. Only the caller decides which groups may serve.
type SmartRouteRanker struct {
	monitor *ChannelMonitorV2Service

	mu                   sync.Mutex
	health               map[smartRouteKey]*smartRouteHealth
	order                list.List
	quality              map[smartRouteKey]smartRouteQuality
	refreshAt, expiresAt time.Time
	refreshing           bool
}

func NewSmartRouteRanker(monitor *ChannelMonitorV2Service) *SmartRouteRanker {
	return &SmartRouteRanker{monitor: monitor}
}

type smartRouteKey struct {
	groupID int64
	model   [sha256.Size]byte
}

// A fixed-size key cannot pin request buffers or conflate long names sharing a prefix.
func smartRouteModel(model string) [sha256.Size]byte {
	return sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(model))))
}

type smartRouteCandidate struct {
	group       *Group
	readyAt     time.Time
	reserved    bool
	quality     smartRouteQuality
	rate, score float64
}

type smartRoutePrices struct {
	count    int
	free     bool
	cheapest float64
}

func (p *smartRoutePrices) add(rate float64) {
	p.count++
	if rate == 0 {
		p.free = true
	} else if p.cheapest == 0 || rate < p.cheapest {
		p.cheapest = rate
	}
}

func (p smartRoutePrices) cost(rate float64) float64 {
	if rate < 0 || p.count < 2 {
		return 0.5
	}
	if rate == 0 {
		return 1
	}
	ratio := p.cheapest / rate
	if p.free {
		ratio *= 0.85
	}
	return min(1, ratio)
}

// Rank orders already eligible groups before dispatch. It never sends a request,
// retries a failure, adds a bound group, or changes the caller's slice.
func (r *SmartRouteRanker) Rank(ctx context.Context, groups []*Group, model string, rates map[int64]float64, boundID int64) []*Group {
	if r == nil || len(groups) < 2 || len(groups) > MaxAPIKeyRouteGroups {
		return groups
	}
	key := smartRouteKey{model: smartRouteModel(model)}
	var candidates [MaxAPIKeyRouteGroups]smartRouteCandidate
	pending := candidates[:len(groups)]
	for i, group := range groups {
		if group == nil || group.ID <= 0 {
			return groups
		}
		rate, ok := rates[group.ID]
		if !ok || rate < 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
			rate = -1 // Missing differs from an explicit zero multiplier.
		}
		pending[i] = smartRouteCandidate{group: group, rate: rate}
	}

	// The short critical section also reserves recovery for just the first
	// choice. No monitor I/O or user callbacks run under the lock.
	active := ctx == nil || ctx.Err() == nil
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if active {
		r.refreshIfDue(now)
	}
	var all, healthy smartRoutePrices
	for i := range pending {
		c := &pending[i]
		key.groupID = c.group.ID
		h := r.health[key]
		c.readyAt = h.readyAt(now)
		c.reserved = h != nil && now.Before(h.reservedUntil)
		c.quality = r.qualityFor(key, now)
		if c.rate >= 0 {
			all.add(c.rate)
			if c.readyAt.IsZero() && !c.quality.failing {
				healthy.add(c.rate)
			}
		}
	}
	// Broken cheap routes must not compress the price spread of usable routes.
	if healthy.count > 0 {
		all.free = healthy.free
		if healthy.cheapest > 0 {
			all.cheapest = healthy.cheapest
		}
	}
	for i := range pending {
		c := &pending[i]
		priority := 1 - float64(i)/float64(len(pending)-1)
		c.score = (0.48*all.cost(c.rate) + c.quality.signal + 0.02*priority) * c.quality.penalty
		if c.group.ID == boundID && c.readyAt.IsZero() && !c.quality.failing {
			c.score = 2 // A healthy binding always beats the maximum weighted score of 1.
		}
	}

	out := make([]*Group, 0, len(groups))
	for len(pending) > 0 {
		i := smartRouteBest(pending)
		out = append(out, pending[i].group)
		pending = slices.Delete(pending, i, i+1)
	}
	key.groupID = out[0].ID
	if active {
		r.health[key].reserveRecovery(now)
	}
	return out
}

// Ready groups have a zero deadline. Among cooling groups prefer the earliest
// recovery, leaving groups with an outstanding recovery request until last.
// Compare ties to the best remaining score to avoid a non-transitive comparator.
func smartRouteBest(cs []smartRouteCandidate) int {
	best := 0
	for i, c := range cs {
		b := cs[best]
		if c.reserved != b.reserved {
			if !c.reserved {
				best = i
			}
			continue
		}
		if c.readyAt.Before(b.readyAt) || c.readyAt.Equal(b.readyAt) && c.score > b.score {
			best = i
		}
	}
	for i, c := range cs[:best] {
		if c.reserved == cs[best].reserved && c.readyAt.Equal(cs[best].readyAt) && c.score >= cs[best].score-0.02 {
			return i
		}
	}
	return best
}
