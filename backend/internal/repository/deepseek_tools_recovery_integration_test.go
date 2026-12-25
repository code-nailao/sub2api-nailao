//go:build integration

package repository

import (
	"database/sql"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

// A separate connection pool has neither the handler's context nor its owner session.
func deepSeekRecoveryWorker(t *testing.T) *usageBillingRepository {
	t.Helper()
	db, err := sql.Open("postgres", integrationDSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return &usageBillingRepository{db: db}
}

func TestDeepSeekRecoveryOwnsFinalDispatch(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		price, rate             float64
		standalone, workerFirst bool
	}{
		{"worker_before_handler", 6, .5, true, true},
		{"positive_after_restart", 6, .5, true, false},
		{"zero_price", 0, 2, true, false},
		{"legacy_zero", 0, 2, true, false},
		{"hosted_paid", 6, .5, false, false},
		{"hosted_zero_rate", 6, 0, false, false},
		{"hosted_model_only", 0, 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, finish, repo, cp := personalToolFixture(t, tc.price, tc.rate, tc.standalone)
			cmd := cp.Command
			if !tc.standalone {
				cmd.InputTokens, cp.Usage.InputTokens = 50, 50
			}
			if tc.name == "hosted_model_only" {
				cp.Usage.BillingSnapshot.DeepSeekTools.SearchCount = 0
				cmd.ToolAccountQuotaCost = 0
			}
			if tc.name == "hosted_paid" {
				// The original billing fingerprint precedes monetary rounding.
				cp.Usage.ActualCost += .000000003
				cmd.BalanceCost = cp.Usage.ActualCost
			}
			original := *cmd
			original.Normalize()
			marker := service.PersonalSpendID(ctx, cmd.UserID)
			require.NoError(t, repo.SaveDeepSeekUsage(ctx, cp))
			if tc.name == "legacy_zero" {
				_, err := integrationDB.Exec("UPDATE deepseek_usage_journal SET command=command-'personal_dispatch_digest' WHERE request_id=$1", cmd.RequestID)
				require.NoError(t, err)
			}
			if !tc.workerFirst {
				finish()
			}
			checkPersonalToolGate(t, cmd.UserID, true)
			worker := deepSeekRecoveryWorker(t)
			var first atomic.Pointer[service.DeepSeekUsageSettlement]
			var wg sync.WaitGroup
			for range 6 {
				wg.Go(func() {
					out, err := worker.SettleDeepSeekUsage(t.Context(), cmd.RequestID, cmd.APIKeyID)
					if err != nil {
						t.Errorf("settle: %v", err)
					} else if out.Result.Applied && !first.CompareAndSwap(nil, out) {
						t.Error("multiple workers applied the same bill")
					}
				})
			}
			wg.Wait()
			require.NotNil(t, first.Load())
			replay, err := repo.SettleDeepSeekUsage(ctx, cmd.RequestID, cmd.APIKeyID)
			require.NoError(t, err)
			require.False(t, replay.Result.Applied)
			require.Equal(t, original.RequestFingerprint, replay.Command.RequestFingerprint)
			public, err := json.Marshal([]*service.DeepSeekUsageSettlement{first.Load(), replay})
			require.NoError(t, err)
			require.NotContains(t, string(public), marker)
			require.NotContains(t, string(public), "personal_dispatch")
			if tc.workerFirst {
				checkPersonalToolGate(t, cmd.UserID, true)
				finish()
			}
			checkPersonalToolGate(t, cmd.UserID, false)
			var balance, quota float64
			var links, logs, claims int
			err = integrationDB.QueryRow(`SELECT u.balance,k.quota_used,
				(SELECT count(*) FROM sources_personal_dispatches WHERE user_id=$1 AND request_id=$3 AND seq=1 AND billing_request_id=$4 AND billing_fingerprint=$5),
				(SELECT count(*) FROM usage_logs WHERE user_id=$1 AND api_key_id=$2 AND request_id=$4),
				(SELECT count(*) FROM usage_billing_dedup WHERE api_key_id=$2 AND request_id=$4 AND request_fingerprint=$5)
				FROM users u JOIN api_keys k ON k.user_id=u.id WHERE u.id=$1 AND k.id=$2`,
				cmd.UserID, cmd.APIKeyID, marker, cmd.RequestID, original.RequestFingerprint).Scan(&balance, &quota, &links, &logs, &claims)
			require.NoError(t, err)
			require.Equal(t, []int{1, 1, 1}, []int{links, logs, claims})
			require.InDelta(t, 1-cmd.BalanceCost, balance, 1e-10)
			require.Equal(t, cmd.BalanceCost, quota)
		})
	}
}

func TestDeepSeekRecoveryKeepsUnconfirmedSpendBusy(t *testing.T) {
	for _, mode := range []string{"pending", "hosted_received", "hosted_unknown", "empty", "legacy_no_owner"} {
		t.Run(mode, func(t *testing.T) {
			ctx, finish, repo, cp := personalToolFixture(t, 6, .5, false)
			cmd := cp.Command
			marker := service.PersonalSpendID(ctx, cmd.UserID)
			cmd.InputTokens, cp.Usage.InputTokens = 50, 50
			switch mode {
			case "pending":
				cp.Ready = false
				_, err := integrationDB.Exec("UPDATE deepseek_usage_journal SET deadline=now()-interval '1 minute' WHERE request_id=$1", cmd.RequestID)
				require.NoError(t, err)
			case "hosted_received", "hosted_unknown":
				// The cumulative bill contains prior confirmed work even if the final turn failed.
				outcome, status := "received", 200
				if mode == "hosted_unknown" {
					outcome, status = "unknown", 504
				}
				_, err := integrationDB.Exec("UPDATE sources_personal_dispatches SET outcome=$2,status_code=$3 WHERE request_id=$1", marker, outcome, status)
				require.NoError(t, err)
			case "empty":
				cp.Usage.BillingSnapshot.DeepSeekTools.SearchCount = 0
				cmd.InputTokens, cp.Usage.InputTokens = 0, 0
				cp.Usage.TotalCost, cp.Usage.ActualCost = 0, 0
				cmd.BalanceCost, cmd.APIKeyQuotaCost, cmd.APIKeyRateLimitCost, cmd.ToolAccountQuotaCost = 0, 0, 0, 0
			}
			require.NoError(t, repo.SaveDeepSeekUsage(ctx, cp))
			if mode == "legacy_no_owner" {
				command, err := json.Marshal(cmd)
				require.NoError(t, err)
				_, err = integrationDB.Exec("UPDATE deepseek_usage_journal SET command=$2 WHERE request_id=$1", cmd.RequestID, command)
				require.NoError(t, err)
			}
			// Even a live caller must never attach an unbound bill to its ambient dispatch.
			out, err := repo.SettleDeepSeekUsage(ctx, cmd.RequestID, cmd.APIKeyID)
			require.NoError(t, err)
			require.True(t, out.Result.Applied)
			finish()
			checkPersonalToolGate(t, cmd.UserID, true)
			var linked bool
			var balance float64
			require.NoError(t, integrationDB.QueryRow(`SELECT d.billing_request_id IS NOT NULL,u.balance
				FROM sources_personal_dispatches d JOIN users u ON u.id=d.user_id WHERE d.request_id=$1`, marker).Scan(&linked, &balance))
			require.False(t, linked)
			require.InDelta(t, 1-cmd.BalanceCost, balance, 1e-10)
		})
	}
}

func TestDeepSeekRecoveryDoesNotClearLaterUnknown(t *testing.T) {
	ctx, finish, repo, cp := personalToolFixture(t, 6, .5, false)
	cmd := cp.Command
	marker := service.PersonalSpendID(ctx, cmd.UserID)
	require.NoError(t, repo.SaveDeepSeekUsage(ctx, cp))
	store := newUserRepositoryWithSQL(testEntClient(t), integrationDB)
	var pid int
	require.NoError(t, integrationDB.QueryRow(`SELECT pid FROM pg_locks l JOIN sources_personal_spends p
		ON l.classid::bigint=((p.owner_lock >> 32) & 4294967295) AND l.objid::bigint=(p.owner_lock & 4294967295)
		WHERE p.request_id=$1 AND l.locktype='advisory' AND l.granted AND l.objsubid=1`, marker).Scan(&pid))
	require.NoError(t, store.DispatchPersonalSpend(ctx, cmd.UserID, marker, 2, pid))
	require.NoError(t, store.ObservePersonalSpend(ctx, cmd.UserID, marker, 2, "unknown", 504))
	finish()
	out, err := deepSeekRecoveryWorker(t).SettleDeepSeekUsage(t.Context(), cmd.RequestID, cmd.APIKeyID)
	require.NoError(t, err)
	require.True(t, out.Result.Applied)
	checkPersonalToolGate(t, cmd.UserID, true)
	var protected bool
	require.NoError(t, integrationDB.QueryRow(`SELECT
		(SELECT billing_request_id=$2 AND billing_fingerprint=$3 FROM sources_personal_dispatches WHERE request_id=$1 AND seq=1)
		AND (SELECT billing_request_id IS NULL AND outcome='unknown' FROM sources_personal_dispatches WHERE request_id=$1 AND seq=2)
		AND (SELECT dispatch_seq=2 AND phase='unknown' FROM sources_personal_spends WHERE request_id=$1)`,
		marker, cmd.RequestID, cmd.RequestFingerprint).Scan(&protected))
	require.True(t, protected)
}

func TestDeepSeekRecoveryRejectsMismatchedDispatch(t *testing.T) {
	for _, tc := range []struct{ name, change string }{
		{"journal_owner", "UPDATE deepseek_usage_journal SET user_id=user_id+1 WHERE user_id=$1"},
		{"usage_key", "UPDATE deepseek_usage_journal SET usage_log=usage_log||jsonb_build_object('APIKeyID',api_key_id+1) WHERE user_id=$1"},
		{"request", "UPDATE deepseek_usage_journal SET command=command||jsonb_build_object('RequestID','other'::text) WHERE user_id=$1"},
		{"fingerprint", "UPDATE deepseek_usage_journal SET command=command||jsonb_build_object('RequestFingerprint','other'::text) WHERE user_id=$1"},
		{"sequence", "UPDATE deepseek_usage_journal SET command=command||jsonb_build_object('personal_dispatch_seq',2) WHERE user_id=$1"},
		{"missing_marker", "UPDATE deepseek_usage_journal SET command=command-'personal_marker' WHERE user_id=$1"},
		{"missing_key", "UPDATE sources_personal_spends SET api_key_id=NULL WHERE user_id=$1"},
		{"wrong_key", "UPDATE sources_personal_spends SET api_key_id=api_key_id+1 WHERE user_id=$1"},
		{"linked_elsewhere", "UPDATE sources_personal_dispatches SET billing_request_id='other',billing_fingerprint='other' WHERE user_id=$1"},
		{"status", "UPDATE sources_personal_dispatches SET status_code=504 WHERE user_id=$1"},
		{"rejected", "UPDATE sources_personal_dispatches SET outcome='rejected' WHERE user_id=$1"},
		{"unconfirmed", "UPDATE sources_personal_dispatches SET outcome='received' WHERE user_id=$1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, finish, repo, cp := personalToolFixture(t, 6, .5, false)
			cmd := cp.Command
			require.NoError(t, repo.SaveDeepSeekUsage(ctx, cp))
			finish()
			result, err := integrationDB.Exec(tc.change, cmd.UserID)
			require.NoError(t, err)
			changed, err := result.RowsAffected()
			require.NoError(t, err)
			require.EqualValues(t, 1, changed)
			_, err = repo.SettleDeepSeekUsage(t.Context(), cmd.RequestID, cmd.APIKeyID)
			require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)
			checkPersonalToolGate(t, cmd.UserID, true)
			var intact bool
			require.NoError(t, integrationDB.QueryRow(`SELECT balance=1 AND
				NOT EXISTS(SELECT 1 FROM usage_billing_dedup WHERE api_key_id=$2) AND
				NOT EXISTS(SELECT 1 FROM usage_logs WHERE api_key_id=$2) AND
				NOT EXISTS(SELECT 1 FROM sources_personal_dispatches WHERE billing_request_id=$3)
				FROM users WHERE id=$1`, cmd.UserID, cmd.APIKeyID, cmd.RequestID).Scan(&intact))
			require.True(t, intact)
		})
	}
}

func TestDeepSeekRecoveryCommitFailure(t *testing.T) {
	ctx, finish, repo, cp := personalToolFixture(t, 6, .5, true)
	cmd := cp.Command
	require.NoError(t, repo.SaveDeepSeekUsage(ctx, cp))
	finish()
	// Fail at COMMIT, after the usage, dispatch and journal writes have all executed.
	_, err := integrationDB.Exec(`CREATE FUNCTION fail_deepseek_commit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'fixture commit failure'; END $$;
		CREATE CONSTRAINT TRIGGER fail_deepseek_commit AFTER UPDATE ON deepseek_usage_journal
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.state='settled' AND NEW.request_id=` + pq.QuoteLiteral(cmd.RequestID) + `)
		EXECUTE FUNCTION fail_deepseek_commit()`)
	require.NoError(t, err)
	removeTrigger := sync.OnceFunc(func() {
		_, err := integrationDB.Exec("DROP TRIGGER fail_deepseek_commit ON deepseek_usage_journal; DROP FUNCTION fail_deepseek_commit()")
		require.NoError(t, err)
	})
	t.Cleanup(removeTrigger)
	_, err = repo.SettleDeepSeekUsage(ctx, cmd.RequestID, cmd.APIKeyID)
	require.ErrorContains(t, err, "fixture commit failure")
	removeTrigger()
	var rolledBack bool
	require.NoError(t, integrationDB.QueryRow(`SELECT state='ready' AND
		(SELECT balance=1 FROM users WHERE id=$2) AND (SELECT quota_used=0 FROM api_keys WHERE id=$3) AND
		NOT EXISTS (SELECT 1 FROM usage_billing_dedup WHERE request_id=$1) AND
		NOT EXISTS (SELECT 1 FROM usage_logs WHERE request_id=$1) AND
		NOT EXISTS (SELECT 1 FROM sources_personal_dispatches WHERE billing_request_id=$1)
		FROM deepseek_usage_journal WHERE request_id=$1`, cmd.RequestID, cmd.UserID, cmd.APIKeyID).Scan(&rolledBack))
	require.True(t, rolledBack)
	checkPersonalToolGate(t, cmd.UserID, true)
	worker := deepSeekRecoveryWorker(t)
	for i := range 2 {
		out, err := worker.SettleDeepSeekUsage(t.Context(), cmd.RequestID, cmd.APIKeyID)
		require.NoError(t, err)
		require.Equal(t, i == 0, out.Result.Applied)
	}
	checkPersonalToolGate(t, cmd.UserID, false)
}

func TestDeepSeekRecoveryAllowsTeamDeposit(t *testing.T) {
	ctx, finish, repo, cp := personalToolFixture(t, 6, 0, false)
	cmd := cp.Command
	cmd.InputTokens, cp.Usage.InputTokens = 50, 50
	var enabled bool
	require.NoError(t, integrationDB.QueryRow("SELECT enabled FROM sources_team_settings WHERE id=1").Scan(&enabled))
	_, err := integrationDB.Exec("UPDATE sources_team_settings SET enabled=true WHERE id=1")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.Exec("UPDATE sources_team_settings SET enabled=$1 WHERE id=1", enabled)
		require.NoError(t, err)
	})
	password := uuid.NewString()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require.NoError(t, err)
	_, err = integrationDB.Exec("UPDATE users SET password_hash=$1 WHERE id=$2", string(hash), cmd.UserID)
	require.NoError(t, err)
	name := "recovery"
	_, _, err = sourcesteams.Run(t.Context(), integrationDB, cmd.UserID, 0, false, true, func(s *sourcesteams.Session) (any, error) {
		return s.Create(sourcesteams.TeamInput{Name: &name})
	})
	require.NoError(t, err)
	var team, wallet int64
	require.NoError(t, integrationDB.QueryRow("SELECT id,wallet_user_id FROM sources_teams WHERE owner_user_id=$1", cmd.UserID).Scan(&team, &wallet))
	t.Cleanup(func() {
		for _, q := range []string{"DELETE FROM sources_team_ledger WHERE team_id=$1", "DELETE FROM sources_team_members WHERE team_id=$1", "DELETE FROM sources_teams WHERE id=$1"} {
			_, err := integrationDB.Exec(q, team)
			require.NoError(t, err)
		}
		_, err := integrationDB.Exec("DELETE FROM users WHERE id=$1", wallet)
		require.NoError(t, err)
	})
	move := sourcesteams.TransferInput{Ref: uuid.NewString(), Amount: decimal.NewFromFloat(.1), Password: password}
	deposit := func() error {
		_, _, err := sourcesteams.Run(t.Context(), integrationDB, cmd.UserID, team, false, true, func(s *sourcesteams.Session) (any, error) {
			return s.Move(move, false, func() error { return nil })
		})
		return err
	}
	require.NoError(t, repo.SaveDeepSeekUsage(ctx, cp))
	finish()
	require.ErrorIs(t, deposit(), sourcesteams.ErrBusy)
	_, err = deepSeekRecoveryWorker(t).SettleDeepSeekUsage(t.Context(), cmd.RequestID, cmd.APIKeyID)
	require.NoError(t, err)
	checkPersonalToolGate(t, cmd.UserID, false)
	require.NoError(t, deposit())
	var credit, balance float64
	require.NoError(t, integrationDB.QueryRow("SELECT w.balance,u.balance FROM users w, users u WHERE w.id=$1 AND u.id=$2", wallet, cmd.UserID).Scan(&credit, &balance))
	require.Equal(t, .1, credit)
	require.Equal(t, .9, balance)
}
