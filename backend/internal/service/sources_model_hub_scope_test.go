//go:build unit

package service

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestModelHubPersonalKeysOnly(t *testing.T) {
	t.Cleanup(SetHubBindings([]HubBinding{{GroupID: 2, AccountIDs: []int64{8}}}))
	ctx := t.Context()
	key := routeTestKey()
	key.User.Role = RoleUser
	groups := &routeTestGroups{groups: []Group{routeTestGroup(2), routeTestGroup(4)}}
	owner := &visibilityUserRepo{user: key.User}
	createRepo, _ := newCreateLimitStubs()
	create := NewAPIKeyService(createRepo, owner, groups, nil, nil, nil, &config.Config{})
	edit, updateRepo := newUpdateFieldsAPIKeyService(key)
	edit.groupRepo, edit.userRepo = groups, owner
	for _, ids := range [][]int64{{4, 2}, {2, 4}} {
		_, err := create.Create(ctx, key.UserID, CreateAPIKeyRequest{GroupIDs: ids})
		require.ErrorIs(t, err, ErrGroupNotAllowed)
		_, err = edit.Update(ctx, key.ID, key.UserID, UpdateAPIKeyRequest{GroupIDs: &ids})
		require.ErrorIs(t, err, ErrGroupNotAllowed)
	}
	require.Empty(t, createRepo.created)
	require.Empty(t, updateRepo.updateFields)

	// Existing routes retain their priority order in storage, but a stale
	// snapshot cannot select a dedicated account or group.
	choices, err := edit.SmartRouteGroups(ctx, key)
	require.NoError(t, err)
	require.Len(t, choices, 1)
	require.Equal(t, int64(4), choices[0].ID)
	_, err = key.ForSmartRoute(&groups.groups[0])
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	require.Equal(t, []int64{4, 2}, key.CandidateGroupIDs())

	solo := []int64{2}
	got, err := create.Create(ctx, key.UserID, CreateAPIKeyRequest{GroupID: &solo[0]})
	require.NoError(t, err)
	require.Equal(t, APIKeyRouteModeSingle, got.RouteMode())
	got, err = edit.Update(ctx, key.ID, key.UserID, UpdateAPIKeyRequest{GroupIDs: &solo})
	require.NoError(t, err)
	require.Equal(t, solo, got.CandidateGroupIDs())
	require.Empty(t, got.RouteGroupIDs)

	key.User.Role = "team_wallet"
	_, err = create.Create(ctx, key.UserID, CreateAPIKeyRequest{GroupIDs: solo})
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	repo := &apiKeyRepoStubForGroupUpdate{key: key}
	admin := &adminServiceImpl{apiKeyRepo: repo}
	_, err = admin.AdminUpdateAPIKeyGroupID(ctx, key.ID, &solo[0])
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	require.Nil(t, repo.updated)
}

func TestModelHubDedicatedAccounts(t *testing.T) {
	t.Cleanup(SetHubBindings([]HubBinding{{GroupID: 2, AccountIDs: []int64{8}}, {GroupID: 4, AccountIDs: []int64{9}}}))
	a := &Account{ID: 8, Schedulable: true, Status: StatusActive}
	require.True(t, a.isSchedulable())
	require.False(t, a.IsSchedulable())
	require.False(t, isPinnedCodexModelsAccountUsable(a))
	a.Schedulable = false
	require.False(t, a.isSchedulable())
	a.ID, a.Schedulable = 3, true
	require.True(t, a.IsSchedulable())
	require.True(t, isPinnedCodexModelsAccountUsable(a))

	require.NoError(t, validateHubAccountGroups(8, []int64{2}))
	require.NoError(t, validateHubAccountGroups(3, []int64{1, 3}))
	for _, ids := range [][]int64{nil, {1}, {2, 1}, {2, 4}, {4}} {
		require.ErrorIs(t, validateHubAccountGroups(8, ids), errHubDedicated)
	}
	require.ErrorIs(t, validateHubAccountGroups(3, []int64{2}), errHubDedicated)

	ctx := t.Context()
	admin := &adminServiceImpl{}
	_, err := admin.CreateAccount(ctx, &CreateAccountInput{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, GroupIDs: []int64{2}, SkipMixedChannelCheck: true})
	require.ErrorIs(t, err, errHubDedicated)
	_, err = admin.UpdateAccount(ctx, 8, &UpdateAccountInput{GroupIDs: &[]int64{1}, SkipMixedChannelCheck: true})
	require.ErrorIs(t, err, errHubDedicated)
	_, err = admin.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{AccountIDs: []int64{8, 3}, GroupIDs: &[]int64{2}, SkipMixedChannelCheck: true})
	require.ErrorIs(t, err, errHubDedicated)
	_, err = admin.DuplicateAccount(ctx, 8, "", "")
	require.ErrorIs(t, err, errHubDedicated)
	_, err = admin.DuplicateGroup(ctx, 2, "", "")
	require.ErrorIs(t, err, errHubDedicated)
	_, err = admin.CreateGroup(ctx, &CreateGroupInput{CopyAccountsFromGroupIDs: []int64{2}})
	require.ErrorIs(t, err, errHubDedicated)
	require.ErrorIs(t, admin.DeleteAccount(ctx, 8), errHubDedicated)
	require.ErrorIs(t, admin.DeleteGroup(ctx, 2), errHubDedicated)
	require.ErrorIs(t, admin.validateFallbackGroup(ctx, 1, 2), errHubDedicated)
	require.ErrorIs(t, (&ChannelService{}).checkGroupConflicts(ctx, 1, []int64{1, 2}), errHubDedicated)
	group := routeTestGroup(2)
	require.NoError(t, validateHubGroupEdit(&group, nil))
	require.ErrorIs(t, validateHubGroupEdit(&group, []int64{1}), errHubDedicated)
	group.RequestSpeedSelectionEnabled = true
	require.ErrorIs(t, validateHubGroupEdit(&group, nil), errHubDedicated)
	group.RequestSpeedSelectionEnabled = false
	group.SubscriptionType = SubscriptionTypeSubscription
	require.ErrorIs(t, validateHubGroupEdit(&group, nil), errHubDedicated)
}
