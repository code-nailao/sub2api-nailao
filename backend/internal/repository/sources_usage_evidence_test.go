//go:build unit

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSourcesUsageEvidenceTeamReceiptCompatibility(t *testing.T) {
	cmd, original := teamNoopFixture(t)
	cmd.Evidence = &service.UsageEvidence{Kind: "usage", InputTokens: 99}
	current, err := teamReceipt(cmd)
	require.NoError(t, err)
	require.Equal(t, original, current)

	recovered, err := decodeTeamReceipt(original, *cmd.TeamHold)
	require.NoError(t, err)
	require.Nil(t, recovered.Evidence)
	recovered.RestoreUsageEvidence(recovered.TeamUsage)
	require.Equal(t, "journal", recovered.Evidence.Kind)
	require.Equal(t, cmd.TeamUsage.InputTokens, recovered.Evidence.InputTokens)
	require.Equal(t, cmd.RequestFingerprint, recovered.RequestFingerprint)
	require.True(t, recovered.Evidence.PricingAt.IsZero())
}
