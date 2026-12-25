//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestAdminGroupNonStreamingConfigDefaultAndUpdates(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode string
	}{
		{name: "standard", mode: config.RunModeStandard},
		{name: "simple", mode: config.RunModeSimple},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repo := &groupRepoStubForAdmin{createID: 8}
			invalidator := &authCacheInvalidatorStub{}
			svc := &adminServiceImpl{groupRepo: repo, authCacheInvalidator: invalidator, cfg: &config.Config{RunMode: tc.mode}}
			defaultGroup, err := svc.CreateGroup(ctx, &CreateGroupInput{
				Name: "default", Platform: PlatformAnthropic, RateMultiplier: 1,
			})
			require.NoError(t, err)
			require.False(t, defaultGroup.DisableNonStreaming)
			group, err := svc.CreateGroup(ctx, &CreateGroupInput{
				Name: "streaming only", Platform: PlatformAnthropic, RateMultiplier: 1, DisableNonStreaming: true,
			})
			require.NoError(t, err)
			require.True(t, group.DisableNonStreaming)
			require.True(t, repo.created.DisableNonStreaming)
			repo.getByID = group

			description := "updated without the routing setting"
			_, err = svc.UpdateGroup(ctx, group.ID, &UpdateGroupInput{Description: &description})
			require.NoError(t, err)
			require.True(t, repo.updated.DisableNonStreaming, "older clients must not clear an existing restriction")
			disabled := false
			_, err = svc.UpdateGroup(ctx, group.ID, &UpdateGroupInput{DisableNonStreaming: &disabled})
			require.NoError(t, err)
			require.False(t, repo.updated.DisableNonStreaming)
			require.Equal(t, []int64{group.ID, group.ID}, invalidator.groupIDs)
		})
	}
}

type groupRepoStubForNonStreamingConfig struct {
	groupRepoStubForAdmin
}

func (*groupRepoStubForNonStreamingConfig) ExistsByName(context.Context, string) (bool, error) {
	return false, nil
}

func TestGroupServiceNonStreamingConfigRoundTrip(t *testing.T) {
	ctx := context.Background()
	repo := &groupRepoStubForNonStreamingConfig{groupRepoStubForAdmin: groupRepoStubForAdmin{createID: 8}}
	invalidator := &authCacheInvalidatorStub{}
	svc := NewGroupService(repo, invalidator)
	group, err := svc.Create(ctx, CreateGroupRequest{Name: "streaming only", RateMultiplier: 1, DisableNonStreaming: true})
	require.NoError(t, err)
	require.True(t, group.DisableNonStreaming)
	repo.getByID = group

	_, err = svc.Update(ctx, group.ID, UpdateGroupRequest{})
	require.NoError(t, err)
	require.True(t, repo.updated.DisableNonStreaming)
	disabled := false
	_, err = svc.Update(ctx, group.ID, UpdateGroupRequest{DisableNonStreaming: &disabled})
	require.NoError(t, err)
	require.False(t, repo.updated.DisableNonStreaming)
	require.Equal(t, []int64{group.ID, group.ID}, invalidator.groupIDs)
}

func TestAPIKeyAuthSnapshotGroupNonStreamingRoundTrip(t *testing.T) {
	svc := &APIKeyService{}
	key := profitAuthTestAPIKey()
	key.Group.DisableNonStreaming = true
	snapshot := svc.snapshotFromAPIKey(context.Background(), key)
	require.NotNil(t, snapshot)

	payload, err := json.Marshal(&APIKeyAuthCacheEntry{Snapshot: snapshot})
	require.NoError(t, err)
	var entry APIKeyAuthCacheEntry
	require.NoError(t, json.Unmarshal(payload, &entry))
	loaded, used, err := svc.applyAuthCacheEntry(key.Key, &entry)
	require.NoError(t, err)
	require.True(t, used)
	require.True(t, loaded.Group.DisableNonStreaming)

	// A pre-feature snapshot omits the field under the same version and must
	// materialize with the legacy default, without purging the shared cache.
	key.Group.DisableNonStreaming = false
	payload, err = json.Marshal(&APIKeyAuthCacheEntry{Snapshot: svc.snapshotFromAPIKey(context.Background(), key)})
	require.NoError(t, err)
	require.NotContains(t, string(payload), "disable_non_streaming")
	var legacy APIKeyAuthCacheEntry
	require.NoError(t, json.Unmarshal(payload, &legacy))
	loaded, used, err = svc.applyAuthCacheEntry(key.Key, &legacy)
	require.NoError(t, err)
	require.True(t, used)
	require.False(t, loaded.Group.DisableNonStreaming)
}
