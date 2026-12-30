//go:build integration

package repository

import (
	"context"
	"database/sql"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Use the migrated table shapes in a private schema. Supply IDs explicitly
// so the copied serial defaults never touch the shared fixture's sequences.
func systemLogLiteralDB(t *testing.T) *sql.DB {
	t.Helper()
	schema := "log_filter_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err := integrationDB.ExecContext(t.Context(), "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.Exec("DROP SCHEMA " + schema + " CASCADE")
		require.NoError(t, err)
	})
	dsn, err := url.Parse(integrationDSN)
	require.NoError(t, err)
	query := dsn.Query()
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()
	db, err := sql.Open("postgres", dsn.String())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = db.ExecContext(t.Context(), `
		CREATE TABLE settings (LIKE public.settings INCLUDING ALL);
		CREATE TABLE ops_system_logs (LIKE public.ops_system_logs INCLUDING ALL)`)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), "INSERT INTO settings(id,key,value) VALUES (1,$1,'false')", service.SettingKeyExternalLogCleanupEnabled)
	require.NoError(t, err)
	return db
}

func TestSystemLogLiteralListAndCleanup(t *testing.T) {
	for _, tc := range []struct{ name, query, content, unrelated, level string }{
		{"plain", "  tImeOut  ", "Timeout", "timer", ""},
		{"percent", "%", "%", "ordinary", ""},
		{"underscore", "_", "_", "x", ""},
		{"backslash", `\`, `\`, "ends in %", ""},
		{"combined", `\_%`, `\_%`, "_text", " WARN "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			db := systemLogLiteralDB(t)
			repo := NewOpsRepository(db)
			_, err := db.ExecContext(ctx, `
				INSERT INTO ops_system_logs(id,level,message,request_id,client_request_id,extra) VALUES
				(1,'warn',$1,NULL,NULL,'{}'),
				(2,'warn','other',$1,NULL,'{}'),
				(3,'warn','other',NULL,$1,'{}'),
				(4,'warn','other',NULL,NULL,jsonb_build_object('detail',$1::text)),
				(5,'warn',$2,NULL,NULL,'{}'),
				(6,'warn','untouched',NULL,NULL,'{}'),
				(7,'info',$1,NULL,NULL,'{}')`, "before "+tc.content+" after", tc.unrelated)
			require.NoError(t, err)

			checkIDs := func(f *service.OpsSystemLogFilter, want ...int64) {
				t.Helper()
				result, err := repo.ListSystemLogs(ctx, f)
				require.NoError(t, err)
				require.Equal(t, len(want), result.Total)
				var got []int64
				for _, row := range result.Logs {
					got = append(got, row.ID)
				}
				require.ElementsMatch(t, want, got)
			}
			for _, empty := range []*service.OpsSystemLogCleanupFilter{nil, {}, {Query: " \t "}} {
				n, err := repo.DeleteSystemLogs(ctx, empty)
				require.ErrorContains(t, err, "requires at least one filter")
				require.Zero(t, n)
			}
			list := &service.OpsSystemLogFilter{Query: tc.query, Level: tc.level}
			remove := &service.OpsSystemLogCleanupFilter{Query: tc.query, Level: tc.level}
			hits, kept := []int64{1, 2, 3, 4}, []int64{5, 6}
			if tc.level == "" {
				hits = append(hits, 7)
			} else {
				kept = append(kept, 7)
			}
			const changeOwner = "UPDATE settings SET value=$1 WHERE key=$2"
			_, err = db.ExecContext(ctx, changeOwner, "true", service.SettingKeyExternalLogCleanupEnabled)
			require.NoError(t, err)
			checkIDs(list, hits...)
			n, err := repo.DeleteSystemLogs(ctx, remove)
			require.ErrorIs(t, err, service.ErrExternalLogCleanupManaged)
			require.Zero(t, n)
			checkIDs(nil, 1, 2, 3, 4, 5, 6, 7)

			_, err = db.ExecContext(ctx, changeOwner, "false", service.SettingKeyExternalLogCleanupEnabled)
			require.NoError(t, err)
			checkIDs(list, hits...)
			n, err = repo.DeleteSystemLogs(ctx, remove)
			require.NoError(t, err)
			require.EqualValues(t, len(hits), n)
			checkIDs(list)
			checkIDs(nil, kept...)
		})
	}
}

func TestSystemLogLiteralHandoffWaitsForDeleteRollback(t *testing.T) {
	db := systemLogLiteralDB(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	// A deferred foreign key holds the real DELETE at commit, then forces
	// rollback. The owner lock must still be held while this check waits.
	_, err := db.ExecContext(ctx, `
		INSERT INTO ops_system_logs(id,level,message) VALUES (1,'warn','target%'),(2,'warn','other');
		CREATE TABLE guard (log_id bigint REFERENCES ops_system_logs(id) DEFERRABLE INITIALLY DEFERRED);
		INSERT INTO guard VALUES (1)`)
	require.NoError(t, err)
	gate, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = gate.Rollback() }()
	var gatePID int
	require.NoError(t, gate.QueryRowContext(ctx, "SELECT pg_backend_pid() FROM guard FOR UPDATE").Scan(&gatePID))

	// Observe both edges of the wait chain, without relying on elapsed time.
	waiter := func(blocker int) int {
		t.Helper()
		var pid int
		require.Eventually(t, func() bool {
			return db.QueryRowContext(ctx, `SELECT pid FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock'
				  AND $1::int = ANY(pg_blocking_pids(pid))`, blocker).Scan(&pid) == nil
		}, 5*time.Second, 10*time.Millisecond)
		return pid
	}
	repo := NewOpsRepository(db)
	filter := &service.OpsSystemLogCleanupFilter{Query: "%"}
	type outcome struct {
		n   int64
		err error
	}
	deleted := make(chan outcome, 1)
	go func() {
		n, err := repo.DeleteSystemLogs(ctx, filter)
		deleted <- outcome{n, err}
	}()
	deletePID := waiter(gatePID)
	handoff := make(chan error, 1)
	go func() {
		_, err := db.ExecContext(ctx, "UPDATE settings SET value='true' WHERE key=$1", service.SettingKeyExternalLogCleanupEnabled)
		handoff <- err
	}()
	waiter(deletePID)
	require.NoError(t, gate.Rollback())
	result := <-deleted
	var violation *pq.Error
	require.ErrorAs(t, result.err, &violation)
	require.Equal(t, pq.ErrorCode("23503"), violation.Code)
	require.Zero(t, result.n)
	require.NoError(t, <-handoff)
	n, err := repo.DeleteSystemLogs(ctx, filter)
	require.ErrorIs(t, err, service.ErrExternalLogCleanupManaged)
	require.Zero(t, n)
	logs, err := repo.ListSystemLogs(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, 2, logs.Total)
}
