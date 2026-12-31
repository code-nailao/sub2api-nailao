//go:build integration

package repository

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// Only use the disposable PG created by this package's integration TestMain.
type reviewRaceFixture struct {
	owner context.Context
	repo  *usageBillingRepository
	row   service.DeepSeekUsageCursor
	cost  float64
}

func newReviewRaceFixture(t *testing.T) reviewRaceFixture {
	t.Helper()
	repo, cp, _ := deepSeekJournalFixture(t)
	cmd, u := cp.Command, cp.Usage.BillingSnapshot.DeepSeekTools
	cleanupDeepSeekReviews(t, cmd.UserID)
	keys := service.NewAPIKeyService(nil, NewUserRepository(testEntClient(t), integrationDB), nil, nil, nil, nil, &config.Config{})
	owner, finish, err := keys.BeginPersonalSpend(t.Context(), cmd.UserID, cmd.APIKeyID)
	require.NoError(t, err)
	marker := service.PersonalSpendID(owner, cmd.UserID)
	require.NotEmpty(t, marker)
	t.Cleanup(func() {
		finish()
		for _, table := range []string{"sources_personal_dispatches", "sources_personal_spends", "sources_personal_spend_receipts"} {
			_, err := integrationDB.Exec("DELETE FROM "+table+" WHERE user_id=$1 AND request_id=$2", cmd.UserID, marker)
			require.NoError(t, err)
		}
	})
	require.NoError(t, service.BeginPersonalDispatch(owner))
	// Model a delayed observation on the original attempt. Do not edit a saved
	// checkpoint or change an unknown/rejected dispatch to a success.
	u.Standalone = true
	u.FetchCount = 0
	cmd.Model = "deepseek-tools-search"
	cp.Usage.Model, cp.Usage.RequestedModel = cmd.Model, cmd.Model
	cp.Usage.TotalCost, cp.Usage.ActualCost = u.BaseCost(), u.Cost()
	cmd.BalanceCost, cmd.APIKeyQuotaCost, cmd.APIKeyRateLimitCost = cp.Usage.ActualCost, cp.Usage.ActualCost, cp.Usage.ActualCost
	cmd.AccountQuotaCost, cmd.ToolAccountQuotaCost = 0, u.SupplierCost()
	cmd.DeepSeekToolFingerprint = "race-fixture"
	cp.Ready = true
	require.Positive(t, cmd.BalanceCost)
	require.NoError(t, repo.SaveDeepSeekUsage(owner, cp))
	var bound bool
	require.NoError(t, integrationDB.QueryRow(`SELECT state='ready' AND command->>'personal_marker'=$2
 AND command ? 'personal_dispatch_digest' FROM deepseek_usage_journal WHERE request_id=$1`, cmd.RequestID, marker).Scan(&bound))
	require.True(t, bound)
	rows, err := repo.ListDeepSeekUsageRecoveryPage(t.Context(), service.DeepSeekUsageRecoveryQuery{Limit: 32})
	require.NoError(t, err)
	for _, row := range rows {
		if row.RequestID == cmd.RequestID && row.APIKeyID == cmd.APIKeyID {
			return reviewRaceFixture{owner, repo, row, cmd.BalanceCost}
		}
	}
	t.Fatal("fixture not eligible")
	return reviewRaceFixture{}
}

type reviewRaceState struct {
	settled, charged, untouched, linked, held, retry bool
	claims, logs                                     int
}

func (f reviewRaceFixture) state(t *testing.T) reviewRaceState {
	t.Helper()
	var x reviewRaceState
	err := integrationDB.QueryRow(`SELECT j.state='settled',
 u.balance=1-$3::numeric AND k.quota_used=$3::numeric,
 u.balance=1 AND k.quota_used=0,
 EXISTS(SELECT FROM sources_personal_dispatches d WHERE d.user_id=j.user_id AND d.billing_request_id=j.request_id),
 r.event_id IS NOT NULL AND r.revision=j.revision AND r.retry_at IS NULL AND NOT r.recheck_requested,
 r.event_id IS NOT NULL AND r.revision=j.revision AND r.retry_at IS NOT NULL,
 (SELECT count(*) FROM usage_billing_dedup WHERE request_id=$1 AND api_key_id=$2),
 (SELECT count(*) FROM usage_logs WHERE request_id=$1 AND api_key_id=$2)
 FROM deepseek_usage_journal j JOIN users u ON u.id=j.user_id JOIN api_keys k ON k.id=j.api_key_id
 LEFT JOIN sources_deepseek_usage_review r ON r.event_id=`+deepSeekReviewEvent+`
 WHERE j.request_id=$1 AND j.api_key_id=$2`, f.row.RequestID, f.row.APIKeyID, f.cost).
		Scan(&x.settled, &x.charged, &x.untouched, &x.linked, &x.held, &x.retry, &x.claims, &x.logs)
	require.NoError(t, err)
	return x
}
func (x reviewRaceState) once() bool {
	return x.settled && x.charged && x.linked && x.claims == 1 && x.logs == 1
}
func (x reviewRaceState) safePending() bool {
	return !x.settled && x.untouched && !x.linked && x.claims == 0 && x.logs == 0
}
func (f reviewRaceFixture) failed(t *testing.T) error {
	t.Helper()
	_, cause := f.repo.SettleDeepSeekUsage(t.Context(), f.row.RequestID, f.row.APIKeyID)
	require.ErrorIs(t, cause, service.ErrUsageBillingRequestConflict)
	reason, hold := deepSeekFailureReason(cause)
	require.True(t, hold)
	require.Equal(t, "dispatch_conflict", reason)
	require.True(t, f.state(t).safePending())
	return cause
}

func reviewRaceBlock(t *testing.T, f reviewRaceFixture, query string) (*sql.Tx, int) {
	t.Helper()
	tx, err := integrationDB.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	var pid int
	require.NoError(t, tx.QueryRow("SELECT pg_backend_pid()").Scan(&pid))
	_, err = tx.Exec(query, f.row.RequestID, f.row.APIKeyID)
	require.NoError(t, err)
	return tx, pid
}
func reviewRaceConn(t *testing.T) (*usageBillingRepository, int) {
	t.Helper()
	repo := deepSeekRecoveryWorker(t)
	repo.db.SetMaxOpenConns(1)
	var pid int
	var iso string
	require.NoError(t, repo.db.QueryRow("SELECT pg_backend_pid(), current_setting('transaction_isolation')").Scan(&pid, &iso))
	require.Equal(t, "read committed", iso)
	return repo, pid
}
func reviewRaceWait(t *testing.T, pid, blocker int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waits bool
		return integrationDB.QueryRow("SELECT $2::int=ANY(pg_blocking_pids($1::int))", pid, blocker).Scan(&waits) == nil && waits
	}, 3*time.Second, 5*time.Millisecond, "the intended SQL lock wait was not observed")
}

type reviewRaceResult struct {
	out *service.DeepSeekUsageSettlement
	err error
}

func (f reviewRaceFixture) start(t *testing.T, blocker int) <-chan reviewRaceResult {
	t.Helper()
	repo, pid := reviewRaceConn(t)
	done := make(chan reviewRaceResult, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	go func() {
		s, e := repo.SettleDeepSeekUsage(ctx, f.row.RequestID, f.row.APIKeyID)
		done <- reviewRaceResult{s, e}
	}()
	reviewRaceWait(t, pid, blocker)
	return done
}
func (f reviewRaceFixture) record(t *testing.T, cause error, want service.DeepSeekUsageDeferral) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	d, err := f.repo.RecordDeepSeekUsageFailure(ctx, f.row, cause)
	require.NoError(t, err)
	require.Equal(t, want, d)
}

func TestDeepSeekReviewFenceBeforeStatement(t *testing.T) {
	f := newReviewRaceFixture(t)
	cause := f.failed(t)
	f.record(t, cause, service.DeepSeekUsageReview)
	service.ObservePersonalDispatch(f.owner, 200)
	_, err := f.repo.SettleDeepSeekUsage(t.Context(), f.row.RequestID, f.row.APIKeyID)
	x := f.state(t)
	require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)
	require.True(t, x.safePending() && x.held)
}

func TestDeepSeekReviewFenceDuringJournalWait(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		rewrite bool
	}{
		{"delayed_success", 200, false}, {"unchanged_unknown", 504, false}, {"row_rewritten", 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newReviewRaceFixture(t)
			if tc.status != 200 {
				service.ObservePersonalDispatch(f.owner, tc.status)
			}
			cause := f.failed(t)
			query := "SELECT 1 FROM deepseek_usage_journal WHERE request_id=$1 AND api_key_id=$2 FOR UPDATE"
			if tc.rewrite {
				query = "UPDATE deepseek_usage_journal SET updated_at=updated_at WHERE request_id=$1 AND api_key_id=$2"
			}
			tx, pid := reviewRaceBlock(t, f, query)
			done := f.start(t, pid)
			f.record(t, cause, service.DeepSeekUsageReview)
			before := f.state(t)
			require.True(t, before.held && before.safePending())
			if tc.status == 200 {
				service.ObservePersonalDispatch(f.owner, tc.status)
			}
			require.NoError(t, tx.Commit())
			res := <-done
			x := f.state(t)
			require.ErrorIs(t, res.err, service.ErrUsageBillingRequestConflict)
			require.Nil(t, res.out)
			require.True(t, x.safePending() && x.held)
		})
	}
}

func TestDeepSeekReviewFenceTimeoutWhileSettling(t *testing.T) {
	f := newReviewRaceFixture(t)
	service.ObservePersonalDispatch(f.owner, 200)
	tx, pid := reviewRaceBlock(t, f, `SELECT 1 FROM users WHERE id=(SELECT user_id FROM deepseek_usage_journal
 WHERE request_id=$1 AND api_key_id=$2) FOR UPDATE`)
	done := f.start(t, pid)
	// Handler owns the journal lock and waits on the balance row. The recovery
	// settlement times out behind it and writes its normal deferral.
	other := deepSeekRecoveryWorker(t)
	wait, cancel := context.WithTimeout(t.Context(), 120*time.Millisecond)
	defer cancel()
	_, err := other.SettleDeepSeekUsage(wait, f.row.RequestID, f.row.APIKeyID)
	require.Error(t, err)
	require.ErrorIs(t, wait.Err(), context.DeadlineExceeded)
	f.record(t, errors.Join(err, wait.Err()), service.DeepSeekUsageRetry)
	require.True(t, f.state(t).retry)
	require.NoError(t, tx.Rollback())
	res := <-done
	require.NoError(t, res.err)
	require.True(t, res.out.Result.Applied)
	x := f.state(t)
	require.True(t, x.once())
	replay, err := f.repo.SettleDeepSeekUsage(t.Context(), f.row.RequestID, f.row.APIKeyID)
	require.NoError(t, err)
	require.False(t, replay.Result.Applied)
	require.Equal(t, x, f.state(t))
	require.False(t, x.retry || x.held)
}

func TestDeepSeekReviewFenceLateHoldDuringDebit(t *testing.T) {
	f := newReviewRaceFixture(t)
	cause := f.failed(t)
	service.ObservePersonalDispatch(f.owner, 200)
	// A worker can finish classifying an earlier failed checkpoint while
	// the live transaction waits on a balance lock. No effects may escape.
	tx, pid := reviewRaceBlock(t, f, `SELECT 1 FROM users WHERE id=(SELECT user_id FROM deepseek_usage_journal
 WHERE request_id=$1 AND api_key_id=$2) FOR UPDATE`)
	done := f.start(t, pid)
	f.record(t, cause, service.DeepSeekUsageReview)
	require.NoError(t, tx.Rollback())
	result := <-done
	require.ErrorIs(t, result.err, service.ErrUsageBillingRequestConflict)
	require.Nil(t, result.out)
	x := f.state(t)
	require.True(t, x.held && x.safePending())
}

func TestDeepSeekReviewFenceRechecksAfterConcurrentCommit(t *testing.T) {
	f := newReviewRaceFixture(t)
	cause := f.failed(t)
	service.ObservePersonalDispatch(f.owner, 200)

	// Queue the successful commit and then the failure writer behind a
	// common event lock. The writer must read after the commit is visible.
	barrier, err := integrationDB.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = barrier.Rollback() }()
	require.NoError(t, lockDeepSeekReview(t.Context(), barrier, f.row.RequestID, f.row.APIKeyID))
	var pid int
	require.NoError(t, barrier.QueryRow("SELECT pg_backend_pid()").Scan(&pid))
	settling := f.start(t, pid)
	other, writer := reviewRaceConn(t)
	type result struct {
		action service.DeepSeekUsageDeferral
		err    error
	}
	resultCh := make(chan result, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	go func() {
		action, err := other.RecordDeepSeekUsageFailure(ctx, f.row, cause)
		resultCh <- result{action, err}
	}()
	reviewRaceWait(t, writer, pid)
	require.NoError(t, barrier.Commit())
	settled := <-settling
	require.NoError(t, settled.err)
	require.True(t, settled.out.Result.Applied)
	got := <-resultCh
	require.NoError(t, got.err)
	require.Empty(t, got.action)
	x := f.state(t)
	require.True(t, x.once() && !x.retry && !x.held)

	// A stale row left by older code is removed without repeating effects.
	_, err = integrationDB.ExecContext(ctx, `INSERT INTO sources_deepseek_usage_review(event_id,revision,reason)
	SELECT `+deepSeekReviewEvent+`, j.revision,'dispatch_conflict' FROM deepseek_usage_journal j WHERE j.request_id=$1 AND j.api_key_id=$2`, f.row.RequestID, f.row.APIKeyID)
	require.NoError(t, err)
	require.True(t, f.state(t).held)
	replayed, err := other.SettleDeepSeekUsage(ctx, f.row.RequestID, f.row.APIKeyID)
	require.NoError(t, err)
	require.False(t, replayed.Result.Applied)
	require.Equal(t, x, f.state(t))
}

func TestDeepSeekReviewFenceDifferentEvent(t *testing.T) {
	f := newReviewRaceFixture(t)
	tx, err := integrationDB.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	require.NoError(t, lockDeepSeekReview(t.Context(), tx, f.row.RequestID+"-another", f.row.APIKeyID))
	require.NoError(t, lockDeepSeekReview(t.Context(), tx, f.row.RequestID, f.row.APIKeyID+1))
	f.record(t, f.failed(t), service.DeepSeekUsageReview)
	require.True(t, f.state(t).held)
}
