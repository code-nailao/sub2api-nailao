package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const (
	usageRequestPrefixMigration = "317_sources_usage_request_prefix_notx.sql"
	usageRequestPrefixIndex     = "idx_usage_logs_request_prefix"
)

// The embedded DDL names usage_logs without a schema. Require it and the
// ledger to resolve to public on the locked connection. Compare catalog
// attributes rather than the search_path-dependent rendering of CREATE INDEX.
const usageRequestPrefixIndexSQL = `
SELECT idx.oid IS NOT NULL,
       COALESCE(idx.relkind = 'i' AND i.indrelid = tbl.oid
         AND am.amname = 'btree' AND NOT i.indisunique AND NOT i.indisexclusion
         AND i.indpred IS NULL AND i.indexprs IS NULL
         AND i.indnkeyatts = 2 AND i.indnatts = 2
         AND first_key.attname = 'request_id' AND second_key.attname = 'created_at'
         AND i.indcollation[0] = 'pg_catalog."C"'::regcollation AND i.indcollation[1] = 0
         AND i.indoption[0] = 0 AND i.indoption[1] = 0
         AND first_ops.opcdefault AND second_ops.opcdefault, false),
       COALESCE(i.indisvalid, false), COALESCE(i.indisready AND i.indislive, false)
FROM pg_catalog.pg_class tbl
LEFT JOIN pg_catalog.pg_class idx ON idx.relnamespace = tbl.relnamespace AND idx.relname = $1
LEFT JOIN pg_catalog.pg_index i ON i.indexrelid = idx.oid
LEFT JOIN pg_catalog.pg_am am ON am.oid = idx.relam
LEFT JOIN pg_catalog.pg_attribute first_key ON first_key.attrelid = tbl.oid AND first_key.attnum = i.indkey[0]
LEFT JOIN pg_catalog.pg_attribute second_key ON second_key.attrelid = tbl.oid AND second_key.attnum = i.indkey[1]
LEFT JOIN pg_catalog.pg_opclass first_ops ON first_ops.oid = i.indclass[0]
LEFT JOIN pg_catalog.pg_opclass second_ops ON second_ops.oid = i.indclass[1]
WHERE tbl.oid = 'public.usage_logs'::regclass AND tbl.oid = 'usage_logs'::regclass
  AND 'public.schema_migrations'::regclass = 'schema_migrations'::regclass`

// Only a pending migration may remove its own failed build. After CREATE
// (including IF NOT EXISTS), and for a recorded migration, fail closed.
func checkUsageRequestPrefixIndex(ctx context.Context, db migrationConnection, prepare bool) error {
	var exists, matches, valid, ready bool
	err := db.QueryRowContext(ctx, usageRequestPrefixIndexSQL, usageRequestPrefixIndex).
		Scan(&exists, &matches, &valid, &ready)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("expected public.usage_logs and public.schema_migrations on the migration search path")
	}
	if err != nil {
		return fmt.Errorf("inspect public.%s: %w", usageRequestPrefixIndex, err)
	}
	if !exists {
		if prepare {
			return nil
		}
		return fmt.Errorf("missing public.%s", usageRequestPrefixIndex)
	}
	if !matches {
		return fmt.Errorf("public.%s has an unexpected definition; refusing to replace it", usageRequestPrefixIndex)
	}
	if prepare && !valid {
		return dropInvalidIndexIfPresent(ctx, db, "public."+usageRequestPrefixIndex)
	}
	if !valid || !ready {
		return fmt.Errorf("public.%s is invalid or not ready", usageRequestPrefixIndex)
	}
	return nil
}
