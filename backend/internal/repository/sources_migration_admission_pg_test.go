//go:build integration || dashboardpg

package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestSourcesMigrationAdmissionPostgres(t *testing.T) {
	const migration = usageMessageIndexMigration
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	db := sourcesTemporaryPostgres(t)
	require.NoError(t, ApplyMigrations(ctx, db))
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	exec(`CREATE TABLE admission_fixture_unrelated (id integer); INSERT INTO admission_fixture_unrelated VALUES (1)`)
	exec("DELETE FROM schema_migrations WHERE filename=$1", migration)
	exec("DROP INDEX public." + usageMessageIndex)
	approved := []string{migration}
	check := func(t *testing.T, want SourcesMigrationAdmission) {
		t.Helper()
		got, err := checkSourcesMigrationAdmission(ctx, db, approved, 50*time.Millisecond)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	hold := func(t *testing.T, stmt string, isolation sql.IsolationLevel) *sql.Tx {
		t.Helper()
		tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: isolation})
		require.NoError(t, err)
		t.Cleanup(func() { _ = tx.Rollback() })
		_, err = tx.ExecContext(ctx, stmt)
		require.NoError(t, err)
		return tx
	}

	t.Run("ready with an exact unchanged plan", func(t *testing.T) {
		check(t, sourcesMigrationReady)
		got, err := CheckSourcesMigrationAdmission(ctx, db, []string{"326_sources_usage_message_digest.sql"})
		require.ErrorContains(t, err, "unapproved pending migration")
		require.Equal(t, sourcesMigrationPlanUnverified, got)
		var name, saved string
		require.NoError(t, db.QueryRowContext(ctx, "SELECT filename, checksum FROM schema_migrations ORDER BY filename LIMIT 1").Scan(&name, &saved))
		exec("UPDATE schema_migrations SET checksum='test-drift' WHERE filename=$1", name)
		defer exec("UPDATE schema_migrations SET checksum=$2 WHERE filename=$1", name, saved)
		got, err = CheckSourcesMigrationAdmission(ctx, db, approved)
		require.ErrorContains(t, err, "checksum mismatch")
		require.Equal(t, sourcesMigrationPlanUnverified, got)
	})
	t.Run("an existing snapshot can delay the concurrent index on a different table", func(t *testing.T) {
		hold(t, "SELECT id FROM admission_fixture_unrelated", sql.LevelRepeatableRead)
		require.Eventually(t, func() bool {
			got, err := checkSourcesMigrationAdmission(ctx, db, approved, 50*time.Millisecond)
			return err == nil && got == sourcesMigrationOldSnapshot
		}, 2*time.Second, 20*time.Millisecond)
	})
	t.Run("different index target stays eligible", func(t *testing.T) {
		hold(t, "LOCK TABLE admission_fixture_unrelated IN ACCESS EXCLUSIVE MODE", sql.LevelDefault)
		check(t, sourcesMigrationReady)
	})
	t.Run("strong granted and queued locks on the target stop admission", func(t *testing.T) {
		blocker := hold(t, "LOCK TABLE public.usage_logs IN SHARE UPDATE EXCLUSIVE MODE", sql.LevelDefault)
		check(t, sourcesMigrationRelationBusy)
		require.NoError(t, blocker.Rollback())

		blocker = hold(t, "LOCK TABLE public.usage_logs IN ACCESS SHARE MODE", sql.LevelDefault)
		wait, stop := context.WithCancel(ctx)
		defer stop()
		done := make(chan error, 1)
		go func() {
			_, err := db.ExecContext(wait, "LOCK TABLE public.usage_logs IN ACCESS EXCLUSIVE MODE; SELECT 1")
			done <- err
		}()
		require.Eventually(t, func() bool {
			var queued bool
			err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM pg_locks
				WHERE relation='public.usage_logs'::regclass AND mode='AccessExclusiveLock' AND NOT granted)`).Scan(&queued)
			return err == nil && queued
		}, 2*time.Second, 10*time.Millisecond)
		check(t, sourcesMigrationRelationBusy)
		stop()
		require.Error(t, <-done)
		require.NoError(t, blocker.Rollback())
	})
	t.Run("transactional migration checks relation lock queues without parsing DDL", func(t *testing.T) {
		// In this fresh cluster mark both ledger entries pending and check the
		// whole approved set. This consults the wider transactional lock scope.
		const transactional = "326_sources_usage_message_digest.sql"
		var checksum string
		require.NoError(t, db.QueryRowContext(ctx, "DELETE FROM schema_migrations WHERE filename=$1 RETURNING checksum", transactional).Scan(&checksum))
		defer exec("INSERT INTO schema_migrations (filename,checksum) VALUES($1,$2)", transactional, checksum)
		hold(t, "LOCK TABLE admission_fixture_unrelated IN ACCESS EXCLUSIVE MODE", sql.LevelDefault)
		got, err := CheckSourcesMigrationAdmission(ctx, db, []string{transactional, migration})
		require.NoError(t, err)
		require.Equal(t, sourcesMigrationRelationBusy, got)
	})
	t.Run("original migration mutex is observed but never acquired", func(t *testing.T) {
		lock, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = lock.Rollback() }()
		_, err = lock.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", migrationsAdvisoryLockID)
		require.NoError(t, err)
		check(t, sourcesMigrationMutexBusy)
		require.NoError(t, lock.Rollback())
		check(t, sourcesMigrationReady)
	})
	t.Run("hidden statistics or a blocked ledger cannot pass", func(t *testing.T) {
		var socket string
		require.NoError(t, db.QueryRowContext(ctx, "SHOW unix_socket_directories").Scan(&socket))
		exec("CREATE ROLE fixture_migration_observer LOGIN; GRANT SELECT ON schema_migrations,atlas_schema_revisions TO fixture_migration_observer")
		observer, err := sql.Open("postgres", "host="+socket+" user=fixture_migration_observer dbname=postgres sslmode=disable default_transaction_read_only=on")
		require.NoError(t, err)
		defer func() { _ = observer.Close() }()
		hold(t, "SELECT id FROM admission_fixture_unrelated", sql.LevelRepeatableRead)
		got, err := CheckSourcesMigrationAdmission(ctx, observer, approved)
		require.NoError(t, err)
		require.Equal(t, sourcesMigrationStatsUnverified, got)

		exec("REVOKE SELECT ON atlas_schema_revisions FROM fixture_migration_observer")
		got, err = CheckSourcesMigrationAdmission(ctx, observer, approved)
		var pgErr *pq.Error
		require.ErrorAs(t, err, &pgErr)
		require.Equal(t, pq.ErrorCode("42501"), pgErr.Code)
		require.Equal(t, sourcesMigrationPlanUnverified, got)

		hold(t, "LOCK TABLE schema_migrations IN ACCESS EXCLUSIVE MODE", sql.LevelDefault)
		short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
		defer stop()
		got, err = CheckSourcesMigrationAdmission(short, db, approved)
		require.Error(t, err)
		require.ErrorIs(t, short.Err(), context.DeadlineExceeded)
		require.Equal(t, sourcesMigrationPlanUnverified, got)
	})
	t.Run("a lock acquired after admission still stops the original runner", func(t *testing.T) {
		check(t, sourcesMigrationReady)
		var socket string
		require.NoError(t, db.QueryRowContext(ctx, "SHOW unix_socket_directories").Scan(&socket))
		writer, err := sql.Open("postgres", "host="+socket+" user=dashboard_test dbname=postgres sslmode=disable lock_timeout=100 statement_timeout=5000")
		require.NoError(t, err)
		defer func() { _ = writer.Close() }()
		blocker := hold(t, "LOCK TABLE public.usage_logs IN ACCESS EXCLUSIVE MODE", sql.LevelDefault)
		err = ApplySourcesDeploymentMigrations(ctx, writer, approved)
		var pgErr *pq.Error
		require.ErrorAs(t, err, &pgErr)
		require.Equal(t, pq.ErrorCode("55P03"), pgErr.Code)
		require.NoError(t, blocker.Rollback())
		pending, err := ListSourcesPendingMigrations(ctx, db)
		require.NoError(t, err)
		require.Equal(t, approved, pending)
		require.NoError(t, ApplySourcesDeploymentMigrations(ctx, writer, approved))
		pending, err = ListSourcesPendingMigrations(ctx, db)
		require.NoError(t, err)
		require.Empty(t, pending)
	})
}

func TestSourcesMigrationAdmissionDeepSeekRecoveryPostgres(t *testing.T) {
	const qualifiedIndex = "public." + deepSeekUsageRecoveryIndex
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	db := sourcesTemporaryPostgres(t)
	require.NoError(t, ApplyMigrations(ctx, db))
	approved := []string{deepSeekUsageRecoveryMigration}
	_, err := db.ExecContext(ctx, "DELETE FROM public.schema_migrations WHERE filename=$1", approved[0])
	require.NoError(t, err)

	check := func(want SourcesMigrationAdmission) {
		t.Helper()
		got, err := CheckSourcesMigrationAdmission(ctx, db, approved)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	readJournal := func(isolation sql.IsolationLevel) *sql.Tx {
		t.Helper()
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: isolation})
		require.NoError(t, err)
		t.Cleanup(func() { _ = tx.Rollback() })
		_, err = tx.ExecContext(ctx, "SELECT request_id FROM public.deepseek_usage_journal LIMIT 1")
		require.NoError(t, err)
		return tx
	}

	// A current reader does not obstruct recording a usable index and does
	// not require the stronger lock when the index has yet to be created.
	reader := readJournal(sql.LevelReadCommitted)
	check(sourcesMigrationReady)
	require.NoError(t, reader.Rollback())
	_, err = db.ExecContext(ctx, "DROP INDEX "+qualifiedIndex)
	require.NoError(t, err)
	reader = readJournal(sql.LevelReadCommitted)
	check(sourcesMigrationReady)
	require.NoError(t, reader.Rollback())

	ddl, err := migrations.FS.ReadFile(approved[0])
	require.NoError(t, err)
	snapshot := readJournal(sql.LevelRepeatableRead)
	buildCtx, stopBuild := context.WithCancel(ctx)
	defer stopBuild()
	done := make(chan error, 1)
	go func() {
		_, err := db.ExecContext(buildCtx, string(ddl))
		done <- err
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := db.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT FROM pg_catalog.pg_stat_progress_create_index p
				JOIN pg_catalog.pg_index i ON i.indexrelid=p.index_relid
				WHERE p.relid='public.deepseek_usage_journal'::regclass
				  AND p.phase='waiting for old snapshots' AND i.indisready AND NOT i.indisvalid
			)`).Scan(&waiting)
		return err == nil && waiting
	}, 5*time.Second, 20*time.Millisecond)
	stopBuild()
	require.Error(t, <-done)
	require.NoError(t, snapshot.Rollback())

	var invalidOID int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT indexrelid::bigint FROM pg_catalog.pg_index
		WHERE indexrelid=to_regclass($1) AND indislive AND indisready AND NOT indisvalid`, qualifiedIndex).Scan(&invalidOID))
	check(sourcesMigrationReady)

	// This later read holds AccessShareLock but no snapshot between statements.
	// It cannot be detected by the ordinary concurrent index lock checks.
	reader = readJournal(sql.LevelReadCommitted)
	var pid int
	require.NoError(t, reader.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&pid))
	var readLockWithoutSnapshot bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT a.backend_xmin IS NULL
		FROM pg_catalog.pg_stat_activity a JOIN pg_catalog.pg_locks l USING (pid)
		WHERE a.pid=$1 AND l.relation='public.deepseek_usage_journal'::regclass
		  AND l.mode='AccessShareLock' AND l.granted`, pid).Scan(&readLockWithoutSnapshot))
	require.True(t, readLockWithoutSnapshot)
	cleanup, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = cleanup.Rollback() }()
	_, err = cleanup.ExecContext(ctx, "LOCK TABLE ONLY public.deepseek_usage_journal IN ACCESS EXCLUSIVE MODE NOWAIT")
	var pgErr *pq.Error
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, pq.ErrorCode("55P03"), pgErr.Code)
	require.NoError(t, cleanup.Rollback())
	check(sourcesMigrationRelationBusy)
	require.NoError(t, reader.Rollback())

	ledgerReader, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = ledgerReader.Rollback() }()
	_, err = ledgerReader.ExecContext(ctx, "LOCK TABLE ONLY public.schema_migrations IN ACCESS SHARE MODE")
	require.NoError(t, err)
	check(sourcesMigrationReady)
	require.NoError(t, ledgerReader.Rollback())

	ledgerWriter, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = ledgerWriter.Rollback() }()
	_, err = ledgerWriter.ExecContext(ctx, "LOCK TABLE ONLY public.schema_migrations IN ROW EXCLUSIVE MODE")
	require.NoError(t, err)
	check(sourcesMigrationRelationBusy)
	require.NoError(t, ledgerWriter.Rollback())

	var oidAfterChecks int64
	require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass($1)::oid::bigint", qualifiedIndex).Scan(&oidAfterChecks))
	require.Equal(t, invalidOID, oidAfterChecks)
	pending, err := ListSourcesPendingMigrations(ctx, db)
	require.NoError(t, err)
	require.Equal(t, approved, pending)
	check(sourcesMigrationReady)
	require.NoError(t, ApplySourcesDeploymentMigrations(ctx, db, approved))
	pending, err = ListSourcesPendingMigrations(ctx, db)
	require.NoError(t, err)
	require.Empty(t, pending)
}
