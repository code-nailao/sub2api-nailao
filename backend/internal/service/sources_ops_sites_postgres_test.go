//go:build integration

package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

type sitesTestAccounts struct {
	AccountRepository
	rows []Account
}

func (r sitesTestAccounts) ListAllWithFilters(context.Context, string, string, string, string, int64, string) ([]Account, error) {
	return r.rows, nil
}

func (r sitesTestAccounts) GetByIDs(_ context.Context, ids []int64) ([]*Account, error) {
	var accounts []*Account
	for _, id := range ids {
		for i := range r.rows {
			if r.rows[i].ID == id {
				accounts = append(accounts, &r.rows[i])
			}
		}
	}
	return accounts, nil
}

type sitesTestWalletRegistry struct {
	WalletRegistryRepository
	state WalletRegistry
}

func (r sitesTestWalletRegistry) Read(context.Context) (WalletRegistry, error) { return r.state, nil }

type sitesTestWalletSnapshots struct {
	AccountWalletSnapshotRepository
	rows []AccountWalletSnapshot
}

func (r sitesTestWalletSnapshots) List(context.Context) ([]AccountWalletSnapshot, error) {
	return r.rows, nil
}

type sitesTestWalletSamples struct {
	AccountWalletSamplesRepository
	rows []WalletBalanceSample
}

func (r sitesTestWalletSamples) Since(context.Context, []int64, time.Time) ([]WalletBalanceSample, error) {
	return append([]WalletBalanceSample(nil), r.rows...), nil
}

func TestSourcesOpsSitesPostgres(t *testing.T) {
	ctx := t.Context()
	db := imageBufferPostgres(t)
	schema, err := migrations.FS.ReadFile("311_sources_ops_sites.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.ExecContext(ctx, string(schema))
		require.NoError(t, err)
	}
	checked := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Minute)
	account := Account{
		ID: 1, Name: "First channel", Status: StatusActive, Type: AccountTypeAPIKey, Platform: PlatformOpenAI,
		Credentials: map[string]any{"base_url": "https://first.site.example/v1", "api_key": "synthetic-fixture"}, Schedulable: true,
	}
	accounts := sitesTestAccounts{rows: []Account{
		account, {ID: 2, Name: "Second channel", Status: StatusActive, Schedulable: true},
		{ID: 3, Name: "Third channel", Status: StatusActive, Schedulable: true},
	}}
	const walletID = "sub:site-fixture"
	identity := AccountWalletIdentity(&account)
	registry := sitesTestWalletRegistry{state: WalletRegistry{
		Profiles: map[string]ManagedWallet{walletID: {ID: walletID, Name: "Synthetic wallet", Provider: "sub", RepresentativeID: 1}},
		Members:  map[int64]WalletMember{1: {WalletID: walletID, Identity: identity}},
	}}
	wallets := NewWalletOverviewService(accounts, registry, sitesTestWalletSnapshots{rows: []AccountWalletSnapshot{
		{AccountID: 1, Identity: identity, Value: AccountWallet{Remaining: "0", Unit: "CRED", Status: "ready", CheckedAt: &checked}},
	}}, nil, sitesTestWalletSamples{rows: []WalletBalanceSample{
		{AccountID: 1, Identity: identity, CheckedAt: checked, Unit: "CRED", Remaining: "0"},
		{AccountID: 1, Identity: identity, CheckedAt: checked.Add(-5 * time.Minute), Unit: "CRED", Remaining: "0.01234"},
	}})
	s := &AccountOperationsService{db: db, accounts: accounts}
	page := SourcesOpsSitePagination{Page: 1, Size: 10}
	first := SourcesOpsSiteFields{Origin: "https://first.site.example/", Name: "First site", Category: "Category", Notes: "Test notes"}
	second := SourcesOpsSiteFields{Origin: "https://second.site.example", Name: "Second site"}
	a, err := s.CreateSourcesOpsSite(ctx, first)
	require.NoError(t, err)
	b, err := s.CreateSourcesOpsSite(ctx, second)
	require.NoError(t, err)

	t.Run("catalog endpoints reuse wallet readings and paginate filters", func(t *testing.T) {
		_, err := s.CreateSourcesOpsSite(ctx, SourcesOpsSiteFields{Name: "Duplicate", Origin: "https://FIRST.site.example:443"})
		require.ErrorIs(t, err, ErrSourcesOpsSiteExists)
		list, err := s.ListSourcesOpsSites(ctx, wallets, SourcesOpsSiteFilters{SourcesOpsSitePagination: page, Query: "channel", Category: "Category"})
		require.NoError(t, err)
		require.Equal(t, []string{"Category"}, list.Categories)
		require.Len(t, list.Items, 1)
		require.Empty(t, list.Items[0].Notes)
		require.Equal(t, 1, list.Items[0].WalletCount)
		detail, err := s.GetSourcesOpsSite(ctx, wallets, sourcesOpsSiteKey(a.ID), page, page, 0)
		require.NoError(t, err)
		require.Equal(t, "Test notes", detail.Site.Notes)
		require.Len(t, detail.Wallets.Items, 1)
		require.Equal(t, "0", detail.Wallets.Items[0].Balance.Remaining)
		history, err := s.SourcesOpsSiteHistory(ctx, wallets, sourcesOpsSiteKey(a.ID), SourcesOpsSiteAssetKey{Kind: "wallet", Key: walletID}, SourcesOpsSitePagination{Page: 2, Size: 1})
		require.NoError(t, err)
		require.Equal(t, 2, history.Total)
		require.Equal(t, "0.01234", history.Items[0].Remaining)
		wrongSite, err := s.SourcesOpsSiteHistory(ctx, wallets, sourcesOpsSiteKey(b.ID), SourcesOpsSiteAssetKey{Kind: "wallet", Key: walletID}, page)
		require.NoError(t, err)
		require.Empty(t, wrongSite.Items)
		_, err = s.GetSourcesOpsSite(ctx, wallets, "site:999", page, page, 0)
		require.ErrorIs(t, err, ErrSourcesOpsSiteNotFound)
	})

	t.Run("binding scope and site revision hold under concurrent writes", func(t *testing.T) {
		on, off := true, false
		link := SourcesOpsSiteLinkChange{SourcesOpsSiteAssetKey: SourcesOpsSiteAssetKey{Kind: "wallet", Key: walletID}, Linked: &on}
		start := make(chan struct{})
		var wg sync.WaitGroup
		var errors [2]error
		var sites [2]SourcesOpsSite
		for i, site := range []SourcesOpsSite{a, b} {
			wg.Go(func() {
				<-start
				in := link
				in.Revision = site.Revision
				sites[i], errors[i] = s.ChangeSourcesOpsSiteLink(ctx, wallets, site.ID, in)
			})
		}
		close(start)
		wg.Wait()
		winner, loser := 0, 1
		if errors[0] != nil {
			winner, loser = 1, 0
		}
		require.NoError(t, errors[winner])
		require.ErrorIs(t, errors[loser], ErrSourcesOpsSiteAssetOwned)
		owner := sites[winner]
		other := []SourcesOpsSite{a, b}[loser]
		require.EqualValues(t, 2, owner.Revision)

		link.Linked, link.Revision = &off, other.Revision
		otherAfter, err := s.ChangeSourcesOpsSiteLink(ctx, wallets, other.ID, link)
		require.NoError(t, err)
		require.Equal(t, other.Revision, otherAfter.Revision)
		binding, err := s.ListSourcesOpsSiteAssets(ctx, wallets, SourcesOpsSiteAssetFilters{
			SourcesOpsSitePagination: page, Kind: "wallet", AssignedSiteID: owner.ID,
		})
		require.NoError(t, err)
		require.Len(t, binding.Items, 1)
		require.Equal(t, owner.ID, binding.Items[0].SiteID)

		link.Revision = owner.Revision - 1
		_, err = s.ChangeSourcesOpsSiteLink(ctx, wallets, owner.ID, link)
		require.ErrorIs(t, err, ErrSourcesOpsSiteVersion)
		link.Revision = owner.Revision
		owner, err = s.ChangeSourcesOpsSiteLink(ctx, wallets, owner.ID, link)
		require.NoError(t, err)
		require.EqualValues(t, 3, owner.Revision)

		owner, err = s.UpdateSourcesOpsSite(ctx, owner.ID, SourcesOpsSitePatch{
			SourcesOpsSiteFields: owner.SourcesOpsSiteFields, Revision: owner.Revision, State: "archived",
		})
		require.NoError(t, err)
		link.Revision, link.Linked = owner.Revision, &on
		_, err = s.ChangeSourcesOpsSiteLink(ctx, wallets, owner.ID, link)
		require.ErrorIs(t, err, ErrSourcesOpsSiteArchived)
		_, err = s.UpdateSourcesOpsSite(ctx, owner.ID, SourcesOpsSitePatch{
			SourcesOpsSiteFields: owner.SourcesOpsSiteFields, Revision: owner.Revision, State: "active",
		})
		require.NoError(t, err)
		require.Equal(t, walletID, registry.state.Members[1].WalletID)
	})

	t.Run("notices have independent revisions and site-local history", func(t *testing.T) {
		notice, err := s.SaveSourcesOpsSiteNotice(ctx, a.ID, 0, SourcesOpsSiteNoticeInput{Title: "Internal", Body: "Local announcement"})
		require.NoError(t, err)
		_, err = s.SaveSourcesOpsSiteNotice(ctx, b.ID, notice.ID, SourcesOpsSiteNoticeInput{Title: "Wrong site", Body: "Wrong scope", Revision: notice.Revision})
		require.ErrorIs(t, err, ErrSourcesOpsSiteNotFound)
		_, err = s.SaveSourcesOpsSiteNotice(ctx, a.ID, notice.ID, SourcesOpsSiteNoticeInput{Title: "Changed", Body: "New content", Revision: notice.Revision})
		require.NoError(t, err)
		require.ErrorIs(t, s.DeleteSourcesOpsSiteNotice(ctx, a.ID, notice.ID, notice.Revision), ErrSourcesOpsSiteVersion)
		current, err := s.ListSourcesOpsSiteNotices(ctx, a.ID, page)
		require.NoError(t, err)
		require.Equal(t, "New content", current.Items[0].Body)
		require.ErrorIs(t, s.DeleteSourcesOpsSiteNotice(ctx, b.ID, notice.ID, current.Items[0].Revision), ErrSourcesOpsSiteNotFound)
		require.NoError(t, s.DeleteSourcesOpsSiteNotice(ctx, a.ID, notice.ID, current.Items[0].Revision))
		activity, err := s.ListSourcesOpsSiteActivity(ctx, a.ID, SourcesOpsSitePagination{Page: 1, Size: 2})
		require.NoError(t, err)
		require.Len(t, activity.Items, 2)
		require.Equal(t, "notice_deleted", activity.Items[0].Action)
		require.Equal(t, "notice_updated", activity.Items[1].Action)
	})

	t.Run("import is read-only until apply, tracks review state and rolls back atomically", func(t *testing.T) {
		in := SourcesOpsSiteImport{Sites: []SourcesOpsSiteImportEntry{
			{SourcesOpsSiteFields: SourcesOpsSiteFields{Name: "Imported", Origin: "https://imported.site.example"}, AccountIDs: []int64{2}},
			{SourcesOpsSiteFields: SourcesOpsSiteFields{Name: "Existing", Origin: b.Origin}},
		}}
		out, err := s.PreviewSourcesOpsSiteImport(ctx, wallets, in)
		require.NoError(t, err)
		require.Equal(t, "ready", out[0].Status)
		require.Equal(t, "existing", out[1].Status)
		catalog, err := s.readSourcesOpsSiteCatalog(ctx)
		require.NoError(t, err)
		require.Len(t, catalog.sites, 2)
		require.Empty(t, catalog.owners)

		_, err = s.ApplySourcesOpsSiteImport(ctx, wallets, SourcesOpsSiteImportApply{SourcesOpsSiteImport: in})
		require.ErrorIs(t, err, ErrSourcesOpsSiteImportChanged)
		applied, err := s.ApplySourcesOpsSiteImport(ctx, wallets, SourcesOpsSiteImportApply{SourcesOpsSiteImport: in, Expected: out})
		require.NoError(t, err)
		require.Equal(t, "created", applied[0].Status)
		require.Equal(t, b.ID, applied[1].SiteID)
		_, err = s.ApplySourcesOpsSiteImport(ctx, wallets, SourcesOpsSiteImportApply{SourcesOpsSiteImport: in, Expected: out})
		require.ErrorIs(t, err, ErrSourcesOpsSiteImportChanged)
		bad := SourcesOpsSiteImport{Sites: []SourcesOpsSiteImportEntry{
			{SourcesOpsSiteFields: SourcesOpsSiteFields{Name: "Occupied", Origin: "https://occupied.site.example"}, AccountIDs: []int64{2}},
			{SourcesOpsSiteFields: SourcesOpsSiteFields{Name: "Missing", Origin: "https://missing.site.example"}, AccountIDs: []int64{999}},
		}}
		rejected, err := s.PreviewSourcesOpsSiteImport(ctx, wallets, bad)
		require.NoError(t, err)
		require.Equal(t, "asset_owned", rejected[0].Status)
		require.Equal(t, "asset_missing", rejected[1].Status)

		const broken = `CREATE FUNCTION fail_synthetic_site_import() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
				IF NEW.action = 'site_imported' AND EXISTS (SELECT 1 FROM sources_ops_sites WHERE id = NEW.site_id AND name = 'Interrupt')
				THEN RAISE EXCEPTION 'synthetic transaction failure';
				END IF;
				RETURN NEW;
			END;
		$$;
		CREATE TRIGGER fail_synthetic_site_import BEFORE INSERT ON sources_ops_site_activity
		FOR EACH ROW EXECUTE FUNCTION fail_synthetic_site_import();`
		_, err = db.ExecContext(ctx, broken)
		require.NoError(t, err)
		batch := SourcesOpsSiteImport{Sites: []SourcesOpsSiteImportEntry{
			{SourcesOpsSiteFields: SourcesOpsSiteFields{Name: "Rollback", Origin: "https://a-rollback.site.example"}, AccountIDs: []int64{3}},
			{SourcesOpsSiteFields: SourcesOpsSiteFields{Name: "Interrupt", Origin: "https://b-rollback.site.example"}},
		}}
		ready, err := s.PreviewSourcesOpsSiteImport(ctx, wallets, batch)
		require.NoError(t, err)
		_, err = s.ApplySourcesOpsSiteImport(ctx, wallets, SourcesOpsSiteImportApply{SourcesOpsSiteImport: batch, Expected: ready})
		require.ErrorContains(t, err, "synthetic transaction failure")
		catalog, err = s.readSourcesOpsSiteCatalog(ctx)
		require.NoError(t, err)
		require.Len(t, catalog.sites, 3)
		require.Len(t, catalog.owners, 1)
		require.Equal(t, applied[0].SiteID, catalog.owners[SourcesOpsSiteAssetKey{Kind: "account", Key: "2"}])
	})
}
