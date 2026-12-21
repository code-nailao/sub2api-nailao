package sourcesdiagnostics

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/lib/pq"
)

// ResolveUsageLogID is the administrator's fallback for a gateway ID that
// differs from the billing ID. It shares the diagnostic reader's concurrency
// budget, retention, and conflict checks. An ID alone never proves ownership.
func (h *Handler) ResolveUsageLogID(ctx context.Context, id string) (int64, error) {
	if h == nil || h.db == nil || timing.SafeID(id) == "" || strings.HasPrefix(id, "client:") || strings.HasPrefix(id, "local:") {
		return 0, nil
	}
	select {
	case h.queries <- struct{}{}:
		defer func() { <-h.queries }()
	default:
		return 0, errors.New("diagnostic lookup is busy")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	r := reader{tx: tx, f: filter{page: 1, size: 1, hours: historyHours}, rows: make(map[string]*record), retention: 24}
	if p := h.config.Load(); p != nil {
		r.retention = p.RetentionHours
	}
	// These are indexed equality probes, never a scan of historical event JSON.
	if err = r.scan(ctx, trace, timingLookup, pq.Array([]string{id}), 2, true, ""); err != nil {
		return 0, err
	}
	if err = r.scan(ctx, ops, "request_id=$4 OR client_request_id=$4", id, 2, true, ""); err != nil {
		return 0, err
	}

	var match scope
	var seed string
	for _, rec := range r.rows {
		next := rec.scope()
		if next.standalone != "" || (seed != "" && match != next) {
			return 0, nil
		}
		seed, match = rec.key(), next
	}
	if seed == "" {
		return 0, nil
	}
	if err = r.expandScoped(ctx); err != nil {
		return 0, err
	}
	// Render just the matched scope, without loading any personal details.
	r.f.detail = seed
	resolved, err := r.render()
	if err != nil {
		return 0, err
	}
	d, ok := resolved.(detail)
	if !ok {
		return 0, errors.New("unexpected diagnostic lookup result")
	}
	return d.usageRowID, tx.Commit()
}
