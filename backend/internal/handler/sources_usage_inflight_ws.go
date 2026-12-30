package handler

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// One socket can outlive many usage tasks. Proxy-local turn numbers restart
// at one on failover, so each attempt receives its own callback bindings.
type inflightSocket struct {
	mu      sync.Mutex
	store   *sourcesinflight.Store
	start   sourcesinflight.Start
	current *inflightAttempt
	pending *sourcesinflight.Lease
	closed  bool
}

type inflightAttempt struct {
	socket  *inflightSocket
	account int64
	name    string
	last    int
	rows    map[int]*sourcesinflight.Lease
}

func beginInflightSocket(c *gin.Context, model string, started time.Time) *inflightSocket {
	scope, in := inflightOwner(c)
	if scope == nil || len(model) > 256 {
		return nil
	}
	in.Model, in.Turn, in.Stream, in.StartedAt = strings.Clone(model), 1, true, started
	// Passthrough skips both BeforeRequest and BeforeTurn for its first frame.
	return &inflightSocket{store: scope.store, start: in, pending: scope.store.Begin(in)}
}

func (s *inflightSocket) finish() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		s.pending.End()
		if s.current != nil {
			for _, l := range s.current.rows {
				l.End()
			}
			s.current = nil
		}
	}
}

func (s *inflightSocket) attempt(ctx context.Context, account int64, name string, hooks *service.OpenAIWSIngressHooks) (context.Context, *inflightAttempt) {
	if s == nil {
		return ctx, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ctx, nil
	}
	a := &inflightAttempt{socket: s, account: account, name: name, last: 1, rows: map[int]*sourcesinflight.Lease{1: s.pending}}
	s.pending.Attempt(account, name)
	s.pending = nil
	s.current = a
	before := hooks.BeforeRequest
	hooks.BeforeRequest = func(turn int, payload []byte, model string) error {
		if err := before(turn, payload, model); err != nil {
			return err
		}
		if turn > 1 {
			if strings.TrimSpace(model) == "" {
				model = gjson.GetBytes(payload, "model").String()
			}
			a.begin(turn, model)
		}
		return nil
	}
	return sourcesinflight.WithTurns(ctx, a.firstToken, a.responseID), a
}

func (a *inflightAttempt) begin(turn int, model string) {
	s := a.socket
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current != a || turn <= a.last {
		return
	}
	// The next request may be admitted before the preceding AfterTurn.
	// Bound retained state even if a transport omits a completion callback.
	for n, l := range a.rows {
		if n < turn-1 {
			l.End()
			delete(a.rows, n)
		}
	}
	s.start.Turn += turn - a.last
	a.last = turn
	in := s.start
	in.StartedAt = time.Now()
	if strings.TrimSpace(model) != "" {
		in.Model = model
	}
	l := s.store.Begin(in)
	l.Attempt(a.account, a.name)
	a.rows[turn] = l
}

func (a *inflightAttempt) responseID(turn int, id string) {
	s := a.socket
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == a {
		a.rows[turn].ResponseID(id)
	}
}

func (a *inflightAttempt) firstToken(turn, ms int) {
	s := a.socket
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == a {
		a.rows[turn].FirstToken(ms)
	}
}

// Never control forwarding or settlement from an observer. Stale or absent
// observations simply leave the original task context untouched.
func (a *inflightAttempt) after(ctx context.Context, turn int, err error) (context.Context, func()) {
	var failover *service.UpstreamFailoverError
	if a == nil || errors.As(err, &failover) {
		return ctx, func() {}
	}
	s := a.socket
	s.mu.Lock()
	defer s.mu.Unlock()
	l := a.rows[turn]
	if s.current != a || l == nil {
		return ctx, func() {}
	}
	// Claim just this turn under the attempt lock. A duplicate completion
	// cannot attach to it while billing is still running.
	delete(a.rows, turn)
	return sourcesinflight.WithLease(ctx, l), l.End
}

func (a *inflightAttempt) finish(err error) {
	if a == nil {
		return
	}
	s := a.socket
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current != a {
		return
	}
	s.current = nil
	var failover *service.UpstreamFailoverError
	if errors.As(err, &failover) {
		// Only the failed logical turn can survive into the next proxy.
		// A rejected retry is released by the socket's outer defer.
		s.pending = a.rows[a.last]
		delete(a.rows, a.last)
	}
	for _, l := range a.rows {
		l.End()
	}
}
