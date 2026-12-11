//go:build integration

package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGroupNonStreamingPersistenceAndAuthInvalidation(t *testing.T) {
	ctx := context.Background()
	tx := testEntTx(t)
	client := tx.Client()
	groups := newGroupRepositoryWithSQL(client, tx)
	keys := NewAPIKeyRepository(client, integrationDB)

	defaultGroup, err := client.Group.Create().SetName("non-streaming-orm-default").Save(ctx)
	require.NoError(t, err)
	require.False(t, defaultGroup.DisableNonStreaming)
	var sqlDefault bool
	rows, err := tx.QueryContext(ctx, "INSERT INTO groups (name) VALUES ('non-streaming-sql-default') RETURNING disable_non_streaming")
	require.NoError(t, err)
	require.True(t, rows.Next())
	require.NoError(t, rows.Scan(&sqlDefault))
	require.NoError(t, rows.Close())
	require.False(t, sqlDefault)

	group := &service.Group{
		Name: "non-streaming-restriction", Platform: service.PlatformOpenAI,
		RateMultiplier: 1, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard,
		DisableNonStreaming: true,
	}
	require.NoError(t, groups.Create(ctx, group))
	loaded, err := groups.GetByIDLite(ctx, group.ID)
	require.NoError(t, err)
	require.True(t, loaded.DisableNonStreaming, "scheduler group reads must retain the restriction")

	user := mustCreateUser(t, client, &service.User{})
	key := &service.APIKey{UserID: user.ID, GroupID: &group.ID, Key: "non-streaming-config-fixture", Name: "fixture", Status: service.StatusActive}
	require.NoError(t, keys.Create(ctx, key))
	getAuthRestriction := func() bool {
		row, err := keys.GetByKeyForAuth(ctx, key.Key)
		require.NoError(t, err)
		require.NotNil(t, row.Group)
		return row.Group.DisableNonStreaming
	}
	require.True(t, getAuthRestriction())

	digest := sha256.Sum256([]byte(key.Key))
	cacheKey := hex.EncodeToString(digest[:])
	clearOutbox := func() {
		_, err := tx.ExecContext(ctx, "DELETE FROM auth_cache_invalidation_outbox WHERE cache_key = $1", cacheKey)
		require.NoError(t, err)
	}
	outboxCount := func() int {
		rows, err := tx.QueryContext(ctx, "SELECT COUNT(*) FROM auth_cache_invalidation_outbox WHERE cache_key = $1", cacheKey)
		require.NoError(t, err)
		defer rows.Close()
		require.True(t, rows.Next())
		var count int
		require.NoError(t, rows.Scan(&count))
		return count
	}

	clearOutbox()
	loaded.DisableNonStreaming = false
	require.NoError(t, groups.Update(ctx, loaded))
	require.False(t, getAuthRestriction())
	require.Equal(t, 1, outboxCount())

	clearOutbox()
	_, err = tx.ExecContext(ctx, "UPDATE groups SET disable_non_streaming = disable_non_streaming WHERE id = $1", group.ID)
	require.NoError(t, err)
	require.Zero(t, outboxCount(), "a no-op edit must not invalidate auth snapshots")
	_, err = tx.ExecContext(ctx, "UPDATE groups SET disable_non_streaming = TRUE WHERE id = $1", group.ID)
	require.NoError(t, err)
	require.True(t, getAuthRestriction())
	require.Equal(t, 1, outboxCount(), "an out-of-band edit must enqueue durable invalidation")
}
