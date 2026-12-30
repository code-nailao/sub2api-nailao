//go:build unit

package dto

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	hub "sources.local/modelhub"
)

func TestModelHubGroupProjection(t *testing.T) {
	const icon = "/ops-assets/fixture.svg"
	t.Cleanup(service.SetHubBindings([]service.HubBinding{{GroupID: 4, AccountIDs: []int64{8}, Icon: icon}}))
	g := &service.Group{ID: 4, Platform: service.PlatformOpenAI}
	k := APIKeyFromService(&service.APIKey{Group: g, GroupID: &g.ID}).Localized("en")
	require.Equal(t, &hub.Public{Icon: icon, Models: []hub.Model{}}, k.Group.ModelHub)
	raw, err := json.Marshal(k.Group.ModelHub)
	require.NoError(t, err)
	require.JSONEq(t, `{"icon":"/ops-assets/fixture.svg","models":[]}`, string(raw))
	admin := GroupFromServiceAdmin(g)
	require.Equal(t, k.Group.ModelHub, admin.ModelHub)

	ordinary := GroupFromService(&service.Group{ID: 3})
	ordinary.LoadModelHub(t.Context(), func(context.Context, int64) (*hub.Public, error) {
		t.Fatal("ordinary group unexpectedly loaded a dedicated catalog")
		return nil, nil
	})
	raw, err = json.Marshal(ordinary)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "model_hub")

	published := &hub.Public{Icon: icon, Models: []hub.Model{{ID: "fixture", Enabled: true, Available: true, Verified: true}}}
	for _, picker := range []*Group{GroupFromService(g).Localized("en"), &admin.Group} {
		picker.LoadModelHub(t.Context(), func(context.Context, int64) (*hub.Public, error) {
			return published, errors.New("failed read")
		})
		require.Equal(t, k.Group.ModelHub, picker.ModelHub)
		picker.LoadModelHub(t.Context(), func(_ context.Context, id int64) (*hub.Public, error) {
			require.Equal(t, g.ID, id)
			return published, nil
		})
		require.Equal(t, published, picker.ModelHub)
	}
	require.Empty(t, k.Group.ModelHub.Models)
}
