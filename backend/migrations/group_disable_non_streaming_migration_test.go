package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGroupDisableNonStreamingMigrationPreservesAuthCacheInvalidation(t *testing.T) {
	const function = "CREATE OR REPLACE FUNCTION enqueue_group_auth_cache_invalidation()"
	previousSQL, err := FS.ReadFile("252_group_upstream_rejection_billing.sql")
	require.NoError(t, err)
	currentSQL, err := FS.ReadFile("278_group_disable_non_streaming.sql")
	require.NoError(t, err)
	ddl, current, found := strings.Cut(string(currentSQL), function)
	require.True(t, found)
	require.Contains(t, ddl, "ADD COLUMN IF NOT EXISTS disable_non_streaming BOOLEAN NOT NULL DEFAULT FALSE")
	_, previous, found := strings.Cut(string(previousSQL), function)
	require.True(t, found)

	newCondition := "       AND OLD.disable_non_streaming IS NOT DISTINCT FROM NEW.disable_non_streaming\n"
	require.Contains(t, current, newCondition)
	require.Equal(t, previous, strings.Replace(current, newCondition, "", 1),
		"all existing invalidation conditions and the outbox write must survive the replacement")
}
