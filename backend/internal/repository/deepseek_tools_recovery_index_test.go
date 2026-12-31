//go:build unit

package repository

import (
	"io/fs"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestDeepSeekRecoveryIndexRetry(t *testing.T) {
	names, err := fs.Glob(migrations.FS, "*_sources_deepseek_usage_recovery_notx.sql")
	require.NoError(t, err)
	require.Equal(t, []string{"324_sources_deepseek_usage_recovery_notx.sql"}, names)
	require.Equal(t, names[0], deepSeekUsageRecoveryMigration)
	ddl, err := migrations.FS.ReadFile(deepSeekUsageRecoveryMigration)
	require.NoError(t, err)
	concurrent, err := validateMigrationExecutionMode(deepSeekUsageRecoveryMigration, string(ddl))
	require.NoError(t, err)
	require.True(t, concurrent)
	require.Contains(t, string(ddl), "CREATE INDEX CONCURRENTLY IF NOT EXISTS "+deepSeekUsageRecoveryIndex)

	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	for _, invalid := range []bool{true, false} {
		mock.ExpectQuery(`SELECT EXISTS \(`).WithArgs(deepSeekUsageRecoveryIndex).
			WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(invalid))
		if invalid {
			mock.ExpectExec(`DROP INDEX CONCURRENTLY IF EXISTS public\.idx_deepseek_usage_recovery_due`).
				WillReturnResult(sqlmock.NewResult(0, 0))
		}
		require.NoError(t, prepareNonTransactionalMigration(t.Context(), db, deepSeekUsageRecoveryMigration))
		require.NoError(t, mock.ExpectationsWereMet())
	}
}
