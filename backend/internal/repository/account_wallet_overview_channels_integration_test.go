//go:build integration

package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestWalletOverviewChannelMetricsProjectionMatchesFullAccounts(t *testing.T) {
	ctx := t.Context()
	tx := testEntTx(t)
	client := tx.Client()
	repo := newAccountRepositoryWithSQL(client, tx, nil)
	create := func(name string, key any) *service.Account {
		return mustCreateAccount(t, client, &service.Account{
			Name: name, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"api_key": key},
		})
	}
	regular := create("regular", "fixture")
	dedicated := mustCreateAccount(t, client, &service.Account{
		Name: "dedicated", Type: service.AccountTypeAPIKey, Concurrency: 9,
		Extra: map[string]any{service.AccountWalletConfigExtraKey: map[string]any{"query_key_encrypted": "fixture"}},
	})
	child := mustCreateAccount(t, client, &service.Account{
		Name: "child", Type: service.AccountTypeAPIKey, Credentials: regular.Credentials,
		ParentAccountID: &regular.ID, QuotaDimension: service.QuotaDimensionSpark,
	})
	unsupported := mustCreateAccount(t, client, &service.Account{
		Name: "unsupported", Platform: service.PlatformAntigravity, Type: service.AccountTypeAPIKey, Credentials: regular.Credentials,
	})
	deleted := create("deleted", "fixture")
	require.NoError(t, client.Account.UpdateOneID(deleted.ID).SetDeletedAt(time.Now()).Exec(ctx))
	legacy := create("legacy", 123)
	invalid := create("invalid", true)
	ids := []int64{dedicated.ID, child.ID, regular.ID, unsupported.ID, deleted.ID, invalid.ID, legacy.ID, regular.ID}

	// Wrapping only the base interface exercises the legacy GetByIDs reader.
	full := struct{ service.AccountRepository }{repo}
	now := time.Now()
	before, err := service.NewWalletOverviewService(full, nil, nil, nil, nil).GetChannels(ctx, now, ids, false, nil)
	require.NoError(t, err)
	after, err := service.NewWalletOverviewService(repo, nil, nil, nil, nil).GetChannels(ctx, now, ids, false, nil)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Equal(t, []service.WalletOverviewChannel{
		{AccountID: dedicated.ID, Concurrency: dedicated.Concurrency},
		{AccountID: regular.ID, Concurrency: regular.Concurrency},
		{AccountID: legacy.ID, Concurrency: legacy.Concurrency},
	}, after.Channels)

	rows, err := repo.GetWalletOverviewAccounts(ctx, []int64{regular.ID, deleted.ID})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, regular.ID, rows[0].ID)
	require.Empty(t, rows[0].Name)
	require.Empty(t, rows[0].Status)
}

func TestWalletOverviewChannelMetricsUseNativePostgresAndRedis(t *testing.T) {
	ctx := t.Context()
	tx := testEntTx(t)
	client := tx.Client()
	usage := newUsageLogRepositoryWithSQL(client, tx)
	accounts := newAccountRepositoryWithSQL(client, tx, nil)
	cache := NewConcurrencyCache(testRedis(t), 15, 0)
	concurrency := service.NewConcurrencyService(cache)
	svc := service.NewWalletOverviewService(accounts, nil, nil, usage, nil)

	user := mustCreateUser(t, client, &service.User{Email: "channel-window@example.invalid"})
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID, Name: "fixture-caller"})
	account := mustCreateAccount(t, client, &service.Account{Name: "fixture-channel", Type: service.AccountTypeAPIKey,
		Concurrency: 8, Credentials: map[string]any{"api_key": "fixture-key"}})
	noUsage := mustCreateAccount(t, client, &service.Account{Name: "fixture-idle", Type: service.AccountTypeAPIKey,
		Concurrency: 12, Credentials: map[string]any{"api_key": "fixture-idle-key"}})
	ignored := mustCreateAccount(t, client, &service.Account{Name: "fixture-ignored"})

	for _, lease := range []string{"fixture-request-1", "fixture-request-2"} {
		ok, err := cache.AcquireAccountSlot(ctx, account.ID, account.Concurrency, lease)
		require.NoError(t, err)
		require.True(t, ok)
	}

	// The integration process pins the server day to UTC.
	windowStart := time.Date(2030, 6, 2, 0, 0, 0, 0, time.UTC)
	for _, fixture := range []struct {
		accountID int64
		at        time.Time
		fee       float64
		standard  float64
		user      float64
	}{
		{account.ID, windowStart.Add(-time.Second), 100, 100, 100},
		{account.ID, windowStart, 2, 3, 1},
		{account.ID, windowStart.Add(time.Hour), 1, 4, 2},
		{ignored.ID, windowStart, 100, 100, 100},
	} {
		_, err := usage.Create(ctx, &service.UsageLog{
			UserID: user.ID, APIKeyID: key.ID, AccountID: fixture.accountID, Model: "fixture-model",
			InputTokens: 6, OutputTokens: 2, CacheReadTokens: 1, CacheCreationTokens: 1,
			TotalCost: fixture.standard, ActualCost: fixture.user, AccountStatsCost: &fixture.fee,
			AccountRateMultiplier: new(float64(2)), CreatedAt: fixture.at,
		})
		require.NoError(t, err)
	}

	readAt := windowStart.Add(2 * time.Hour)
	data, err := svc.GetChannels(ctx, readAt, []int64{account.ID, noUsage.ID, account.ID, ignored.ID}, true, concurrency)
	require.NoError(t, err)
	require.Equal(t, windowStart, data.WindowStart)
	require.Equal(t, readAt, data.WindowEnd)
	require.Equal(t, "UTC", data.Timezone)
	require.False(t, data.ConcurrencyError)
	require.Equal(t, []service.WalletOverviewChannel{
		{AccountID: account.ID, Concurrency: 8, CurrentConcurrency: new(int(2)), Usage: &usagestats.AccountStats{
			Requests: 2, Tokens: 20, Cost: 6, StandardCost: 7, UserCost: 3,
		}},
		{AccountID: noUsage.ID, Concurrency: 12, CurrentConcurrency: new(int(0)), Usage: &usagestats.AccountStats{}},
	}, data.Channels)
}
