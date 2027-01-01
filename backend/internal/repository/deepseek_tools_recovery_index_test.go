//go:build unit

package repository

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestDeepSeekRecoveryIndexMigrationIsReviewed(t *testing.T) {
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
	digest := sha256.Sum256([]byte(strings.TrimSpace(string(ddl))))
	require.Equal(t, deepSeekUsageRecoveryChecksum, hex.EncodeToString(digest[:]))
}

func TestDeepSeekRecoveryIndexPreservesRedactedStartupRetry(t *testing.T) {
	raw := &pq.Error{Code: "57P03", Message: "synthetic confidential detail"}
	err := deepSeekRecoveryIndexDBError(t.Context(), "inspect recovery index", raw)
	require.True(t, isTransientDatabaseInitializationError(err))
	require.NotContains(t, err.Error(), raw.Message)
}
