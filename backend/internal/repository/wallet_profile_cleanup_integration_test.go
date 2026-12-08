//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestWalletCleanupRequiresDeletedChannelsAndPreservesHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var original []byte
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT value FROM sources_wallet_management WHERE id=1`).Scan(&original))
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(context.Background(), `UPDATE sources_wallet_management SET value=$1::jsonb WHERE id=1`, string(original))
		require.NoError(t, err)
	})
	newAccount := func(name string) int64 {
		a := walletEditFixture()
		a.ID = 0
		a.Name, a.Status, a.Concurrency = name, "active", 1
		repo := newAccountRepositoryWithSQL(testEntClient(t), integrationDB, nil)
		require.NoError(t, repo.Create(ctx, a))
		t.Cleanup(func() {
			_, err := integrationDB.ExecContext(context.Background(), `DELETE FROM accounts WHERE id=$1`, a.ID)
			require.NoError(t, err)
		})
		return a.ID
	}
	representative, channel := newAccount("cleanup-representative"), newAccount("cleanup-channel")
	registry := &walletRegistryRepository{db: integrationDB}
	manager := &service.WalletManager{Repo: registry}
	const target, other, sourceID, unbound = "sub:cleanup-fixture", "new:cleanup-fixture", "cleanup-fixture", "site:unbound-fixture"
	name := "Historical wallet"
	profile := service.ManagedWallet{ID: target, Provider: "sub", Name: name, Revision: 4, RepresentativeID: representative}
	requests := service.WalletProfileCleanupInput{ID: target, Revision: 4, ExpectedName: &name, MemberRevisions: map[int64]int64{channel: 7}}
	require.NoError(t, registry.ChangeMetadata(ctx, func(state *service.WalletRegistry) error {
		state.Profiles[target] = profile
		state.Profiles[other] = service.ManagedWallet{ID: other, Provider: "new", SourceID: sourceID, Revision: 1, Name: name}
		state.Members[channel] = service.WalletMember{WalletID: target, Revision: 7, Identity: "fixture"}
		// This ID coincides numerically with a Main account. It refers to an
		// unrelated account at the upstream and must not block cleanup.
		state.Sources[sourceID] = service.PortalWalletSource{ID: sourceID, AccountID: channel, Revision: 1, Status: "ok"}
		state.DisplayNames[target] = service.WalletDisplayName{Name: "Historical alias"}
		state.DisplayNames[unbound] = service.WalletDisplayName{Name: "Other alias"}
		state.Deliveries["done"] = service.WalletDelivery{ID: "done", WalletID: target, Status: "sent", WalletRevision: profile.Revision}
		return nil
	}))
	// A stale client cannot select the current row or guess its member set.
	staleName := "Prior name"
	for _, tc := range []struct {
		label  string
		mutate func(*service.WalletProfileCleanupInput)
	}{
		{"name", func(in *service.WalletProfileCleanupInput) { in.ExpectedName = &staleName }},
		{"revision", func(in *service.WalletProfileCleanupInput) { in.Revision-- }},
		{"member revision", func(in *service.WalletProfileCleanupInput) { in.MemberRevisions = map[int64]int64{channel: 6} }},
		{"member omitted", func(in *service.WalletProfileCleanupInput) { in.MemberRevisions = map[int64]int64{} }},
	} {
		t.Run(tc.label, func(t *testing.T) {
			in := requests
			tc.mutate(&in)
			require.ErrorIs(t, manager.CleanupHistoricalProfile(ctx, in), service.ErrWalletRegistryConflict)
		})
	}
	portal := service.WalletProfileCleanupInput{ID: other, Revision: 1, ExpectedName: &name, MemberRevisions: map[int64]int64{}}
	require.ErrorIs(t, manager.CleanupHistoricalProfile(ctx, portal), service.ErrWalletCleanupReferenced)
	setDeleted := func(id int64) {
		t.Helper()
		_, err := integrationDB.ExecContext(ctx, `UPDATE accounts SET deleted_at=NOW() WHERE id=$1`, id)
		require.NoError(t, err)
	}
	setDeleted(channel)
	// The representative is intentionally omitted from Members. It still
	// blocks cleanup while active, regardless of the reviewed binding list.
	require.ErrorIs(t, manager.CleanupHistoricalProfile(ctx, requests), service.ErrWalletCleanupReferenced)
	setDeleted(representative)
	// An undeleted channel that this feature cannot currently query still
	// blocks cleanup, even when another account has been soft-deleted.
	_, err := integrationDB.ExecContext(ctx, `UPDATE accounts SET deleted_at=NULL, type='oauth' WHERE id=$1`, channel)
	require.NoError(t, err)
	require.ErrorIs(t, manager.CleanupHistoricalProfile(ctx, requests), service.ErrWalletCleanupReferenced)
	setDeleted(channel)
	_, err = integrationDB.ExecContext(ctx, `INSERT INTO sources_account_wallet_snapshots(account_id, identity, value, next_check_at, lease_token, lease_until)
		VALUES ($1, 'fixture', '{"status":"ready","remaining":"1","auto_refresh":true}', NOW(), 'fixture-lease', NOW()+INTERVAL '1 minute')`, channel)
	require.NoError(t, err)
	require.ErrorIs(t, manager.CleanupHistoricalProfile(ctx, requests), service.ErrWalletCleanupActivity)
	_, err = integrationDB.ExecContext(ctx, `UPDATE sources_account_wallet_snapshots SET lease_until=NOW()-INTERVAL '1 minute' WHERE account_id=$1`, channel)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `INSERT INTO sources_account_wallet_samples(account_id, checked_at, identity, remaining, unit)
		VALUES ($1, NOW(), 'fixture', '1', 'USD')`, channel)
	require.NoError(t, err)
	for _, status := range []string{"pending", "retry", "sending", "uncertain", "unknown"} {
		require.NoError(t, registry.ChangeMetadata(ctx, func(state *service.WalletRegistry) error {
			state.Deliveries["activity"] = service.WalletDelivery{ID: "activity", WalletID: target, Status: status}
			return nil
		}))
		require.ErrorIs(t, manager.CleanupHistoricalProfile(ctx, requests), service.ErrWalletCleanupActivity, status)
	}
	require.NoError(t, registry.ChangeMetadata(ctx, func(state *service.WalletRegistry) error {
		state.Deliveries["activity"] = service.WalletDelivery{ID: "activity", WalletID: target, Status: "cancelled"}
		return nil
	}))

	// No account table lock is necessary. A competing restore holds the
	// exact channel row; cleanup must stop even though its read view still
	// sees the account marked deleted and cannot see the uncommitted restore.
	restore, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = restore.Rollback() }()
	_, err = restore.ExecContext(ctx, `UPDATE accounts SET deleted_at=NULL WHERE id=$1`, channel)
	require.NoError(t, err)
	require.ErrorIs(t, manager.CleanupHistoricalProfile(ctx, requests), service.ErrWalletCleanupBusy)
	require.NoError(t, restore.Commit())
	require.ErrorIs(t, manager.CleanupHistoricalProfile(ctx, requests), service.ErrWalletCleanupReferenced)
	setDeleted(channel)

	// Removing a profile without a physical account row would leave a gap
	// where an insert could race the check. Keep such a profile untouched.
	const missing = "sub:missing-fixture"
	missingID := channel + 1_000_000
	require.NoError(t, registry.ChangeMetadata(ctx, func(state *service.WalletRegistry) error {
		state.Profiles[missing] = service.ManagedWallet{ID: missing, Provider: "sub", Name: name, Revision: 1, RepresentativeID: missingID}
		return nil
	}))
	withoutAccount := service.WalletProfileCleanupInput{ID: missing, Revision: 1, ExpectedName: &name, MemberRevisions: map[int64]int64{}}
	require.ErrorIs(t, manager.CleanupHistoricalProfile(ctx, withoutAccount), service.ErrWalletCleanupReferenced)
	// A different Main profile may still name the deleted representative.
	const shared = "sub:shared-fixture"
	require.NoError(t, registry.ChangeMetadata(ctx, func(state *service.WalletRegistry) error {
		state.Profiles[shared] = service.ManagedWallet{ID: shared, Provider: "sub", Name: name, Revision: 1, RepresentativeID: channel}
		return nil
	}))
	require.ErrorIs(t, manager.CleanupHistoricalProfile(ctx, requests), service.ErrWalletCleanupReferenced)
	require.NoError(t, registry.ChangeMetadata(ctx, func(state *service.WalletRegistry) error {
		delete(state.Profiles, shared)
		return nil
	}))
	t.Run("ambiguous member keys", func(t *testing.T) {
		var original string
		var originalUpdatedAt time.Time
		require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT value::text,updated_at FROM sources_wallet_management WHERE id=1`).Scan(&original, &originalUpdatedAt))
		t.Cleanup(func() {
			_, err := integrationDB.ExecContext(ctx, `UPDATE sources_wallet_management SET value=$1::jsonb,updated_at=$2 WHERE id=1`, original, originalUpdatedAt)
			require.NoError(t, err)
		})
		writer, err := integrationDB.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = writer.Rollback() }()
		var writerPID int
		require.NoError(t, writer.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&writerPID))
		canonical := strconv.FormatInt(channel, 10)
		aliased := "0" + canonical
		// The longer key is returned after the canonical one by JSONB. The
		// typed decoder would see the target wallet, while the literal key
		// to be removed actually belongs to a different profile.
		var corruptRow string
		require.NoError(t, writer.QueryRowContext(ctx, `UPDATE sources_wallet_management m
			SET value=jsonb_set(
				jsonb_set(value, ARRAY['members',$1::text],
					jsonb_build_object('wallet_id',$2::text,'identity','fixture','revision',8), false),
				ARRAY['members',$3::text], value->'members'->($1::text)), updated_at=NOW()
			WHERE id=1 RETURNING to_jsonb(m)::text`, canonical, other, aliased).Scan(&corruptRow))

		// First let cleanup read the old, valid state. Once it is waiting on
		// the registry lock, commit the ambiguous keys so the locked reread
		// is what detects them.
		cleanupCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		finished := make(chan error, 1)
		go func() { finished <- manager.CleanupHistoricalProfile(cleanupCtx, requests) }()
		require.Eventually(t, func() bool {
			var blocked bool
			err := integrationDB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity
				WHERE $1::int = ANY(pg_blocking_pids(pid)))`, writerPID).Scan(&blocked)
			return err == nil && blocked
		}, time.Second, 10*time.Millisecond)
		require.NoError(t, writer.Commit())
		require.ErrorIs(t, <-finished, service.ErrWalletCleanupReferenced)
		// Now the ambiguity is also present in the initial read.
		require.ErrorIs(t, manager.CleanupHistoricalProfile(ctx, requests), service.ErrWalletCleanupReferenced)
		var after string
		require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT to_jsonb(m)::text FROM sources_wallet_management m WHERE id=1`).Scan(&after))
		require.Equal(t, corruptRow, after)
	})
	for _, field := range []string{"profiles", "members", "deliveries", "display_names", "sources"} {
		t.Run("noncanonical field "+field, func(t *testing.T) {
			alias := strings.ToUpper(field[:1]) + field[1:]
			t.Cleanup(func() {
				_, err := integrationDB.ExecContext(ctx, `UPDATE sources_wallet_management SET value=value - $1::text WHERE id=1`, alias)
				require.NoError(t, err)
			})
			var before, after string
			require.NoError(t, integrationDB.QueryRowContext(ctx, `UPDATE sources_wallet_management m
				SET value=value || jsonb_build_object($2::text, value->($1::text))
				WHERE id=1 RETURNING to_jsonb(m)::text`, field, alias).Scan(&before))
			require.ErrorIs(t, manager.CleanupHistoricalProfile(ctx, requests), service.ErrWalletCleanupReferenced)
			require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT to_jsonb(m)::text FROM sources_wallet_management m WHERE id=1`).Scan(&after))
			require.Equal(t, before, after)
		})
	}
	// Unrelated forward-compatible fields must also survive the update.
	_, err = integrationDB.ExecContext(ctx, `UPDATE sources_wallet_management SET value=value || '{"fixture_future_field":{"raw":true}}'::jsonb WHERE id=1`)
	require.NoError(t, err)
	readRow := func(table string, id int64) string {
		t.Helper()
		var row string
		q := fmt.Sprintf(`SELECT to_jsonb(t)::text FROM %s t WHERE %s=$1`, table, "account_id")
		if table == "accounts" {
			q = `SELECT to_jsonb(t)::text FROM accounts t WHERE id=$1`
		}
		require.NoError(t, integrationDB.QueryRowContext(ctx, q, id).Scan(&row))
		return row
	}
	before, err := registry.Read(ctx)
	require.NoError(t, err)
	require.Equal(t, profile, before.Profiles[target])
	snapshot := readRow("sources_account_wallet_snapshots", channel)
	sample := readRow("sources_account_wallet_samples", channel)
	repAccount, memberAccount := readRow("accounts", representative), readRow("accounts", channel)
	require.NoError(t, manager.CleanupHistoricalProfile(ctx, requests))
	after, err := registry.Read(ctx)
	require.NoError(t, err)
	delete(before.Profiles, target)
	delete(before.Members, channel)
	delete(before.DisplayNames, target)
	require.Equal(t, before, after)
	require.Equal(t, snapshot, readRow("sources_account_wallet_snapshots", channel))
	require.Equal(t, sample, readRow("sources_account_wallet_samples", channel))
	require.Equal(t, repAccount, readRow("accounts", representative))
	require.Equal(t, memberAccount, readRow("accounts", channel))
	var future json.RawMessage
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT value->'fixture_future_field' FROM sources_wallet_management WHERE id=1`).Scan(&future))
	require.JSONEq(t, `{"raw":true}`, string(future))
	require.ErrorIs(t, manager.CleanupHistoricalProfile(ctx, requests), service.ErrWalletProfileNotFound)

	t.Run("explicit empty members", func(t *testing.T) {
		const id = "sub:empty-fixture"
		const revision = 2
		// An earlier unlink can leave a revision but no binding to this profile.
		// The representative still has to be soft-deleted, and the revision
		// entry for that account must survive cleanup unchanged.
		unlink := service.WalletMember{Revision: 8}
		require.NoError(t, registry.ChangeMetadata(ctx, func(state *service.WalletRegistry) error {
			state.Profiles[id] = service.ManagedWallet{ID: id, Provider: "sub", Name: name, Revision: revision, RepresentativeID: representative}
			state.DisplayNames[id] = service.WalletDisplayName{Name: "Unlinked alias"}
			state.Members[representative] = unlink
			return nil
		}))
		in := service.WalletProfileCleanupInput{ID: id, Revision: revision, ExpectedName: &name, MemberRevisions: map[int64]int64{}}
		require.NoError(t, manager.CleanupHistoricalProfile(ctx, in))
		state, err := registry.Read(ctx)
		require.NoError(t, err)
		require.NotContains(t, state.Profiles, id)
		require.NotContains(t, state.DisplayNames, id)
		require.Equal(t, unlink, state.Members[representative])
		require.Equal(t, repAccount, readRow("accounts", representative))
	})
}
