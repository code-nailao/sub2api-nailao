//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAdminDashboardUsageIncludesLiveAndDeletedHistory(t *testing.T) {
	ctx := context.Background()
	tx := testEntTx(t)
	client := tx.Client()
	repo := newUsageLogRepositoryWithSQL(client, tx)

	// The stored times span both occurrences of 01:00 in this timezone.
	_, err := tx.ExecContext(ctx, `SET LOCAL TIME ZONE 'America/New_York'`)
	require.NoError(t, err)
	start := time.Date(2025, 11, 2, 5, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)
	secondHour := start.Add(time.Hour)
	top := mustCreateUser(t, client, &service.User{Email: "trend-top@example.test", Username: "top"})
	other := mustCreateUser(t, client, &service.User{Email: "trend-other@example.test", Username: "other"})
	topKey := mustCreateApiKey(t, client, &service.APIKey{UserID: top.ID, Key: "fixture-dashboard-top"})
	otherKey := mustCreateApiKey(t, client, &service.APIKey{UserID: other.ID, Key: "fixture-dashboard-other"})
	account := mustCreateAccount(t, client, &service.Account{Name: "dashboard-history-fixture"})

	// A single live row exceeds 32 bits when its token columns are added.
	const liveTopInput, topTokens = 2_147_483_647, 2_147_483_647 + 50
	live := &service.UsageLog{
		UserID: top.ID, APIKeyID: topKey.ID, AccountID: account.ID, RequestID: "fixture-dashboard-live-top",
		Model: "fallback", InputTokens: liveTopInput, OutputTokens: 10, CacheCreationTokens: 1, CacheReadTokens: 3,
		TotalCost: 2.5, ActualCost: 1.25, CreatedAt: start,
	}
	_, err = repo.Create(ctx, live)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `UPDATE usage_logs SET requested_model = ' requested-one ', upstream_model = '  ',
		account_stats_cost = 3, account_rate_multiplier = 0.5 WHERE id = $1`, live.ID)
	require.NoError(t, err)
	liveOther := &service.UsageLog{
		UserID: other.ID, APIKeyID: otherKey.ID, AccountID: account.ID, RequestID: "fixture-dashboard-live-other",
		Model: "fallback", InputTokens: 40, TotalCost: 1, ActualCost: 0.5, CreatedAt: secondHour,
	}
	_, err = repo.Create(ctx, liveOther)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `UPDATE usage_logs SET requested_model = NULL, upstream_model = ' provider-two ',
		account_stats_cost = NULL, account_rate_multiplier = NULL WHERE id = $1`, liveOther.ID)
	require.NoError(t, err)
	outside := *liveOther
	outside.ID, outside.RequestID, outside.CreatedAt = 0, "fixture-dashboard-outside", end
	_, err = repo.Create(ctx, &outside)
	require.NoError(t, err)

	const removedUserID = -1 // no foreign key on retained history
	_, err = tx.ExecContext(ctx, `INSERT INTO usage_cleanup_user_hourly
		(bucket_start, sub_bucket_start, user_id, requests, input_tokens, output_tokens,
		cache_creation_tokens, cache_read_tokens, total_cost, actual_cost) VALUES
		($1, $2, $3, 2, 20, 10, 3, 3, 3.5, 2.75),
		($1, $4, $5, 3, 30, 0, 0, 0, 12, 9),
		($6, $6, $3, 100, 500, 0, 0, 0, 50, 50)`,
		secondHour, secondHour.Add(15*time.Minute), top.ID, secondHour.Add(30*time.Minute), removedUserID, end)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `INSERT INTO usage_cleanup_model_hourly
		(bucket_start, sub_bucket_start, model_source, model_name, requests, input_tokens,
		output_tokens, cache_creation_tokens, cache_read_tokens, total_cost, actual_cost, account_cost)
		SELECT $1::timestamptz, $2::timestamptz, model_source, model_name, 2, 20, 10, 3, 3, 3.5, 2.75, 2
		FROM (VALUES ('requested', 'requested-one'), ('upstream', 'fallback'), ('mapping', 'requested-one -> fallback'))
		AS u(model_source, model_name)
		UNION ALL SELECT $1, $3, 'requested', 'history-only', 3, 30, 0, 0, 0, 12, 9, 9
		UNION ALL SELECT $4::timestamptz, $4, 'requested', 'requested-one', 100, 500, 0, 0, 0, 50, 50, 50`,
		secondHour, secondHour.Add(15*time.Minute), secondHour.Add(30*time.Minute), end)
	require.NoError(t, err)

	t.Run("model dimensions and half-open bounds", func(t *testing.T) {
		combined := ModelStat{
			Requests: 3, InputTokens: liveTopInput + 20, OutputTokens: 20, CacheCreationTokens: 4, CacheReadTokens: 6,
			TotalTokens: topTokens, Cost: 6, ActualCost: 4, AccountCost: 3.5,
		}
		for _, tc := range []struct{ source, first, second string }{
			{usagestats.ModelSourceRequested, "requested-one", "fallback"},
			{usagestats.ModelSourceUpstream, "fallback", "provider-two"},
			{usagestats.ModelSourceMapping, "requested-one -> fallback", "fallback -> provider-two"},
			{"invalid", "requested-one", "fallback"},
		} {
			t.Run(tc.source, func(t *testing.T) {
				combined.Model = tc.first
				want := []ModelStat{combined, {Model: tc.second, Requests: 1, InputTokens: 40, TotalTokens: 40, Cost: 1, ActualCost: 0.5, AccountCost: 1}}
				if tc.source == usagestats.ModelSourceRequested || tc.source == "invalid" {
					want = append(want, ModelStat{Model: "history-only", Requests: 3, InputTokens: 30, TotalTokens: 30, Cost: 12, ActualCost: 9, AccountCost: 9})
				}
				got, err := repo.GetModelStatsWithFiltersBySource(ctx, start, end, 0, 0, 0, 0, nil, nil, nil, tc.source)
				require.NoError(t, err)
				require.Equal(t, want, got)
			})
		}
	})

	t.Run("ranking totals include users outside limit", func(t *testing.T) {
		want := &UserSpendingRankingResponse{Ranking: []UserSpendingRankingItem{
			{UserID: removedUserID, ActualCost: 9, Requests: 3, Tokens: 30},
			{UserID: top.ID, Email: top.Email, Username: top.Username, ActualCost: 4, Requests: 3, Tokens: topTokens},
		}, TotalActualCost: 13.5, TotalRequests: 7, TotalTokens: topTokens + 70}
		// Cover both the short-window view and the longer query that merges
		// live and retained per-user totals. Both exclude rows at end.
		for _, from := range []time.Time{start, end.Add(-48 * time.Hour)} {
			got, err := repo.GetUserSpendingRanking(ctx, from, end, 2)
			require.NoError(t, err)
			require.Equal(t, want, got)
		}
	})

	t.Run("trend uses merged local hour and keeps both ranking modes", func(t *testing.T) {
		wantTop := UserUsageTrendPoint{
			Date: "2025-11-02 01:00", UserID: top.ID, Email: top.Email, Username: top.Username,
			Requests: 3, Tokens: topTokens, Cost: 6, ActualCost: 4,
		}
		got, err := repo.GetUserUsageTrend(ctx, start, end, "hour", 1, "tokens")
		require.NoError(t, err)
		require.Equal(t, []UserUsageTrendPoint{wantTop}, got)

		for _, tc := range []struct{ unit, label string }{{"week", "2025-44"}, {"month", "2025-11"}, {"invalid", "2025-11-02"}} {
			got, err := repo.GetUserUsageTrend(ctx, start, end, tc.unit, 1, "actual_cost")
			require.NoError(t, err)
			require.Equal(t, []UserUsageTrendPoint{{Date: tc.label, UserID: removedUserID, Requests: 3, Tokens: 30, Cost: 12, ActualCost: 9}}, got)
		}

		// Larger limits maintain the previous semi-join and return the same rows.
		got, err = repo.GetUserUsageTrend(ctx, start, end, "hour", 100, "tokens")
		require.NoError(t, err)
		require.Equal(t, []UserUsageTrendPoint{
			wantTop,
			{Date: wantTop.Date, UserID: other.ID, Email: other.Email, Username: other.Username, Requests: 1, Tokens: 40, Cost: 1, ActualCost: 0.5},
			{Date: wantTop.Date, UserID: removedUserID, Requests: 3, Tokens: 30, Cost: 12, ActualCost: 9},
		}, got)
	})
}
