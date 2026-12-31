//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Only this migration's index and ledger entry are reset in the disposable
// integration database. Exercise the real deployment runner and embedded SQL.
func TestDeepSeekRecoveryIndexInterruptedBuild(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	db := integrationDB
	approved := []string{deepSeekUsageRecoveryMigration}
	before, err := readSourcesMigrationLedger(ctx, db)
	require.NoError(t, err)
	require.NotEmpty(t, before[deepSeekUsageRecoveryMigration])
	const index = `SELECT indexrelid::bigint, indisvalid, indisready AND indislive, pg_get_indexdef(indexrelid)
		FROM pg_index WHERE indexrelid=to_regclass($1) AND indrelid='public.deepseek_usage_journal'::regclass`
	const qualified = "public." + deepSeekUsageRecoveryIndex
	var initial, rebuilt, replayed int64
	var valid, ready bool
	var expected, definition string
	require.NoError(t, db.QueryRowContext(ctx, index, qualified).Scan(&initial, &valid, &ready, &expected))
	require.True(t, valid && ready)
	removeRecord := func() {
		t.Helper()
		result, err := db.ExecContext(ctx, "DELETE FROM schema_migrations WHERE filename=$1 AND checksum=$2",
			deepSeekUsageRecoveryMigration, before[deepSeekUsageRecoveryMigration])
		require.NoError(t, err)
		n, err := result.RowsAffected()
		require.NoError(t, err)
		require.EqualValues(t, 1, n, "expected the exact embedded migration to be recorded")
	}
	removeRecord()
	t.Cleanup(func() {
		if t.Failed() {
			restore, stop := context.WithTimeout(context.Background(), 30*time.Second)
			defer stop()
			require.NoError(t, ApplyMigrations(restore, db))
		}
	})
	_, err = db.ExecContext(ctx, "DROP INDEX "+qualified)
	require.NoError(t, err)
	require.NoError(t, CheckSourcesDeploymentMigrationPlan(ctx, db, approved))

	// The concurrent build publishes an invalid catalog entry before it waits
	// for pre-existing writers. Cancel at that point, without editing pg_index.
	writer, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = writer.Rollback() }()
	_, err = writer.ExecContext(ctx, "LOCK TABLE public.deepseek_usage_journal IN ROW EXCLUSIVE MODE")
	require.NoError(t, err)
	buildCtx, interrupt := context.WithCancel(ctx)
	defer interrupt()
	done := make(chan error, 1)
	go func() { done <- ApplySourcesDeploymentMigrations(buildCtx, db, approved) }()
	require.Eventually(t, func() bool {
		var building bool
		err := db.QueryRowContext(ctx, `SELECT NOT indisvalid FROM pg_index WHERE indexrelid=to_regclass($1)`, qualified).Scan(&building)
		return err == nil && building
	}, 15*time.Second, 20*time.Millisecond)
	interrupt()
	require.ErrorContains(t, <-done, "apply migration "+deepSeekUsageRecoveryMigration+" (non-tx statement")
	require.NoError(t, writer.Rollback())

	var failed int64
	require.NoError(t, db.QueryRowContext(ctx, index, qualified).Scan(&failed, &valid, &ready, &definition))
	require.False(t, valid)
	require.NotEqual(t, initial, failed)
	require.Equal(t, expected, definition)
	pending, err := ListSourcesPendingMigrations(ctx, db)
	require.NoError(t, err)
	require.Equal(t, approved, pending)

	require.NoError(t, ApplySourcesDeploymentMigrations(ctx, db, approved))
	require.NoError(t, db.QueryRowContext(ctx, index, qualified).Scan(&rebuilt, &valid, &ready, &definition))
	require.NotEqual(t, failed, rebuilt, "IF NOT EXISTS must not silently keep the invalid index")
	require.True(t, valid && ready)
	require.Equal(t, expected, definition)

	// A crash after a successful build but before bookkeeping needs no rebuild.
	removeRecord()
	require.NoError(t, ApplySourcesDeploymentMigrations(ctx, db, approved))
	require.NoError(t, db.QueryRowContext(ctx, index, qualified).Scan(&replayed, &valid, &ready, &definition))
	require.Equal(t, rebuilt, replayed)
	require.True(t, valid && ready)
	after, err := readSourcesMigrationLedger(ctx, db)
	require.NoError(t, err)
	require.Equal(t, before, after)
}
