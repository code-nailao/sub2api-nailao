package sourcesinflight

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
)

// Only overlap reads with the same access on the same Store. Filter includes both the
// authenticated viewer and the requested owner, which may differ for admins.
type listScope struct {
	Filter
	keyID   string
	creator int64
}

type listReads struct {
	mu      sync.Mutex
	pending map[listScope]*listRead
	running int // Includes unshareable and canceled work until it actually exits.
}

type listRead struct {
	done     chan struct{}
	budget   <-chan struct{}
	cancel   context.CancelFunc
	deadline time.Time
	waiters  int
	shared   bool
	result   Snapshot
	models   map[string]Snapshot // Only for different model-only queries sharing a pending fetch.
}

// Bound workers, not just joinable scopes. A stuck connection may outlive
// its last caller, and unshareable reads never enter the pending map.
const maxPendingLists = 64

func (g *listReads) forget(scope listScope, call *listRead) {
	g.mu.Lock()
	g.forgetLocked(scope, call)
	g.mu.Unlock()
}

func (g *listReads) forgetLocked(scope listScope, call *listRead) {
	if call.models != nil {
		for key, other := range g.pending {
			if other == call {
				delete(g.pending, key)
			}
		}
	} else if g.pending[scope] == call {
		delete(g.pending, scope)
	}
}

// A model never changes the Redis command. Keep a distinct admission slot
// per filter, even when sharing the transport and validation. Only inspect
// the bounded pending map under g.mu, and never join a completed read.
func (g *listReads) joinModel(scope listScope, now time.Time) *listRead {
	only := Filter{viewer: scope.viewer, admin: scope.admin, model: scope.model}
	if !only.admin {
		only.user = only.viewer
	}
	if scope.model == "" || scope.Filter != only || g.running >= maxPendingLists {
		return nil
	}
	for key, call := range g.pending {
		peer := scope
		peer.model = key.model
		if key.model == "" || key != peer || !now.Before(call.deadline) {
			continue
		}
		if call.models == nil {
			call.models = map[string]Snapshot{key.model: {}}
		}
		call.models[scope.model] = Snapshot{}
		g.pending[scope] = call
		g.running++
		return call
	}
	return nil
}

// After sealing, each model gets a disjoint segment. Empty matches inherit
// the same coverage flag. Never publish a cross-model snapshot.
func (call *listRead) decode(ctx context.Context, f Filter, batch []any) {
	if call.models == nil {
		call.result = decodeList(ctx, f, batch)
		return
	}
	f.model = "" // The per-model membership test replaces only this predicate.
	out := decodeWindow(ctx, f, batch, call.models)
	if !out.Available {
		return
	}
	rows := out.Items
	out.Items = []Record{}
	for model := range call.models {
		call.models[model] = out
	}
	for len(rows) > 0 {
		model := rows[0].Model
		n := 1
		for n < len(rows) && rows[n].Model == model {
			n++
		}
		out.Items = rows[:n:n]
		call.models[model] = out.limitRows()
		rows = rows[n:]
	}
}

func (s *Store) readList(parent context.Context, f Filter) Snapshot {
	scope := listScope{Filter: f}
	share := f.viewer > 0 && !f.independent
	if principal := adminaccess.FromContext(parent); principal != nil {
		// Only the handler's full-access key path has a stable sharing scope.
		share = share && f.admin && principal.Policy.FullAccess && principal.KeyID != ""
		scope.keyID, scope.creator = principal.KeyID, principal.CreatorID
	}
	g := &s.reads
	g.mu.Lock()
	now := time.Now()
	call := g.pending[scope]
	if share && call == nil {
		call = g.joinModel(scope, now)
	}
	if share && call != nil && now.Before(call.deadline) {
		call.waiters++
		call.shared = true
		g.mu.Unlock()
	} else if g.running >= maxPendingLists {
		// Existing scopes can still be joined. A distinct read must not
		// block its caller on Redis or spawn an unbounded fallback worker.
		g.mu.Unlock()
		return Snapshot{}
	} else {
		// The first caller may leave while others still need this batch.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), cacheTimeout)
		deadline, _ := ctx.Deadline()
		call = &listRead{done: make(chan struct{}), budget: ctx.Done(), cancel: cancel, deadline: deadline, waiters: 1}
		g.running++
		if share {
			if g.pending == nil {
				g.pending = make(map[listScope]*listRead)
			}
			g.pending[scope] = call
		}
		g.mu.Unlock()
		go func() {
			defer cancel()
			batch := s.fetchList(ctx, f)
			// Seal before decoding. A later request must read Redis again,
			// even when this batch is still being validated or delivered.
			if share {
				g.forget(scope, call)
			}
			call.decode(ctx, f, batch)
			g.mu.Lock()
			g.running -= max(1, len(call.models))
			g.mu.Unlock()
			close(call.done)
		}()
	}

	select {
	case <-parent.Done():
		g.mu.Lock()
		call.waiters--
		last := call.waiters == 0
		if last {
			g.forgetLocked(scope, call)
		}
		g.mu.Unlock()
		if last {
			call.cancel()
		}
		return Snapshot{}
	case <-call.done:
	case <-call.budget:
		// Successful completion also releases the timeout context. Only
		// consume a published result, never wait for a late connection.
		select {
		case <-call.done:
		default:
			g.forget(scope, call)
			return Snapshot{}
		}
	}
	if !time.Now().Before(call.deadline) || parent.Err() != nil {
		return Snapshot{}
	}
	out := call.result
	if call.models != nil {
		out = call.models[f.model]
	}
	if call.shared && out.Available {
		// Each caller owns the slice and optional measurements. Allocate
		// storage for those pointers at most once per result.
		out.Items = slices.Clone(out.Items)
		var first []int
		for i := range out.Items {
			if ms := out.Items[i].FirstTokenMS; ms != nil {
				if first == nil {
					first = make([]int, len(out.Items))
				}
				first[i] = *ms
				out.Items[i].FirstTokenMS = &first[i]
			}
		}
	}
	return out
}
