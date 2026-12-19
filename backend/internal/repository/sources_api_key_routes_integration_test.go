//go:build integration

package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestSourcesAPIKeyRoutesPostgres(t *testing.T) {
	tx := testEntTx(t)
	checkAPIKeyRoutes(t, newAPIKeyRepositoryWithSQL(tx.Client(), tx), tx.Client())
}

func TestSourcesAPIKeyRouteAdminMoves(t *testing.T) {
	tx := testEntTx(t)
	client := tx.Client()
	ctx := dbent.NewTxContext(t.Context(), tx)
	repo := newAPIKeyRepositoryWithSQL(client, tx)
	// Use a base repo with an external transaction, like ReplaceUserGroup.
	base := newAPIKeyRepositoryWithSQL(integrationEntClient, integrationDB)
	owner := mustCreateAPIKeyRepoUser(t, ctx, client, "route-admin@example.test")
	other := mustCreateAPIKeyRepoUser(t, ctx, client, "route-untouched@example.test")
	a := routeTestGroup(t, client, "admin A")
	b := routeTestGroup(t, client, "admin B")
	c := routeTestGroup(t, client, "admin C")
	primary := createRouteTestKey(t, repo, owner.ID, "primary", a, b, c)
	secondary := createRouteTestKey(t, repo, owner.ID, "secondary", c, a, b)
	pair := createRouteTestKey(t, repo, owner.ID, "pair", b, a)
	outside := createRouteTestKey(t, repo, other.ID, "outside", a, b)
	check := func(key *service.APIKey, want ...int64) {
		t.Helper()
		got, err := base.GetByID(ctx, key.ID)
		require.NoError(t, err)
		require.Equal(t, want, got.CandidateGroupIDs())
		var stored int
		require.NoError(t, scanSingleRow(ctx, tx, "SELECT COUNT(*) FROM sources_api_key_routes WHERE api_key_id = $1", []any{key.ID}, &stored))
		require.Equal(t, len(got.RouteGroupIDs), stored)
	}
	n, err := base.UpdateGroupIDByUserAndGroup(ctx, owner.ID, a, b)
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	check(primary, b)
	check(secondary, c, b)
	check(pair, b)
	check(outside, a, b)
	var events int
	require.NoError(t, scanSingleRow(ctx, tx, `SELECT COUNT(*) FROM auth_cache_invalidation_outbox
        WHERE cache_key = encode(sha256(convert_to($1, 'UTF8')), 'hex')`, []any{secondary.Key}, &events))
	require.Equal(t, 1, events)
	tokens, err := base.ListKeysByGroupID(ctx, a)
	require.NoError(t, err)
	require.Equal(t, []string{outside.Key}, tokens)
	n, err = base.ClearGroupIDByGroupID(ctx, b)
	require.NoError(t, err)
	require.EqualValues(t, 2, n)
	check(primary)
	check(secondary, c)
	check(pair)
	check(outside, a)
	remaining, err := base.ListAllByUserID(ctx, owner.ID, service.APIKeyListFilters{GroupID: &b})
	require.NoError(t, err)
	require.Empty(t, remaining)
}

func TestSourcesAPIKeyRouteGroupDeletion(t *testing.T) {
	ctx := t.Context()
	tx := testEntTx(t)
	client := tx.Client()
	repo := newAPIKeyRepositoryWithSQL(client, tx)
	groups := newGroupRepositoryWithSQL(client, tx)
	owner := mustCreateAPIKeyRepoUser(t, ctx, client, "route-deletion@example.test")
	a := routeTestGroup(t, client, "delete A")
	b := routeTestGroup(t, client, "delete B")
	c := routeTestGroup(t, client, "delete C")
	key := createRouteTestKey(t, repo, owner.ID, "deletion", a, b, c)
	_, err := groups.DeleteCascade(ctx, b)
	require.NoError(t, err)
	got, err := repo.GetByKeyForAuth(ctx, key.Key)
	require.NoError(t, err)
	require.Equal(t, []int64{a, c}, got.RouteGroupIDs)
	keys, err := repo.ListAllByUserID(ctx, owner.ID, service.APIKeyListFilters{GroupID: &b})
	require.NoError(t, err)
	require.Empty(t, keys)
	retired, err := repo.ListKeysByGroupID(ctx, b)
	require.NoError(t, err)
	require.Equal(t, []string{key.Key}, retired, "invalidation still finds cached keys after group deletion")
	_, err = groups.DeleteCascade(ctx, a)
	require.NoError(t, err)
	got, err = repo.GetByKeyForAuth(ctx, key.Key)
	require.NoError(t, err)
	require.Equal(t, a, *got.GroupID)
	require.Nil(t, got.Group, "the deleted primary must still fail native authentication")
	require.Nil(t, got.RouteGroupIDs)
	stale, err := groups.GetByIDsLite(ctx, key.RouteGroupIDs)
	require.NoError(t, err)
	require.Empty(t, stale, "a stale auth snapshot must not promote a deleted primary")
	count, err := repo.CountByGroupID(ctx, c)
	require.NoError(t, err)
	require.Zero(t, count)
	require.NoError(t, repo.DeleteWithAudit(ctx, key.ID))
	var rows int
	require.NoError(t, scanSingleRow(ctx, tx, "SELECT COUNT(*) FROM sources_api_key_routes WHERE api_key_id=$1", []any{key.ID}, &rows))
	require.Zero(t, rows)
	fresh := createRouteTestKey(t, repo, owner.ID, "deletion", c)
	require.NotEqual(t, key.ID, fresh.ID)
	got, err = repo.GetByKeyForAuth(ctx, key.Key)
	require.NoError(t, err)
	require.Nil(t, got.RouteGroupIDs)
}

// Block a real second connection until the first transaction commits. Poll
// PostgreSQL's lock graph rather than assuming timing from a sleep.
func waitAPIKeyRouteWriter(t *testing.T, tx *dbent.Tx, write func() error) <-chan error {
	t.Helper()
	var pid int
	require.NoError(t, scanSingleRow(t.Context(), tx, "SELECT pg_backend_pid()", nil, &pid))
	done := make(chan error, 1)
	go func() { done <- write() }()
	require.Eventually(t, func() bool {
		var blocked bool
		err := integrationDB.QueryRowContext(t.Context(), `SELECT EXISTS (
            SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))
        )`, pid).Scan(&blocked)
		return err == nil && blocked
	}, 5*time.Second, 10*time.Millisecond, "route writer did not wait on the transaction")
	return done
}

func TestSourcesAPIKeyRouteConcurrentWriters(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	client := testEntClient(t)
	repo := newAPIKeyRepositoryWithSQL(client, integrationDB)
	suffix := fmt.Sprint(time.Now().UnixNano())
	u := mustCreateAPIKeyRepoUser(t, ctx, client, "route-race-"+suffix+"@example.test")
	a := routeTestGroup(t, client, "route-race-a-"+suffix)
	b := routeTestGroup(t, client, "route-race-b-"+suffix)
	c := routeTestGroup(t, client, "route-race-c-"+suffix)
	key := createRouteTestKey(t, repo, u.ID, "race-"+suffix, a, b)
	t.Cleanup(func() {
		_, err := integrationDB.Exec("DELETE FROM api_keys WHERE id=$1", key.ID)
		require.NoError(t, err)
		_, err = integrationDB.Exec("DELETE FROM groups WHERE id=ANY($1)", pq.Array([]int64{a, b, c}))
		require.NoError(t, err)
		_, err = integrationDB.Exec("DELETE FROM users WHERE id=$1", u.ID)
		require.NoError(t, err)
		_, err = integrationDB.Exec("DELETE FROM auth_cache_invalidation_outbox WHERE cache_key=encode(sha256(convert_to($1,'UTF8')),'hex')", key.Key)
		require.NoError(t, err)
	})
	check := func(ctx context.Context, want ...int64) {
		t.Helper()
		got, err := repo.GetByKeyForAuth(ctx, key.Key)
		require.NoError(t, err)
		require.Equal(t, want, got.CandidateGroupIDs())
	}

	edit := *key
	edit.RouteGroupIDs = []int64{a, b, c}
	fields := service.APIKeyUpdateFields{RouteGroupIDs: true}
	tx := testEntTx(t)
	opCtx := dbent.NewTxContext(ctx, tx)
	require.NoError(t, repo.Update(opCtx, &edit, fields))
	check(opCtx, a, b, c)
	check(ctx, a, b)
	require.NoError(t, tx.Rollback())
	check(ctx, a, b)

	tx = testEntTx(t)
	require.NoError(t, repo.Update(dbent.NewTxContext(ctx, tx), &edit, fields))
	next := *key
	next.RouteGroupIDs = []int64{a, c, b}
	done := waitAPIKeyRouteWriter(t, tx, func() error { return repo.Update(ctx, &next, fields) })
	check(ctx, a, b)
	require.NoError(t, tx.Commit())
	require.NoError(t, <-done)
	check(ctx, a, c, b)
	var events int
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM auth_cache_invalidation_outbox
        WHERE cache_key = encode(sha256(convert_to($1,'UTF8')),'hex')`, key.Key).Scan(&events))
	require.Equal(t, 2, events, "only committed route replacements enqueue invalidations")

	// Revoke an exclusive candidate while a writer is waiting on the same
	// grant. A checked-but-stale route must not be persisted after revocation.
	require.NoError(t, client.Group.UpdateOneID(b).SetIsExclusive(true).Exec(ctx))
	require.NoError(t, client.UserAllowedGroup.Create().SetUserID(u.ID).SetGroupID(b).Exec(ctx))
	tx = testEntTx(t)
	_, err := tx.ExecContext(ctx, "DELETE FROM user_allowed_groups WHERE user_id=$1 AND group_id=$2", u.ID, b)
	require.NoError(t, err)
	done = waitAPIKeyRouteWriter(t, tx, func() error { return repo.Update(ctx, &edit, fields) })
	require.NoError(t, tx.Commit())
	require.ErrorIs(t, <-done, service.ErrGroupNotAllowed)
	check(ctx, a, c, b)
	require.NoError(t, client.Group.UpdateOneID(b).SetIsExclusive(false).Exec(ctx))

	tx = testEntTx(t)
	_, err = tx.ExecContext(ctx, "UPDATE groups SET deleted_at=NOW() WHERE id=$1", b)
	require.NoError(t, err)
	done = waitAPIKeyRouteWriter(t, tx, func() error { return repo.Update(ctx, &edit, fields) })
	require.NoError(t, tx.Commit())
	require.ErrorIs(t, <-done, service.ErrGroupNotAllowed)
	check(ctx, a, c)

	tx = testEntTx(t)
	_, err = repo.UpdateGroupIDByUserAndGroup(dbent.NewTxContext(ctx, tx), u.ID, a, c)
	require.NoError(t, err)
	next.RouteGroupIDs = []int64{a, c}
	done = waitAPIKeyRouteWriter(t, tx, func() error { return repo.Update(ctx, &next, fields) })
	require.NoError(t, tx.Commit())
	require.ErrorIs(t, <-done, service.ErrRequestSpeedConflict)
	check(ctx, c)
}
