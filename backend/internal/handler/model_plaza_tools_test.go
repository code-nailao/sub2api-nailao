//go:build unit

package handler

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestToModelPlazaGroupDTO_ToolPriceWhitelistAndNoMultipliers(t *testing.T) {
	g := service.PlazaGroup{
		ID: 10, Platform: service.PlatformDeepseek, RateMultiplier: 7,
		PeakRateEnabled: true, PeakRateMultiplier: 9,
		ToolPricing: []service.PlazaToolPricing{
			{Tool: "search", Price: 2, Unit: "per_1k_requests", Currency: "CNY"},
			{Tool: "asr", Price: 0, Unit: "per_hour", Currency: "CNY"},
		},
	}
	raw, err := json.Marshal(toModelPlazaGroupDTO(&g, map[int64]float64{10: 0.5}))
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(raw, &decoded))
	require.Equal(t, []any{
		map[string]any{"tool": "search", "price": float64(2), "unit": "per_1k_requests", "currency": "CNY"},
		map[string]any{"tool": "asr", "price": float64(0), "unit": "per_hour", "currency": "CNY"},
	}, decoded["tool_pricing"], "tool output has only public fields and keeps final prices, including zero")
	require.Equal(t, []any{}, decoded["models"], "tools-only groups keep the existing models array contract")
	for _, forbidden := range []string{"account_id", "supplier", "auto_inject", "deepseek_tools", "credentials"} {
		require.NotContains(t, string(raw), forbidden)
	}
	g.ToolPricing = nil
	raw, err = json.Marshal(toModelPlazaGroupDTO(&g, nil))
	require.NoError(t, err)
	require.NotContains(t, string(raw), "tool_pricing", "existing groups without tools retain their JSON shape")
}

func TestFilterPlazaVisibleGroups_ToolsUseExistingGroupVisibility(t *testing.T) {
	price := []service.PlazaToolPricing{{Tool: "ocr", Price: 4, Unit: "per_1k_pages", Currency: "CNY"}}
	groups := []service.PlazaGroup{
		{ID: 1, Name: "public-tools", ToolPricing: price},
		{ID: 2, Name: "exclusive-tools", IsExclusive: true, ToolPricing: price},
	}
	for _, tt := range []struct {
		name       string
		allowed    map[int64]struct{}
		restricted bool
		want       []int64
	}{
		{name: "anonymous", want: []int64{1}},
		{name: "ungranted", allowed: map[int64]struct{}{}, want: []int64{1}},
		{name: "granted", allowed: map[int64]struct{}{2: {}}, want: []int64{1, 2}},
		{name: "restricted", allowed: map[int64]struct{}{2: {}}, restricted: true, want: []int64{2}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			visible := filterPlazaVisibleGroups(groups, tt.allowed, tt.restricted)
			dtos := toLocalizedModelPlazaGroups(visible, nil, "en")
			ids := make([]int64, 0, len(dtos))
			for _, dto := range dtos {
				ids = append(ids, dto.ID)
				require.Len(t, dto.ToolPricing, 1)
			}
			require.Equal(t, tt.want, ids)
		})
	}
}

func TestToModelPlazaGroupDTO_DeepSeekGroupToolRate(t *testing.T) {
	base := 6.0
	group := service.PlazaGroup{ID: 10, Platform: service.PlatformDeepseek, RateMultiplier: 2,
		ToolPricing: []service.PlazaToolPricing{{Tool: "search", Unit: "per_1k_requests", Currency: "CNY", BasePrice: &base, Price: 12}}}
	for _, tc := range []struct {
		rates       map[int64]float64
		rate, price float64
	}{
		{nil, 2, 12}, {map[int64]float64{10: .5}, .5, 3}, {map[int64]float64{10: 0}, 0, 0}, {map[int64]float64{11: 3}, 2, 12},
	} {
		out := toModelPlazaGroupDTO(&group, tc.rates)
		require.Empty(t, out.Models)
		require.Len(t, out.ToolPricing, 1)
		tool := out.ToolPricing[0]
		require.Equal(t, tc.price, tool.Price)
		require.Equal(t, tc.rate, *tool.RateMultiplier)
		require.Equal(t, base, *tool.BasePrice)
		require.Equal(t, 12., group.ToolPricing[0].Price)
	}
}
