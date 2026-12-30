// Package sourcesinflight observes admitted requests. Its leases are disposable
// display data and never participate in concurrency, retries or billing.
package sourcesinflight

import (
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/google/uuid"
)

// Item is the complete personal projection. Never marshal the Redis value
// directly to a personal client, even when its owner is an administrator.
type Item struct {
	LiveID       string    `json:"live_id"`
	RequestID    string    `json:"request_id,omitempty"`
	APIKeyID     int64     `json:"api_key_id"`
	Model        string    `json:"model"`
	StartedAt    time.Time `json:"started_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	Stage        string    `json:"stage"`
	Stream       bool      `json:"stream"`
	GroupID      int64     `json:"group_id,omitempty"`
	GroupName    string    `json:"group_name,omitempty"`
	FirstTokenMS *int      `json:"first_token_ms,omitempty"`
	InputTokens  int       `json:"input_tokens,omitempty"`
	OutputTokens int       `json:"output_tokens,omitempty"`
	Turn         int       `json:"turn,omitempty"`
}

type Record struct {
	Item
	UserID       int64  `json:"user_id,omitempty"`
	UserEmail    string `json:"user_email,omitempty"`
	AccountID    int64  `json:"account_id,omitempty"`
	AttemptCount int    `json:"attempt_count,omitempty"`
}

// Start accepts copied metadata only. No request bodies, keys, headers or
// references to pooled request contexts enter the writer.
type Start struct {
	UserID, APIKeyID, GroupID              int64
	UserEmail, GroupName, Model, RequestID string
	StartedAt                              time.Time
	Stream                                 bool
	Turn                                   int
}

func label(s string) string {
	if len(s) > 256 || !utf8.ValidString(s) || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return ""
	}
	return strings.Clone(strings.TrimSpace(s))
}

type Lease struct {
	store *Store
	// Protected by store.mu. A slot belongs to one request or one WS turn.
	row         Record
	tasks       int
	ended       bool
	settleUntil time.Time
	published   bool
}

func (s *Store) Begin(in Start) *Lease {
	if s == nil || in.UserID <= 0 || in.APIKeyID <= 0 || in.Turn < 0 {
		return nil
	}
	model := label(in.Model)
	if model == "" {
		return nil
	}
	now := time.Now().UTC()
	if in.StartedAt.IsZero() || in.StartedAt.After(now) {
		in.StartedAt = now
	}
	l := &Lease{store: s, row: Record{
		Item: Item{LiveID: uuid.NewString(), RequestID: strings.Clone(timing.SafeID(in.RequestID)),
			APIKeyID: in.APIKeyID, Model: model, Stream: in.Stream, StartedAt: in.StartedAt.UTC(),
			Stage: "waiting", Turn: in.Turn},
		UserID: in.UserID, UserEmail: label(in.UserEmail),
	}}
	if in.GroupID > 0 {
		l.row.GroupID, l.row.GroupName = in.GroupID, label(in.GroupName)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || len(s.active) >= maxActive {
		return nil
	}
	s.active[l] = struct{}{}
	s.enqueue(l)
	return l
}

// Attempt counts handler selections including same-account retries. No
// correlation ID is ever used as the identity of a lease.
func (l *Lease) Attempt(accountID int64) {
	if l == nil || accountID <= 0 {
		return
	}
	s := l.store
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.ended || l.row.Stage == "settling" {
		return
	}
	l.row.AccountID = accountID
	l.row.AttemptCount++
	l.row.Stage, l.row.FirstTokenMS = "waiting", nil
	s.enqueue(l)
}

func (l *Lease) Streaming() {
	if l == nil {
		return
	}
	s := l.store
	s.mu.Lock()
	defer s.mu.Unlock()
	if !l.ended && l.row.Stream && l.row.Stage == "waiting" {
		l.row.Stage = "streaming"
		s.enqueue(l)
	}
}

// Result copies only evidence already computed by the gateway. An omitted
// count cannot be distinguished from zero on a partial upstream response.
func (l *Lease) Result(first *int, input, output int, turnID string) {
	if l == nil {
		return
	}
	s := l.store
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.ended {
		return
	}
	if first != nil && *first >= 0 {
		l.row.FirstTokenMS = new(*first)
	}
	if input > 0 {
		l.row.InputTokens = input
	}
	if output > 0 {
		l.row.OutputTokens = output
	}
	if l.row.Turn > 0 {
		l.row.RequestID = strings.Clone(timing.SafeID(turnID))
	}
}

// Settle transfers lifetime to the existing usage task, including queue
// delay. Both the worker's defer and its discard path release the same ref.
func (l *Lease) Settle() func() {
	if l == nil {
		return func() {}
	}
	s := l.store
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.ended {
		return func() {}
	}
	l.tasks++
	l.row.Stage = "settling"
	s.enqueue(l)
	return sync.OnceFunc(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		l.tasks--
		if _, ok := s.active[l]; ok && l.tasks == 0 && l.ended {
			s.enqueue(l)
		}
	})
}

func (l *Lease) End() {
	if l == nil {
		return
	}
	s := l.store
	s.mu.Lock()
	defer s.mu.Unlock()
	if !l.ended {
		l.ended = true
		if l.tasks == 0 {
			s.enqueue(l)
		} else {
			// A lost worker callback must not renew an orphan forever.
			// This deadline belongs only to the display, never to the task.
			l.settleUntil = time.Now().Add(2 * s.ttl)
		}
	}
}
