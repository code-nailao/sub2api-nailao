package sourcesdiagnostics

import (
	"context"
	"log/slog"
	"time"

	"github.com/lib/pq"
)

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
			if n >= purgeBatch {
				timer.Reset(time.Second)
			} else {
				timer.Reset(time.Minute)
			}
		}
	}
}

// Each pass is bounded even when an administrator reduces capacity by a large
// amount. Lateral index probes avoid scanning every live row for excess slots.
// A legacy observation never outlives its original one-day policy.
func (h *Handler) expire(parent context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	// Serialize each small pass with a policy change, not with the
	// request path. Once a larger budget is saved we cannot delete rows
	// based on an earlier, smaller one.
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	p, err := scanPolicy(tx.QueryRowContext(ctx, "SELECT "+policyColumns+" FROM sources_timing_policy WHERE singleton FOR SHARE"))
	if err != nil {
		return 0, err
	}
	var names []string
	var sizes []int
	for i, pool := range pools {
		names = append(names, pool.name)
		sizes = append(sizes, lane(i).slots(&p))
	}
	var expired, evicted int64
	err = tx.QueryRowContext(ctx, `
        WITH legacy AS (
            DELETE FROM sources_request_timings WHERE slot IN (
                SELECT slot FROM sources_request_timings
                WHERE created_at < now() - LEAST(24,$1::int) * interval '1 hour'
                ORDER BY created_at, id LIMIT $2 FOR UPDATE SKIP LOCKED
            ) RETURNING 1
        ), stale AS (
            SELECT reason,slot FROM sources_timing_samples
            WHERE created_at < now() - $1::int * interval '1 hour'
            ORDER BY created_at, id LIMIT $2 FOR UPDATE SKIP LOCKED
        ), excess AS (
            SELECT lane.reason,x.slot FROM unnest($3::text[],$4::int[]) AS lane(reason,quota)
            CROSS JOIN LATERAL (
                SELECT slot FROM sources_timing_samples
                WHERE reason=lane.reason AND slot >= lane.quota
                ORDER BY slot LIMIT $2 FOR UPDATE SKIP LOCKED
            ) x LIMIT $2
        ), removed AS (
            DELETE FROM sources_timing_samples WHERE (reason,slot) IN (
                SELECT * FROM stale UNION ALL SELECT * FROM excess
            ) RETURNING created_at < now() - $1::int * interval '1 hour' AS expired
        )
        SELECT (SELECT count(*) FROM legacy)+count(*) FILTER (WHERE expired),
               count(*) FILTER (WHERE NOT expired) FROM removed
    `, p.RetentionHours, purgeBatch, pq.Array(names), pq.Array(sizes)).Scan(&expired, &evicted)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	h.publish(p)
	h.metrics.expired.Add(expired)
	h.metrics.evicted.Add(evicted)
	return expired + evicted, nil
}
