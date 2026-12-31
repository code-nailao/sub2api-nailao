//go:build integration

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
	hub "sources.local/modelhub"
)

type hubCatalogTestAccount struct {
	AccountRepository
	a       *Account
	readErr error
}

func (r *hubCatalogTestAccount) GetByID(_ context.Context, id int64) (*Account, error) {
	if r.a.ID != id {
		return nil, ErrAccountNotFound
	}
	return r.a, r.readErr
}

func (r *hubCatalogTestAccount) GetByIDs(_ context.Context, _ []int64) ([]*Account, error) {
	return []*Account{r.a}, r.readErr
}

type hubCatalogTestGroup struct {
	GroupRepository
	group *Group
}

func (r hubCatalogTestGroup) GetByIDLite(_ context.Context, id int64) (*Group, error) {
	if r.group.ID != id {
		return nil, ErrGroupNotFound
	}
	return r.group, nil
}

type hubCatalogTestPages struct {
	HTTPUpstream
	count   int
	body    string
	offline bool
}

func (p *hubCatalogTestPages) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	if req.Method != http.MethodGet || req.Body != nil || p.offline {
		return nil, errors.New("fixture read failed")
	}
	p.count++
	body := `{"data":[]}`
	if req.URL.Path == "/api/v1/models" {
		body = p.body
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestModelHubCatalogPostgres(t *testing.T) {
	db, ctx := imageBufferPostgres(t), t.Context()
	_, err := db.ExecContext(ctx, `CREATE TABLE groups (id BIGINT PRIMARY KEY); INSERT INTO groups VALUES (1)`)
	require.NoError(t, err)
	raw, err := migrations.FS.ReadFile("321_sources_model_hub_catalog.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.ExecContext(ctx, string(raw))
		require.NoError(t, err)
	}
	const offer = `{"data":[{"id":"fixture/model","architecture":{"input_modalities":["text"],"output_modalities":["text"]},
        "endpoints":["/api/v1/chat/completions"],"context_length":128,"pricing":{"prompt":"1","private":"hidden"}}]}`
	group := &Group{ID: 1, Platform: PlatformOpenAI, Name: "Demo", Status: StatusActive, SubscriptionType: SubscriptionTypeStandard}
	account := &Account{ID: 2, GroupIDs: []int64{group.ID}, Status: StatusActive, Platform: group.Platform, Type: AccountTypeAPIKey,
		Schedulable: true, Credentials: map[string]any{"base_url": "https://fixture.invalid/api/v1", "api_key": "SYNTHETIC"}}
	accounts := &hubCatalogTestAccount{a: account}
	channels := &ChannelService{groupRepo: hubCatalogTestGroup{group: group}}
	channels.cache.Store(populateChannelCache(nil, nil))
	pages := &hubCatalogTestPages{body: offer}
	binding := HubBinding{GroupID: group.ID, AccountIDs: []int64{account.ID}}
	m := &ModelHub{db: db, bindings: map[int64]HubBinding{group.ID: binding}, gateway: &OpenAIGatewayService{
		accountRepo: accounts, channelService: channels, httpUpstream: pages,
	}}
	visible := func(n int) *hub.Public {
		t.Helper()
		v, err := m.Visible(ctx, group.ID)
		require.NoError(t, err)
		require.NotNil(t, v)
		require.NotNil(t, v.Models)
		require.Len(t, v.Models, n)
		return v
	}
	visible(0)
	out, err := m.HubCatalogs(ctx)
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Zero(t, out[0].Revision)
	require.Zero(t, pages.count, "listing must not trigger discovery")
	snapshot, err := m.SyncHubCatalog(ctx, group.ID)
	require.NoError(t, err)
	require.Len(t, snapshot.Models, 1)
	require.True(t, snapshot.Paused)
	require.NotContains(t, snapshot.Models[0].Pricing, "_digest")
	require.Equal(t, len(hub.CatalogPaths()), pages.count)
	visible(0)

	edits := snapshot.Models
	edits[0].Enabled, edits[0].Verified, edits[0].MaxCost = true, true, "1"
	edits[0].Params.MaxInput = 64
	edits[0].Pricing = nil
	updated, err := m.SaveHubCatalog(ctx, group.ID, snapshot.Revision, false, edits)
	require.NoError(t, err)
	require.True(t, updated.SyncedAt.Equal(snapshot.SyncedAt))
	require.Equal(t, "1", updated.Models[0].Pricing["prompt"])
	require.Equal(t, 128, updated.Models[0].DiscoveredParams.MaxInput)
	projected := visible(1).Models[0]
	require.Nil(t, projected.DiscoveredParams)
	require.Equal(t, 64, projected.Params.MaxInput)
	require.Equal(t, map[string]string{"prompt": ""}, projected.Pricing)
	require.Empty(t, projected.ReferencePrices)
	quoted, err := m.VisibleForPlaza(ctx, group.ID, 0.5)
	require.NoError(t, err)
	require.Len(t, quoted.Models, 1)
	require.Equal(t, map[string]string{"prompt": ""}, quoted.Models[0].Pricing)
	require.Equal(t, []hub.ReferencePrice{{
		Unit: "million_tokens", Variant: "input", USD: "1000000", Credit: "500000",
	}}, quoted.Models[0].ReferencePrices)
	require.Empty(t, visible(1).Models[0].ReferencePrices)
	_, err = m.SaveHubCatalog(ctx, group.ID, snapshot.Revision, true, edits)
	require.ErrorIs(t, err, errHubCatalogChanged)
	visible(1)

	// A stale writer cannot undo a pause. Exercise a real concurrent UPDATE,
	// independent of when either goroutine reads its starting revision.
	outcomes := make(chan error, 2)
	for range 2 {
		go func() { _, err := m.SaveHubCatalog(ctx, group.ID, updated.Revision, true, edits); outcomes <- err }()
	}
	a, b := <-outcomes, <-outcomes
	require.True(t, a == nil && errors.Is(b, errHubCatalogChanged) || b == nil && errors.Is(a, errHubCatalogChanged))
	visible(0)
	updated, err = m.SaveHubCatalog(ctx, group.ID, updated.Revision+1, false, edits)
	require.NoError(t, err)
	visible(1)

	group.ModelAllowlist = GroupModelAllowlist{Enabled: true, Models: []string{"fixture/other"}}
	visible(0)
	group.ModelAllowlist.Models = []string{"fixture/*"}
	account.Credentials["model_mapping"] = map[string]any{"*": "*"}
	visible(0)
	account.Credentials["model_mapping"] = map[string]any{"fixture/model": "fixture/alias"}
	visible(0)
	account.Credentials["model_mapping"] = map[string]any{"fixture/model": "fixture/model"}
	visible(1)
	account.Schedulable = false
	visible(0)
	account.Schedulable = true
	account.Credentials["api_key"] = "REPLACEMENT"
	visible(0)
	account.Credentials["api_key"] = "SYNTHETIC"
	accounts.readErr = errors.New("private read error")
	failed, err := m.Visible(ctx, group.ID)
	require.ErrorIs(t, err, errHubCatalogUnavailable)
	require.NotContains(t, err.Error(), accounts.readErr.Error())
	require.Empty(t, failed.Models)
	accounts.readErr = nil

	pages.offline = true
	m.SyncAll(ctx)
	visible(1)
	out, err = m.HubCatalogs(ctx)
	require.NoError(t, err)
	require.Equal(t, updated.Revision, out[0].Revision)
	require.True(t, updated.SyncedAt.Equal(out[0].SyncedAt))
	_, err = db.ExecContext(ctx, `UPDATE sources_model_hub_catalog SET synced_at=$1`, time.Now().Add(-hubCatalogLifetime))
	require.NoError(t, err)
	visible(0)
	pages.offline = false
	m.SyncAll(ctx)
	visible(1)
	pages.body = strings.Replace(offer, `"prompt":"1"`, `"prompt":"2"`, 1)
	updated, err = m.SyncHubCatalog(ctx, group.ID)
	require.NoError(t, err)
	require.False(t, updated.Models[0].Verified)
	require.False(t, updated.Models[0].Enabled)
	visible(0)

	updated, err = m.SaveHubCatalog(ctx, group.ID, updated.Revision, false, edits)
	require.NoError(t, err)
	require.Equal(t, "2", updated.Models[0].Pricing["prompt"])
	visible(1)
	pages.body = `{"data":[]}`
	updated, err = m.SyncHubCatalog(ctx, group.ID)
	require.NoError(t, err)
	require.False(t, updated.Models[0].Available)
	visible(0)
	pages.body = offer
	m.SyncAll(ctx)
	visible(0)
	_, err = db.ExecContext(ctx, `UPDATE sources_model_hub_catalog SET models='{}'::jsonb`)
	require.NoError(t, err)
	failed, err = m.Visible(ctx, group.ID)
	require.ErrorIs(t, err, errHubCatalogUnavailable)
	require.Empty(t, failed.Models)
}
