//go:build unit

package repository

import (
	"slices"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestModelHubExcludesDedicatedAccountsFromRegularPools(t *testing.T) {
	t.Cleanup(service.SetHubBindings([]service.HubBinding{{GroupID: 4, AccountIDs: []int64{2}}}))
	repo := newParameterLimitAccountRepo(t)
	accounts := []*dbent.Account{{ID: 1}, {ID: 2}, {ID: 3}}
	regular, err := repo.regularPoolAccounts(t.Context(), slices.Clone(accounts))
	require.NoError(t, err)
	require.Len(t, regular, 2)
	require.Equal(t, int64(1), regular[0].ID)
	require.Equal(t, int64(3), regular[1].ID)
	all, err := repo.accountsToService(t.Context(), accounts)
	require.NoError(t, err)
	require.Len(t, all, 3)
	require.Equal(t, int64(2), all[1].ID)
}
