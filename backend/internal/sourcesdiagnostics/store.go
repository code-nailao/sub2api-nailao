package sourcesdiagnostics

import (
	"context"
	"database/sql"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/processrole"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
)

const (
	batchSize  = 64
	queueSize  = 512
	purgeBatch = 256
)

type Handler struct {
	db         *sql.DB
	queries    chan struct{}
	lookups    *lookupReads
	queue      chan sample
	unregister func()
	cancel     context.CancelFunc
	workers    sync.WaitGroup
	stopOnce   sync.Once
	gate       sync.RWMutex
	stopped    bool
	config     atomic.Pointer[policy]
	metrics    counters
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
	h.lookups = newLookupReads(db)
	h.refresh(ctx)
	h.workers.Go(func() { h.refreshLoop(ctx) })
	if processrole.Default().Role() != processrole.Background {
		h.queue = make(chan sample, queueSize)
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
		h.lookups.close()
		if h.unregister != nil {
			h.unregister()
			h.gate.Lock()
			h.stopped = true
			close(h.queue)
			h.gate.Unlock()
		}
		h.workers.Wait()
		if h.db != nil {
			h.flushHealth(context.Background())
		}
	})
}

func (h *Handler) offer(s sample) {
	if !h.gate.TryRLock() {
		h.metrics.queueDropped.Add(1)
		return
	}
	defer h.gate.RUnlock()
	// Do not let ordinary or boosted samples occupy the emergency reserve.
	if h.stopped || ((s.lane == ordinary || s.lane == focus) && len(h.queue) >= cap(h.queue)*3/4 && cap(h.queue) >= 4) {
		h.metrics.queueDropped.Add(1)
		return
	}
	select {
	case h.queue <- s:
	default:
		h.metrics.queueDropped.Add(1)
	}
}

func (h *Handler) writeLoop() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	batch := make([]sample, 0, batchSize)
	flush := func(ctx context.Context) {
		if len(batch) == 0 {
			return
		}
		if err := h.insert(ctx, batch); err != nil {
			h.metrics.writeFailed.Add(int64(len(batch)))
		}
		clear(batch)
		batch = batch[:0]
	}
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
WITH incoming AS (
 SELECT * FROM jsonb_to_recordset($1::jsonb) AS r(
 reason text, slot int, slow boolean, semantic_ms int,
 started_at timestamptz, api_key_id bigint, account_id bigint, request_id text, client_request_id text,
 usage_request_id text, upstream_request_id text, stream boolean, status_code smallint,
 outcome text, zero_output boolean, read_body_ms int, auth_ms int, routing_ms int, connect_ms int,
 first_byte_ms int, upstream_ms int, first_token_ms int, first_visible_ms int, forward_ms int,
 response_ms int, total_ms int, attempt_count int, attempts jsonb)
), advance AS (
 UPDATE sources_timing_budget SET lanes=$2::jsonb WHERE singleton
), written AS (
INSERT INTO sources_timing_samples (
 reason, slot, slow, semantic_ms, started_at, api_key_id, account_id, request_id, client_request_id, usage_request_id,
 upstream_request_id, stream, status_code, outcome, zero_output, read_body_ms, auth_ms,
 routing_ms, connect_ms, first_byte_ms, upstream_ms, first_token_ms, first_visible_ms,
 forward_ms, response_ms, total_ms, attempt_count, attempts)
SELECT reason, slot, slow, semantic_ms, started_at, api_key_id, NULLIF(account_id,0), NULLIF(request_id,''), NULLIF(client_request_id,''),
 NULLIF(usage_request_id,''), NULLIF(upstream_request_id,''), stream, NULLIF(status_code,0),
 outcome, zero_output, read_body_ms, auth_ms, routing_ms, connect_ms, first_byte_ms, upstream_ms,
 first_token_ms, first_visible_ms, forward_ms, response_ms, total_ms, attempt_count, COALESCE(attempts,'[]')
FROM incoming
ON CONFLICT (reason, slot) DO UPDATE SET
 (id, slow, semantic_ms, created_at, started_at, api_key_id, account_id, request_id, client_request_id,
 usage_request_id, upstream_request_id, stream, status_code, outcome, zero_output,
 read_body_ms, auth_ms, routing_ms, connect_ms, first_byte_ms, upstream_ms,
 first_token_ms, first_visible_ms, forward_ms, response_ms, total_ms, attempt_count, attempts)
 = (EXCLUDED.id, EXCLUDED.slow, EXCLUDED.semantic_ms, EXCLUDED.created_at, EXCLUDED.started_at, EXCLUDED.api_key_id,
 EXCLUDED.account_id, EXCLUDED.request_id, EXCLUDED.client_request_id, EXCLUDED.usage_request_id,
 EXCLUDED.upstream_request_id, EXCLUDED.stream, EXCLUDED.status_code, EXCLUDED.outcome,
 EXCLUDED.zero_output, EXCLUDED.read_body_ms, EXCLUDED.auth_ms, EXCLUDED.routing_ms,
 EXCLUDED.connect_ms, EXCLUDED.first_byte_ms, EXCLUDED.upstream_ms, EXCLUDED.first_token_ms,
 EXCLUDED.first_visible_ms, EXCLUDED.forward_ms, EXCLUDED.response_ms, EXCLUDED.total_ms,
 EXCLUDED.attempt_count, EXCLUDED.attempts)
)
SELECT count(*) FROM incoming JOIN sources_timing_samples USING (reason,slot)`

func sanitize(batch []sample) {
	for i := range batch {
		s := &batch[i]
		s.RequestID, s.ClientRequestID = timing.SafeCorrelationID(s.RequestID), timing.SafeCorrelationID(s.ClientRequestID)
		s.UsageRequestID, s.UpstreamRequestID = timing.SafeCorrelationID(s.UsageRequestID), timing.SafeCorrelationID(s.UpstreamRequestID)
		s.SanitizeResultAliases()
		s.UserID = 0
		s.Outcome = outcome(s.Outcome)
		for j := range s.Attempts {
			a := &s.Attempts[j]
			a.UpstreamRequestID = timing.SafeCorrelationID(a.UpstreamRequestID)
			a.Outcome = outcome(a.Outcome)
		}
	}
}

// Global admission is deliberately off the hot path. The singleton lock
// covers one bounded batch; timeouts drop diagnostics, never replay a request.
func (h *Handler) insert(parent context.Context, batch []sample) error {
	if err := parent.Err(); err != nil {
		return err
	}
	sanitize(batch)
	ctx, cancel := context.WithTimeout(parent, time.Second)
	defer cancel()
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var p policy
	var now time.Time
	var state []byte
	err = tx.QueryRowContext(ctx, `
        SELECT lanes, clock_timestamp(), retention_hours, capacity
        FROM sources_timing_budget b CROSS JOIN sources_timing_policy p
        WHERE b.singleton AND p.singleton FOR UPDATE OF b
    `).Scan(&state, &now, &p.RetentionHours, &p.Capacity)
	if err != nil {
		return err
	}
	var limits budgets
	if err := json.Unmarshal(state, &limits); err != nil {
		return err
	}
	accepted := limits.reserve(batch, &p, now)
	if len(accepted) == 0 {
		h.metrics.limited.Add(int64(len(batch)))
		return nil
	}
	raw, err := json.Marshal(accepted)
	if err != nil {
		return err
	}
	state, err = json.Marshal(limits)
	if err != nil {
		return err
	}
	var replaced int64
	if err := tx.QueryRowContext(ctx, insertSQL, string(raw), string(state)).Scan(&replaced); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	h.metrics.limited.Add(int64(len(batch) - len(accepted)))
	h.metrics.written.Add(int64(len(accepted)))
	h.metrics.evicted.Add(replaced)
	return nil
}
