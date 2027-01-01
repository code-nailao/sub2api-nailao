//go:build integration || dashboardpg

package repository

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestPgDumperWarnsWithoutInterruptingDatabaseSessions(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	admin := sourcesTemporaryPostgres(t)
	_, err := admin.ExecContext(ctx, "CREATE ROLE backup_fixture LOGIN NOSUPERUSER")
	require.NoError(t, err)
	_, err = admin.ExecContext(ctx, "CREATE DATABASE backup_fixture OWNER backup_fixture")
	require.NoError(t, err)
	_, err = admin.ExecContext(ctx, "CREATE DATABASE restore_fixture OWNER backup_fixture")
	require.NoError(t, err)

	cfg := config.Config{Database: config.DatabaseConfig{User: "backup_fixture", DBName: "backup_fixture", SSLMode: "disable"}}
	require.NoError(t, admin.QueryRowContext(ctx, `SELECT current_setting('unix_socket_directories'), current_setting('port')`).
		Scan(&cfg.Database.Host, &cfg.Database.Port))
	db, err := sql.Open("postgres", cfg.Database.DSN()+" statement_timeout=10000")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.ExecContext(ctx, `
		CREATE TABLE backup_rows (id integer PRIMARY KEY, n integer NOT NULL);
		INSERT INTO backup_rows VALUES (1, 10);
		CREATE TABLE export_gate (id integer);
	`)
	require.NoError(t, err)

	bin, err := exec.Command("pg_config", "--bindir").Output()
	require.NoError(t, err)
	t.Setenv("PATH", strings.TrimSpace(string(bin))+string(os.PathListSeparator)+os.Getenv("PATH"))

	logFile, err := os.CreateTemp(t.TempDir(), "backup-pressure-")
	require.NoError(t, err)
	defer func() { _ = logFile.Close() }()
	oldLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(logFile, nil)))
	defer slog.SetDefault(oldLogger)

	gate, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = gate.Rollback() }()
	_, err = gate.ExecContext(ctx, "LOCK TABLE export_gate IN ACCESS EXCLUSIVE MODE")
	require.NoError(t, err)
	writer, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = writer.Rollback() }()
	_, err = writer.ExecContext(ctx, "UPDATE backup_rows SET n = n + 1 WHERE id = 1")
	require.NoError(t, err)
	waiter, err := db.Conn(ctx)
	require.NoError(t, err)
	defer func() { cancel(); _ = waiter.Close() }()
	writeDone := make(chan error, 1)
	go func() {
		_, err := waiter.ExecContext(ctx, "UPDATE backup_rows SET n = n + 1 WHERE id = 1")
		writeDone <- err
	}()

	dumper := NewPgDumper(&cfg, db).(*PgDumper)
	dumper.pressure = backupDumpPressurePolicy{
		interval: 25 * time.Millisecond, longSnapshotAge: 100 * time.Millisecond, waitingQueryAge: 25 * time.Millisecond,
	}
	exportCtx, cancelExport := context.WithCancel(ctx)
	dump, err := dumper.Dump(exportCtx)
	require.NoError(t, err)
	defer func() { cancelExport(); _ = dump.Close() }()
	require.Eventually(t, func() bool {
		logs, err := os.ReadFile(logFile.Name())
		return err == nil && bytes.Contains(logs, []byte("backup_export_long_snapshot")) &&
			bytes.Contains(logs, []byte("backup_export_database_lock_wait"))
	}, 5*time.Second, 25*time.Millisecond)

	// Pressure sampling leaves the migration lock and both concurrent sessions live.
	peer, err := db.Conn(ctx)
	require.NoError(t, err)
	defer func() { _ = peer.Close() }()
	var locked bool
	require.NoError(t, peer.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", migrationsAdvisoryLockID).Scan(&locked))
	require.False(t, locked)
	select {
	case err := <-writeDone:
		t.Fatalf("waiting write ended before its blocker was released: %v", err)
	default:
	}

	cancelExport()
	_, err = io.Copy(io.Discard, dump)
	require.NoError(t, err)
	require.ErrorIs(t, dump.Close(), context.Canceled)
	require.NoError(t, peer.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", migrationsAdvisoryLockID).Scan(&locked))
	require.True(t, locked)
	require.NoError(t, pgAdvisoryUnlock(ctx, peer))

	// PostgreSQL can only drop the dump backend once it observes the disconnect.
	require.NoError(t, gate.Rollback())
	require.Eventually(t, func() bool {
		var present bool
		err := peer.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_stat_activity
			               WHERE datname = current_database() AND application_name LIKE 'sub2api-backup-%')
		`).Scan(&present)
		return err == nil && !present
	}, 5*time.Second, 25*time.Millisecond)
	require.NoError(t, writer.Commit())
	select {
	case err := <-writeDone:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	successfulDump, err := dumper.Dump(ctx)
	require.NoError(t, err)
	sqlDump, readErr := io.ReadAll(successfulDump)
	closeErr := successfulDump.Close()
	require.NoError(t, readErr)
	require.NoError(t, closeErr)

	restoreCfg := cfg
	restoreCfg.Database.DBName = "restore_fixture"
	restore := NewPgDumper(&restoreCfg, nil)
	require.NoError(t, restore.Restore(ctx, bytes.NewReader(sqlDump)))
	restoredDB, err := sql.Open("postgres", restoreCfg.Database.DSN())
	require.NoError(t, err)
	defer func() { _ = restoredDB.Close() }()
	var value int
	require.NoError(t, restoredDB.QueryRowContext(ctx, "SELECT n FROM backup_rows WHERE id = 1").Scan(&value))
	require.Equal(t, 12, value)
}
