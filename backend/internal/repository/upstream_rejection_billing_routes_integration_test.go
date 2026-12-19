//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func rejectionRouteGroup(t *testing.T) int64 {
	t.Helper()
	g := mustCreateGroup(t, testEntClient(t), &service.Group{
		Name: "billing-route-" + uuid.NewString(), Platform: service.PlatformOpenAI, RateMultiplier: 1,
	})
	t.Cleanup(func() {
		_, err := integrationDB.Exec("DELETE FROM groups WHERE id=$1", g.ID)
		require.NoError(t, err)
	})
	return g.ID
}

// The existing fixture's group is the selected, fixed-fee fallback. Change
// the actual primary through the repository so the two bindings differ.
func smartRejectionFixture(t *testing.T) rejectionBillingFixture {
	t.Helper()
	primary := rejectionRouteGroup(t)
	f := newRejectionBillingFixture(t, 10)
	client := testEntClient(t)
	require.NoError(t, client.Group.UpdateOneID(f.group.ID).
		SetUpstreamRejectionBillingEnabled(true).SetUpstreamRejectionPrice(f.command().Price).Exec(t.Context()))
	f.key.GroupID = &primary
	f.key.RouteGroupIDs = []int64{primary, f.group.ID}
	require.NoError(t, NewAPIKeyRepository(client, integrationDB).Update(t.Context(), f.key, service.APIKeyUpdateFields{GroupID: true, RouteGroupIDs: true}))
	return f
}

func TestUpstreamRejectionSmartRouteSettlement(t *testing.T) {
	for _, outcome := range []string{service.UpstreamRejectionRejected, service.UpstreamRejectionNormal} {
		t.Run(outcome, func(t *testing.T) {
			ctx := t.Context()
			f := smartRejectionFixture(t)
			client := testEntClient(t)
			// A restricted owner may use the explicitly granted, exclusive
			// candidate even while the original group is disabled.
			require.NoError(t, client.User.UpdateOneID(f.user.ID).SetRestrictPublicGroups(true).Exec(ctx))
			require.NoError(t, client.Group.UpdateOneID(*f.key.GroupID).SetStatus(service.StatusDisabled).Exec(ctx))
			require.NoError(t, client.Group.UpdateOneID(f.group.ID).SetIsExclusive(true).Exec(ctx))
			require.NoError(t, client.UserAllowedGroup.Create().SetUserID(f.user.ID).SetGroupID(f.group.ID).Exec(ctx))
			cmd := f.command()
			reserveAndSendRejection(t, f, cmd)
			assertRejectionMoney(t, f, "9.9", "0.1", "0")
			// A completed request keeps its own immutable group, policy and
			// price even if an administrator unbinds the key before settlement.
			f.key.GroupID = nil
			require.NoError(t, NewAPIKeyRepository(client, integrationDB).Update(ctx, f.key, service.APIKeyUpdateFields{GroupID: true}))
			require.NoError(t, client.Group.UpdateOneID(f.group.ID).SetStatus(service.StatusDisabled).SetUpstreamRejectionPrice(2*cmd.Price).Exec(ctx))
			replay, err := f.ledger.ReserveUpstreamRejection(ctx, cmd)
			require.NoError(t, err)
			require.False(t, replay.Applied)
			require.Equal(t, *cmd, replay.Reservation.UpstreamRejectionReserveCommand)
			_, err = f.ledger.ReserveUpstreamRejection(ctx, f.command())
			require.ErrorIs(t, err, service.ErrUpstreamRejectionConflict)
			if outcome == service.UpstreamRejectionRejected {
				final := rejectedBillingCommand(cmd)
				for i := range 2 {
					result, err := f.ledger.FinalizeUpstreamRejection(ctx, final)
					require.NoError(t, err)
					require.Equal(t, i == 0, result.Applied)
				}
				assertRejectionMoney(t, f, "9.9", "0", "0.1")
			} else {
				bill := &service.UsageBillingCommand{
					RequestID: uuid.NewString(), UserID: cmd.UserID, APIKeyID: cmd.APIKeyID, AccountID: cmd.AccountID,
					AccountType: service.AccountTypeAPIKey, Model: cmd.Model, RequestPayloadHash: cmd.RequestPayloadHash,
					UpstreamRejectionReservationID: cmd.RequestID, BalanceCost: 0.025, APIKeyQuotaCost: 0.025, APIKeyRateLimitCost: 0.025,
				}
				for i := range 2 {
					result, err := f.repo.Apply(ctx, bill)
					require.NoError(t, err)
					require.Equal(t, i == 0, result.Applied)
				}
				assertRejectionMoney(t, f, "9.975", "0", "0.025")
			}
			stored, err := f.ledger.GetUpstreamRejection(ctx, cmd.RequestID, cmd.APIKeyID)
			require.NoError(t, err)
			require.Equal(t, *cmd, stored.UpstreamRejectionReserveCommand)
			require.Equal(t, outcome, stored.State)
			assertRejectionReceiptCount(t, cmd, outcome, 1)
		})
	}
}

func TestUpstreamRejectionSmartRouteSharedBudget(t *testing.T) {
	f := smartRejectionFixture(t)
	ctx := t.Context()
	require.NoError(t, testEntClient(t).APIKey.UpdateOneID(f.key.ID).SetQuota(f.command().Price).Exec(ctx))
	require.NoError(t, testEntClient(t).Group.UpdateOneID(*f.key.GroupID).SetPlatform(service.PlatformGrok).
		SetUpstreamRejectionBillingEnabled(true).SetUpstreamRejectionPrice(f.command().Price).Exec(ctx))
	cmd := f.command()
	reserveAndSendRejection(t, f, cmd)
	_, err := f.ledger.FinalizeUpstreamRejection(ctx, &service.UpstreamRejectionFinalizeCommand{
		RequestID: cmd.RequestID, APIKeyID: cmd.APIKeyID, Outcome: service.UpstreamRejectionUnknown,
	})
	require.NoError(t, err)
	for _, id := range []int64{*f.key.GroupID, f.group.ID} {
		another := f.command()
		another.GroupID = id
		_, err = f.ledger.ReserveUpstreamRejection(ctx, another)
		require.ErrorIs(t, err, service.ErrAPIKeyQuotaExhausted)
	}
	assertRejectionMoney(t, f, "9.9", "0.1", "0")
}

func TestUpstreamRejectionSmartRouteConcurrentRebind(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	replacement := rejectionRouteGroup(t)
	f := smartRejectionFixture(t)
	tx := testEntTx(t)
	f.key.GroupID = &replacement
	repo := NewAPIKeyRepository(testEntClient(t), integrationDB)
	require.NoError(t, repo.Update(dbent.NewTxContext(ctx, tx), f.key, service.APIKeyUpdateFields{GroupID: true}))
	cmd := f.command()
	done := waitAPIKeyRouteWriter(t, tx, func() error {
		_, err := f.ledger.ReserveUpstreamRejection(ctx, cmd)
		return err
	})
	require.NoError(t, tx.Commit())
	require.ErrorIs(t, <-done, service.ErrUpstreamRejectionConflict)
	assertNoSmartRouteHold(t, f, cmd)
}

func assertNoSmartRouteHold(t *testing.T, f rejectionBillingFixture, cmd *service.UpstreamRejectionReserveCommand) {
	t.Helper()
	_, err := f.ledger.GetUpstreamRejection(t.Context(), cmd.RequestID, cmd.APIKeyID)
	require.ErrorIs(t, err, service.ErrUpstreamRejectionNotFound)
	assertRejectionMoney(t, f, "10", "0", "0")
	assertRejectionReceiptCount(t, cmd, service.UpstreamRejectionReserved, 0)
}

func TestUpstreamRejectionSmartRouteDenied(t *testing.T) {
	for _, reason := range []string{
		"disabled", "deleted", "policy off", "repriced", "subscription", "primary deleted", "primary mismatch",
		"primary missing", "candidate removed", "exclusive grant revoked", "public restricted", "other key",
		"other group", "other owner", "expired", "inactive key",
	} {
		t.Run(reason, func(t *testing.T) {
			ctx := t.Context()
			f := smartRejectionFixture(t)
			cmd := f.command()
			want := service.ErrUpstreamRejectionConflict
			exec := func(query string, args ...any) {
				t.Helper()
				result, err := integrationDB.ExecContext(ctx, query, args...)
				require.NoError(t, err)
				changed, err := result.RowsAffected()
				require.NoError(t, err)
				require.EqualValues(t, 1, changed)
			}
			switch reason {
			case "disabled":
				exec("UPDATE groups SET status='inactive' WHERE id=$1", cmd.GroupID)
			case "deleted":
				exec("UPDATE groups SET deleted_at=NOW() WHERE id=$1", cmd.GroupID)
			case "policy off":
				exec("UPDATE groups SET upstream_rejection_billing_enabled=false WHERE id=$1", cmd.GroupID)
			case "repriced":
				exec("UPDATE groups SET upstream_rejection_price=upstream_rejection_price*2 WHERE id=$1", cmd.GroupID)
			case "subscription":
				exec("UPDATE groups SET upstream_rejection_billing_enabled=false,subscription_type='subscription' WHERE id=$1", cmd.GroupID)
			case "primary deleted":
				exec("UPDATE groups SET deleted_at=NOW() WHERE id=$1", *f.key.GroupID)
			case "primary mismatch":
				// Simulate a legacy writer leaving the old route rows intact.
				exec("UPDATE api_keys SET group_id=$2 WHERE id=$1", cmd.APIKeyID, rejectionRouteGroup(t))
			case "primary missing":
				exec("DELETE FROM sources_api_key_routes WHERE api_key_id=$1 AND position=1", cmd.APIKeyID)
			case "candidate removed":
				exec("DELETE FROM sources_api_key_routes WHERE api_key_id=$1 AND position=2", cmd.APIKeyID)
			case "exclusive grant revoked":
				exec("UPDATE groups SET is_exclusive=true WHERE id=$1", cmd.GroupID)
				exec("INSERT INTO user_allowed_groups(user_id, group_id) VALUES ($1,$2)", cmd.UserID, cmd.GroupID)
				exec("DELETE FROM user_allowed_groups WHERE user_id=$1 AND group_id=$2", cmd.UserID, cmd.GroupID)
			case "public restricted":
				exec("UPDATE users SET restrict_public_groups=true WHERE id=$1", cmd.UserID)
				exec("INSERT INTO user_allowed_groups(user_id, group_id) VALUES ($1,$2)", cmd.UserID, *f.key.GroupID)
			case "other key":
				other := mustCreateApiKey(t, testEntClient(t), &service.APIKey{UserID: f.user.ID, GroupID: f.key.GroupID, Key: uuid.NewString()})
				cmd.APIKeyID = other.ID
			case "other group":
				other := newRejectionBillingFixture(t, 10)
				exec("UPDATE groups SET upstream_rejection_billing_enabled=true,upstream_rejection_price=$2 WHERE id=$1", other.group.ID, cmd.Price)
				cmd.GroupID = other.group.ID
			case "other owner":
				cmd.UserID = newRejectionBillingFixture(t, 10).user.ID
				want = service.ErrAPIKeyNotFound
			case "expired":
				exec("UPDATE api_keys SET expires_at=NOW()-INTERVAL '1 second' WHERE id=$1", cmd.APIKeyID)
				want = service.ErrUpstreamRejectionState
			case "inactive key":
				exec("UPDATE api_keys SET status='inactive' WHERE id=$1", cmd.APIKeyID)
				want = service.ErrUpstreamRejectionState
			}
			_, err := f.ledger.ReserveUpstreamRejection(ctx, cmd)
			require.ErrorIs(t, err, want)
			assertNoSmartRouteHold(t, f, cmd)
		})
	}
}

func TestUpstreamRejectionSmartRoutePendingPolicyChanges(t *testing.T) {
	for _, change := range []string{"disable", "revoke", "remove route"} {
		t.Run(change, func(t *testing.T) {
			f := smartRejectionFixture(t)
			cmd := f.command()
			ctx := t.Context()
			client := testEntClient(t)
			require.NoError(t, client.Group.UpdateOneID(cmd.GroupID).SetIsExclusive(true).Exec(ctx))
			require.NoError(t, client.UserAllowedGroup.Create().SetUserID(cmd.UserID).SetGroupID(cmd.GroupID).Exec(ctx))
			tx := testEntTx(t)
			var err error
			switch change {
			case "disable":
				_, err = tx.ExecContext(ctx, "UPDATE groups SET status='inactive' WHERE id=$1", cmd.GroupID)
			case "revoke":
				_, err = tx.ExecContext(ctx, "DELETE FROM user_allowed_groups WHERE user_id=$1 AND group_id=$2", cmd.UserID, cmd.GroupID)
			case "remove route":
				_, err = tx.ExecContext(ctx, "DELETE FROM sources_api_key_routes WHERE api_key_id=$1 AND group_id=$2", cmd.APIKeyID, cmd.GroupID)
			}
			require.NoError(t, err)
			// Fail closed without waiting on a group or grant while holding
			// financial locks. Reading the old committed version is unsafe.
			admission, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			_, err = f.ledger.ReserveUpstreamRejection(admission, cmd)
			require.ErrorIs(t, err, service.ErrUpstreamRejectionConflict)
			assertNoSmartRouteHold(t, f, cmd)
			require.NoError(t, tx.Rollback())
			reserveAndSendRejection(t, f, f.command())
		})
	}
}

func TestUpstreamRejectionSmartRouteExpiresDuringLockWait(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	f := smartRejectionFixture(t)
	cmd := f.command()
	tx := testEntTx(t)
	_, err := tx.ExecContext(ctx, "SELECT id FROM api_keys WHERE id=$1 FOR UPDATE", cmd.APIKeyID)
	require.NoError(t, err)
	done := waitAPIKeyRouteWriter(t, tx, func() error {
		_, err := f.ledger.ReserveUpstreamRejection(ctx, cmd)
		return err
	})
	// The reservation transaction's NOW() precedes this expiry. The actual
	// admission statement runs only once the key lock has been released.
	_, err = tx.ExecContext(ctx, "UPDATE api_keys SET expires_at=clock_timestamp() WHERE id=$1", cmd.APIKeyID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	require.ErrorIs(t, <-done, service.ErrUpstreamRejectionConflict)
	assertNoSmartRouteHold(t, f, cmd)
}
