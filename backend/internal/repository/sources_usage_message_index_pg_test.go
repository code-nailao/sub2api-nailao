//go:build integration || dashboardpg

package repository

import (
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Exercise both phases of a real concurrent build, including the point
// where writers already maintain the index but readers cannot use it.
func TestSourcesUsageMessageIndexPostgres(t *testing.T) {
	db := sourcesTemporaryPostgres(t)
	ctx := t.Context()
	require.NoError(t, ApplyMigrations(ctx, db))
	blocker, err := db.Conn(ctx)
	require.NoError(t, err)
	defer func() { _ = blocker.Close() }()
	db.SetMaxOpenConns(2)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	exec("SET lock_timeout='300ms'; SET statement_timeout='30s'")
	indexState := func(valid, ready, recorded bool) int64 {
		t.Helper()
		var oid int64
		var v, r, applied bool
		var timeout string
		require.NoError(t, db.QueryRowContext(ctx, `SELECT indexrelid::bigint, indisvalid, indisready,
            EXISTS(SELECT FROM schema_migrations WHERE filename=$1),current_setting('statement_timeout')
            FROM pg_index WHERE indexrelid=to_regclass($2)`, usageMessageIndexMigration, "public."+usageMessageIndex).Scan(&oid, &v, &r, &applied, &timeout))
		require.Equal(t, []bool{valid, ready, recorded}, []bool{v, r, applied})
		require.Equal(t, "30s", timeout)
		return oid
	}
	removeRecord := func() { exec("DELETE FROM public.schema_migrations WHERE filename=$1", usageMessageIndexMigration) }
	apply := func() error {
		return ApplySourcesDeploymentMigrations(ctx, db, []string{usageMessageIndexMigration})
	}
	initial := indexState(true, true, true)
	removeRecord()
	require.NoError(t, apply())
	require.Equal(t, initial, indexState(true, true, true))

	for i, hold := range []string{
		"LOCK TABLE public.usage_logs IN ROW EXCLUSIVE MODE",
		"SET TRANSACTION ISOLATION LEVEL REPEATABLE READ; SELECT id FROM public.usage_logs LIMIT 1",
	} {
		removeRecord()
		exec("DROP INDEX public." + usageMessageIndex)
		tx, err := blocker.BeginTx(ctx, nil)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, hold)
		require.NoError(t, err)
		err = apply()
		require.NoError(t, tx.Rollback())
		var pgErr *pq.Error
		require.ErrorAs(t, err, &pgErr)
		require.Equal(t, pq.ErrorCode("55P03"), pgErr.Code)
		interrupted := indexState(false, i == 1, false)
		require.NoError(t, apply())
		require.NotEqual(t, interrupted, indexState(true, true, true))
	}

	// A same-named index with a wrong predicate must survive both recorded
	// drift checks and pending retries. Never delete an unrelated object.
	exec("DROP INDEX public." + usageMessageIndex)
	exec("CREATE INDEX " + usageMessageIndex + " ON public.usage_logs (message_id_digest) WHERE message_id_digest IS NULL")
	wrong := indexState(true, true, true)
	require.ErrorContains(t, ApplyMigrations(ctx, db), "verify recorded migration")
	removeRecord()
	require.ErrorContains(t, apply(), "unexpected definition")
	require.Equal(t, wrong, indexState(true, true, false))
	exec("DROP INDEX public." + usageMessageIndex)
	tx, err := blocker.BeginTx(ctx, nil)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, "LOCK TABLE public.usage_logs IN ROW EXCLUSIVE MODE")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "CREATE INDEX CONCURRENTLY "+usageMessageIndex+" ON public.usage_logs (created_at)")
	require.NoError(t, tx.Rollback())
	require.Error(t, err)
	invalid := indexState(false, false, false)
	require.ErrorContains(t, apply(), "unexpected definition")
	require.Equal(t, invalid, indexState(false, false, false))
	exec("DROP INDEX public." + usageMessageIndex)
	require.NoError(t, apply())
	indexState(true, true, true)
	require.NoError(t, ApplyMigrations(ctx, db))
}
