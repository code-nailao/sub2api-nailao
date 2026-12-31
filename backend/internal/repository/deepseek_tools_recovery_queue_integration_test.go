//go:build integration

package repository

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestDeepSeekRecoveryQueueContinuedArrivals(t *testing.T) {
	ctx := t.Context()
	repo, cp, _ := deepSeekJournalFixture(t)
	cmd := cp.Command
	// The original partial checkpoint is still live. Every round adds more
	// expired placeholders than can be processed, plus two real checkpoints.
	require.NoError(t, repo.SaveDeepSeekUsage(ctx, cp))
	lane := newSourcesBillingLane(t)
	var scanner service.DeepSeekUsageRecoverySource = lane
	for range 3 {
		_, err := integrationDB.ExecContext(ctx, `
			INSERT INTO deepseek_usage_journal (request_id, api_key_id, user_id, account_id, deadline, updated_at)
			SELECT $1::text || i, $2, $3, $4, NOW()-INTERVAL '2 hours', NOW()-INTERVAL '3 hours'
			FROM generate_series(1, 300) i`, "deepseek-tools:"+uuid.NewString(), cmd.APIKeyID, cmd.UserID, cmd.AccountID)
		require.NoError(t, err)
		var ids []string
		for _, ready := range []bool{false, true} {
			id := "deepseek-tools:" + uuid.NewString()
			ids = append(ids, id)
			deadline := time.Now().Add(-time.Minute)
			if ready {
				deadline = time.Now().Add(time.Hour)
			}
			require.NoError(t, repo.BeginDeepSeekUsage(ctx, id, cmd.APIKeyID, cmd.UserID, cmd.AccountID, deadline))
			command, usage := *cmd, *cp.Usage
			command.RequestID, usage.RequestID, command.RequestFingerprint = id, id, ""
			require.NoError(t, repo.SaveDeepSeekUsage(ctx, &service.DeepSeekUsageCheckpoint{
				Command: &command, Usage: &usage, Revision: 1, Ready: ready,
			}))
		}
		rows, err := scanner.ListDeepSeekUsageRecoveryPage(ctx, service.DeepSeekUsageRecoveryQuery{Limit: 32})
		require.NoError(t, err)
		require.Len(t, rows, 2)
		for i, item := range rows {
			require.Equal(t, ids[i], item.RequestID)
			for attempt := range 2 {
				out, err := scanner.SettleDeepSeekUsage(ctx, item.RequestID, item.APIKeyID)
				require.NoError(t, err)
				require.Equal(t, attempt == 0, out.Result.Applied)
				require.Equal(t, cmd.BalanceCost, out.Command.BalanceCost)
			}
		}
		empty, err := scanner.ListDeepSeekUsageRecoveryPage(ctx, service.DeepSeekUsageRecoveryQuery{Placeholders: true, Limit: 256})
		require.NoError(t, err)
		require.Len(t, empty, 256)
		var settledAt time.Time
		for attempt := range 2 {
			out, err := scanner.SettleDeepSeekUsage(ctx, empty[0].RequestID, empty[0].APIKeyID)
			require.NoError(t, err)
			require.Nil(t, out.Command)
			require.False(t, out.Result.Applied)
			var updated time.Time
			require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT updated_at FROM deepseek_usage_journal
				WHERE request_id=$1 AND api_key_id=$2 AND state='settled'`, empty[0].RequestID, empty[0].APIKeyID).Scan(&updated))
			if attempt == 0 {
				settledAt = updated
			} else {
				require.Equal(t, settledAt, updated, "an empty replay must be read-only")
			}
		}
	}
	var intact bool
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT
		(SELECT state='pending' AND revision=1 FROM deepseek_usage_journal WHERE request_id=$1 AND api_key_id=$2)
		AND (SELECT COUNT(*)=6 FROM usage_logs WHERE api_key_id=$2)
		AND (SELECT COUNT(*)=6 FROM usage_billing_dedup WHERE api_key_id=$2)
		AND (SELECT COUNT(*)=3 FROM deepseek_usage_journal WHERE api_key_id=$2 AND revision=0 AND state='settled')`,
		cmd.RequestID, cmd.APIKeyID).Scan(&intact))
	require.True(t, intact)
	require.Zero(t, lane.Stats().BatchedCommands)
}

func TestDeepSeekRecoveryQueueCursorAndIndex(t *testing.T) {
	ctx := t.Context()
	repo, cp, _ := deepSeekJournalFixture(t)
	cmd := cp.Command
	for _, placeholders := range []bool{false, true} {
		// Identical due times and request IDs still require a full keyset.
		id := "deepseek-tools:" + uuid.NewString()
		_, err := integrationDB.ExecContext(ctx, `
			INSERT INTO deepseek_usage_journal (request_id,api_key_id,user_id,account_id,deadline,state,updated_at)
			SELECT $1,i,$2,$3,NOW()-INTERVAL '1 hour',
				CASE WHEN $4 THEN 'pending' ELSE 'ready' END,NOW()-INTERVAL '1 hour'
			FROM generate_series(1,3) i`, id, cmd.UserID, cmd.AccountID, placeholders)
		require.NoError(t, err)
		q := service.DeepSeekUsageRecoveryQuery{Placeholders: placeholders, Limit: 2}
		first, err := repo.ListDeepSeekUsageRecoveryPage(ctx, q)
		require.NoError(t, err)
		require.Len(t, first, 2)
		require.EqualValues(t, 1, first[0].APIKeyID)
		require.EqualValues(t, 2, first[1].APIKeyID)
		require.True(t, first[0].DueAt.Equal(first[1].DueAt))
		q.After = &first[1]
		_, err = integrationDB.ExecContext(ctx, `
			INSERT INTO deepseek_usage_journal (request_id,api_key_id,user_id,account_id,deadline,state)
			VALUES ($1,4,$2,$3,NOW(),CASE WHEN $4 THEN 'pending' ELSE 'ready' END)`,
			id, cmd.UserID, cmd.AccountID, placeholders)
		require.NoError(t, err)
		tail, err := repo.ListDeepSeekUsageRecoveryPage(ctx, q)
		require.NoError(t, err)
		require.Len(t, tail, 1, "new arrivals cannot extend a sweep indefinitely")
		require.EqualValues(t, 3, tail[0].APIKeyID)
		require.True(t, first[0].Through.Equal(tail[0].Through))
		for _, after := range []*service.DeepSeekUsageCursor{nil, &first[1]} {
			q.After = after
			checkDeepSeekRecoveryIndex(t, q)
		}
		q.After, q.Limit = nil, 8
		next, err := repo.ListDeepSeekUsageRecoveryPage(ctx, q)
		require.NoError(t, err)
		require.Len(t, next, 4)
		require.EqualValues(t, 4, next[3].APIKeyID)
	}
	for _, limit := range []int{0, -1, 513} {
		_, err := repo.ListDeepSeekUsageRecoveryPage(ctx, service.DeepSeekUsageRecoveryQuery{Limit: limit})
		require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)
	}
}

func checkDeepSeekRecoveryIndex(t *testing.T, q service.DeepSeekUsageRecoveryQuery) {
	t.Helper()
	ctx := t.Context()
	tx, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	// The page above has only a few live keys. Give EXPLAIN a real suffix
	// beyond the cursor so unrelated dead tuples cannot dominate its cost
	// estimate. This transaction rolls back before the next page is read.
	_, err = tx.ExecContext(ctx, `
		INSERT INTO deepseek_usage_journal (request_id, api_key_id, user_id, account_id, state, deadline, updated_at)
		SELECT $1::text || n, n, 1, 1, CASE WHEN $2 THEN 'pending' ELSE 'ready' END,
		       NOW()-INTERVAL '1 minute', NOW()-INTERVAL '1 minute'
		FROM generate_series(1,512) n`, "deepseek-tools:"+uuid.NewString(), q.Placeholders)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, "ANALYZE deepseek_usage_journal")
	require.NoError(t, err)
	// Tiny fixtures otherwise favor a sequential scan. Verify index eligibility
	// and ordering, not a planner cost estimate or production throughput.
	_, err = tx.ExecContext(ctx, "SET LOCAL enable_seqscan=off")
	require.NoError(t, err)
	query, args := deepSeekUsageRecoveryPageSQL(q)
	rows, err := tx.QueryContext(ctx, "EXPLAIN (COSTS OFF) "+query, args...)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var plan strings.Builder
	for rows.Next() {
		var line string
		require.NoError(t, rows.Scan(&line))
		plan.WriteString(line)
	}
	require.NoError(t, rows.Err())
	// Keep the entire journal range in the ordered index condition. Only
	// the single row found by the separate review primary key may need a
	// filter for its revision, retry deadline or operator request.
	journal, review, found := strings.Cut(plan.String(), "Index Scan using sources_deepseek_usage_review_pkey")
	require.True(t, found, plan.String())
	require.Contains(t, journal, deepSeekUsageRecoveryIndex)
	require.Contains(t, journal, "Index Cond:")
	require.NotContains(t, journal, "Filter:")
	require.Contains(t, review, "Index Cond: (event_id =")
	require.NotContains(t, plan.String(), "Sort")
}

func TestDeepSeekRecoveryQueueRejectsDamagedRows(t *testing.T) {
	ctx := t.Context()
	repo, cp, _ := deepSeekJournalFixture(t)
	cmd := cp.Command
	for _, tc := range []struct {
		name, state    string
		revision       int
		command, usage any
	}{
		{"usage_only", "pending", 0, nil, "{}"},
		{"command_only", "pending", 1, "{}", nil},
		{"lost_checkpoint", "pending", 1, nil, nil},
		{"empty_ready", "ready", 0, nil, nil},
		{"ready_usage_only", "ready", 1, nil, "{}"},
		{"ready_command_only", "ready", 1, "{}", nil},
		{"json_nulls", "pending", 0, "null", "null"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "deepseek-tools:" + uuid.NewString()
			_, err := integrationDB.ExecContext(ctx, `
				INSERT INTO deepseek_usage_journal (request_id,api_key_id,user_id,account_id,deadline,state,revision,command,usage_log)
				VALUES ($1,$2,$3,$4,NOW()-INTERVAL '1 minute',$5,$6,$7,$8)`,
				id, cmd.APIKeyID, cmd.UserID, cmd.AccountID, tc.state, tc.revision, tc.command, tc.usage)
			require.NoError(t, err)
			out, err := repo.SettleDeepSeekUsage(ctx, id, cmd.APIKeyID)
			require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)
			require.Nil(t, out)
			var intact bool
			require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT state=$3 AND revision=$4 AND
				command IS NOT DISTINCT FROM $5::jsonb AND usage_log IS NOT DISTINCT FROM $6::jsonb AND
				NOT EXISTS(SELECT FROM usage_billing_dedup WHERE request_id=$1) AND
				NOT EXISTS(SELECT FROM usage_logs WHERE request_id=$1)
				FROM deepseek_usage_journal WHERE request_id=$1 AND api_key_id=$2`,
				id, cmd.APIKeyID, tc.state, tc.revision, tc.command, tc.usage).Scan(&intact))
			require.True(t, intact)
		})
	}
	empty, err := repo.ListDeepSeekUsageRecoveryPage(ctx, service.DeepSeekUsageRecoveryQuery{Placeholders: true, Limit: 32})
	require.NoError(t, err)
	require.Empty(t, empty, "neither live nor damaged rows are disposable")
	waiting, err := repo.SettleDeepSeekUsage(ctx, cmd.RequestID, cmd.APIKeyID)
	require.NoError(t, err)
	require.Nil(t, waiting)
}

func TestDeepSeekRecoveryQueueInterruptedLockAndStaleSelection(t *testing.T) {
	ctx := t.Context()
	repo, cp, _ := deepSeekJournalFixture(t)
	cmd := cp.Command
	_, err := integrationDB.ExecContext(ctx, `UPDATE deepseek_usage_journal
		SET deadline=NOW()-INTERVAL '1 minute' WHERE request_id=$1`, cmd.RequestID)
	require.NoError(t, err)
	worker := deepSeekRecoveryWorker(t)
	rows, err := worker.ListDeepSeekUsageRecoveryPage(ctx, service.DeepSeekUsageRecoveryQuery{Placeholders: true, Limit: 1})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	item := rows[0]
	require.Equal(t, cmd.RequestID, item.RequestID)
	lock, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = lock.Rollback() }()
	_, err = lock.ExecContext(ctx, "SELECT 1 FROM deepseek_usage_journal WHERE request_id=$1 FOR UPDATE", item.RequestID)
	require.NoError(t, err)
	blocked, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	out, err := worker.SettleDeepSeekUsage(blocked, item.RequestID, item.APIKeyID)
	require.Error(t, err)
	require.ErrorIs(t, blocked.Err(), context.DeadlineExceeded)
	require.Nil(t, out)
	require.NoError(t, lock.Rollback())

	// The writer won before the stale placeholder selection was retried.
	// A restarted worker and the original caller must use the saved bill.
	cp.Ready = true
	require.NoError(t, repo.SaveDeepSeekUsage(ctx, cp))
	var applied atomic.Int32
	var wg sync.WaitGroup
	for _, r := range []*usageBillingRepository{worker, repo, deepSeekRecoveryWorker(t)} {
		wg.Go(func() {
			result, err := r.SettleDeepSeekUsage(ctx, item.RequestID, item.APIKeyID)
			if err != nil || result == nil || result.Command == nil {
				t.Errorf("lost checkpoint after interrupted recovery: %v", err)
			} else if result.Result.Applied {
				applied.Add(1)
			}
		})
	}
	wg.Wait()
	require.EqualValues(t, 1, applied.Load())
	var intact bool
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT state='settled' AND revision=1 AND
		(SELECT COUNT(*)=1 FROM usage_billing_dedup WHERE request_id=$1 AND api_key_id=$2) AND
		(SELECT COUNT(*)=1 FROM usage_logs WHERE request_id=$1 AND api_key_id=$2)
		FROM deepseek_usage_journal WHERE request_id=$1 AND api_key_id=$2`,
		item.RequestID, item.APIKeyID).Scan(&intact))
	require.True(t, intact)
}
