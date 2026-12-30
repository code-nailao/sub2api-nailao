//go:build integration

package repository

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestSourcesModelHubPendingIdentityGuards(t *testing.T) {
	ctx, client := t.Context(), testEntClient(t)
	f := newHubLedgerFixture(t)
	t.Cleanup(service.SetHubBindings([]service.HubBinding{{GroupID: f.base.GroupID, AccountIDs: []int64{f.base.AccountID}}}))
	keys := newAPIKeyRepositoryWithSQL(client, integrationDB)
	accounts := newAccountRepositoryWithSQL(client, integrationDB, nil)
	key, err := keys.GetByID(ctx, f.base.KeyID)
	require.NoError(t, err)
	account, err := accounts.GetByID(ctx, f.base.AccountID)
	require.NoError(t, err)
	other := mustCreateAccount(t, client, &service.Account{Name: uuid.NewString(), Platform: account.Platform, Type: account.Type})
	f.rows.accounts = append(f.rows.accounts, other.ID)
	second := mustCreateApiKey(t, client, &service.APIKey{UserID: f.base.UserID, GroupID: &f.base.GroupID})
	next := routeTestGroup(t, client, uuid.NewString())
	f.rows.groups = append(f.rows.groups, next)
	backup := routeTestGroup(t, client, uuid.NewString())
	f.rows.groups = append(f.rows.groups, backup)
	move := *key
	move.GroupID = &next
	unbind := *key
	unbind.GroupID = nil
	smart := move
	smart.RouteGroupIDs = []int64{next, backup}
	change := *account
	change.Credentials = maps.Clone(account.Credentials)
	change.Credentials["api_key"] = uuid.NewString()
	base := map[string]any{"base_url": "https://other.invalid/api/v1"}
	draft := f.task()
	task, created, err := f.HubReserve(ctx, &draft)
	require.NoError(t, err)
	require.True(t, created)
	for _, state := range []string{"reserved", "sending", "running", "review"} {
		if task.State != state {
			previous := task.State
			task.State = state
			if state == "running" {
				task.UpstreamID = uuid.NewString()
			}
			require.NoError(t, f.HubUpdate(ctx, task, previous))
		}
		require.ErrorIs(t, keys.Update(ctx, &move, service.APIKeyUpdateFields{GroupID: true}), errHubTaskPending, state)
		require.ErrorIs(t, keys.Update(ctx, &unbind, service.APIKeyUpdateFields{GroupID: true}), errHubTaskPending, state)
		require.ErrorIs(t, keys.Update(ctx, &smart, service.APIKeyUpdateFields{GroupID: true, RouteGroupIDs: true}), errHubTaskPending, state)
		n, err := keys.UpdateGroupIDByUserAndGroup(ctx, key.UserID, task.GroupID, next)
		require.ErrorIs(t, err, errHubTaskPending, state)
		require.Zero(t, n)
		_, err = keys.ClearGroupIDByGroupID(ctx, task.GroupID)
		require.ErrorIs(t, err, errHubTaskPending, state)
		require.ErrorIs(t, accounts.Update(ctx, &change), errHubTaskPending, state)
		require.ErrorIs(t, accounts.UpdateCredentials(ctx, account.ID, base), errHubTaskPending, state)
		_, err = accounts.BulkUpdate(ctx, []int64{other.ID, account.ID}, service.AccountBulkUpdate{Credentials: base})
		require.ErrorIs(t, err, errHubTaskPending, state)
		require.ErrorIs(t, accounts.Delete(ctx, account.ID), errHubTaskPending, state)
	}
	for _, id := range []int64{key.ID, second.ID} {
		got, err := keys.GetByID(ctx, id)
		require.NoError(t, err)
		require.Equal(t, []int64{task.GroupID}, got.CandidateGroupIDs())
	}
	row, err := accounts.GetByID(ctx, other.ID)
	require.NoError(t, err)
	require.NotEqual(t, base["base_url"], row.Credentials["base_url"])

	// Administrative pause and metadata changes must remain available.
	account.Name = uuid.NewString()
	require.NoError(t, accounts.Update(ctx, account))
	paused := false
	_, err = accounts.BulkUpdate(ctx, []int64{account.ID}, service.AccountBulkUpdate{Schedulable: &paused,
		Credentials: map[string]any{"base_url": account.Credentials["base_url"]}})
	require.NoError(t, err)
	key.Status = service.StatusDisabled
	require.NoError(t, keys.Update(ctx, key, service.APIKeyUpdateFields{Status: true, GroupID: true, RouteGroupIDs: true}))
	task.Result = "cancelled"
	task.ReviewAudit = "admin:release:1:" + strings.Repeat("a", 64)
	finished, err := f.HubFinish(ctx, task, nil, nil, true)
	require.NoError(t, err)
	require.True(t, finished)
	require.NoError(t, keys.Update(ctx, &move, service.APIKeyUpdateFields{GroupID: true}))
	require.NoError(t, accounts.UpdateCredentials(ctx, account.ID, change.Credentials))
}

func TestSourcesModelHubKeyRevocationKeepsSettlement(t *testing.T) {
	f := newHubLedgerFixture(t)
	task := f.send(t)
	keys := newAPIKeyRepositoryWithSQL(testEntClient(t), integrationDB)
	require.NoError(t, keys.DeleteWithAudit(t.Context(), task.KeyID))
	task.UpstreamID = uuid.NewString()
	cmd, usage := hubTestBill(t, &task)
	settled, err := f.HubFinish(t.Context(), &task, cmd, usage, false)
	require.NoError(t, err)
	require.True(t, settled)
	stored, err := f.HubGet(t.Context(), task.ID)
	require.NoError(t, err)
	require.Equal(t, "settled", stored.State)
	require.Equal(t, 2.5, stored.Actual)
	var balance, frozen float64
	require.NoError(t, integrationDB.QueryRowContext(t.Context(), "SELECT balance,frozen_balance FROM users WHERE id=$1", task.UserID).Scan(&balance, &frozen))
	require.Equal(t, 17.5, balance)
	require.Zero(t, frozen)
	require.Equal(t, cmd.Evidence, readUsageEvidence(t, task.KeyID, cmd.RequestID))
}

// Reproduce the last two reservation steps while the edits wait on their
// respective locks. Neither edit may use the statement's pre-wait snapshot.
func TestSourcesModelHubPendingGuardsWaitForReservation(t *testing.T) {
	ctx, client := t.Context(), testEntClient(t)
	f := newHubLedgerFixture(t)
	t.Cleanup(service.SetHubBindings([]service.HubBinding{{GroupID: f.base.GroupID, AccountIDs: []int64{f.base.AccountID}}}))
	keys := newAPIKeyRepositoryWithSQL(client, integrationDB)
	accounts := newAccountRepositoryWithSQL(client, integrationDB, nil)
	key, err := keys.GetByID(ctx, f.base.KeyID)
	require.NoError(t, err)
	key.GroupID = nil
	tx := testEntTx(t)
	_, err = tx.ExecContext(ctx, "SELECT id FROM api_keys WHERE id=$1 FOR UPDATE", key.ID)
	require.NoError(t, err)
	keyDone := waitAPIKeyRouteWriter(t, tx, func() error {
		return keys.Update(ctx, key, service.APIKeyUpdateFields{GroupID: true})
	})
	_, err = tx.ExecContext(ctx, "SELECT id FROM accounts WHERE id=$1 FOR UPDATE", f.base.AccountID)
	require.NoError(t, err)
	accountDone := waitAPIKeyRouteWriter(t, tx, func() error {
		return accounts.UpdateCredentials(ctx, f.base.AccountID, map[string]any{"api_key": uuid.NewString()})
	})
	var pid int
	require.NoError(t, scanSingleRow(ctx, tx, "SELECT pg_backend_pid()", nil, &pid))
	require.Eventually(t, func() bool {
		var waiting int
		err := integrationDB.QueryRowContext(ctx,
			"SELECT count(*) FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))", pid).Scan(&waiting)
		return err == nil && waiting >= 2
	}, 5*time.Second, 10*time.Millisecond)
	_, err = tx.ExecContext(ctx, `INSERT INTO sources_model_hub_tasks(id,user_id,api_key_id,group_id,account_id,account_ref,capability,
		path,model,stream,fingerprint,rate,hold,max_cost,account_rate,account_default,account_hold,
		account_concurrency,user_concurrency,state,next_at)
		VALUES ($1,$2,$3,$4,$5,'fixture','video','/videos','fixture',false,'fixture',1,0,'1',1,true,0,1,1,'reserved',now())`,
		uuid.NewString(), key.UserID, key.ID, f.base.GroupID, f.base.AccountID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	require.ErrorIs(t, <-keyDone, errHubTaskPending)
	require.ErrorIs(t, <-accountDone, errHubTaskPending)
}
