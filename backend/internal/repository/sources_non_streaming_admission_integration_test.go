//go:build integration

package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/servertiming"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestCurrentNonStreamingAdmissionUsesFreshRowsAndGroupPrecedence(t *testing.T) {
	ctx := context.Background()
	tx := testEntTx(t)
	client := tx.Client()
	accounts := newAccountRepositoryWithSQL(client, tx, nil)
	groups := newGroupRepositoryWithSQL(client, tx)
	selected := mustCreateAccount(t, client, &service.Account{Name: "text-admission", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey})
	authenticated := mustCreateGroup(t, client, &service.Group{Name: "text-admission-auth"})
	effective := mustCreateGroup(t, client, &service.Group{Name: "text-admission-effective"})
	check := func(authenticatedID, effectiveID int64, want error) {
		t.Helper()
		handled, err := accounts.CheckCurrentNonStreamingAdmission(ctx, groups, selected, authenticatedID, effectiveID)
		require.True(t, handled)
		if want == nil {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, want)
		}
	}
	setCapability := func(extra map[string]any) {
		t.Helper()
		_, err := client.Account.UpdateOneID(selected.ID).SetExtra(extra).Save(ctx)
		require.NoError(t, err)
	}
	setGroupRestriction := func(id int64, disabled bool) {
		t.Helper()
		_, err := client.Group.UpdateOneID(id).SetDisableNonStreaming(disabled).Save(ctx)
		require.NoError(t, err)
	}

	check(authenticated.ID, authenticated.ID, nil)
	check(0, effective.ID, nil)
	setCapability(map[string]any{service.SupportsNonStreamingExtraKey: nil})
	check(authenticated.ID, effective.ID, nil)
	setCapability(map[string]any{service.SupportsNonStreamingExtraKey: "false"})
	check(authenticated.ID, effective.ID, nil)
	setCapability(map[string]any{service.SupportsNonStreamingExtraKey: false})
	check(authenticated.ID, effective.ID, service.ErrNonStreamingAccountUnsupported)

	setGroupRestriction(effective.ID, true)
	check(authenticated.ID, effective.ID, service.ErrNonStreamingGroupUnsupported)
	_, err := client.Group.UpdateOneID(authenticated.ID).SetDeletedAt(time.Now()).Save(ctx)
	require.NoError(t, err)
	check(authenticated.ID, effective.ID, service.ErrGroupNotFound)
	_, err = client.Group.UpdateOneID(authenticated.ID).ClearDeletedAt().SetDisableNonStreaming(true).Save(ctx)
	require.NoError(t, err)
	_, err = client.Group.UpdateOneID(effective.ID).SetDeletedAt(time.Now()).Save(ctx)
	require.NoError(t, err)
	check(authenticated.ID, effective.ID, service.ErrNonStreamingGroupUnsupported)
	setGroupRestriction(authenticated.ID, false)
	check(authenticated.ID, effective.ID, service.ErrGroupNotFound)

	// Identity changes must be classified as unavailable before acting on the flag.
	_, err = client.Account.UpdateOneID(selected.ID).SetType(service.AccountTypeOAuth).Save(ctx)
	require.NoError(t, err)
	check(authenticated.ID, authenticated.ID, service.ErrNoAvailableAccounts)
	_, err = client.Account.UpdateOneID(selected.ID).SetType(selected.Type).SetPlatform(service.PlatformAnthropic).Save(ctx)
	require.NoError(t, err)
	check(authenticated.ID, authenticated.ID, service.ErrNoAvailableAccounts)
	_, err = client.Account.UpdateOneID(selected.ID).SetPlatform(selected.Platform).SetDeletedAt(time.Now()).Save(ctx)
	require.NoError(t, err)
	check(authenticated.ID, authenticated.ID, service.ErrNoAvailableAccounts)
	require.Empty(t, selected.Extra, "the selected account snapshot is preserved")

	handled, err := accounts.CheckCurrentNonStreamingAdmission(ctx, groups, nil, authenticated.ID, authenticated.ID)
	require.True(t, handled)
	require.ErrorIs(t, err, service.ErrNoAvailableAccounts)
	handled, err = accounts.CheckCurrentNonStreamingAdmission(dbent.NewTxContext(ctx, tx), groups, selected, authenticated.ID, effective.ID)
	require.NoError(t, err)
	require.False(t, handled, "leave transaction-scoped requests on their original lookups")
}

// A mode flag alone cannot authorize an account whose latest configuration
// would fail to decode in the original post-queue lookup.
func TestCurrentNonStreamingAdmissionMalformedRecords(t *testing.T) {
	ctx := service.WithTextGenerationStream(t.Context(), false)
	tx := testEntTx(t)
	client := tx.Client()
	accounts := newAccountRepositoryWithSQL(client, tx, nil)
	groups := newGroupRepositoryWithSQL(client, tx)
	selected := mustCreateAccount(t, client, &service.Account{Name: "malformed-policy", Platform: service.PlatformAnthropic, Type: service.AccountTypeAPIKey})
	group := mustCreateGroup(t, client, &service.Group{Name: "admission-policy"})
	linked := mustCreateGroup(t, client, &service.Group{Name: "linked-policy"})
	_, err := client.AccountGroup.Create().SetAccountID(selected.ID).SetGroupID(linked.ID).Save(ctx)
	require.NoError(t, err)
	snapshot := service.NewSchedulerSnapshotService(nil, nil, accounts, groups, nil)
	gateway := service.NewOpenAIGatewayService(accounts, nil, nil, nil, nil, nil, nil,
		&config.Config{}, snapshot, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	exec := func(query string, id int64) {
		t.Helper()
		_, err := tx.ExecContext(ctx, query, id)
		require.NoError(t, err)
	}
	check := func() error {
		t.Helper()
		_, err := gateway.RecheckTextGenerationStreamAccount(ctx, selected, &group.ID, &group.ID)
		return err
	}
	exec(`UPDATE accounts SET extra='null', credentials='null' WHERE id=$1`, selected.ID)
	require.NoError(t, check())
	exec(`UPDATE accounts SET extra='[]' WHERE id=$1`, selected.ID)
	require.Error(t, check())
	exec(`UPDATE groups SET disable_non_streaming=TRUE WHERE id=$1`, group.ID)
	require.ErrorIs(t, check(), service.ErrNonStreamingGroupUnsupported)
	exec(`UPDATE groups SET disable_non_streaming=FALSE WHERE id=$1`, group.ID)
	exec(`UPDATE accounts SET extra='{}', credentials='{"invalid":1e500}' WHERE id=$1`, selected.ID)
	require.Error(t, check())
	exec(`UPDATE accounts SET credentials='{}' WHERE id=$1`, selected.ID)
	for _, id := range []int64{group.ID, linked.ID} {
		exec(`UPDATE groups SET model_routing='{"fixture":{}}' WHERE id=$1`, id)
		require.Error(t, check())
		exec(`UPDATE groups SET model_routing='{}' WHERE id=$1`, id)
		require.NoError(t, check())
	}
}

// Wrapping the account repository hides only the optional combined lookup and
// measures the ordered full-repository lookups used by older/custom adapters.
func TestCurrentNonStreamingAdmissionSQLRoundTrips(t *testing.T) {
	ctx := context.Background()
	connector, err := pq.NewConnector(integrationDSN)
	require.NoError(t, err)
	db := sql.OpenDB(newServerTimingConnector(connector))
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	tx, err := client.Tx(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	scoped := tx.Client()
	proxy := mustCreateProxy(t, scoped, &service.Proxy{Name: "text-admission-proxy"})
	group := mustCreateGroup(t, scoped, &service.Group{Name: "text-admission-rtt", Platform: service.PlatformOpenAI})
	selected := mustCreateAccount(t, scoped, &service.Account{Name: "text-admission-rtt", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, ProxyID: &proxy.ID})
	_, err = scoped.AccountGroup.Create().SetAccountID(selected.ID).SetGroupID(group.ID).Save(ctx)
	require.NoError(t, err)
	accounts := newAccountRepositoryWithSQL(scoped, tx, nil)
	groups := newGroupRepositoryWithSQL(scoped, tx)
	for _, tc := range []struct {
		name     string
		accounts service.AccountRepository
		mode     bool
		queryTag string
	}{
		{"ordered full reads", struct{ service.AccountRepository }{accounts}, false, `desc="queries=5"`},
		{"combined policy read", accounts, false, `desc="queries=1"`},
		{"streaming", accounts, true, `desc="queries=0"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := service.NewSchedulerSnapshotService(nil, nil, tc.accounts, groups, nil)
			gateway := service.NewOpenAIGatewayService(tc.accounts, nil, nil, nil, nil, nil, nil,
				&config.Config{}, snapshot, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
			started := time.Now()
			collector := servertiming.New(started)
			request := service.WithTextGenerationStream(servertiming.WithCollector(ctx, collector), tc.mode)
			got, err := gateway.RecheckTextGenerationStreamAccount(request, selected, &group.ID, &group.ID)
			require.NoError(t, err)
			require.Same(t, selected, got)
			timing := collector.HeaderValue(time.Now(), "")
			require.Contains(t, timing, tc.queryTag)
			t.Log(timing)
		})
	}
}
