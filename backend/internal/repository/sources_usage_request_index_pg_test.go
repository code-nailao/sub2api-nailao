//go:build integration || dashboardpg

package repository

import (
	"context"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Exercise the embedded migration and reviewed deployment path in a private,
// socket-only cluster. Never remove ledger rows from a shared test database.
func TestSourcesUsageRequestIndexPostgres(t *testing.T) {
	const (
		migration = "317_sources_usage_request_prefix_notx.sql"
		index     = "idx_usage_logs_request_prefix"
	)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	db := sourcesTemporaryPostgres(t)
	require.NoError(t, ApplyMigrations(ctx, db))
	exec := func(t *testing.T, q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	history := func(t *testing.T) string {
		t.Helper()
		var ledger string
		require.NoError(t, db.QueryRowContext(ctx, "SELECT jsonb_object_agg(filename, checksum)::text FROM public.schema_migrations").Scan(&ledger))
		return ledger
	}
	original := history(t)
	state := func(t *testing.T, wantValid, wantReady, wantRecorded bool) int64 {
		t.Helper()
		var oid int64
		var valid, ready, recorded bool
		require.NoError(t, db.QueryRowContext(ctx, `
			SELECT indexrelid::bigint, indisvalid, indisready,
			       EXISTS (SELECT 1 FROM public.schema_migrations WHERE filename=$1)
			FROM pg_index WHERE indexrelid=to_regclass($2)`, migration, "public."+index).
			Scan(&oid, &valid, &ready, &recorded))
		t.Logf("valid=%t ready=%t recorded=%t", valid, ready, recorded)
		require.Equal(t, wantValid, valid)
		require.Equal(t, wantReady, ready)
		require.Equal(t, wantRecorded, recorded)
		return oid
	}
	apply := func(t *testing.T) error {
		t.Helper()
		pending, err := ListSourcesPendingMigrations(ctx, db)
		require.NoError(t, err)
		require.Equal(t, []string{migration}, pending)
		return ApplySourcesDeploymentMigrations(ctx, db, pending)
	}
	// Keep the migration connection's settings stable while another connection
	// holds the write lock that concurrent index creation waits for.
	blocker, err := db.Conn(ctx)
	require.NoError(t, err)
	defer func() { _ = blocker.Close() }()
	db.SetMaxOpenConns(2)
	exec(t, "SET lock_timeout = '2s'; SET statement_timeout = '30s'")
	settings := func(t *testing.T) {
		t.Helper()
		var statement, lock string
		require.NoError(t, db.QueryRowContext(ctx, "SELECT current_setting('statement_timeout'),current_setting('lock_timeout')").Scan(&statement, &lock))
		require.Equal(t, "30s", statement)
		require.Equal(t, "2s", lock)
	}
	const blockWrites = "LOCK TABLE public.usage_logs IN ROW EXCLUSIVE MODE"
	interrupt := func(t *testing.T, hold string, build func() error) {
		t.Helper()
		tx, err := blocker.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		_, err = tx.ExecContext(ctx, hold)
		require.NoError(t, err)
		err = build()
		settings(t)
		var pgErr *pq.Error
		require.ErrorAs(t, err, &pgErr)
		require.Equal(t, pq.ErrorCode("55P03"), pgErr.Code)
		t.Logf("interrupted build: %v", pgErr)
	}

	t.Run("deployment statement scope", func(t *testing.T) {
		exec(t, "DELETE FROM public.schema_migrations WHERE filename=$1", migration)
		exec(t, "DROP INDEX public."+index)
		exec(t, `CREATE FUNCTION observe_budget() RETURNS event_trigger LANGUAGE plpgsql AS $$
        BEGIN
            IF current_setting('statement_timeout') <> '10min' OR current_setting('lock_timeout') <> '2s' THEN
                RAISE EXCEPTION 'unexpected CREATE budget %', current_setting('statement_timeout');
            END IF;
            PERFORM pg_sleep(current_setting('test.delay')::float8);
        END $$;
        CREATE EVENT TRIGGER observe_build ON ddl_command_start WHEN TAG IN ('CREATE INDEX') EXECUTE FUNCTION observe_budget()`)
		defer exec(t, "DROP EVENT TRIGGER observe_build; DROP FUNCTION observe_budget()")
		require.ErrorContains(t, ApplyMigrations(ctx, db), "unexpected CREATE budget 30s")
		settings(t)
		require.ErrorContains(t, ApplySourcesDeploymentMigrations(ctx, db, []string{migration, migration}), "duplicate")
		exec(t, "UPDATE schema_migrations SET checksum='drift' WHERE filename=(SELECT min(filename) FROM schema_migrations)")
		require.ErrorContains(t, ApplySourcesDeploymentMigrations(ctx, db, []string{migration}), "checksum mismatch")
		exec(t, "UPDATE schema_migrations SET checksum=$1::jsonb->>filename WHERE checksum='drift'", original)
		exec(t, "SET test.delay='45'")
		child, stop := context.WithCancel(ctx)
		defer stop()
		result := make(chan error, 1)
		go func() { result <- ApplySourcesDeploymentMigrations(child, db, []string{migration}) }()
		require.Eventually(t, func() bool {
			var sleeping bool
			err := blocker.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM pg_stat_activity WHERE wait_event='PgSleep' AND query LIKE 'CREATE INDEX CONCURRENTLY%')`).Scan(&sleeping)
			return err == nil && sleeping
		}, 5*time.Second, 20*time.Millisecond)
		stop()
		require.Error(t, <-result)
		pending, err := ListSourcesPendingMigrations(ctx, db)
		require.NoError(t, err)
		require.Equal(t, []string{migration}, pending)
		// lib/pq may discard a canceled connection. Its replacement uses
		// the test DSN's 10s default and must never inherit the raised limit.
		var timeout string
		require.NoError(t, db.QueryRowContext(ctx, "SHOW statement_timeout").Scan(&timeout))
		require.Contains(t, []string{"10s", "30s"}, timeout)
		exec(t, "SET lock_timeout='2s'; SET statement_timeout='30s'; SET test.delay='0'")
		if os.Getenv("SOURCES_TEST_SLOW_PREFIX") == "1" {
			exec(t, "SET test.delay='31'")
		}
		exec(t, `CREATE FUNCTION check_record_budget() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN
            IF current_setting('statement_timeout') <> '30s' THEN
                RAISE EXCEPTION 'timeout leaked into ledger';
            END IF;
            RETURN NEW;
        END $$;
        CREATE TRIGGER check_record BEFORE INSERT ON schema_migrations FOR EACH ROW EXECUTE FUNCTION check_record_budget()`)
		defer exec(t, "DROP TRIGGER check_record ON schema_migrations; DROP FUNCTION check_record_budget()")
		started := time.Now()
		require.NoError(t, apply(t))
		t.Logf("approved build elapsed %s", time.Since(started))
		settings(t)
		state(t, true, true, true)
		require.ErrorContains(t, ApplySourcesDeploymentMigrations(ctx, db, []string{migration}), "differs")
		require.Equal(t, original, history(t))
	})

	t.Run("prebuilt index and historical checksums stay intact", func(t *testing.T) {
		oid := state(t, true, true, true)
		exec(t, "DELETE FROM public.schema_migrations WHERE filename=$1", migration)
		require.NoError(t, apply(t))
		require.Equal(t, oid, state(t, true, true, true))
		require.Equal(t, original, history(t))
	})

	t.Run("interrupted build is repaired before recording despite a shadow index", func(t *testing.T) {
		exec(t, "DELETE FROM public.schema_migrations WHERE filename=$1", migration)
		exec(t, "DROP INDEX public."+index)
		interrupt(t, blockWrites, func() error { return apply(t) })
		failed := state(t, false, false, false)
		exec(t, "CREATE TEMP TABLE other(id bigint); CREATE INDEX "+index+" ON pg_temp.other(id)")
		defer exec(t, "DROP TABLE pg_temp.other")
		var shadow int64
		require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass($1)::bigint", index).Scan(&shadow))
		require.NotEqual(t, failed, shadow)
		require.NoError(t, apply(t))
		rebuilt := state(t, true, true, true)
		require.NotEqual(t, failed, rebuilt)
		var retained int64
		require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass($1)::bigint", "pg_temp."+index).Scan(&retained))
		require.Equal(t, shadow, retained)
		require.NoError(t, ApplyMigrations(ctx, db))
		require.Equal(t, rebuilt, state(t, true, true, true))
		require.Equal(t, original, history(t))
		pending, err := ListSourcesPendingMigrations(ctx, db)
		require.NoError(t, err)
		require.Empty(t, pending)
	})

	exec(t, "DELETE FROM public.schema_migrations WHERE filename=$1", migration)
	exec(t, "DROP INDEX public."+index)
	t.Run("already recorded failed build requires explicit repair", func(t *testing.T) {
		// An old snapshot interrupts a later phase, after indisready is set.
		interrupt(t, "SET TRANSACTION ISOLATION LEVEL REPEATABLE READ; SELECT id FROM public.usage_logs LIMIT 1", func() error { return apply(t) })
		failed := state(t, false, true, false)
		defer exec(t, "DROP INDEX public."+index)
		t.Log("simulate a previously misrecorded migration")
		exec(t, "INSERT INTO public.schema_migrations(filename, checksum) SELECT $1, $2::jsonb->>$1::text", migration, original)
		defer exec(t, "DELETE FROM public.schema_migrations WHERE filename=$1", migration)
		require.ErrorContains(t, ApplyMigrations(ctx, db), "verify recorded migration")
		require.Equal(t, failed, state(t, false, true, true))
		require.Equal(t, original, history(t))
	})
	t.Run("shadow usage table is not a migration target", func(t *testing.T) {
		exec(t, "CREATE TEMP TABLE usage_logs (LIKE public.usage_logs)")
		defer exec(t, "DROP TABLE pg_temp.usage_logs")
		require.ErrorContains(t, apply(t), "public.usage_logs")
		var untouched bool
		require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass($1) IS NULL", index).Scan(&untouched))
		require.True(t, untouched)
	})
	t.Run("verify the created index before recording", func(t *testing.T) {
		// Simulate a successful CREATE that did not produce the required index.
		files := fstest.MapFS{migration: {Data: []byte("CREATE INDEX CONCURRENTLY IF NOT EXISTS " + index + " ON public.usage_logs(created_at)")}}
		require.ErrorContains(t, applyMigrationsFS(ctx, db, files), "before recording")
		defer exec(t, "DROP INDEX public."+index)
		state(t, true, true, false)
	})
	exec(t, "CREATE TABLE public.other_target (LIKE public.usage_logs)")
	for _, tc := range []struct{ name, definition string }{
		{"wrong table", "other_target (request_id COLLATE \"C\", created_at)"},
		{"wrong access method", "usage_logs USING brin (request_id COLLATE \"C\", created_at)"},
		{"wrong column order", "usage_logs (created_at, request_id COLLATE \"C\")"},
		{"default collation", "usage_logs (request_id, created_at)"},
		{"partial", "usage_logs (request_id COLLATE \"C\", created_at) WHERE request_id IS NOT NULL"},
		{"include", "usage_logs (request_id COLLATE \"C\", created_at) INCLUDE (id)"},
		{"direction", "usage_logs (request_id COLLATE \"C\", created_at DESC)"},
		{"operator class", "usage_logs (request_id COLLATE \"C\" varchar_pattern_ops, created_at)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec(t, "CREATE INDEX "+index+" ON public."+tc.definition)
			defer exec(t, "DROP INDEX public."+index)
			oid := state(t, true, true, false)
			require.ErrorContains(t, apply(t), "definition")
			require.Equal(t, oid, state(t, true, true, false))
		})
	}

	t.Run("invalid unrelated index survives", func(t *testing.T) {
		interrupt(t, blockWrites, func() error {
			_, err := db.ExecContext(ctx, "CREATE INDEX CONCURRENTLY "+index+" ON public.usage_logs (created_at)")
			return err
		})
		oid := state(t, false, false, false)
		require.ErrorContains(t, apply(t), "definition")
		require.Equal(t, oid, state(t, false, false, false))
	})
}
