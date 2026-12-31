package sourcesdiagnostics

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"
)

// A usage lookup is a bounded point read. Do not spend long-running timeline
// query slots on these reads or let a burst of list requests starve timelines.
// Cap the in-process share even when the driver has an unlimited pool.
const (
	maxLookupReads   = 8
	maxLookupWaiters = 64
	lookupQueueWait  = 150 * time.Millisecond
)

var errLookupBusy = errors.New("usage lookup capacity unavailable")

type lookupReads struct {
	slots      chan struct{}
	waiting    chan struct{}
	mu         sync.Mutex
	statements map[usageLookupShape]*sql.Stmt
	closed     bool
}

func newLookupReads(db *sql.DB) *lookupReads {
	n := maxLookupReads
	if cap := db.Stats().MaxOpenConnections; cap > 0 {
		n = min(n, max(1, cap/4))
	}
	return &lookupReads{slots: make(chan struct{}, n), waiting: make(chan struct{}, maxLookupWaiters), statements: make(map[usageLookupShape]*sql.Stmt)}
}

func (s *lookupReads) acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case s.slots <- struct{}{}:
		return nil
	default:
	}
	select {
	case s.waiting <- struct{}{}:
		defer func() { <-s.waiting }()
	default:
		return errLookupBusy
	}
	timer := time.NewTimer(lookupQueueWait)
	defer timer.Stop()
	select {
	case s.slots <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-s.slots
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return errLookupBusy
	}
}

func (s *lookupReads) release() { <-s.slots }

// Only the fixed query shapes are retained. Never cache IDs, identities or
// results. A cancelled first reader does not invalidate future preparations.
func (s *lookupReads) query(ctx context.Context, db *sql.DB, shape usageLookupShape, args ...any) (*sql.Rows, error) {
	s.mu.Lock()
	stmt, closed := s.statements[shape], s.closed
	s.mu.Unlock()
	if closed {
		return nil, errLookupBusy
	}
	if stmt == nil {
		next, err := db.PrepareContext(ctx, usageLookupStatements[shape])
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		stmt, closed = s.statements[shape], s.closed
		if !closed && stmt == nil {
			s.statements[shape] = next
			stmt = next
		}
		s.mu.Unlock()
		if stmt != next {
			_ = next.Close()
		}
		if closed {
			return nil, errLookupBusy
		}
	}
	return stmt.QueryContext(ctx, args...)
}

func (s *lookupReads) close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.closed = true
	statements := s.statements
	s.statements = nil
	s.mu.Unlock()
	for _, stmt := range statements {
		_ = stmt.Close()
	}
}
