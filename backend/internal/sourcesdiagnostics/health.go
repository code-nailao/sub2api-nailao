package sourcesdiagnostics

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"
)

// Counters are deliberately not keyed by user, request or account. They can
// explain overall sample coverage, never the fate of one missing observation.
type counters struct {
	filtered, limited, queueDropped, writeFailed, written, evicted, expired atomic.Int64
}

type health struct {
	Filtered     int64      `json:"filtered"`
	Limited      int64      `json:"limited"`
	QueueDropped int64      `json:"queue_dropped"`
	WriteFailed  int64      `json:"write_failed"`
	Written      int64      `json:"written"`
	Evicted      int64      `json:"evicted"`
	Expired      int64      `json:"expired"`
	UpdatedAt    *time.Time `json:"updated_at"`
}

func (h *Handler) readHealth(ctx context.Context, v *health) error {
	return h.db.QueryRowContext(ctx, `
       SELECT COALESCE(sum(filtered),0), COALESCE(sum(limited),0), COALESCE(sum(queue_dropped),0),
              COALESCE(sum(write_failed),0), COALESCE(sum(written),0), COALESCE(sum(evicted),0),
              COALESCE(sum(expired),0), max(updated_at)
       FROM sources_timing_health
       WHERE hour_bucket BETWEEN floor(extract(epoch FROM now())/3600)-23 AND floor(extract(epoch FROM now())/3600)
    `).Scan(&v.Filtered, &v.Limited, &v.QueueDropped, &v.WriteFailed, &v.Written, &v.Evicted, &v.Expired, &v.UpdatedAt)
}

func (h *Handler) flushHealth(parent context.Context) {
	c := &h.metrics
	v := health{
		Filtered: c.filtered.Swap(0), Limited: c.limited.Swap(0), QueueDropped: c.queueDropped.Swap(0),
		WriteFailed: c.writeFailed.Swap(0), Written: c.written.Swap(0), Evicted: c.evicted.Swap(0), Expired: c.expired.Swap(0),
	}
	if v == (health{}) {
		return
	}
	if v.QueueDropped > 0 || v.WriteFailed > 0 {
		slog.Warn("Request timing samples dropped")
	}
	ctx, cancel := context.WithTimeout(parent, time.Second)
	defer cancel()
	_, err := h.db.ExecContext(ctx, `
       WITH stale AS (
          DELETE FROM sources_timing_health WHERE hour_bucket < floor(extract(epoch FROM now())/3600)-23
       )
       INSERT INTO sources_timing_health AS h
           (hour_bucket, filtered, limited, queue_dropped, write_failed, written, evicted, expired)
       VALUES (floor(extract(epoch FROM now())/3600),$1,$2,$3,$4,$5,$6,$7)
       ON CONFLICT (hour_bucket) DO UPDATE SET
           filtered=h.filtered+EXCLUDED.filtered, limited=h.limited+EXCLUDED.limited,
           queue_dropped=h.queue_dropped+EXCLUDED.queue_dropped, write_failed=h.write_failed+EXCLUDED.write_failed,
           written=h.written+EXCLUDED.written, evicted=h.evicted+EXCLUDED.evicted,
           expired=h.expired+EXCLUDED.expired, updated_at=GREATEST(h.updated_at, EXCLUDED.updated_at)
    `, v.Filtered, v.Limited, v.QueueDropped, v.WriteFailed, v.Written, v.Evicted, v.Expired)
	if err != nil {
		// Preserve observations during a database outage, without growing
		// a queue of historical batches. Health is approximate, not a ledger.
		c.filtered.Add(v.Filtered)
		c.limited.Add(v.Limited)
		c.queueDropped.Add(v.QueueDropped)
		c.writeFailed.Add(v.WriteFailed)
		c.written.Add(v.Written)
		c.evicted.Add(v.Evicted)
		c.expired.Add(v.Expired)
		slog.Warn("Request timing counters unavailable")
	}
}

func (h *Handler) refresh(ctx context.Context) {
	read, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if _, err := h.loadPolicy(read); err != nil && ctx.Err() == nil {
		slog.Warn("Request timing settings unavailable")
	}
}

func (h *Handler) refreshLoop(ctx context.Context) {
	config := time.NewTicker(10 * time.Second)
	healthTick := time.NewTicker(30 * time.Second)
	defer config.Stop()
	defer healthTick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-config.C:
			h.refresh(ctx)
		case <-healthTick.C:
			h.flushHealth(ctx)
		}
	}
}
