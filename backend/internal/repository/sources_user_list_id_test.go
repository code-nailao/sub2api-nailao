package repository

import (
	"strconv"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUserListExactIDSQLite(t *testing.T) {
	repo, _ := newUserEntRepo(t)
	checkUserListExactID(t, repo)
}

func checkUserListExactID(t *testing.T, repo *userRepository) {
	t.Helper()
	ctx := t.Context()
	target := mustCreateAPIKeyRepoUser(t, ctx, repo.client, "list-target@example.invalid")
	// This user sorts first and matches a text search for the target's ID.
	other := mustCreateAPIKeyRepoUser(t, ctx, repo.client, "list-other@example.invalid")
	require.NoError(t, repo.client.User.UpdateOneID(other.ID).SetUsername(strconv.FormatInt(target.ID, 10)).Exec(ctx))

	params := pagination.PaginationParams{Page: 1, PageSize: 1, SortBy: "id", SortOrder: "desc"}
	filters := service.UserListFilters{UserID: target.ID}
	users, page, err := repo.ListWithFilters(ctx, params, filters)
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total)
	require.Len(t, users, 1)
	require.Equal(t, target.ID, users[0].ID)

	params.Page = 2
	users, page, err = repo.ListWithFilters(ctx, params, filters)
	require.NoError(t, err)
	require.Empty(t, users)
	require.EqualValues(t, 1, page.Total)

	params.Page = 1
	filters.Search = "list-other"
	users, page, err = repo.ListWithFilters(ctx, params, filters)
	require.NoError(t, err)
	require.Empty(t, users)
	require.Zero(t, page.Total)

	filters.Search = ""
	require.NoError(t, repo.client.User.DeleteOneID(target.ID).Exec(ctx))
	users, page, err = repo.ListWithFilters(ctx, params, filters)
	require.NoError(t, err)
	require.Empty(t, users)
	require.Zero(t, page.Total)
}
