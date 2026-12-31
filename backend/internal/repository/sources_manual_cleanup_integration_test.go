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
	"github.com/stretchr/testify/require"
)

// Isolate the owner row and the target from all other integration fixtures.
func TestManualSystemLogCleanupSerializesHandoff(t *testing.T) {
	schema := "cleanup_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err := integrationDB.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.Exec("DROP SCHEMA " + schema + " CASCADE")
		require.NoError(t, err)
	})
	dsn, err := url.Parse(integrationDSN)
	require.NoError(t, err)
	q := dsn.Query()
	q.Set("search_path", schema)
	dsn.RawQuery = q.Encode()
	db, err := sql.Open("postgres", dsn.String())
	require.NoError(t, err)
	defer db.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	_, err = db.ExecContext(ctx, "CREATE TABLE settings (key text PRIMARY KEY, value text); CREATE TABLE ops_system_logs (request_id text); INSERT INTO ops_system_logs VALUES ('target'), ('other')")
	require.NoError(t, err)
	repo := NewOpsRepository(db)
	filter := &service.OpsSystemLogCleanupFilter{RequestID: "target"}
	check := func(wantErr error) {
		t.Helper()
		n, err := repo.DeleteSystemLogs(ctx, filter)
		require.ErrorIs(t, err, wantErr)
		require.Zero(t, n)
		var left int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM ops_system_logs").Scan(&left))
		require.Equal(t, 2, left)
	}
	check(service.ErrCleanupOwnershipUnavailable)
	const setOwner = "INSERT INTO settings (key,value) VALUES ($1,$2) ON CONFLICT(key) DO UPDATE SET value=excluded.value"
	key := service.SettingKeyExternalLogCleanupEnabled
	_, err = db.ExecContext(ctx, setOwner, key, "invalid")
	require.NoError(t, err)
	check(service.ErrCleanupOwnershipUnavailable)
	_, err = db.ExecContext(ctx, setOwner, key, "false")
	require.NoError(t, err)
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, setOwner, key, "true")
	require.NoError(t, err)
	check(service.ErrCleanupOwnershipUnavailable)
	require.NoError(t, tx.Commit())
	check(service.ErrExternalLogCleanupManaged)
	_, err = db.ExecContext(ctx, setOwner, key, "false")
	require.NoError(t, err)
	n, err := repo.DeleteSystemLogs(ctx, filter)
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	var left string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT request_id FROM ops_system_logs").Scan(&left))
	require.Equal(t, "other", left)
}
