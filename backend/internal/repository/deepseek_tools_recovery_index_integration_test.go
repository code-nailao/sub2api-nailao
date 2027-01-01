//go:build integration || dashboardpg

package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

type recoveryIndexFixtureState struct {
	oid                          int64
	valid, ready, live, recorded bool
}

func TestDeepSeekRecoveryIndexInterruptedBuild(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	db := sourcesTemporaryPostgres(t)
	const migration = deepSeekUsageRecoveryMigration
	const qualified = "public." + deepSeekUsageRecoveryIndex
	approved := []string{migration}
	exec := func(t *testing.T, query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	require.NoError(t, ApplyMigrations(ctx, db))
	before, err := readSourcesMigrationLedger(ctx, db)
	require.NoError(t, err)
	require.Equal(t, deepSeekUsageRecoveryChecksum, before[migration])

	// Match the deployment connection's lock timeout on each new connection.
	exec(t, "ALTER DATABASE postgres SET lock_timeout = '2s'")
	db.SetMaxIdleConns(0)
	db.SetMaxOpenConns(4)
	state := func(t *testing.T) recoveryIndexFixtureState {
		t.Helper()
		var s recoveryIndexFixtureState
		require.NoError(t, db.QueryRowContext(ctx, `
			SELECT COALESCE(indexrelid::bigint, 0), COALESCE(indisvalid, false),
			       COALESCE(indisready, false), COALESCE(indislive, false),
			       EXISTS (SELECT FROM public.schema_migrations WHERE filename=$1)
			FROM pg_index RIGHT JOIN (SELECT to_regclass($2) AS oid) target ON target.oid=indexrelid`,
			migration, qualified).Scan(&s.oid, &s.valid, &s.ready, &s.live, &s.recorded))
		return s
	}
	removeRecord := func(t *testing.T) {
		t.Helper()
		result, err := db.ExecContext(ctx, "DELETE FROM public.schema_migrations WHERE filename=$1 AND checksum=$2",
			migration, before[migration])
		require.NoError(t, err)
		n, err := result.RowsAffected()
		require.NoError(t, err)
		require.EqualValues(t, 1, n)
	}
	apply := func() error { return ApplySourcesDeploymentMigrations(ctx, db, approved) }
	assertLedger := func(t *testing.T) {
		t.Helper()
		after, err := readSourcesMigrationLedger(ctx, db)
		require.NoError(t, err)
		require.Equal(t, before, after)
	}

	exec(t, `INSERT INTO public.deepseek_usage_journal
		(request_id, api_key_id, user_id, account_id, deadline, updated_at, state, revision)
		VALUES ('checkpoint-a',1,1,1,now()+interval '1 hour',now()-interval '2 hours','ready',1),
		       ('checkpoint-b',1,1,1,now()-interval '1 hour',now(),'pending',1),
		       ('placeholder-a',1,1,1,now()-interval '2 hours',now(),'pending',0),
		       ('placeholder-b',1,1,1,now()-interval '1 hour',now(),'pending',0),
		       ('future',1,1,1,now()+interval '1 hour',now(),'pending',0),
		       ('settled',1,1,1,now()-interval '3 hours',now(),'settled',1)`)

	t.Run("old snapshot interrupts a write-ready build", func(t *testing.T) {
		initial := state(t)
		require.True(t, initial.valid && initial.ready && initial.live && initial.recorded)
		removeRecord(t)
		exec(t, "DROP INDEX "+qualified)
		require.Zero(t, state(t))
		assertDeepSeekRecoveryIndexQueue(t, db, false)

		old, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
		require.NoError(t, err)
		defer func() { _ = old.Rollback() }()
		_, err = old.ExecContext(ctx, "SELECT request_id FROM public.deepseek_usage_journal LIMIT 1")
		require.NoError(t, err)
		done := make(chan error, 1)
		buildCtx, stopBuild := context.WithCancel(ctx)
		defer stopBuild()
		go func() { done <- ApplySourcesDeploymentMigrations(buildCtx, db, approved) }()
		require.Eventually(t, func() bool {
			var waiting bool
			err := db.QueryRowContext(ctx, `SELECT EXISTS (
				SELECT FROM pg_catalog.pg_stat_progress_create_index p
				JOIN pg_catalog.pg_index i ON i.indexrelid=p.index_relid
				WHERE p.relid='public.deepseek_usage_journal'::regclass
				AND p.phase='waiting for old snapshots' AND i.indisready AND NOT i.indisvalid
			)`).Scan(&waiting)
			return err == nil && waiting
		}, 5*time.Second, 10*time.Millisecond)
		require.ErrorContains(t, <-done, "build recovery index: lock unavailable or wait timed out")
		failed := state(t)
		require.NotZero(t, failed.oid)
		require.NotEqual(t, initial.oid, failed.oid)
		require.True(t, failed.ready && failed.live)
		require.False(t, failed.valid || failed.recorded)
		assertDeepSeekRecoveryIndexQueue(t, db, false)
		pending, err := ListSourcesPendingMigrations(ctx, db)
		require.NoError(t, err)
		require.Equal(t, approved, pending)

		require.ErrorContains(t, apply(), "lock recovery table for cleanup")
		require.Equal(t, failed, state(t))
		require.NoError(t, old.Rollback())

		require.ErrorContains(t, ApplyMigrations(ctx, db), "requires the approved migration-only command")
		require.Error(t, ApplySourcesDeploymentMigrations(ctx, db, []string{migration, migration}))
		t.Run("requires database ownership", func(t *testing.T) {
			exec(t, "CREATE ROLE recovery_reader")
			conn, err := db.Conn(ctx)
			require.NoError(t, err)
			defer func() { _ = conn.Close() }()
			_, err = conn.ExecContext(ctx, "SET ROLE recovery_reader")
			require.NoError(t, err)
			ddl, err := migrations.FS.ReadFile(migration)
			require.NoError(t, err)
			require.ErrorContains(t, applyDeepSeekRecoveryIndex(ctx, conn, string(ddl), true), "requires the table owner")
			require.Equal(t, failed, state(t))
		})
		exec(t, "UPDATE public.schema_migrations SET checksum='drift' WHERE filename='254_deepseek_tools.sql'")
		require.ErrorContains(t, apply(), "checksum mismatch")
		exec(t, "UPDATE public.schema_migrations SET checksum=$1 WHERE filename='254_deepseek_tools.sql'", before["254_deepseek_tools.sql"])
		require.Equal(t, failed, state(t))

		exec(t, "ALTER INDEX "+qualified+" DEPENDS ON EXTENSION plpgsql")
		require.ErrorContains(t, apply(), "has dependencies")
		require.Equal(t, failed, state(t))
		exec(t, "ALTER INDEX "+qualified+" NO DEPENDS ON EXTENSION plpgsql")

		// Fabricate a record of the interrupted build to prove that both
		// startup roles report drift and leave the DDL and ledger untouched.
		exec(t, "INSERT INTO public.schema_migrations (filename,checksum) VALUES ($1,$2)", migration, before[migration])
		require.ErrorContains(t, ApplyMigrations(ctx, db), "verify recorded migration")
		require.ErrorContains(t, verifySourcesMigrations(ctx, db, migrations.FS), "verify recorded migration")
		recordedFailure := failed
		recordedFailure.recorded = true
		require.Equal(t, recordedFailure, state(t))
		assertLedger(t)
		removeRecord(t)

		require.NoError(t, apply())
		rebuilt := state(t)
		require.NotEqual(t, failed.oid, rebuilt.oid)
		require.True(t, rebuilt.valid && rebuilt.ready && rebuilt.live && rebuilt.recorded)
		assertDeepSeekRecoveryIndexQueue(t, db, true)
		assertLedger(t)
	})

	t.Run("verified prebuilt index records without running CREATE", func(t *testing.T) {
		built := state(t)
		removeRecord(t)
		exec(t, `CREATE FUNCTION fixture_build_failure() RETURNS event_trigger LANGUAGE plpgsql AS $$
			BEGIN RAISE EXCEPTION 'synthetic sensitive error detail'; END $$;
			CREATE EVENT TRIGGER fixture_build_failure ON ddl_command_start
			WHEN TAG IN ('CREATE INDEX') EXECUTE FUNCTION fixture_build_failure()`)
		defer exec(t, "DROP EVENT TRIGGER fixture_build_failure; DROP FUNCTION fixture_build_failure()")

		require.NoError(t, apply())
		require.Equal(t, built, state(t))
		assertLedger(t)
		require.NoError(t, verifySourcesMigrations(ctx, db, migrations.FS))

		removeRecord(t)
		exec(t, "DROP INDEX "+qualified)
		err := apply()
		require.ErrorContains(t, err, "build recovery index: database operation failed")
		require.NotContains(t, err.Error(), "synthetic sensitive error detail")
		require.Zero(t, state(t))
	})

	t.Run("same name with different definition is retained", func(t *testing.T) {
		exec(t, "CREATE TABLE public.recovery_other (LIKE public.deepseek_usage_journal)")
		exec(t, "CREATE INDEX "+deepSeekUsageRecoveryIndex+" ON public.recovery_other (request_id)")
		wrong := state(t)
		require.NotZero(t, wrong.oid)
		require.ErrorContains(t, apply(), "unexpected definition")
		require.Equal(t, wrong, state(t))
		exec(t, "DROP INDEX "+qualified)

		writer, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = writer.Rollback() }()
		_, err = writer.ExecContext(ctx, "LOCK TABLE public.deepseek_usage_journal IN ROW EXCLUSIVE MODE")
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, "CREATE INDEX CONCURRENTLY "+deepSeekUsageRecoveryIndex+" ON public.deepseek_usage_journal (request_id)")
		require.Error(t, err)
		require.NoError(t, writer.Rollback())
		wrong = state(t)
		require.NotZero(t, wrong.oid)
		require.False(t, wrong.valid)
		require.ErrorContains(t, apply(), "unexpected definition")
		require.Equal(t, wrong, state(t))
	})
}

func assertDeepSeekRecoveryIndexQueue(t *testing.T, db *sql.DB, indexed bool) {
	t.Helper()
	ctx := t.Context()
	repo := &usageBillingRepository{db: db}
	for _, tc := range []struct {
		placeholders bool
		first, next  string
	}{
		{false, "checkpoint-a", "checkpoint-b"},
		{true, "placeholder-a", "placeholder-b"},
	} {
		q := service.DeepSeekUsageRecoveryQuery{Placeholders: tc.placeholders, Limit: 1}
		first, err := repo.ListDeepSeekUsageRecoveryPage(ctx, q)
		require.NoError(t, err)
		require.Len(t, first, 1)
		require.Equal(t, tc.first, first[0].RequestID)
		q.After = &first[0]
		next, err := repo.ListDeepSeekUsageRecoveryPage(ctx, q)
		require.NoError(t, err)
		require.Len(t, next, 1)
		require.Equal(t, tc.next, next[0].RequestID)
		require.True(t, first[0].Through.Equal(next[0].Through))

		// With sequential scans discouraged, check eligibility as an ordered
		// access path. This fixture does not measure production throughput.
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		require.NoError(t, err)
		t.Cleanup(func() { _ = tx.Rollback() })
		_, err = tx.ExecContext(ctx, "SET LOCAL enable_seqscan = off")
		require.NoError(t, err)
		query, args := deepSeekUsageRecoveryPageSQL(q)
		var plan string
		err = tx.QueryRowContext(ctx, "EXPLAIN (FORMAT JSON, COSTS OFF) "+query, args...).Scan(&plan)
		require.NoError(t, err)
		require.NoError(t, tx.Rollback())
		if indexed {
			require.Contains(t, plan, deepSeekUsageRecoveryIndex)
		} else {
			require.NotContains(t, plan, deepSeekUsageRecoveryIndex)
		}
	}
}
