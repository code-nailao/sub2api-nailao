//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	hub "sources.local/modelhub"
)

func TestModelPlazaHubVisibilityAndEstimates(t *testing.T) {
	groups := []service.PlazaGroup{
		{ID: 1, Name: "existing", Models: []service.PlazaModel{{Name: "same"}}},
		{ID: 2, Name: "public", RateMultiplier: 2},
		{ID: 3, Name: "private", IsExclusive: true, RateMultiplier: 3, PeakRateEnabled: true, PeakRateMultiplier: 4,
			VideoRateIndependent: true, VideoRateMultiplier: 9, UpstreamRejectionBillingEnabled: true,
			Models: []service.PlazaModel{{Name: "legacy-channel"}}, ToolPricing: []service.PlazaToolPricing{{Tool: "ocr"}}},
		{ID: 4, Name: "withdrawn"},
	}
	video := hub.Model{ID: "same", Capability: hub.Video, MaxCost: "1.000000001",
		Enabled: true, Available: true, Verified: true,
		Pricing: map[string]string{
			"duration_seconds_720p": "private-price", "duration_seconds_1080p": "", "video_tokens": "", "private-field": "",
		},
	}
	reorder := video
	reorder.Capability = hub.Rerank
	reorder.Pricing = map[string]string{"request": ""}
	catalogs := map[int64]*hub.Public{
		2: {Models: []hub.Model{reorder}},
		3: {Icon: "/ops-assets/sample.svg", Models: []hub.Model{video, reorder}},
		4: {},
	}
	var lookups []int64
	lookup := func(ctx context.Context, id int64) (*hub.Public, error) {
		lookups = append(lookups, id)
		return catalogs[id], nil
	}
	anonymous := toLocalizedModelPlazaGroups(filterPlazaVisibleGroups(groups, nil, false), nil, "")
	out, err := projectModelPlazaHubs(t.Context(), anonymous, lookup, false)
	require.NoError(t, err)
	require.Equal(t, []int64{1, 2, 4}, lookups)
	require.Len(t, out, 2)
	require.Equal(t, anonymous[0], out[0])
	require.Equal(t, 2.00000001, out[1].ModelHub.Models[0].EstimatedMaxCredit)

	lookups = nil
	visible := filterPlazaVisibleGroups(groups, map[int64]struct{}{3: {}}, true)
	out, err = projectModelPlazaHubs(t.Context(), toLocalizedModelPlazaGroups(visible, map[int64]float64{3: 0.5}, ""), lookup, false)
	require.NoError(t, err)
	require.Equal(t, []int64{3}, lookups)
	require.Len(t, out, 1)
	require.False(t, out[0].PeakRateEnabled)
	require.False(t, out[0].VideoRateIndependent)
	require.False(t, out[0].UpstreamRejectionBillingEnabled)
	require.Equal(t, "/ops-assets/sample.svg", out[0].ModelHub.Icon)
	models := out[0].ModelHub.Models
	require.Len(t, models, 2)
	require.Equal(t, 0.50000001, models[0].EstimatedMaxCredit)
	require.Equal(t, []string{"video_second", "video_token"}, models[0].Units)
	require.Equal(t, []string{"search_unit"}, models[1].Units)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"models":[]`)
	for _, field := range []string{"legacy-channel", "tool_pricing", "private-price", "private-field", "account_id", "per_request_price", `"pricing"`} {
		require.NotContains(t, string(raw), field)
	}
	require.Equal(t, "private-price", catalogs[3].Models[0].Pricing["duration_seconds_720p"])
}

func TestModelPlazaHubNoChannelFallback(t *testing.T) {
	groups := []modelPlazaGroup{
		{ID: 1, Models: []modelPlazaModel{{Name: "old"}}},
		{ID: 2, Models: []modelPlazaModel{{Name: "must-not-leak"}}, RateMultiplier: 1},
	}
	catalog := &hub.Public{}
	lookup := func(ctx context.Context, id int64) (*hub.Public, error) {
		if id == 1 {
			return nil, nil
		}
		return catalog, nil
	}
	want := groups[:1]
	out, err := projectModelPlazaHubs(t.Context(), groups, lookup, false)
	require.NoError(t, err)
	require.Equal(t, want, out)

	valid := hub.Model{ID: "sample", Capability: hub.Image, Verified: true, Enabled: true, Available: true, MaxCost: "1"}
	disabled, unverified, withdrawn, unsupported, invalid := valid, valid, valid, valid, valid
	disabled.Enabled = false
	unverified.Verified = false
	withdrawn.Available = false
	unsupported.Capability = "IMAGE"
	invalid.MaxCost = "0"
	catalog.Models = []hub.Model{disabled, unverified, withdrawn, unsupported, invalid}
	out, err = projectModelPlazaHubs(t.Context(), groups, lookup, false)
	require.NoError(t, err)
	require.Equal(t, want, out)
	catalog.Models = []hub.Model{valid}
	out, err = projectModelPlazaHubs(t.Context(), groups, lookup, true)
	require.NoError(t, err)
	require.Equal(t, want, out)
	groups[1].UserRateMultiplier = testPtr(0)
	out, err = projectModelPlazaHubs(t.Context(), groups, lookup, false)
	require.NoError(t, err)
	require.Zero(t, out[1].ModelHub.Models[0].EstimatedMaxCredit)
	out, err = projectModelPlazaHubs(t.Context(), groups, func(context.Context, int64) (*hub.Public, error) {
		return nil, errors.New("catalog unavailable")
	}, false)
	require.Error(t, err)
	require.Nil(t, out)
}
