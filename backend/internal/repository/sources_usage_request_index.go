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
	usageMessageIndexMigration  = "327_sources_usage_message_digest_notx.sql"
	usageMessageIndex           = "idx_usage_logs_message_digest"
)

// The original prefix DDL names usage_logs without a schema. Require it and
// the ledger to resolve to public on the locked connection. Compare catalog
// attributes rather than the search_path-dependent rendering of CREATE INDEX.
const usageIndexSQL = `
SELECT idx.oid IS NOT NULL,
       COALESCE(idx.relkind = 'i' AND i.indrelid = tbl.oid
         AND am.amname = 'btree' AND NOT i.indisunique AND NOT i.indisexclusion
         AND i.indexprs IS NULL AND first_ops.opcdefault AND i.indoption[0] = 0
         AND i.indcollation[0] = 'pg_catalog."C"'::regcollation
         AND CASE WHEN $2::boolean THEN
           i.indnkeyatts = 1 AND i.indnatts = 1 AND first_key.attname = 'message_id_digest'
           AND pg_catalog.format_type(first_key.atttypid, first_key.atttypmod) = 'character varying(67)'
           AND first_key.attcollation = i.indcollation[0] AND NOT first_key.attnotnull
           AND pg_catalog.pg_get_expr(i.indpred, i.indrelid) = '(message_id_digest IS NOT NULL)'
         ELSE i.indpred IS NULL
           AND i.indnkeyatts = 2 AND i.indnatts = 2
           AND first_key.attname = 'request_id' AND second_key.attname = 'created_at'
           AND i.indcollation[1] = 0 AND i.indoption[1] = 0 AND second_ops.opcdefault
         END, false),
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
func checkUsageIndex(ctx context.Context, db migrationConnection, migration string, prepare bool) error {
	var name string
	switch migration {
	case usageRequestPrefixMigration:
		name = usageRequestPrefixIndex
	case usageMessageIndexMigration:
		name = usageMessageIndex
	default:
		return fmt.Errorf("unexpected usage index migration %s", migration)
	}
	var exists, matches, valid, ready bool
	err := db.QueryRowContext(ctx, usageIndexSQL, name, migration == usageMessageIndexMigration).
		Scan(&exists, &matches, &valid, &ready)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("expected public.usage_logs and public.schema_migrations on the migration search path")
	}
	if err != nil {
		return fmt.Errorf("inspect public.%s: %w", name, err)
	}
	if !exists {
		if prepare {
			return nil
		}
		return fmt.Errorf("missing public.%s", name)
	}
	if !matches {
		return fmt.Errorf("public.%s has an unexpected definition; refusing to replace it", name)
	}
	if prepare && !valid {
		return dropInvalidIndexIfPresent(ctx, db, "public."+name)
	}
	if !valid || !ready {
		return fmt.Errorf("public.%s is invalid or not ready", name)
	}
	return nil
}
