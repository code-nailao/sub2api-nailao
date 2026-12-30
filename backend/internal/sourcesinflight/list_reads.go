package sourcesinflight

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
)

// Only overlap equivalent reads on the same Store. Filter includes both the
// authenticated viewer and the requested owner, which may differ for admins.
type listScope struct {
	Filter
	keyID   string
	creator int64
}

type listReads struct {
	mu      sync.Mutex
	pending map[listScope]*listRead
}

type listRead struct {
	done     chan struct{}
	budget   <-chan struct{}
	cancel   context.CancelFunc
	deadline time.Time
	waiters  int
	shared   bool
	result   Snapshot
}

// Keep unique-filter bursts bounded. Overflow still uses the normal Redis
// pool and read deadline, without retaining another joinable scope.
const maxPendingLists = 64

func (g *listReads) forget(scope listScope, call *listRead) {
	g.mu.Lock()
	if g.pending[scope] == call {
		delete(g.pending, scope)
	}
	g.mu.Unlock()
}

func (s *Store) readList(parent context.Context, f Filter) Snapshot {
	scope := listScope{Filter: f}
	share := f.viewer > 0
	if principal := adminaccess.FromContext(parent); principal != nil {
		// Only the handler's full-access key path has a stable sharing scope.
		share = share && f.admin && principal.Policy.FullAccess && principal.KeyID != ""
		scope.keyID, scope.creator = principal.KeyID, principal.CreatorID
	}
	g := &s.reads
	g.mu.Lock()
	call := g.pending[scope]
	if share && call != nil && time.Now().Before(call.deadline) {
		call.waiters++
		call.shared = true
		g.mu.Unlock()
	} else if !share || len(g.pending) >= maxPendingLists {
		g.mu.Unlock()
		ctx, cancel := context.WithTimeout(parent, cacheTimeout)
		defer cancel()
		return decodeList(ctx, f, s.fetchList(ctx, f))
	} else {
		// The first caller may leave while others still need this batch.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), cacheTimeout)
		deadline, _ := ctx.Deadline()
		call = &listRead{done: make(chan struct{}), budget: ctx.Done(), cancel: cancel, deadline: deadline, waiters: 1}
		if g.pending == nil {
			g.pending = make(map[listScope]*listRead)
		}
		g.pending[scope] = call
		g.mu.Unlock()
		go func() {
			defer cancel()
			batch := s.fetchList(ctx, f)
			// Seal before decoding. A later request must read Redis again,
			// even when this batch is still being validated or delivered.
			g.forget(scope, call)
			call.result = decodeList(ctx, f, batch)
			close(call.done)
		}()
	}

	select {
	case <-parent.Done():
		g.mu.Lock()
		call.waiters--
		if call.waiters == 0 {
			if g.pending[scope] == call {
				delete(g.pending, scope)
			}
			call.cancel()
		}
		g.mu.Unlock()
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
