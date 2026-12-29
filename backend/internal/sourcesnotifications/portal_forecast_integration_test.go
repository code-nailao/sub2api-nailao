//go:build integration

package sourcesnotifications

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestPortalForecastUnbindPostgres(t *testing.T) {
	db := notificationDB(t)
	ctx := t.Context()
	for _, name := range []string{"250_sources_account_wallet_snapshots.sql", "275_sources_account_wallet_samples.sql"} {
		script, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		execSQL(t, db, string(script))
	}
	execSQL(t, db, "INSERT INTO accounts(id,name,platform,type) VALUES (1,'a','fixture','apikey'),(2,'b','fixture','apikey')")
	repo := repository.NewWalletRegistryRepository(db)
	hist := repository.NewAccountWalletSamplesRepository(db)
	m := &service.WalletManager{Repo: repo, Samples: hist, Accounts: localChannels{}}
	var src service.PortalWalletSource
	require.NoError(t, json.Unmarshal([]byte(`{"id":"src","name":"test","origin":"https://a.invalid","account_id":42,"revision":1,"status":"ok","last_balance":{"account_id":42,"remaining":"100","unit":"USD"}}`), &src))
	src.BalanceConversionID = strings.Repeat("a", 64)
	base := time.Now().UTC().Add(-10 * time.Second)
	syncSource := func(now time.Time, amount int) {
		src.LastBalance.CheckedAt = now
		src.LastBalance.Remaining = fmt.Sprint(amount)
		require.NoError(t, m.SyncPortal(ctx, service.PortalWalletSync{GeneratedAt: time.Now().UTC(), Sources: []service.PortalWalletSource{src}}))
	}
	syncSource(base.Add(-time.Hour), 16)
	for id := int64(1); id <= 2; id++ {
		require.NoError(t, m.BindSource(ctx, id, src.ID, 1, 0, 1))
	}
	for i := 11; i >= 1; i-- {
		syncSource(base.Add(-time.Duration(i)*time.Minute*5), 4+i)
	}
	state, err := repo.Read(ctx)
	require.NoError(t, err)
	w := state.Profiles["new:src"]
	enabled := true
	_, err = m.Save(ctx, 1, 1, service.WalletSettingsInput{ID: w.ID, Name: w.Name, Revision: w.Revision, Provider: "new", SourceID: src.ID, Members: []int64{1, 2}, ConfirmShared: true, RunwayInbox: &enabled})
	require.NoError(t, err)
	syncSource(time.Now().UTC(), 4)
	m.Tick(ctx)
	m.Tick(ctx)
	snapshots := repository.NewAccountWalletSnapshotRepository(db)
	ov, err := service.NewWalletOverviewService(localChannels{}, repo, snapshots, nil, hist).GetBalances(ctx, time.Now().UTC(), 0)
	require.NoError(t, err)
	var tier int
	for _, row := range ov.Rows {
		if row.WalletID == w.ID {
			tier = row.RunwayTier
			require.Len(t, row.Members, 2)
			require.Equal(t, "measured", row.RateSource)
		}
	}
	a := routes(New(db), 3, "admin", "jwt")
	b := routes(New(db), 4, "admin", "jwt")
	inbox := func(staff int) gjson.Result {
		r := a
		if staff == 4 {
			r = b
		}
		res := request(r, "GET", adminPath, "")
		require.Equal(t, 200, res.Code)
		return gjson.Get(res.Body.String(), "data")
	}
	first := inbox(3)
	require.Equal(t, int64(1), first.Get("total").Int())
	require.Equal(t, int64(tier), first.Get("items.0.tier").Int())
	require.Equal(t, 200, request(a, "POST", adminPath+"/read", selectIDs(t, first.Get("items.0.id").Str)).Code)
	require.Zero(t, inbox(3).Get("unread").Int())
	require.Equal(t, int64(1), inbox(4).Get("unread").Int())
	syncSource(time.Now().UTC(), 0)
	m.Tick(ctx)
	require.Zero(t, inbox(4).Get("total").Int())
	state, err = repo.Read(ctx)
	require.NoError(t, err)
	require.Zero(t, state.Profiles[w.ID].Runway.Tier)
	require.Equal(t, tier, state.Profiles[w.ID].Runway.LastTier)
	for id := int64(1); id <= 2; id++ {
		state, err = repo.Read(ctx)
		require.NoError(t, err)
		require.NoError(t, m.BindSource(ctx, id, "", 0, state.Members[id].Revision, 1))
	}
	m.Tick(ctx)
	state, err = repo.Read(ctx)
	require.NoError(t, err)
	w = state.Profiles["new:src"]
	require.False(t, w.RunwayInbox)
	require.Nil(t, w.Runway)
	require.Zero(t, inbox(4).Get("total").Int())
	execSQL(t, db, "INSERT INTO sources_account_wallet_snapshots(account_id,identity,lease_until) VALUES(1,'fixture',now()+interval '1 minute'),(2,'fixture',null)")
	list, err := snapshots.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 2)
	for _, s := range list {
		require.Equal(t, s.AccountID == 1, s.InFlight)
	}
}
