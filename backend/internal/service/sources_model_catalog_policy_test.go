//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestModelCatalogPolicyFollowsAdmission(t *testing.T) {
	const id int64 = 12
	g := Group{ID: id, Platform: PlatformAnthropic}
	for _, tc := range []struct {
		source string
		names  []string
	}{
		{BillingModelSourceRequested, []string{"priced", "priced[1m]", "rate-large", "wild-case", "wild-model"}},
		{BillingModelSourceChannelMapped, []string{"alias", "alias[1m]", "rate-large", "wild-case", "wild-model"}},
		{BillingModelSourceResponse, []string{"alias", "alias[1m]", "rate-large", "wild-case", "wild-model"}},
		{"", []string{"alias", "alias[1m]", "rate-large", "wild-case", "wild-model"}},
		{BillingModelSourceUpstream, []string{"alias", "alias[1m]", "priced", "priced[1m]", "rate-large", "wild-case", "wild-model", "unknown"}},
	} {
		t.Run(tc.source, func(t *testing.T) {
			ch := plazaPricedChannel(1, "example", []int64{id}, g.Platform, "priced", "RATE-LARGE", "wild-*")
			ch.ModelMapping = map[string]map[string]string{g.Platform: {"alias": "rate-large", "priced": "missing", "wild-*": "rate-large"}}
			ch.BillingModelSource = tc.source
			ch.RestrictModels = true
			input := []string{"alias", "alias[1m]", "priced", "priced[1m]", "rate-large", "wild-case", "wild-model", "unknown"}
			original := append([]string(nil), input...)
			p := plazaCatalogPolicy(&ch, &g)
			require.True(t, p.Restricted())
			require.Equal(t, tc.names, p.Filter(g.Platform, input))
			require.Equal(t, original, input)
			if tc.source != BillingModelSourceUpstream {
				out := p.Filter(g.Platform, []string{"unknown"})
				require.NotNil(t, out)
				require.Empty(t, out)
			}
			require.Nil(t, p.Filter(g.Platform, nil))
		})
	}
}

func TestModelCatalogPolicyFailsClosedOnUnavailableCache(t *testing.T) {
	repo := &mockChannelRepository{listAllFn: func(context.Context) ([]Channel, error) { return nil, errors.New("fixture unavailable") }}
	s := NewChannelService(repo, nil, nil, nil, nil)
	for range 2 {
		_, err := s.modelCatalogPolicy(t.Context(), 1)
		require.Error(t, err)
	}
}

func TestModelCatalogPlazaChannelAndGroupIntersection(t *testing.T) {
	const platform = PlatformOpenAI
	ch := plazaPricedChannel(1, "test", []int64{1, 2, 3, 4}, platform, "mapped", "visible", "other-*")
	ch.RestrictModels = true
	ch.ModelMapping = map[string]map[string]string{platform: {"alias": "mapped", "unpriced": "absent", "hidden": "absent"}}
	groups := []Group{
		{ID: 1, Platform: platform, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"alias", "unpriced"}}},
		{ID: 2, Platform: platform, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"visible", "hidden"}}},
		{ID: 3, Platform: platform, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"unpriced"}}},
		{ID: 4, Platform: platform},
	}
	got, err := newPlazaService([]Channel{ch}, groups, nil).ListGroups(t.Context())
	require.NoError(t, err)
	models := map[int64][]string{}
	for _, group := range got {
		for _, m := range group.Models {
			models[group.ID] = append(models[group.ID], m.Name)
		}
	}
	require.Equal(t, map[int64][]string{1: {"alias"}, 2: {"visible"}, 4: {"alias", "mapped", "visible"}}, models)
	require.Len(t, got, 3)
}

func TestModelCatalogPlazaUpstreamAliasesAndPlatformIsolation(t *testing.T) {
	ch := plazaPricedChannel(1, "test", []int64{7}, PlatformOpenAI, "shared")
	ch.RestrictModels = true
	ch.ModelMapping = map[string]map[string]string{
		PlatformGemini: {"alias": "shared"},
		PlatformOpenAI: {"public": "account-mapped"},
	}
	g := Group{ID: 7, Platform: PlatformComposite}
	for _, tc := range []struct {
		source string
		count  int
	}{
		{BillingModelSourceChannelMapped, 1}, {BillingModelSourceRequested, 1}, {BillingModelSourceUpstream, 3},
	} {
		ch.BillingModelSource = tc.source
		groups, err := newPlazaService([]Channel{ch}, []Group{g}, nil).ListGroups(t.Context())
		require.NoError(t, err)
		require.Len(t, groups, 1)
		require.Len(t, groups[0].Models, tc.count)
		if tc.count == 1 {
			require.Equal(t, "shared", groups[0].Models[0].Name)
			require.Equal(t, PlatformOpenAI, groups[0].Models[0].Platform)
		}
	}
}

func TestModelCatalogAvailableOnlyIncludesGrantedGroups(t *testing.T) {
	ch := plazaPricedChannel(1, "catalog", []int64{1, 2, 3}, PlatformOpenAI, "priced", "other")
	ch.RestrictModels = true
	ch.ModelMapping = map[string]map[string]string{PlatformOpenAI: {"alias": "priced", "no-price": "missing"}, PlatformGemini: {"alias": "priced"}}
	ch.ModelPricing = append(ch.ModelPricing, ChannelModelPricing{Platform: PlatformGemini, Models: []string{"gemini-public"}})
	g1 := Group{ID: 1, Platform: PlatformOpenAI, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"alias", "no-price"}}}
	g2 := Group{ID: 2, Platform: PlatformOpenAI, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"other"}}}
	g3 := Group{ID: 3, Platform: PlatformComposite, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"alias", "gemini-*"}}}
	inactive := ch
	inactive.Status = StatusDisabled
	// The group snapshot was already obtained by the API key permission check.
	repo := &stubGroupRepoForAvailable{listActiveErr: errors.New("redundant group query")}
	svc := newAvailableChannelService([]Channel{ch, inactive}, repo)
	for _, tc := range []struct {
		groups []Group
		want   []string
	}{
		{nil, nil}, {[]Group{{ID: 7, Platform: PlatformOpenAI}}, nil},
		{[]Group{g1}, []string{"openai/alias"}},
		{[]Group{g2}, []string{"openai/other"}},
		{[]Group{g1, g2}, []string{"openai/alias", "openai/other"}},
		{[]Group{g3, g1}, []string{"openai/alias", "gemini/gemini-public"}},
		{[]Group{g1}, []string{"openai/alias"}},
	} {
		got, err := svc.ListAvailableForGroups(t.Context(), tc.groups)
		require.NoError(t, err)
		if len(tc.want) == 0 {
			require.Empty(t, got)
			continue
		}
		require.Len(t, got, 1)
		require.Len(t, got[0].Groups, len(tc.groups))
		var names []string
		for _, m := range got[0].SupportedModels {
			names = append(names, m.Platform+"/"+m.Name)
		}
		require.ElementsMatch(t, tc.want, names)
	}
	require.Zero(t, repo.listActiveCalls)
}
