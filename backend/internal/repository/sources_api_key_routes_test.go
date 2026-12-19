package repository

import (
	"fmt"
	"strings"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/apikey"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func routeTestGroup(t *testing.T, client *dbent.Client, name string) int64 {
	t.Helper()
	g, err := client.Group.Create().SetName(name).SetStatus(service.StatusActive).
		SetSubscriptionType(service.SubscriptionTypeStandard).Save(t.Context())
	require.NoError(t, err)
	return g.ID
}

func createRouteTestKey(t *testing.T, repo *apiKeyRepository, owner int64, label string, ids ...int64) *service.APIKey {
	t.Helper()
	key := &service.APIKey{UserID: owner, Key: "fixture-" + label, Name: label, Status: service.StatusActive}
	if len(ids) > 0 {
		key.GroupID = &ids[0]
	}
	if len(ids) > 1 {
		key.RouteGroupIDs = ids
	}
	require.NoError(t, repo.Create(t.Context(), key))
	return key
}

func TestSourcesAPIKeyRoutesSQLite(t *testing.T) {
	repo, client := newAPIKeyRepoSQLite(t)
	checkAPIKeyRoutes(t, repo, client)
}

// Also run on PostgreSQL to exercise the production projections and locks.
func checkAPIKeyRoutes(t *testing.T, repo *apiKeyRepository, client *dbent.Client) {
	ctx := t.Context()
	owner := mustCreateAPIKeyRepoUser(t, ctx, client, "routes@example.test")
	other := mustCreateAPIKeyRepoUser(t, ctx, client, "routes-other@example.test")
	a := routeTestGroup(t, client, "route A")
	b := routeTestGroup(t, client, "route B")
	c := routeTestGroup(t, client, "route C")
	require.NoError(t, client.Group.UpdateOneID(b).SetIsExclusive(true).SetPlatform(service.PlatformGemini).SetRateMultiplier(2).Exec(ctx))
	require.NoError(t, client.User.UpdateOneID(owner.ID).SetRestrictPublicGroups(true).Exec(ctx))
	for _, id := range []int64{a, b, c} {
		require.NoError(t, client.UserAllowedGroup.Create().SetUserID(owner.ID).SetGroupID(id).Exec(ctx))
	}
	smart := createRouteTestKey(t, repo, owner.ID, "ordered", c, b, a)
	single := createRouteTestKey(t, repo, owner.ID, "single", c)
	unbound := createRouteTestKey(t, repo, owner.ID, "unbound")
	outside := createRouteTestKey(t, repo, other.ID, "other", a, c)
	checkRouteReadQueries(t, client, smart)
	byID, err := repo.GetByID(ctx, smart.ID)
	require.NoError(t, err)
	byKey, err := repo.GetByKey(ctx, smart.Key)
	require.NoError(t, err)
	auth, err := repo.GetByKeyForAuth(ctx, smart.Key)
	require.NoError(t, err)
	for _, key := range []*service.APIKey{byID, byKey, auth} {
		require.Equal(t, smart.RouteGroupIDs, key.RouteGroupIDs)
		require.Equal(t, c, *key.GroupID)
		require.Equal(t, c, key.Group.ID)
		require.True(t, key.User.RestrictPublicGroups)
		require.ElementsMatch(t, []int64{a, b, c}, key.User.AllowedGroups)
	}
	require.Empty(t, auth.Key, "the auth projection should not fetch the credential")
	args := pagination.PaginationParams{Page: 1, PageSize: 1, SortBy: "group", SortOrder: "asc"}
	keys, page, err := repo.ListByUserID(ctx, owner.ID, args, service.APIKeyListFilters{GroupID: &b})
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total)
	require.Len(t, keys, 1)
	require.Equal(t, smart.RouteGroupIDs, keys[0].RouteGroupIDs)
	keys, err = repo.ListAllByUserID(ctx, owner.ID, service.APIKeyListFilters{GroupID: &c})
	require.NoError(t, err)
	require.Len(t, keys, 2)
	require.Equal(t, smart.RouteGroupIDs, keys[0].RouteGroupIDs)
	require.Equal(t, single.ID, keys[1].ID)
	require.Nil(t, keys[1].RouteGroupIDs)
	zero := int64(0)
	keys, err = repo.ListAllByUserID(ctx, owner.ID, service.APIKeyListFilters{GroupID: &zero})
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.Equal(t, unbound.ID, keys[0].ID)
	keys, page, err = repo.ListByGroupID(ctx, b, args)
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total)
	require.Equal(t, smart.RouteGroupIDs, keys[0].RouteGroupIDs)
	keys, err = repo.SearchAPIKeys(ctx, owner.ID, smart.Name, 5)
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.Equal(t, smart.RouteGroupIDs, keys[0].RouteGroupIDs)
	owners, err := client.User.Query().Where(user.HasAPIKeysWith(apiKeyInGroup(b), apikey.DeletedAtIsNil())).IDs(ctx)
	require.NoError(t, err)
	require.Equal(t, []int64{owner.ID}, owners)
	count, err := repo.CountByGroupID(ctx, c)
	require.NoError(t, err)
	require.EqualValues(t, 3, count)
	tokens, err := repo.ListKeysByGroupID(ctx, c)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{smart.Key, single.Key, outside.Key}, tokens)

	// Route-only edits preserve concurrent usage and refuse a stale primary.
	require.NoError(t, client.APIKey.UpdateOneID(smart.ID).SetQuotaUsed(4).SetUsage5h(3).Exec(ctx))
	byID.RouteGroupIDs = []int64{c, a, b}
	require.NoError(t, repo.Update(ctx, byID, service.APIKeyUpdateFields{RouteGroupIDs: true}))
	byKey.Name = "rename"
	require.NoError(t, repo.Update(ctx, byKey, service.APIKeyUpdateFields{Name: true, GroupID: true}))
	current, err := repo.GetByID(ctx, smart.ID)
	require.NoError(t, err)
	require.Equal(t, byID.RouteGroupIDs, current.RouteGroupIDs)
	require.Equal(t, 4.0, current.QuotaUsed)
	require.Equal(t, 3.0, current.Usage5h)

	// The service gets hydrated policies in the key's order, including other
	// platforms. A stale auth snapshot cannot revive a revoked grant.
	groups := newGroupRepositoryWithSQL(client, repo.sql)
	svc := service.NewAPIKeyService(repo, nil, groups, nil, nil, nil, &config.Config{})
	eligible, err := svc.SmartRouteGroups(ctx, current)
	require.NoError(t, err)
	require.Len(t, eligible, 3)
	require.Equal(t, []int64{c, a, b}, []int64{eligible[0].ID, eligible[1].ID, eligible[2].ID})
	require.Equal(t, service.PlatformGemini, eligible[2].Platform)
	require.Equal(t, 2.0, eligible[2].RateMultiplier)
	_, err = client.ExecContext(ctx, "DELETE FROM user_allowed_groups WHERE user_id=$1 AND group_id=$2", owner.ID, b)
	require.NoError(t, err)
	eligible, err = svc.SmartRouteGroups(ctx, current)
	require.NoError(t, err)
	require.Len(t, eligible, 2)
	require.Equal(t, a, eligible[1].ID)
	fresh, err := repo.GetByID(ctx, smart.ID)
	require.NoError(t, err)
	require.ElementsMatch(t, []int64{a, c}, fresh.User.AllowedGroups)
	require.ErrorIs(t, repo.Update(ctx, current, service.APIKeyUpdateFields{RouteGroupIDs: true}), service.ErrGroupNotAllowed)

	require.NoError(t, client.Group.UpdateOneID(c).SetStatus(service.StatusDisabled).Exec(ctx))
	eligible, err = svc.SmartRouteGroups(ctx, current)
	require.NoError(t, err)
	require.Len(t, eligible, 1)
	require.Equal(t, a, eligible[0].ID)
	require.NoError(t, client.Group.UpdateOneID(c).SetStatus(service.StatusActive).Exec(ctx))
	_, err = client.ExecContext(ctx, "DELETE FROM user_allowed_groups WHERE user_id=$1 AND group_id=$2", owner.ID, c)
	require.NoError(t, err)
	eligible, err = svc.SmartRouteGroups(ctx, current)
	require.NoError(t, err)
	require.Len(t, eligible, 1)
	require.Equal(t, a, eligible[0].ID)
	require.NoError(t, client.UserAllowedGroup.Create().SetUserID(owner.ID).SetGroupID(c).Exec(ctx))

	current.GroupID = &a
	require.NoError(t, repo.Update(ctx, current, service.APIKeyUpdateFields{GroupID: true}))
	require.Nil(t, current.RouteGroupIDs)
	fresh.RouteGroupIDs = []int64{c, a}
	require.ErrorIs(t, repo.Update(ctx, fresh, service.APIKeyUpdateFields{RouteGroupIDs: true}), service.ErrRequestSpeedConflict)
	reloaded, err := repo.GetByKeyForAuth(ctx, smart.Key)
	require.NoError(t, err)
	require.Equal(t, a, *reloaded.GroupID)
	require.Nil(t, reloaded.RouteGroupIDs)
	tokens, err = repo.ListKeysByGroupID(ctx, b)
	require.NoError(t, err)
	require.Empty(t, tokens)
}

func TestSourcesAPIKeyRoutesRejectInvalidAndRollback(t *testing.T) {
	repo, client := newAPIKeyRepoSQLite(t)
	ctx := t.Context()
	u := mustCreateAPIKeyRepoUser(t, ctx, client, "routes-rollback@example.test")
	ids := make([]int64, service.MaxAPIKeyRouteGroups+1)
	for i := range ids {
		ids[i] = routeTestGroup(t, client, fmt.Sprintf("route limit %d", i))
	}
	a, b, c := ids[0], ids[1], ids[2]
	key := createRouteTestKey(t, repo, u.ID, "limit", ids[:service.MaxAPIKeyRouteGroups]...)
	groups := newGroupRepositoryWithSQL(client, repo.sql)
	for _, bad := range [][]int64{{a, b, b}, {a, 0}, ids} {
		_, err := groups.GetByIDsLite(ctx, bad)
		require.ErrorIs(t, err, service.ErrGroupNotAllowed)
	}
	require.NoError(t, client.Group.UpdateOneID(b).SetSubscriptionType(service.SubscriptionTypeSubscription).Exec(ctx))
	require.NoError(t, client.Group.UpdateOneID(c).SetStatus(service.StatusDisabled).Exec(ctx))
	for _, bad := range [][]int64{{a, a}, {c, a}, {a, b}, {a, c}, {a, -1}, {a, ids[len(ids)-1] + 1}, ids} {
		invalid := *key
		invalid.RouteGroupIDs = bad
		invalid.Name = "invalid edit"
		require.ErrorIs(t, repo.Update(ctx, &invalid, service.APIKeyUpdateFields{Name: true, RouteGroupIDs: true}), service.ErrGroupNotAllowed)
	}
	// Inject a statement failure after the key has been saved. Both the key
	// mutation and the DELETE of the old route must roll back.
	_, err := client.ExecContext(ctx, `CREATE TEMP TRIGGER reject_route BEFORE INSERT ON sources_api_key_routes
        WHEN NEW.position = 2 BEGIN SELECT RAISE(ABORT, 'fixture route failure'); END`)
	require.NoError(t, err)
	edit := *key
	edit.Name = "failed edit"
	edit.GroupID = &ids[3]
	edit.RouteGroupIDs = []int64{ids[3], a}
	require.ErrorContains(t, repo.Update(ctx, &edit, service.APIKeyUpdateFields{Name: true, GroupID: true, RouteGroupIDs: true}), "fixture route failure")
	got, err := repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Equal(t, key.Name, got.Name)
	require.Equal(t, a, *got.GroupID)
	require.Equal(t, key.RouteGroupIDs, got.RouteGroupIDs)
	require.Equal(t, key.UpdatedAt, edit.UpdatedAt, "a failed edit must not return a saved timestamp")
	edit.ID = 0
	edit.Key = "fixture-create-failure"
	require.ErrorContains(t, repo.Create(ctx, &edit), "fixture route failure")
	require.Zero(t, edit.ID)
	exists, err := repo.ExistsByKey(ctx, edit.Key)
	require.NoError(t, err)
	require.False(t, exists)
}

func checkRouteReadQueries(t *testing.T, client *dbent.Client, key *service.APIKey) {
	t.Helper()
	ctx := t.Context()
	// Keep only counts. The debug arguments contain the synthetic credential.
	reads, projections := 0, 0
	probe := dbent.NewClient(dbent.Driver(client.Driver()), dbent.Debug(), dbent.Log(func(args ...any) {
		query := fmt.Sprint(args...)
		if strings.Contains(query, "SELECT") {
			reads++
		}
		if strings.Contains(query, apiKeyRoutesColumn) {
			projections++
		}
	}))
	keys := newAPIKeyRepositoryWithSQL(probe, probe)
	auth, err := keys.GetByKeyForAuth(ctx, key.Key)
	require.NoError(t, err)
	require.Equal(t, 4, reads, "key with routes, owner, grants, primary")
	require.Equal(t, 1, projections)
	reads, projections = 0, 0
	page, _, err := keys.ListByUserID(ctx, key.UserID, pagination.PaginationParams{Page: 1, PageSize: 10}, service.APIKeyListFilters{})
	require.NoError(t, err)
	require.Greater(t, len(page), 1)
	require.Equal(t, 4, reads, "count, page with routes, groups, latest IPs")
	require.Equal(t, 1, projections)

	reads = 0
	groups := newGroupRepositoryWithSQL(probe, probe)
	svc := service.NewAPIKeyService(keys, nil, groups, nil, nil, nil, &config.Config{})
	got, err := svc.SmartRouteGroups(ctx, auth)
	require.NoError(t, err)
	require.Len(t, got, len(key.RouteGroupIDs))
	require.Equal(t, 1, reads, "one bounded lookup includes live grants and group policies")
}

func TestSourcesAPIKeyRouteExplicitUpdates(t *testing.T) {
	repo, client := newAPIKeyRepoSQLite(t)
	ctx := t.Context()
	owner := mustCreateAPIKeyRepoUser(t, ctx, client, "route-updates@example.test")
	a := routeTestGroup(t, client, "updates A")
	b := routeTestGroup(t, client, "updates B")
	c := routeTestGroup(t, client, "updates C")
	key := createRouteTestKey(t, repo, owner.ID, "switch", a, b, c)
	key.GroupID = &b
	key.RouteGroupIDs = []int64{b, c, a}
	fields := service.APIKeyUpdateFields{GroupID: true, RouteGroupIDs: true, CheckExpectedGroupID: true, ExpectedGroupID: &a}
	require.NoError(t, repo.Update(ctx, key, fields))
	got, err := repo.GetByKeyForAuth(ctx, key.Key)
	require.NoError(t, err)
	require.Equal(t, key.RouteGroupIDs, got.RouteGroupIDs)
	require.Equal(t, b, *got.GroupID)

	key.RouteGroupIDs = nil
	require.NoError(t, repo.Update(ctx, key, service.APIKeyUpdateFields{RouteGroupIDs: true}))
	got, err = repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Nil(t, got.RouteGroupIDs)
	require.Equal(t, b, *got.GroupID)

	key.RouteGroupIDs = []int64{b, c, a}
	require.NoError(t, repo.Update(ctx, key, service.APIKeyUpdateFields{RouteGroupIDs: true}))
	key.GroupID = nil
	require.NoError(t, repo.Update(ctx, key, service.APIKeyUpdateFields{GroupID: true}))
	got, err = repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Nil(t, got.GroupID)
	require.Nil(t, got.RouteGroupIDs)
	// A direct legacy group change cannot reactivate the old sequence.
	require.NoError(t, client.APIKey.UpdateOneID(key.ID).SetGroupID(b).Exec(ctx))
	got, err = repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Nil(t, got.RouteGroupIDs)
}
