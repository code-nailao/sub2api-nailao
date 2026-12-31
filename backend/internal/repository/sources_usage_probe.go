package repository

import (
	"context"
	"database/sql"
	"slices"
	"sync"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
)

// Only unfiltered, newest-first admin probes. PostgreSQL can switch a
// user/date probe to a generic plan that scans a heavy user's entire range.
// Match the whole generated SQL so a new predicate or sort simply opts out.
const (
	adminProbeWhere = "WHERE (request_id = ANY($1) OR upstream_request_id = $2"
	adminProbeOrder = "created_at DESC, id DESC"
)

var usageProbeQueries = [...]string{
	usageProbeSQL(adminProbeWhere+")", "", adminProbeOrder),
	usageProbeSQL(adminProbeWhere+" OR id = ANY($3))", "", adminProbeOrder),
	usageProbeSQL(adminProbeWhere+" OR message_id_digest = $3)",
		", COALESCE(message_id_digest = $3, false) AS verified_message", adminProbeOrder),
}

// The repository lives with its original pool. database/sql closes driver
// statements with each connection, including on DB.Close.
type usageProbeStatements [len(usageProbeQueries)]struct {
	mu   sync.Mutex
	stmt *sql.Stmt
}

func (r *usageLogRepository) queryUsageMatchPage(ctx context.Context, query string, args []any, probe int) (*sql.Rows, error) {
	if probe > 0 && r.db != nil && r.sql == r.db &&
		dbent.TxFromContext(ctx) == nil && adminaccess.RestrictedFromContext(ctx) == nil {
		if stmt := r.exactProbes.prepare(ctx, r.db, query); stmt != nil {
			return stmt.QueryContext(ctx, args...)
		}
	}
	return r.sql.QueryContext(ctx, query, args...)
}

// Never queue behind another request's prepare or retain a failed attempt.
// Only preparation can fall back. An executed query is never retried here.
func (p *usageProbeStatements) prepare(ctx context.Context, db *sql.DB, query string) *sql.Stmt {
	i := slices.Index(usageProbeQueries[:], query)
	if i < 0 {
		return nil
	}
	slot := &p[i]
	if !slot.mu.TryLock() {
		return nil
	}
	defer slot.mu.Unlock()
	if slot.stmt != nil {
		return slot.stmt
	}
	stmt, err := db.PrepareContext(ctx, usageProbeQueries[i])
	if err != nil {
		return nil
	}
	if ctx.Err() != nil {
		_ = stmt.Close()
		return nil
	}
	slot.stmt = stmt
	return stmt
}
