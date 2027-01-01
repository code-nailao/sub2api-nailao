package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
)

const (
	deepSeekUsageRecoveryMigration = "324_sources_deepseek_usage_recovery_notx.sql"
	deepSeekUsageRecoveryIndex     = "idx_deepseek_usage_recovery_due"
	deepSeekUsageRecoveryChecksum  = "a8bdd90410153866bde52cda17925db1efdcde6802e09ec679fd78d7994b5a7d"
)

// Check the keys (including expressions), ordering, predicate, collation and
// access method. Deparse individual keys so schema qualification in the full
// CREATE statement does not depend on the session's search path.
const deepSeekRecoveryIndexSQL = `
SELECT COALESCE(idx.oid::bigint, 0),
       COALESCE(idx.relkind = 'i' AND i.indrelid = tbl.oid AND am.amname = 'btree'
         AND NOT i.indisunique AND NOT i.indisexclusion
         AND i.indnkeyatts = 4 AND i.indnatts = 4 AND i.indoption::text = '0 0 0 0'
         AND i.indcollation[0] = 'pg_catalog."default"'::regcollation AND i.indcollation[1] = 0
         AND i.indcollation[2] = 'pg_catalog."default"'::regcollation AND i.indcollation[3] = 0
         AND NOT EXISTS (
             SELECT FROM pg_catalog.pg_opclass opc
             WHERE opc.oid = ANY(i.indclass) AND NOT opc.opcdefault
         )
         AND pg_catalog.regexp_replace(pg_catalog.pg_get_indexdef(i.indexrelid, 1, false), '[[:space:]]+', ' ', 'g') =
             '( CASE WHEN ((state = ''pending''::text) AND (revision = 0) AND (command IS NULL) AND (usage_log IS NULL)) THEN ''placeholder''::text ELSE ''checkpoint''::text END)'
         AND pg_catalog.regexp_replace(pg_catalog.pg_get_indexdef(i.indexrelid, 2, false), '[[:space:]]+', ' ', 'g') =
             '( CASE WHEN (state = ''ready''::text) THEN updated_at ELSE deadline END)'
         AND pg_catalog.pg_get_indexdef(i.indexrelid, 3, false) = 'request_id'
         AND pg_catalog.pg_get_indexdef(i.indexrelid, 4, false) = 'api_key_id'
         AND pg_catalog.pg_get_expr(i.indpred, i.indrelid) = '(state <> ''settled''::text)', false),
       COALESCE(i.indisvalid, false), COALESCE(i.indisready, false), COALESCE(i.indislive, false),
       COALESCE(NOT i.indisprimary AND NOT i.indisclustered AND NOT i.indisreplident
         AND NOT EXISTS (
             SELECT FROM pg_catalog.pg_depend d
             WHERE (d.refclassid = 'pg_catalog.pg_class'::regclass AND d.refobjid = idx.oid)
                OR (d.classid = 'pg_catalog.pg_class'::regclass AND d.objid = idx.oid AND d.deptype NOT IN ('a', 'n'))
         ), false),
       pg_catalog.pg_has_role(current_user, tbl.relowner, 'USAGE')
FROM pg_catalog.pg_class tbl
JOIN pg_catalog.pg_class ledger ON ledger.oid = pg_catalog.to_regclass('public.schema_migrations')
   AND ledger.relkind = 'r' AND NOT ledger.relispartition
LEFT JOIN pg_catalog.pg_class idx ON idx.relnamespace = tbl.relnamespace AND idx.relname = $1
LEFT JOIN pg_catalog.pg_index i ON i.indexrelid = idx.oid
LEFT JOIN pg_catalog.pg_am am ON am.oid = idx.relam
WHERE tbl.oid = pg_catalog.to_regclass('public.deepseek_usage_journal')
  AND tbl.relkind = 'r' AND NOT tbl.relispartition
  AND tbl.oid = pg_catalog.to_regclass('deepseek_usage_journal')
  AND ledger.oid = pg_catalog.to_regclass('schema_migrations')`

type deepSeekRecoveryIndexState struct {
	oid                         int64
	matches, valid, ready, live bool
	independent, ownsTable      bool
}

func inspectDeepSeekRecoveryIndex(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (deepSeekRecoveryIndexState, error) {
	var state deepSeekRecoveryIndexState
	err := db.QueryRowContext(ctx, deepSeekRecoveryIndexSQL, deepSeekUsageRecoveryIndex).
		Scan(&state.oid, &state.matches, &state.valid, &state.ready, &state.live, &state.independent, &state.ownsTable)
	if errors.Is(err, sql.ErrNoRows) {
		return state, errors.New("expected public.deepseek_usage_journal and public.schema_migrations on the migration search path")
	}
	if err != nil {
		return state, deepSeekRecoveryIndexDBError(ctx, "inspect recovery index", err)
	}
	return state, nil
}

func (state deepSeekRecoveryIndexState) requireUsable() error {
	switch {
	case state.oid == 0:
		return errors.New("recovery index is missing")
	case !state.matches:
		return errors.New("recovery index has an unexpected definition")
	case !state.live:
		return errors.New("recovery index is not live")
	case !state.valid && state.ready:
		return errors.New("recovery index accepts writes but is invalid for queries")
	case !state.valid || !state.ready:
		return errors.New("recovery index is invalid or not ready")
	default:
		return nil
	}
}

func (state deepSeekRecoveryIndexState) requireRemovable() error {
	switch {
	case !state.matches || state.valid || !state.live:
		return errors.New("expected a live, invalid recovery index with the reviewed definition")
	case !state.ownsTable:
		return errors.New("recovery index cleanup requires the table owner")
	case !state.independent:
		return errors.New("recovery index has dependencies; refusing to remove it")
	default:
		return nil
	}
}

func verifyDeepSeekRecoveryIndex(ctx context.Context, conn migrationConnection) error {
	state, err := inspectDeepSeekRecoveryIndex(ctx, conn)
	if err != nil {
		return err
	}
	return state.requireUsable()
}

func applyDeepSeekRecoveryIndex(ctx context.Context, conn *sql.Conn, content string, approved bool) error {
	// runMigrations has checked the immutable checksum. Qualify this single
	// CREATE INDEX CONCURRENTLY in case a different schema gains a same-name
	// table after catalog verification.
	create := strings.Replace(content, "\n    ON deepseek_usage_journal (", "\n    ON public.deepseek_usage_journal (", 1)
	if create == content {
		return errors.New("unexpected recovery index migration target")
	}
	state, err := inspectDeepSeekRecoveryIndex(ctx, conn)
	if err != nil {
		return err
	}
	if state.oid != 0 {
		if state.valid || !state.matches {
			return state.requireUsable()
		}
		if !approved {
			return errors.New("invalid recovery index requires the approved migration-only command")
		}
		if err := state.requireRemovable(); err != nil {
			return err
		}
		if err := dropDeepSeekRecoveryIndex(ctx, conn, state.oid); err != nil {
			return err
		}
	}
	if _, err := conn.ExecContext(ctx, create); err != nil {
		return deepSeekRecoveryIndexDBError(ctx, "build recovery index", err)
	}
	if err := verifyDeepSeekRecoveryIndex(ctx, conn); err != nil {
		return fmt.Errorf("verify recovery index before recording: %w", err)
	}
	return nil
}

func dropDeepSeekRecoveryIndex(ctx context.Context, conn *sql.Conn, oid int64) error {
	// DROP INDEX CONCURRENTLY cannot keep the identity check and drop in the
	// same transaction. Take the locks only if immediately available and
	// bound the short cleanup transaction, including the ordinary RESTRICT
	// drop. The concurrent rebuild happens after releasing both table locks.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return deepSeekRecoveryIndexDBError(ctx, "begin recovery index cleanup", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "LOCK TABLE ONLY public.schema_migrations IN SHARE MODE NOWAIT"); err != nil {
		return deepSeekRecoveryIndexDBError(ctx, "lock migration ledger for cleanup", err)
	}
	if _, err := tx.ExecContext(ctx, "LOCK TABLE ONLY public.deepseek_usage_journal IN ACCESS EXCLUSIVE MODE NOWAIT"); err != nil {
		return deepSeekRecoveryIndexDBError(ctx, "lock recovery table for cleanup", err)
	}
	var recorded bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT FROM public.schema_migrations WHERE filename = $1)",
		deepSeekUsageRecoveryMigration).Scan(&recorded); err != nil {
		return deepSeekRecoveryIndexDBError(ctx, "verify recovery migration is pending", err)
	}
	if recorded {
		return errors.New("recovery migration is already recorded; refusing to clean up")
	}
	state, err := inspectDeepSeekRecoveryIndex(ctx, tx)
	if err != nil {
		return err
	}
	if state.oid != oid {
		return errors.New("recovery index identity changed before cleanup")
	}
	if err := state.requireRemovable(); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DROP INDEX public."+deepSeekUsageRecoveryIndex+" RESTRICT"); err != nil {
		return deepSeekRecoveryIndexDBError(ctx, "drop invalid recovery index", err)
	}
	var removed bool
	// Even an out-of-band index rename must not turn the name-based drop
	// into removal of another object. Refuse to commit unless the OID is gone.
	if err := tx.QueryRowContext(ctx, "SELECT NOT EXISTS (SELECT FROM pg_catalog.pg_class WHERE oid = $1::oid)", oid).Scan(&removed); err != nil {
		return deepSeekRecoveryIndexDBError(ctx, "verify removed recovery index", err)
	}
	if !removed {
		return errors.New("recovery index identity changed during cleanup")
	}
	if err := tx.Commit(); err != nil {
		return deepSeekRecoveryIndexDBError(ctx, "commit recovery index cleanup", err)
	}
	return nil
}

// DDL errors can include details from triggers or indexed rows. Report only a
// fixed operation and reason, not database error messages, details or queries.
func deepSeekRecoveryIndexDBError(ctx context.Context, operation string, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("%s: %w", operation, ctx.Err())
	}
	var pgError interface{ SQLState() string }
	if errors.As(err, &pgError) {
		code := pgError.SQLState()
		switch {
		case code == "57P03" || strings.HasPrefix(code, "08"):
			// Keep startup's existing database reconnect policy without
			// retaining any driver-supplied message or connection detail.
			return fmt.Errorf("%s: %w", operation, &pq.Error{
				Code: pq.ErrorCode(code), Message: "database temporarily unavailable",
			})
		case code == "55P03":
			return fmt.Errorf("%s: lock unavailable or wait timed out", operation)
		case code == "57014":
			return fmt.Errorf("%s: statement canceled or timed out", operation)
		case code == "42501":
			return fmt.Errorf("%s: insufficient database privileges", operation)
		case code == "2BP01":
			return fmt.Errorf("%s: dependent objects prevent cleanup", operation)
		}
	}
	return fmt.Errorf("%s: database operation failed", operation)
}
