//go:build integration || dashboardpg

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func TestSourcesAPIKeyDashboardPostgresRetainedHistoryAndWindows(t *testing.T) {
	db := sourcesSpendPostgres(t)
	ctx := t.Context()
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(`ALTER TABLE usage_logs ADD COLUMN api_key_id bigint NOT NULL;
		CREATE INDEX ON usage_logs (api_key_id, created_at);`)

	// Just after midnight in a zone with a non-hour offset: the rate window
	// includes rows from yesterday, independent of the day boundary.
	day := time.Date(2025, time.January, 8, 0, 0, 0, 0, time.FixedZone("fixture", 5*3600+45*60))
	recent := day.Add(-3 * time.Minute)
	const key = int64(5)
	exec(`INSERT INTO usage_logs (user_id, api_key_id, created_at, input_tokens, output_tokens,
		cache_creation_tokens, cache_read_tokens, total_cost, actual_cost, duration_ms) VALUES
		(1, $1, $2, 100, 20, 5, 5, 0.5, 0.25, 150),
		(1, $1, $3, 10, 5, 1, 4, 0.25, 0.125, 50),
		(1, $1, $4, 10, 2, 3, 5, 0.125, 0.0625, NULL),
		(1, $1, $5, 10, 2, 3, 5, 0.125, 0.0625, NULL),
		(1, $1, $6, 10, 2, 3, 5, 0.125, 0.0625, NULL),
		(1, $1, $7, 10, 2, 3, 5, 0.125, 0.0625, NULL),
		(1, $1, $8, 10, 2, 3, 5, 0.125, 0.0625, NULL),
		(1, $1 + 1, $8, 800, 0, 0, 0, 10, 10, 500)`,
		key, day.AddDate(0, 0, -60), recent.Add(-time.Microsecond), recent,
		day.Add(-time.Microsecond), day, day.Add(time.Minute), day.Add(2*time.Minute))

	// Attribute a separate earlier contribution to the same user. The legacy
	// cleanup archive has lost its key dimension, so it cannot join key totals.
	archived := day.AddDate(0, 0, -90)
	exec(`INSERT INTO usage_logs (user_id, api_key_id, created_at, input_tokens, total_cost, actual_cost)
		VALUES (1, $1, $2, 900, 6, 3)`, key, archived)
	repo := newUsageLogRepositoryWithSQL(nil, db)
	before, err := repo.queryAPIKeyDashboardStats(ctx, key, day, recent)
	require.NoError(t, err)
	require.Equal(t, int64(1150), before.TotalTokens)
	exec(`WITH moved AS (DELETE FROM usage_logs WHERE api_key_id = $1 AND created_at = $2
		RETURNING user_id, input_tokens, total_cost, actual_cost)
		INSERT INTO usage_cleanup_user_hourly (bucket_start, sub_bucket_start, user_id, requests, input_tokens, total_cost, actual_cost)
		SELECT date_trunc('hour', $2), $2, user_id, 1, input_tokens, total_cost, actual_cost FROM moved`, key, archived)

	stats, err := repo.queryAPIKeyDashboardStats(ctx, key, day, recent)
	require.NoError(t, err)
	require.Equal(t, &UserDashboardStats{
		TotalAPIKeys: 1, ActiveAPIKeys: 1,
		TotalRequests: 7, TotalInputTokens: 160, TotalOutputTokens: 35,
		TotalCacheCreationTokens: 21, TotalCacheReadTokens: 34, TotalTokens: 250,
		TotalCost: 1.375, TotalActualCost: 0.6875, AverageDurationMs: 100,
		TodayRequests: 3, TodayInputTokens: 30, TodayOutputTokens: 6,
		TodayCacheCreationTokens: 9, TodayCacheReadTokens: 15, TodayTokens: 60,
		TodayCost: 0.375, TodayActualCost: 0.1875,
		Rpm: 1, Tpm: 20,
	}, stats)

	empty, err := repo.queryAPIKeyDashboardStats(ctx, key+2, day, recent)
	require.NoError(t, err)
	require.Equal(t, &UserDashboardStats{TotalAPIKeys: 1, ActiveAPIKeys: 1}, empty)
}

func TestSourcesAPIKeyDashboardPostgresCancelsAbandonedRead(t *testing.T) {
	db := sourcesUserPostgres(t)
	ctx := context.WithValue(t.Context(), ctxkey.UserID, int64(1))
	_, err := db.ExecContext(ctx, `ALTER TABLE usage_logs ADD COLUMN api_key_id bigint NOT NULL;
		INSERT INTO usage_logs(user_id, api_key_id, created_at) VALUES (1, 5, now());`)
	require.NoError(t, err)
	repo := &usageLogRepository{sql: db}
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `LOCK TABLE usage_logs IN ACCESS EXCLUSIVE MODE`)
	require.NoError(t, err)

	start := func(apiKeyID int64) (context.CancelFunc, <-chan error) {
		caller, cancel := context.WithCancel(ctx)
		t.Cleanup(cancel)
		result := make(chan error, 1)
		go func() {
			_, err := repo.GetAPIKeyDashboardStats(caller, apiKeyID)
			result <- err
		}()
		return cancel, result
	}
	waitForQueries := func(want int) {
		t.Helper()
		require.Eventually(t, func() bool {
			var waiting int
			err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity
				WHERE wait_event_type = 'Lock' AND left(query, 60) = left($1, 60)`, apiKeyDashboardSQL).Scan(&waiting)
			return err == nil && waiting == want
		}, 3*time.Second, 10*time.Millisecond)
	}

	cancelFirst, first := start(5)
	waitForQueries(1)
	cancelJoined, joined := start(5)
	cancelOther, other := start(6)
	require.Eventually(t, func() bool {
		repo.keyDashboard.mu.Lock()
		defer repo.keyDashboard.mu.Unlock()
		for scope, call := range repo.keyDashboard.pending {
			if scope.apiKeyID == 5 && call.waiters == 2 {
				return true
			}
		}
		return false
	}, 3*time.Second, 10*time.Millisecond)
	waitForQueries(2)
	cancelFirst()
	require.ErrorIs(t, <-first, context.Canceled)
	waitForQueries(2)
	cancelOther()
	require.ErrorIs(t, <-other, context.Canceled)
	waitForQueries(1)
	cancelJoined()
	require.ErrorIs(t, <-joined, context.Canceled)
	waitForQueries(0)
	require.Eventually(t, func() bool {
		repo.keyDashboard.mu.Lock()
		defer repo.keyDashboard.mu.Unlock()
		return repo.keyDashboard.running == 0
	}, 3*time.Second, 10*time.Millisecond)
	require.NoError(t, tx.Rollback())
	stats, err := repo.GetAPIKeyDashboardStats(ctx, 5)
	require.NoError(t, err)
	require.Equal(t, int64(1), stats.TotalRequests)
}
