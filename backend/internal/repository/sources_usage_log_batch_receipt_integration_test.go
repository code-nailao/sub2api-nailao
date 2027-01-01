//go:build integration

package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestUsageLogRepositoryFlushCreateBatchCrossConnectionReceipt(t *testing.T) {
	client := testEntClient(t)
	user := mustCreateUser(t, client, &service.User{})
	otherUser := mustCreateUser(t, client, &service.User{})
	account := mustCreateAccount(t, client, &service.Account{Name: "usage-receipt-fixture"})
	sharedKey := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID})
	otherKey := mustCreateApiKey(t, client, &service.APIKey{UserID: otherUser.ID})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := integrationDB.ExecContext(ctx, "DELETE FROM usage_logs WHERE account_id = $1", account.ID)
		require.NoError(t, err)
		_, err = integrationDB.ExecContext(ctx, "DELETE FROM api_keys WHERE id IN ($1, $2)", sharedKey.ID, otherKey.ID)
		require.NoError(t, err)
		_, err = integrationDB.ExecContext(ctx, "DELETE FROM accounts WHERE id = $1", account.ID)
		require.NoError(t, err)
		_, err = integrationDB.ExecContext(ctx, "DELETE FROM users WHERE id IN ($1, $2)", user.ID, otherUser.ID)
		require.NoError(t, err)
	})

	for _, tc := range []struct {
		name   string
		commit bool
	}{
		{name: "other transaction commits", commit: true},
		{name: "other transaction rolls back"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()

			batchDB, err := sql.Open("postgres", integrationDSN)
			require.NoError(t, err)
			defer func() { _ = batchDB.Close() }()
			batchDB.SetMaxOpenConns(1)
			var batchPID int
			require.NoError(t, batchDB.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&batchPID))

			rival, err := integrationDB.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer func() { _ = rival.Rollback() }()
			repo := newUsageLogRepositoryWithSQL(client, batchDB)
			batchTime := time.Now().UTC().Truncate(time.Second)
			rivalLog := &service.UsageLog{
				UserID:    user.ID,
				APIKeyID:  sharedKey.ID,
				AccountID: account.ID,
				RequestID: uuid.NewString(),
				Model:     "fixture-rival",
				CreatedAt: batchTime.Add(-time.Minute),
			}
			inserted, err := repo.createSingle(ctx, rival, rivalLog)
			require.NoError(t, err)
			require.True(t, inserted)

			newRequest := func(key *service.APIKey) usageLogCreateRequest {
				log := &service.UsageLog{
					UserID:    key.UserID,
					APIKeyID:  key.ID,
					AccountID: account.ID,
					RequestID: rivalLog.RequestID,
					Model:     "fixture-batch",
					CreatedAt: batchTime,
				}
				return usageLogCreateRequest{
					log:      log,
					prepared: prepareUsageLogInsert(log),
					resultCh: make(chan usageLogCreateResult, 1),
				}
			}
			batch := []usageLogCreateRequest{newRequest(sharedKey), newRequest(otherKey), newRequest(sharedKey)}
			done := make(chan struct{})
			go func() {
				defer close(done)
				repo.flushCreateBatch(batchDB, batch)
			}()

			// The batch's snapshot is established by the time it waits on the rival.
			require.Eventually(t, func() bool {
				var blocked bool
				err := rival.QueryRowContext(ctx, "SELECT pg_backend_pid() = ANY(pg_blocking_pids($1))", batchPID).Scan(&blocked)
				return err == nil && blocked
			}, 5*time.Second, 10*time.Millisecond)
			if tc.commit {
				require.NoError(t, rival.Commit())
			} else {
				require.NoError(t, rival.Rollback())
			}
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal("batch did not return receipts")
			}

			for i, req := range batch {
				res := <-req.resultCh
				require.NoError(t, res.err)
				require.Equal(t, i == 1 || (i == 0 && !tc.commit), res.inserted, "batch entry %d", i)
				require.NotZero(t, req.log.ID, "batch entry %d", i)
				require.NotZero(t, req.log.CreatedAt, "batch entry %d", i)
			}
			first, independent, duplicate := batch[0].log, batch[1].log, batch[2].log
			require.Equal(t, first.ID, duplicate.ID)
			require.True(t, first.CreatedAt.Equal(duplicate.CreatedAt))
			require.NotEqual(t, first.ID, independent.ID)
			require.True(t, batchTime.Equal(independent.CreatedAt))

			expectedModel := first.Model
			if tc.commit {
				require.Equal(t, rivalLog.ID, first.ID)
				require.True(t, rivalLog.CreatedAt.Equal(first.CreatedAt))
				expectedModel = rivalLog.Model
			} else {
				require.NotEqual(t, rivalLog.ID, first.ID)
				require.True(t, batchTime.Equal(first.CreatedAt))
			}
			var id int64
			var model string
			require.NoError(t, batchDB.QueryRowContext(ctx,
				"SELECT id, model FROM usage_logs WHERE request_id = $1 AND api_key_id = $2",
				rivalLog.RequestID, sharedKey.ID,
			).Scan(&id, &model))
			require.Equal(t, first.ID, id)
			require.Equal(t, expectedModel, model)
		})
	}
}
