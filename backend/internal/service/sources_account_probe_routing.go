package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const (
	accountProbeRoutingTTL      = 5 * time.Second
	accountProbeRoutingRefresh  = time.Second // refresh ahead of hard expiry under traffic
	accountProbeRoutingTimeout  = 150 * time.Millisecond
	accountProbeRoutingColdWait = 75 * time.Millisecond
	accountProbeRoutingSQL      = `
SELECT p.account_id, COALESCE(ag.group_id, 0)
FROM sources_account_probe_plans p
JOIN accounts a ON a.id = p.account_id AND a.platform = 'openai' AND a.deleted_at IS NULL
LEFT JOIN account_groups ag ON ag.account_id = p.account_id
WHERE p.isolated AND p.guard_enabled`
)

// The snapshot is a preference, never an eligibility list. In particular, it
// must not cache a group's "last good account": the eligible set depends on
// the request, the current native account state and the caller's exclusions.
type accountProbeRoutingGuard struct {
	db    *sql.DB
	cache atomic.Pointer[accountProbeRoutingSnapshot]
}

type accountProbeRoutingSnapshot struct {
	expiresAt time.Time
	byGroup   map[int64]map[int64]struct{} // group 0 is the ungrouped bucket
	all       map[int64]struct{}           // shared simple-mode pool

	// Singleflight per snapshot generation: one short-lived refresh and one
	// shared notification, not a channel retained for each gateway request.
	refresh sync.Once
	done    chan struct{}
}

func newAccountProbeRoutingGuard(db *sql.DB) *accountProbeRoutingGuard {
	g := &accountProbeRoutingGuard{db: db}
	g.invalidate()
	return g
}

func (g *accountProbeRoutingGuard) invalidate() {
	if g != nil {
		// Fence any read that started before the local transaction committed.
		g.cache.Store(&accountProbeRoutingSnapshot{done: make(chan struct{})})
	}
}

func (g *accountProbeRoutingGuard) snapshot(ctx context.Context) *accountProbeRoutingSnapshot {
	if g == nil || g.db == nil || ctx.Err() != nil {
		return nil
	}
	cached := g.cache.Load()
	if cached == nil {
		return nil
	}
	remaining := time.Until(cached.expiresAt)
	if remaining > accountProbeRoutingRefresh {
		return cached
	}
	cached.refresh.Do(func() { go g.refreshSnapshot(cached) })
	if remaining > 0 {
		// Warm requests do not wait for SQL, even with an empty snapshot.
		return cached
	}
	// Only a cold start, explicit invalidation or a long idle gap waits.
	// Bound the caller independently of driver cancellation and pool waits.
	select {
	case <-ctx.Done():
		return nil
	case <-time.After(accountProbeRoutingColdWait):
		return nil
	case <-cached.done:
		return g.cache.Load()
	}
}

func (g *accountProbeRoutingGuard) refreshSnapshot(old *accountProbeRoutingSnapshot) {
	defer close(old.done)
	expiresAt := time.Now().Add(accountProbeRoutingTTL)
	ctx, cancel := context.WithTimeout(context.Background(), accountProbeRoutingTimeout)
	defer cancel()
	next, err := g.load(ctx)
	if err != nil {
		// Drop stale and partial data. Cache the fail-open result too, so a
		// persistent outage cannot turn into a query per request.
		next = &accountProbeRoutingSnapshot{}
		slog.Warn("account probe routing unavailable; using native scheduling")
	}
	next.expiresAt = expiresAt
	next.done = make(chan struct{})
	g.cache.CompareAndSwap(old, next)
}

func (g *accountProbeRoutingGuard) load(ctx context.Context) (*accountProbeRoutingSnapshot, error) {
	rows, err := g.db.QueryContext(ctx, accountProbeRoutingSQL)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	next := &accountProbeRoutingSnapshot{
		byGroup: make(map[int64]map[int64]struct{}),
		all:     make(map[int64]struct{}),
	}
	for rows.Next() {
		var id, groupID int64
		if err := rows.Scan(&id, &groupID); err != nil {
			return nil, err
		}
		if next.byGroup[groupID] == nil {
			next.byGroup[groupID] = make(map[int64]struct{})
		}
		next.byGroup[groupID][id] = struct{}{}
		next.all[id] = struct{}{}
	}
	return next, rows.Err()
}

func (s *OpenAIGatewayService) probeIsolatedAccounts(ctx context.Context, groupID *int64, platform string) map[int64]struct{} {
	if s == nil || s.probeGuard == nil || s.probeGuard.db == nil || compositePoolPlatformDenied(ctx, PlatformOpenAI) {
		return nil
	}
	if openAICompositePoolActive(ctx) {
		if !slices.Contains(CompositeCandidatePlatformsFromContext(ctx), PlatformOpenAI) {
			return nil
		}
	} else if platform != "" && platform != PlatformOpenAI {
		return nil
	}

	snapshot := s.probeGuard.snapshot(ctx)
	if snapshot == nil {
		return nil
	}
	if s.cfg.UsesSharedSimpleModePool() {
		return snapshot.all
	}
	return snapshot.byGroup[derefGroupID(groupID)]
}

type accountProbeRoutingPass struct {
	ctx      context.Context
	excluded map[int64]struct{}
}

type accountProbePoolKey struct{}

type accountProbePool struct {
	groupID  int64
	platform string
	load     func() ([]Account, error)
}

// Share one lazy native bucket between the two passes. Sticky hits need no
// list, and a fallback must neither query the bucket again nor let a stale
// high-priority candidate rejected by the DB recheck fill Top-K a second time.
// Only the original scheduler may determine eligibility and acquire a slot.
func (s *OpenAIGatewayService) accountProbePasses(ctx context.Context, groupID *int64, platform string, excluded map[int64]struct{}) (first, fallback accountProbeRoutingPass) {
	first = accountProbeRoutingPass{ctx: ctx, excluded: excluded}
	isolated := s.probeIsolatedAccounts(ctx, groupID, platform)
	if len(isolated) == 0 {
		return first, fallback
	}
	ids := make(map[int64]struct{}, len(excluded)+len(isolated))
	maps.Copy(ids, excluded)
	maps.Copy(ids, isolated)
	if len(ids) == len(excluded) {
		return first, fallback
	}

	poolContext := func(load func() ([]Account, error)) context.Context {
		return context.WithValue(ctx, accountProbePoolKey{}, accountProbePool{
			groupID: derefGroupID(groupID), platform: NormalizeOpenAICompatiblePlatform(platform), load: load,
		})
	}
	load := sync.OnceValues(func() ([]Account, error) {
		return s.listSchedulableAccounts(ctx, groupID, platform)
	})
	reserve := sync.OnceValues(func() ([]Account, error) {
		accounts, err := load()
		if err != nil {
			return nil, err
		}
		held := make([]Account, 0, min(len(accounts), len(isolated)))
		for i := range accounts {
			if _, ok := isolated[accounts[i].ID]; ok {
				held = append(held, accounts[i])
			}
		}
		return held, nil
	})
	first = accountProbeRoutingPass{ctx: poolContext(load), excluded: ids}
	fallback = accountProbeRoutingPass{ctx: poolContext(reserve), excluded: excluded}
	return first, fallback
}

func (p accountProbeRoutingPass) availableAfter(err error) bool {
	return p.ctx != nil && p.ctx.Err() == nil &&
		(errors.Is(err, ErrNoAvailableAccounts) || errors.Is(err, ErrNoAvailableCompactAccounts))
}

// Only a native no-candidate result permits another selection. A wait plan
// counts as success. This function never wraps forwarding or a user request.
func pickAccountProbe[T any](first, fallback accountProbeRoutingPass, pick func(accountProbeRoutingPass) (*T, error)) (*T, error) {
	selected, err := pick(first)
	if selected != nil || !fallback.availableAfter(err) {
		return selected, err
	}
	selected, reserveErr := pick(fallback)
	if selected == nil && fallback.availableAfter(reserveErr) {
		// Neither pool was eligible. Keep the native compact error and the
		// model-rate-limit diagnostics consumed by the gateway handlers.
		if errors.Is(err, ErrNoAvailableCompactAccounts) || errors.Is(reserveErr, ErrNoAvailableCompactAccounts) {
			return nil, ErrNoAvailableCompactAccounts
		}
		return nil, fmt.Errorf("%w; probe reserve: %w", err, reserveErr)
	}
	return selected, reserveErr
}
