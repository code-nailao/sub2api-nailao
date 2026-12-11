package dto

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGroupMapperExposesDisableNonStreamingOnlyToAdmins(t *testing.T) {
	for _, restricted := range []bool{false, true} {
		group := &service.Group{DisableNonStreaming: restricted}
		for _, userDTO := range []*Group{GroupFromService(group), GroupFromServiceShallow(group)} {
			userJSON, err := json.Marshal(userDTO)
			require.NoError(t, err)
			require.NotContains(t, string(userJSON), `"disable_non_streaming"`)
		}

		adminJSON, err := json.Marshal(GroupFromServiceAdmin(group))
		require.NoError(t, err)
		var adminFields map[string]any
		require.NoError(t, json.Unmarshal(adminJSON, &adminFields))
		require.Equal(t, restricted, adminFields["disable_non_streaming"])
	}
}
