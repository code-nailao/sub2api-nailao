//go:build unit

package sourcesteamkeys

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/stretchr/testify/require"
)

func TestModelHubRejectsTeamKeys(t *testing.T) {
	t.Cleanup(service.SetHubBindings([]service.HubBinding{{GroupID: 2, AccountIDs: []int64{8}}}))
	require.ErrorIs(t, CheckGroup(t.Context(), nil, 1, 1, 2), sourcesteams.ErrForbidden)
}
