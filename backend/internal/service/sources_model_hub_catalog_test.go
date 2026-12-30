//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestModelHubCatalogBindingReadFailure(t *testing.T) {
	var disabled *ModelHub
	m := &ModelHub{bindings: map[int64]HubBinding{1: {GroupID: 1}}}
	for _, notBound := range []*ModelHub{disabled, m} {
		got, err := notBound.Visible(t.Context(), 2)
		require.NoError(t, err)
		require.Nil(t, got)
	}
	got, err := m.Visible(t.Context(), 1)
	require.ErrorIs(t, err, errHubCatalogUnavailable)
	require.NotNil(t, got)
	require.NotNil(t, got.Models)
	require.Empty(t, got.Models)
}

func TestModelHubCatalogRequiresExactAccountMapping(t *testing.T) {
	a := &Account{Credentials: map[string]any{}}
	const id = "fixture/exact"
	require.True(t, HubAccountAllows(a, id))
	for _, rules := range []any{
		map[string]string{id: "fixture/alias"},
		map[string]any{"fixture/*": id},
		map[string]any{id: 1},
		"invalid",
	} {
		a.Credentials["model_mapping"] = rules
		require.False(t, HubAccountAllows(a, id))
	}
	a.Credentials["model_mapping"] = map[string]any{id: id}
	require.True(t, HubAccountAllows(a, id))
	require.False(t, HubAccountAllows(a, "fixture/Exact"))
}
