//go:build unit

package service

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func plazaToolTestGroup() Group {
	return Group{
		ID: 10, Name: "tools", Platform: PlatformDeepseek,
		SubscriptionType: SubscriptionTypeStandard,
		RateMultiplier:   7, PeakRateEnabled: true, PeakRateMultiplier: 9,
		SearchPricePer1k: testPtrFloat64(2),
		DeepSeekTools: DeepSeekToolsConfig{
			Enabled: true, FetchPricePer1K: testPtrFloat64(3),
			OCRPricePer1KPages: testPtrFloat64(4),
			ASRPricePerHour:    testPtrFloat64(5), TTSPricePer10KChars: testPtrFloat64(6),
		},
	}
}

func TestListPlazaGroups_ToolPricesMatchFixedBilling(t *testing.T) {
	group := plazaToolTestGroup()
	groups, err := newPlazaService(nil, []Group{group}, nil).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, groups, 1, "a tools-only group must remain discoverable")
	require.Empty(t, groups[0].Models, "tools are not fabricated token models")
	expected := []PlazaToolPricing{
		{Tool: DeepSeekToolSearch, Price: 2, Unit: "per_1k_requests", Currency: "CNY"},
		{Tool: DeepSeekToolFetch, Price: 3, Unit: "per_1k_requests", Currency: "CNY"},
		{Tool: DeepSeekToolOCR, Price: 4, Unit: "per_1k_pages", Currency: "CNY"},
		{Tool: DeepSeekToolASR, Price: 5, Unit: "per_hour", Currency: "CNY"},
		{Tool: DeepSeekToolTTS, Price: 6, Unit: "per_10k_chars", Currency: "CNY"},
	}
	require.Equal(t, expected, groups[0].ToolPricing)
	units := map[string]int{"per_1k_requests": 1000, "per_1k_pages": 1000, "per_hour": 3600, "per_10k_chars": 10000}
	for _, price := range groups[0].ToolPricing {
		charge, offered := DeepSeekToolEstimate(&group, &DeepSeekToolRequest{
			Operation: price.Tool, EstimateUnits: units[price.Unit],
		})
		require.True(t, offered)
		require.Equal(t, price.Price, charge, "%s public price must match fixed billing without group or peak multipliers", price.Tool)
	}
	*group.DeepSeekTools.ASRPricePerHour = 8
	require.Equal(t, expected, groups[0].ToolPricing, "public prices must be copied, not alias configuration pointers")
}

func TestPlazaToolPricing_EligibilityAndOptionalPrices(t *testing.T) {
	for _, tt := range []struct {
		name string
		edit func(*Group)
	}{
		{"disabled", func(g *Group) { g.DeepSeekTools.Enabled = false }},
		{"other platform", func(g *Group) { g.Platform = PlatformOpenAI }},
		{"subscription", func(g *Group) { g.SubscriptionType = SubscriptionTypeSubscription }},
		{"missing search", func(g *Group) { g.SearchPricePer1k = nil }},
		{"missing fetch", func(g *Group) { g.DeepSeekTools.FetchPricePer1K = nil }},
		{"negative search", func(g *Group) { g.SearchPricePer1k = testPtrFloat64(-1) }},
		{"infinite fetch", func(g *Group) { g.DeepSeekTools.FetchPricePer1K = testPtrFloat64(math.Inf(1)) }},
		{"nan media", func(g *Group) { g.DeepSeekTools.OCRPricePer1KPages = testPtrFloat64(math.NaN()) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			group := plazaToolTestGroup()
			tt.edit(&group)
			groups, err := newPlazaService(nil, []Group{group}, nil).ListGroups(context.Background())
			require.NoError(t, err)
			require.Empty(t, groups, "an unoffered tools-only group should not be listed")
		})
	}
	require.Nil(t, ConfiguredDeepSeekToolPricing(nil))
	group := plazaToolTestGroup()
	group.DeepSeekTools.OCRPricePer1KPages = nil
	group.DeepSeekTools.ASRPricePerHour = testPtrFloat64(0)
	group.DeepSeekTools.TTSPricePer10KChars = nil
	group.SearchPricePer1k = testPtrFloat64(0)
	group.DeepSeekTools.FetchPricePer1K = testPtrFloat64(0)
	require.Equal(t, []PlazaToolPricing{
		{Tool: DeepSeekToolSearch, Unit: "per_1k_requests", Currency: "CNY"},
		{Tool: DeepSeekToolFetch, Unit: "per_1k_requests", Currency: "CNY"},
		{Tool: DeepSeekToolASR, Unit: "per_hour", Currency: "CNY"},
	}, ConfiguredDeepSeekToolPricing(&group), "nil is unoffered, but explicit zero is free")
}

func TestListPlazaGroups_ToolPricesDoNotChangeModelsOrOrder(t *testing.T) {
	tools := plazaToolTestGroup()
	tools.ID = 20
	modelGroup := Group{ID: 10, Name: "models", Platform: PlatformOpenAI, RateMultiplier: 2}
	channel := plazaPricedChannel(1, "channel", []int64{10}, PlatformOpenAI, "model-example")
	baseline, err := newPlazaService([]Channel{channel}, []Group{modelGroup}, nil).ListGroups(context.Background())
	require.NoError(t, err)
	groups, err := newPlazaService([]Channel{channel}, []Group{tools, modelGroup}, nil).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, groups, 2)
	require.Equal(t, int64(20), groups[0].ID)
	require.Equal(t, baseline[0], groups[1], "existing model quote objects must remain unchanged")
}
