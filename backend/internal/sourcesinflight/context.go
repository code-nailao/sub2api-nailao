package sourcesinflight

import "context"

type leaseKey struct{}
type turnsKey struct{}

func WithLease(ctx context.Context, l *Lease) context.Context {
	if l == nil {
		return ctx
	}
	return context.WithValue(ctx, leaseKey{}, l)
}

// From only returns the exact lease handed to this request or usage task.
// Connection-wide contexts do not implicitly select a current turn.
func From(ctx context.Context) *Lease {
	if ctx == nil {
		return nil
	}
	l, _ := ctx.Value(leaseKey{}).(*Lease)
	return l
}

func WithTurns(ctx context.Context, observe func(int, int)) context.Context {
	return context.WithValue(ctx, turnsKey{}, observe)
}

// FirstToken consumes the existing protocol parser's decision once, without
// reparsing frames. Negative ms means only the event itself was observed.
func FirstToken(ctx context.Context, turn, ms int) {
	if ctx == nil {
		return
	}
	if turn == 0 {
		From(ctx).FirstToken(ms)
	} else if observe, ok := ctx.Value(turnsKey{}).(func(int, int)); ok {
		observe(turn, ms)
	}
}

func (l *Lease) FirstToken(ms int) {
	if l == nil {
		return
	}
	s := l.store
	s.mu.Lock()
	defer s.mu.Unlock()
	if !l.ended && l.row.Stream && l.row.Stage != "settling" && l.row.FirstTokenMS == nil {
		if ms >= 0 {
			l.row.FirstTokenMS = new(ms)
		} else if l.row.Stage == "streaming" {
			return
		}
		l.row.Stage = "streaming"
		s.enqueue(l)
	}
}
