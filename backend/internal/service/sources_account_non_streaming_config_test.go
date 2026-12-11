//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type nonStreamingConfigRepo struct {
	longContextBillingRepoStub
}

func (r *nonStreamingConfigRepo) UpdateExtra(_ context.Context, _ int64, updates map[string]any) error {
	r.updateExtraCalls++
	r.account.Extra = mergeMap(r.account.Extra, updates)
	return nil
}

func (r *nonStreamingConfigRepo) BulkUpdate(_ context.Context, _ []int64, updates AccountBulkUpdate) (int64, error) {
	r.bulkUpdateCalls++
	r.account.Extra = mergeMap(r.account.Extra, updates.Extra)
	return 1, nil
}

func TestNonStreamingAccountConfigAdminLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := &nonStreamingConfigRepo{}
	svc := &adminServiceImpl{accountRepo: repo}
	account, err := svc.CreateAccount(ctx, &CreateAccountInput{
		Name:                 "fixture",
		Platform:             PlatformOpenAI,
		Type:                 AccountTypeAPIKey,
		Credentials:          map[string]any{"api_key": "fixture"},
		SkipDefaultGroupBind: true,
	})
	require.NoError(t, err)
	require.True(t, account.SupportsNonStreaming())
	require.NotContains(t, account.Extra, SupportsNonStreamingExtraKey)

	account, err = svc.UpdateAccount(ctx, account.ID, &UpdateAccountInput{
		Extra: map[string]any{SupportsNonStreamingExtraKey: false, "old_setting": "old"},
	})
	require.NoError(t, err)
	require.False(t, account.SupportsNonStreaming())

	// The legacy client sends a replacement map for settings it understands.
	account, err = svc.UpdateAccount(ctx, account.ID, &UpdateAccountInput{Extra: map[string]any{"new_setting": "new"}})
	require.NoError(t, err)
	require.False(t, account.SupportsNonStreaming())
	require.NotContains(t, account.Extra, "old_setting")
	require.Equal(t, "new", account.Extra["new_setting"])

	account, err = svc.UpdateAccount(ctx, account.ID, &UpdateAccountInput{Extra: map[string]any{}})
	require.NoError(t, err)
	require.False(t, account.SupportsNonStreaming())
	require.NotContains(t, account.Extra, "new_setting")

	_, err = svc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{
		AccountIDs: []int64{account.ID},
		Extra:      map[string]any{"another_setting": true},
	})
	require.NoError(t, err)
	require.False(t, repo.account.SupportsNonStreaming())
	require.Equal(t, true, repo.account.Extra["another_setting"])

	_, err = svc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{
		AccountIDs: []int64{account.ID},
		Extra:      map[string]any{SupportsNonStreamingExtraKey: true},
	})
	require.NoError(t, err)
	require.True(t, repo.account.SupportsNonStreaming())

	require.NoError(t, svc.UpdateAccountExtra(ctx, account.ID, map[string]any{SupportsNonStreamingExtraKey: false}))
	require.False(t, repo.account.SupportsNonStreaming())
}

func TestNonStreamingAccountConfigRejectsMalformedWrites(t *testing.T) {
	ctx := context.Background()
	repo := &nonStreamingConfigRepo{}
	admin := &adminServiceImpl{accountRepo: repo}
	native := &AccountService{accountRepo: repo}
	for _, value := range []any{"false", nil, 0, []bool{false}} {
		extra := map[string]any{SupportsNonStreamingExtraKey: value}
		_, err := admin.CreateAccount(ctx, &CreateAccountInput{Extra: extra})
		require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
		_, err = admin.UpdateAccount(ctx, 1, &UpdateAccountInput{Extra: extra})
		require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
		err = admin.UpdateAccountExtra(ctx, 1, extra)
		require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
		_, err = admin.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{AccountIDs: []int64{1}, Extra: extra})
		require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
		_, err = native.Create(ctx, CreateAccountRequest{Extra: extra})
		require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
		_, err = native.Update(ctx, 1, UpdateAccountRequest{Extra: &extra})
		require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
	}
	require.Nil(t, repo.createdAccount)
	require.Zero(t, repo.updateExtraCalls)
	require.Zero(t, repo.bulkUpdateCalls)
}
