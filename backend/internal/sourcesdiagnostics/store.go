package sourcesdiagnostics

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/processrole"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
)

const (
	batchSize      = 64
	queueSize      = 64
	retentionHours = 24
	purgeBatch     = 256
)

type Handler struct {
	db         *sql.DB
	queries    chan struct{}
	queue      chan timing.Snapshot
	unregister func()
	cancel     context.CancelFunc
	workers    sync.WaitGroup
	stopOnce   sync.Once
	gate       sync.RWMutex
	stopped    bool
	dropped    atomic.Uint64
	samples    sampler
}

// New attaches the process-local sink. Only the background owner expires rows.
func New(db *sql.DB) *Handler {
	h := &Handler{db: db, queries: make(chan struct{}, 2)}
	if db == nil {
		return h
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	if processrole.Default().Role() != processrole.Background {
		h.queue = make(chan timing.Snapshot, queueSize)
		h.unregister = timing.Register(h.enqueue)
		h.workers.Go(h.writeLoop)
	}
	processrole.StartBackground("RequestTimingRetention", func() {
		h.workers.Go(func() { h.expireLoop(ctx) })
	})
	return h
}

// Stop detaches before draining. A callback already in flight cannot send on a
// closed channel. Call after gateway drain and before closing the shared DB.
func (h *Handler) Stop() {
	if h == nil || h.cancel == nil {
		return
	}
	h.stopOnce.Do(func() {
		h.cancel()
		if h.unregister != nil {
			h.unregister()
			h.gate.Lock()
			h.stopped = true
			close(h.queue)
			h.gate.Unlock()
		}
		h.workers.Wait()
	})
}

// Independent token buckets admit low traffic and reserve bandwidth for
// anomalies even during a flood of ordinary requests. No per-ID state.
type sampler struct {
	normal, abnormal, empty atomic.Int64
}

func (b *sampler) allow(s *timing.Snapshot, now time.Time) bool {
	bucket, interval, burst := &b.normal, 10*time.Second, 6
	switch {
	case s.ZeroOutput != nil && *s.ZeroOutput:
		bucket, interval, burst = &b.empty, 5*time.Second, 12
	case s.StatusCode >= 400 || s.AttemptCount > 1 || s.Outcome == timing.Failed || s.Outcome == timing.Canceled || s.Outcome == timing.Incomplete:
		bucket, interval, burst = &b.abnormal, 5*time.Second, 12
	}
	// Virtual finish time advances by one token interval per admitted sample.
	// A concurrent winner may consume this slot. Never spin on the gateway.
	prev := bucket.Load()
	ns := now.UnixNano()
	next := max(ns, prev) + int64(interval)
	return next <= ns+int64(burst)*int64(interval) && bucket.CompareAndSwap(prev, next)
}

func (h *Handler) enqueue(s timing.Snapshot) {
	if !h.samples.allow(&s, time.Now()) {
		return
	}
	h.offer(s)
}

func (h *Handler) offer(s timing.Snapshot) {
	if !h.gate.TryRLock() {
		h.dropped.Add(1)
		return
	}
	defer h.gate.RUnlock()
	if h.stopped || s.APIKeyID <= 0 || len(s.Attempts) > timing.MaxAttempts {
		h.dropped.Add(1)
		return
	}
	select {
	case h.queue <- s:
	default:
		h.dropped.Add(1)
	}
}

func (h *Handler) writeLoop() {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	batch := make([]timing.Snapshot, 0, batchSize)
	flush := func(ctx context.Context) {
		if len(batch) == 0 {
			return
		}
		if err := h.insert(ctx, batch); err != nil {
			h.dropped.Add(uint64(len(batch)))
		}
		clear(batch)
		batch = batch[:0]
	}
	warn := func() {
		if h.dropped.Swap(0) != 0 {
			slog.Warn("Request timing samples dropped")
		}
	}
	defer warn()
	for {
		select {
		case s, ok := <-h.queue:
			if !ok {
				flush(context.Background())
				return
			}
			batch = append(batch, s)
			if len(batch) < batchSize {
				continue
			}
		case <-tick.C:
			warn()
		}
		// A single deadline covers the entire shutdown backlog.
		h.gate.RLock()
		stopped := h.stopped
		h.gate.RUnlock()
		if stopped {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			flush(ctx)
			for s := range h.queue {
				batch = append(batch, s)
				if len(batch) == batchSize {
					flush(ctx)
				}
			}
			flush(ctx)
			return
		}
		flush(context.Background())
	}
}

// A fixed column projection discards all fields outside the storage contract,
// including the user ID. No billing values or unstructured metadata are copied.
const insertSQL = `
INSERT INTO sources_request_timings (
 started_at, api_key_id, account_id, request_id, client_request_id, usage_request_id,
 upstream_request_id, stream, status_code, outcome, zero_output, read_body_ms, auth_ms,
 routing_ms, connect_ms, first_byte_ms, upstream_ms, first_token_ms, first_visible_ms,
 forward_ms, response_ms, total_ms, attempt_count, attempts)
SELECT started_at, api_key_id, NULLIF(account_id,0), NULLIF(request_id,''), NULLIF(client_request_id,''),
 NULLIF(usage_request_id,''), NULLIF(upstream_request_id,''), stream, NULLIF(status_code,0),
 outcome, zero_output, read_body_ms, auth_ms, routing_ms, connect_ms, first_byte_ms, upstream_ms,
 first_token_ms, first_visible_ms, forward_ms, response_ms, total_ms, attempt_count, COALESCE(attempts,'[]')
FROM jsonb_to_recordset($1::jsonb) AS r(
 started_at timestamptz, api_key_id bigint, account_id bigint, request_id text, client_request_id text,
 usage_request_id text, upstream_request_id text, stream boolean, status_code smallint,
 outcome text, zero_output boolean, read_body_ms int, auth_ms int, routing_ms int, connect_ms int,
 first_byte_ms int, upstream_ms int, first_token_ms int, first_visible_ms int, forward_ms int,
 response_ms int, total_ms int, attempt_count int, attempts jsonb)
ON CONFLICT (slot) DO UPDATE SET
 (id, created_at, started_at, api_key_id, account_id, request_id, client_request_id,
 usage_request_id, upstream_request_id, stream, status_code, outcome, zero_output,
 read_body_ms, auth_ms, routing_ms, connect_ms, first_byte_ms, upstream_ms,
 first_token_ms, first_visible_ms, forward_ms, response_ms, total_ms, attempt_count, attempts)
 = (EXCLUDED.id, EXCLUDED.created_at, EXCLUDED.started_at, EXCLUDED.api_key_id,
 EXCLUDED.account_id, EXCLUDED.request_id, EXCLUDED.client_request_id, EXCLUDED.usage_request_id,
 EXCLUDED.upstream_request_id, EXCLUDED.stream, EXCLUDED.status_code, EXCLUDED.outcome,
 EXCLUDED.zero_output, EXCLUDED.read_body_ms, EXCLUDED.auth_ms, EXCLUDED.routing_ms,
 EXCLUDED.connect_ms, EXCLUDED.first_byte_ms, EXCLUDED.upstream_ms, EXCLUDED.first_token_ms,
 EXCLUDED.first_visible_ms, EXCLUDED.forward_ms, EXCLUDED.response_ms, EXCLUDED.total_ms,
 EXCLUDED.attempt_count, EXCLUDED.attempts)
 WHERE sources_request_timings.id < EXCLUDED.id`

func (h *Handler) insert(parent context.Context, batch []timing.Snapshot) error {
	if err := parent.Err(); err != nil {
		return err
	}
	for i := range batch {
		s := &batch[i]
		s.UserID = 0
		s.RequestID, s.ClientRequestID = timing.SafeID(s.RequestID), timing.SafeID(s.ClientRequestID)
		s.UsageRequestID, s.UpstreamRequestID = timing.SafeID(s.UsageRequestID), timing.SafeID(s.UpstreamRequestID)
		s.Outcome = outcome(s.Outcome)
		for j := range s.Attempts {
			a := &s.Attempts[j]
			a.UpstreamRequestID = timing.SafeID(a.UpstreamRequestID)
			a.Outcome = outcome(a.Outcome)
		}
	}
	raw, err := json.Marshal(batch)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, time.Second)
	defer cancel()
	_, err = h.db.ExecContext(ctx, insertSQL, string(raw))
	return err
}

func (h *Handler) expireLoop(ctx context.Context) {
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			n, err := h.expire(ctx)
			if err != nil && ctx.Err() == nil {
				slog.Warn("Request timing retention unavailable")
			}
			if n == purgeBatch {
				timer.Reset(time.Second)
			} else {
				timer.Reset(time.Minute)
			}
		}
	}
}

func (h *Handler) expire(parent context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	result, err := h.db.ExecContext(ctx, `
        DELETE FROM sources_request_timings WHERE slot IN (
          SELECT slot FROM sources_request_timings
          WHERE created_at < now() - $1 * interval '1 hour'
          ORDER BY created_at, id LIMIT $2 FOR UPDATE SKIP LOCKED
        )`, retentionHours, purgeBatch)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
