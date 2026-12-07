//go:build integration

package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestWalletOverviewHourlyCostsUseExactRollingBounds(t *testing.T) {
	ctx := t.Context()
	tx := testEntTx(t)
	client := tx.Client()
	repo := newUsageLogRepositoryWithSQL(client, tx)
	user := mustCreateUser(t, client, &service.User{Email: "rolling-window@example.invalid"})
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID, Name: "rolling-window"})
	account := mustCreateAccount(t, client, &service.Account{Name: "rolling-window"})
	other := mustCreateAccount(t, client, &service.Account{Name: "outside-selected-accounts"})

	// Like a request at hh:05, this rolling hour spans two calendar hours.
	end := time.Now().UTC().Truncate(time.Hour).Add(5 * time.Minute)
	start := end.Add(-time.Hour)
	wideStart := end.Add(-72 * time.Hour)
	for _, fixture := range []struct {
		accountID  int64
		at         time.Time
		cost       float64
		accountFee *float64
		multiplier *float64
	}{
		{account.ID, start.Add(-time.Microsecond), 100, nil, nil},
		{account.ID, start, 2, nil, nil},
		{account.ID, start.Add(30 * time.Minute), 100, new(float64(3)), new(float64(2))},
		{account.ID, end.Add(-time.Microsecond), 5, nil, nil},
		{account.ID, end, 100, nil, nil},
		{account.ID, end.Add(time.Microsecond), 100, nil, nil},
		{other.ID, start, 100, nil, nil},
	} {
		_, err := repo.Create(ctx, &service.UsageLog{UserID: user.ID, APIKeyID: key.ID, AccountID: fixture.accountID,
			Model: "fixture-model", TotalCost: fixture.cost, AccountStatsCost: fixture.accountFee,
			AccountRateMultiplier: fixture.multiplier, CreatedAt: fixture.at})
		require.NoError(t, err)
	}

	rows, err := repo.GetAccountHourlyCosts(ctx, []int64{account.ID}, wideStart, end)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.True(t, start.Add(-time.Hour).Equal(rows[0].Bucket))
	require.Equal(t, 100.0, rows[0].Cost)
	require.EqualValues(t, 1, rows[0].Requests)
	require.Equal(t, account.ID, rows[1].AccountID)
	require.True(t, start.Equal(rows[1].Bucket))
	require.Equal(t, 13.0, rows[1].Cost, "The final bucket includes the whole rolling hour, not the current calendar hour")
	require.EqualValues(t, 3, rows[1].Requests)
}
