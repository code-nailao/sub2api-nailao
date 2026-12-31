//go:build integration

package repository

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func cleanupDeepSeekReviews(t *testing.T, userID int64) {
	t.Helper()
	t.Cleanup(func() {
		_, err := integrationDB.Exec(`DELETE FROM sources_deepseek_usage_review r USING deepseek_usage_journal j
			WHERE j.user_id=$1 AND r.event_id=`+deepSeekReviewEvent, userID)
		require.NoError(t, err)
	})
}

func TestDeepSeekReviewFullPageAndRestart(t *testing.T) {
	ctx := t.Context()
	repo, partial, _ := deepSeekJournalFixture(t)
	_, ready, _ := deepSeekJournalFixture(t)
	cmd := partial.Command
	cleanupDeepSeekReviews(t, cmd.UserID)
	require.NoError(t, repo.SaveDeepSeekUsage(ctx, partial))
	_, err := integrationDB.ExecContext(ctx, `UPDATE deepseek_usage_journal SET deadline=NOW()-INTERVAL '1 minute'
		WHERE request_id=$1 AND api_key_id=$2`, cmd.RequestID, cmd.APIKeyID)
	require.NoError(t, err)
	ready.Ready = true
	require.NoError(t, repo.SaveDeepSeekUsage(ctx, ready))
	empty := "deepseek-tools:" + uuid.NewString()
	require.NoError(t, repo.BeginDeepSeekUsage(ctx, empty, cmd.APIKeyID, cmd.UserID, cmd.AccountID, time.Now().Add(-time.Hour)))
	_, err = integrationDB.ExecContext(ctx, `INSERT INTO deepseek_usage_journal
		(request_id,api_key_id,user_id,account_id,deadline,state,revision,usage_log,updated_at)
		SELECT $1::text || i,$2,$3,$4,NOW()-INTERVAL '2 hours','ready',1,'{}',NOW()-INTERVAL '2 hours'
		FROM generate_series(1,32) i`, "deepseek-tools:"+uuid.NewString(), cmd.APIKeyID, cmd.UserID, cmd.AccountID)
	require.NoError(t, err)
	lane := newSourcesBillingLane(t)
	q := service.DeepSeekUsageRecoveryQuery{Limit: 32}
	first, err := lane.ListDeepSeekUsageRecoveryPage(ctx, q)
	require.NoError(t, err)
	require.Len(t, first, q.Limit)
	for _, item := range first {
		_, cause := lane.SettleDeepSeekUsage(ctx, item.RequestID, item.APIKeyID)
		require.ErrorIs(t, cause, service.ErrUsageBillingRequestConflict)
		status, err := lane.RecordDeepSeekUsageFailure(ctx, item, cause)
		require.NoError(t, err)
		require.Equal(t, service.DeepSeekUsageReview, status)
	}
	// A fresh pool has no cursor. Neither class should lose slots to held rows.
	restarted := deepSeekRecoveryWorker(t)
	rows, err := restarted.ListDeepSeekUsageRecoveryPage(ctx, q)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, cmd.RequestID, rows[0].RequestID)
	require.Equal(t, ready.Command.RequestID, rows[1].RequestID)
	for _, item := range rows {
		out, err := restarted.SettleDeepSeekUsage(ctx, item.RequestID, item.APIKeyID)
		require.NoError(t, err)
		require.True(t, out.Result.Applied)
	}
	q.Placeholders = true
	rows, err = restarted.ListDeepSeekUsageRecoveryPage(ctx, q)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, empty, rows[0].RequestID)
	out, err := restarted.SettleDeepSeekUsage(ctx, empty, cmd.APIKeyID)
	require.NoError(t, err)
	require.Nil(t, out.Command)
	var retained int
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM deepseek_usage_journal j
		JOIN sources_deepseek_usage_review r ON r.event_id=`+deepSeekReviewEvent+`
		WHERE j.user_id=$1 AND j.state='ready' AND j.command IS NULL AND j.usage_log IS NOT NULL
		  AND r.reason='incomplete_checkpoint' AND r.attempts=1 AND r.retry_at IS NULL AND NOT r.recheck_requested`,
		cmd.UserID).Scan(&retained))
	require.Equal(t, q.Limit, retained)
}

func TestDeepSeekReviewLockTimeoutBackoffAndRecovery(t *testing.T) {
	ctx := t.Context()
	repo, cp, _ := deepSeekJournalFixture(t)
	cmd := cp.Command
	cleanupDeepSeekReviews(t, cmd.UserID)
	cp.Ready = true
	require.NoError(t, repo.SaveDeepSeekUsage(ctx, cp))
	q := service.DeepSeekUsageRecoveryQuery{Limit: 1}
	items, err := repo.ListDeepSeekUsageRecoveryPage(ctx, q)
	require.NoError(t, err)
	require.Len(t, items, 1)
	item := items[0]
	writer, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = writer.Rollback() }()
	_, err = writer.ExecContext(ctx, "SELECT 1 FROM deepseek_usage_journal WHERE request_id=$1 FOR UPDATE", cmd.RequestID)
	require.NoError(t, err)
	wait, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	_, cause := repo.SettleDeepSeekUsage(wait, item.RequestID, item.APIKeyID)
	require.Error(t, cause)
	require.ErrorIs(t, wait.Err(), context.DeadlineExceeded)
	write, stop := context.WithTimeout(ctx, time.Second)
	defer stop()
	action, err := repo.RecordDeepSeekUsageFailure(write, item, errors.Join(cause, wait.Err()))
	require.NoError(t, err, "tracking must not wait for the journal row lock")
	require.Equal(t, service.DeepSeekUsageRetry, action)
	require.NoError(t, writer.Rollback())
	restarted := deepSeekRecoveryWorker(t)
	for i, delay := range []int{1, 2, 4, 8, 15, 15} {
		rows, err := restarted.ListDeepSeekUsageRecoveryPage(ctx, q)
		require.NoError(t, err)
		require.Empty(t, rows)
		action, err := restarted.RecordDeepSeekUsageFailure(ctx, item, context.DeadlineExceeded)
		require.NoError(t, err)
		require.Empty(t, action, "a stale failure cannot extend a pending cooldown")
		var attempts, minutes int
		var reason string
		require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT attempts,
			EXTRACT(EPOCH FROM (retry_at-failed_at))::int / 60, reason
			FROM sources_deepseek_usage_review r JOIN deepseek_usage_journal j ON r.event_id=`+deepSeekReviewEvent+`
			WHERE j.request_id=$1`, item.RequestID).Scan(&attempts, &minutes, &reason))
		require.Equal(t, i+1, attempts)
		require.Equal(t, delay, minutes)
		if i == 0 {
			require.Equal(t, "timeout", reason)
		} else {
			require.Equal(t, "storage", reason)
		}
		_, err = integrationDB.ExecContext(ctx, `UPDATE sources_deepseek_usage_review r SET retry_at=NOW()-INTERVAL '1 second'
			FROM deepseek_usage_journal j WHERE j.request_id=$1 AND r.event_id=`+deepSeekReviewEvent, item.RequestID)
		require.NoError(t, err)
		rows, err = restarted.ListDeepSeekUsageRecoveryPage(ctx, q)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		if i < 5 {
			action, err = restarted.RecordDeepSeekUsageFailure(ctx, rows[0], errors.New("synthetic database failure"))
			require.NoError(t, err)
			require.Equal(t, service.DeepSeekUsageRetry, action)
		}
	}
	out, err := restarted.SettleDeepSeekUsage(ctx, item.RequestID, item.APIKeyID)
	require.NoError(t, err)
	require.True(t, out.Result.Applied)
	action, err = repo.RecordDeepSeekUsageFailure(ctx, item, context.DeadlineExceeded)
	require.NoError(t, err)
	require.Empty(t, action, "ambiguous success must not put a settled entry back in review")
}

// The application exposes no review endpoint. Reproduce the least-privilege
// database grants in the disposable integration instance only.
func deepSeekReviewOperator(t *testing.T) func([]byte, int, int) {
	t.Helper()
	ctx := t.Context()
	name := "review_" + uuid.NewString()
	role := pq.QuoteIdentifier(name)
	_, err := integrationDB.ExecContext(ctx, "CREATE ROLE "+role+" NOLOGIN")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.Exec("REVOKE ALL ON sources_deepseek_usage_review FROM " + role + "; DROP ROLE " + role)
		require.NoError(t, err)
	})
	access := func(read, request bool) {
		t.Helper()
		var canRead, canRequest, canEdit bool
		require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT
			has_table_privilege($1,'sources_deepseek_usage_review','SELECT'),
			has_column_privilege($1,'sources_deepseek_usage_review','recheck_requested','UPDATE'),
			has_column_privilege($1,'sources_deepseek_usage_review','retry_at','UPDATE') OR
			has_column_privilege($1,'sources_deepseek_usage_review','revision','UPDATE') OR
			has_table_privilege($1,'sources_deepseek_usage_review','INSERT,DELETE') OR
			has_table_privilege($1,'deepseek_usage_journal','SELECT,UPDATE') OR
			has_table_privilege($1,'sources_personal_dispatches','UPDATE') OR
			has_table_privilege($1,'users','UPDATE')`, name).Scan(&canRead, &canRequest, &canEdit))
		require.Equal(t, read, canRead)
		require.Equal(t, request, canRequest)
		require.False(t, canEdit)
	}
	access(false, false)
	_, err = integrationDB.ExecContext(ctx, "GRANT SELECT ON sources_deepseek_usage_review TO "+role)
	require.NoError(t, err)
	access(true, false)
	_, err = integrationDB.ExecContext(ctx, "GRANT UPDATE (recheck_requested) ON sources_deepseek_usage_review TO "+role)
	require.NoError(t, err)
	access(true, true)
	return func(event []byte, revision, attempt int) {
		t.Helper()
		tx, err := integrationDB.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		_, err = tx.ExecContext(ctx, "SET LOCAL ROLE "+role)
		require.NoError(t, err)
		for _, count := range []int64{1, 0} {
			result, err := tx.ExecContext(ctx, `UPDATE sources_deepseek_usage_review SET recheck_requested=TRUE
				WHERE event_id=$1 AND revision=$2 AND attempts=$3 AND retry_at IS NULL AND NOT recheck_requested`,
				event, revision, attempt)
			require.NoError(t, err)
			changed, err := result.RowsAffected()
			require.NoError(t, err)
			require.Equal(t, count, changed)
		}
		require.NoError(t, tx.Commit())
	}
}

func TestDeepSeekReviewLateEvidenceRequiresExplicitCheck(t *testing.T) {
	ctx, finish, repo, cp := personalToolFixture(t, 6, .5, false)
	cmd := cp.Command
	cleanupDeepSeekReviews(t, cmd.UserID)
	marker := service.PersonalSpendID(ctx, cmd.UserID)
	require.NoError(t, repo.SaveDeepSeekUsage(ctx, cp))
	// A successful HTTP response has not yet been acknowledged by the
	// hosted protocol owner. The saved marker alone must not authorize it.
	_, err := integrationDB.ExecContext(ctx, `UPDATE sources_personal_dispatches SET outcome='received'
		WHERE user_id=$1 AND request_id=$2 AND seq=1`, cmd.UserID, marker)
	require.NoError(t, err)
	check := deepSeekReviewOperator(t)
	worker := deepSeekRecoveryWorker(t)
	q := service.DeepSeekUsageRecoveryQuery{Limit: 1}
	var item service.DeepSeekUsageCursor
	var event []byte
	for attempt := 1; attempt <= 2; attempt++ {
		rows, err := worker.ListDeepSeekUsageRecoveryPage(t.Context(), q)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		item = rows[0]
		_, cause := worker.SettleDeepSeekUsage(t.Context(), item.RequestID, item.APIKeyID)
		require.ErrorIs(t, cause, service.ErrUsageBillingRequestConflict)
		status, err := worker.RecordDeepSeekUsageFailure(t.Context(), item, cause)
		require.NoError(t, err)
		require.Equal(t, service.DeepSeekUsageReview, status)
		require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT r.event_id FROM sources_deepseek_usage_review r
			JOIN deepseek_usage_journal j ON r.event_id=`+deepSeekReviewEvent+`
			WHERE j.request_id=$1 AND j.state='ready' AND r.reason='dispatch_conflict'
			AND r.retry_at IS NULL AND NOT r.recheck_requested AND r.attempts=$2
			AND NOT EXISTS (SELECT 1 FROM usage_billing_dedup WHERE request_id=$1)
			AND NOT EXISTS (SELECT 1 FROM usage_logs WHERE request_id=$1)
			AND (SELECT balance=1 FROM users WHERE id=j.user_id)`, cmd.RequestID, attempt).Scan(&event))
		require.Len(t, event, 32)
		if attempt == 1 {
			check(event, item.Revision, attempt)
		}
	}
	store := newUserRepositoryWithSQL(testEntClient(t), integrationDB)
	require.NoError(t, store.ObservePersonalSpend(ctx, cmd.UserID, marker, 1, "next", 0))
	finish()
	restarted := deepSeekRecoveryWorker(t)
	rows, err := restarted.ListDeepSeekUsageRecoveryPage(t.Context(), q)
	require.NoError(t, err)
	require.Empty(t, rows, "later proof alone is not approval to charge")
	_, err = restarted.SettleDeepSeekUsage(t.Context(), item.RequestID, item.APIKeyID)
	require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)
	checkPersonalToolGate(t, cmd.UserID, true)
	check(event, item.Revision, 2)
	rows, err = restarted.ListDeepSeekUsageRecoveryPage(t.Context(), q)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	var applied atomic.Int32
	var wg sync.WaitGroup
	for _, caller := range []*usageBillingRepository{worker, restarted, repo} {
		wg.Go(func() {
			out, err := caller.SettleDeepSeekUsage(t.Context(), item.RequestID, item.APIKeyID)
			if err != nil || out == nil {
				t.Errorf("recheck failed: %v", err)
			} else if out.Result.Applied {
				applied.Add(1)
			}
		})
	}
	wg.Wait()
	require.EqualValues(t, 1, applied.Load())
	var once bool
	require.NoError(t, integrationDB.QueryRow(`SELECT
		NOT EXISTS (SELECT 1 FROM sources_deepseek_usage_review WHERE event_id=$1)
		AND (SELECT COUNT(*)=1 FROM usage_billing_dedup WHERE request_id=$2)
		AND (SELECT COUNT(*)=1 FROM usage_logs WHERE request_id=$2)
		AND (SELECT billing_request_id=$2 FROM sources_personal_dispatches WHERE request_id=$3 AND seq=1)`,
		event, cmd.RequestID, marker).Scan(&once))
	require.True(t, once)
	checkPersonalToolGate(t, cmd.UserID, false)
}

func TestDeepSeekReviewDoesNotOverrideUnknownOrConflictingEvidence(t *testing.T) {
	for _, tc := range []struct{ name, change, reason string }{
		{"unknown", `UPDATE sources_personal_dispatches SET outcome='unknown',status_code=504 WHERE user_id=$1`, "dispatch_conflict"},
		{"wrong_owner", `UPDATE sources_personal_spends SET api_key_id=api_key_id+1 WHERE user_id=$1`, "dispatch_conflict"},
		{"digest", `UPDATE deepseek_usage_journal SET command=command-'personal_dispatch_digest' WHERE user_id=$1`, "dispatch_conflict"},
		{"identity", `UPDATE deepseek_usage_journal SET usage_log=usage_log||jsonb_build_object('AccountID',account_id+1) WHERE user_id=$1`, "identity_conflict"},
		{"malformed", `UPDATE deepseek_usage_journal SET usage_log=usage_log||'{"CreatedAt":"invalid"}'::jsonb WHERE user_id=$1`, "invalid_checkpoint"},
		{"dedup", `INSERT INTO usage_billing_dedup (request_id,api_key_id,request_fingerprint)
			SELECT request_id,api_key_id,'different' FROM deepseek_usage_journal WHERE user_id=$1`, "dedup_conflict"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, finish, repo, cp := personalToolFixture(t, 6, .5, false)
			cmd := cp.Command
			cleanupDeepSeekReviews(t, cmd.UserID)
			require.NoError(t, repo.SaveDeepSeekUsage(ctx, cp))
			finish()
			_, err := integrationDB.Exec(tc.change, cmd.UserID)
			require.NoError(t, err)
			q := service.DeepSeekUsageRecoveryQuery{Limit: 1}
			rows, err := repo.ListDeepSeekUsageRecoveryPage(t.Context(), q)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			item := rows[0]
			// A late timeout must never hide a confirmed conflict in either order.
			status, err := repo.RecordDeepSeekUsageFailure(t.Context(), item, context.DeadlineExceeded)
			require.NoError(t, err)
			require.Equal(t, service.DeepSeekUsageRetry, status)
			for attempt := range 2 {
				if attempt == 1 {
					_, err = integrationDB.Exec(`UPDATE sources_deepseek_usage_review r SET recheck_requested=TRUE
						FROM deepseek_usage_journal j WHERE j.request_id=$1 AND r.event_id=`+deepSeekReviewEvent, item.RequestID)
					require.NoError(t, err)
				}
				_, cause := repo.SettleDeepSeekUsage(t.Context(), item.RequestID, item.APIKeyID)
				require.Error(t, cause)
				status, err = repo.RecordDeepSeekUsageFailure(t.Context(), item, cause)
				require.NoError(t, err)
				require.Equal(t, service.DeepSeekUsageReview, status)
				status, err = repo.RecordDeepSeekUsageFailure(t.Context(), item, context.DeadlineExceeded)
				require.NoError(t, err)
				require.Empty(t, status)
			}
			var intact bool
			require.NoError(t, integrationDB.QueryRow(`SELECT r.reason=$2 AND r.retry_at IS NULL AND NOT r.recheck_requested
				AND j.state='ready' AND (SELECT balance=1 FROM users WHERE id=j.user_id)
				AND NOT EXISTS(SELECT FROM usage_logs WHERE request_id=$1)
				AND NOT EXISTS(SELECT FROM usage_billing_dedup WHERE request_id=$1 AND request_fingerprint<>'different')
				AND NOT EXISTS(SELECT FROM sources_personal_dispatches WHERE billing_request_id=$1)
				FROM deepseek_usage_journal j JOIN sources_deepseek_usage_review r ON r.event_id=`+deepSeekReviewEvent+`
				WHERE j.request_id=$1`, cmd.RequestID, tc.reason).Scan(&intact))
			require.True(t, intact)
			checkPersonalToolGate(t, cmd.UserID, true)
		})
	}
}

func TestDeepSeekReviewLateFailureCannotBlockNewCheckpoint(t *testing.T) {
	ctx := t.Context()
	repo, cp, _ := deepSeekJournalFixture(t)
	cmd := cp.Command
	cleanupDeepSeekReviews(t, cmd.UserID)
	_, err := integrationDB.ExecContext(ctx, `UPDATE deepseek_usage_journal SET deadline=NOW()-INTERVAL '1 minute'
		WHERE request_id=$1`, cmd.RequestID)
	require.NoError(t, err)
	rows, err := repo.ListDeepSeekUsageRecoveryPage(ctx, service.DeepSeekUsageRecoveryQuery{Placeholders: true, Limit: 1})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	stale := rows[0]
	status, err := repo.RecordDeepSeekUsageFailure(ctx, stale, context.Canceled)
	require.NoError(t, err)
	require.Empty(t, status)
	status, err = repo.RecordDeepSeekUsageFailure(ctx, stale, context.DeadlineExceeded)
	require.NoError(t, err)
	require.Equal(t, service.DeepSeekUsageRetry, status)
	cp.Ready = true
	require.NoError(t, repo.SaveDeepSeekUsage(ctx, cp))
	status, err = repo.RecordDeepSeekUsageFailure(ctx, stale, service.ErrUsageBillingRequestConflict)
	require.NoError(t, err)
	require.Empty(t, status)
	current, err := repo.ListDeepSeekUsageRecoveryPage(ctx, service.DeepSeekUsageRecoveryQuery{Limit: 1})
	require.NoError(t, err)
	require.Len(t, current, 1)
	require.Equal(t, cp.Revision, current[0].Revision)
	out, err := repo.SettleDeepSeekUsage(ctx, cmd.RequestID, cmd.APIKeyID)
	require.NoError(t, err)
	require.True(t, out.Result.Applied)
}
