//go:build integration || dashboardpg

package repository

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestSourcesUsageEvidenceStreamPostgres(t *testing.T) {
	ctx, db := t.Context(), sourcesTemporaryPostgres(t)
	schema, err := migrations.FS.ReadFile("318_sources_usage_evidence.sql")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, string(schema))
	require.NoError(t, err)

	observed := &service.StreamUsageEvidence{
		Protocol: "responses", InitialUsage: true, TerminalUsage: true, TerminalEvent: "response.completed",
		EndReason: "completed", DownstreamAborted: true,
	}
	cmd := func(id string, stream *service.StreamUsageEvidence) *service.UsageBillingCommand {
		return &service.UsageBillingCommand{APIKeyID: 1, RequestID: id,
			Evidence: &service.UsageEvidence{Version: 1, Kind: "usage", InputTokens: 7, OutputTokens: 1, StreamUsage: stream}}
	}
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	require.NoError(t, retainUsageEvidenceBatch(ctx, tx, []*service.UsageBillingCommand{
		cmd("private-stream", observed), cmd("private-legacy", nil), cmd("private-skipped", observed),
	}, []bool{true, true, false}))
	require.NoError(t, retainUsageEvidenceBatch(ctx, tx, []*service.UsageBillingCommand{
		cmd("private-stream", nil), cmd("private-legacy", observed),
	}, []bool{true, true}))
	require.NoError(t, tx.Commit())
	var raw []byte
	require.NoError(t, db.QueryRowContext(ctx, `SELECT json_agg(basis ORDER BY (basis ? 'stream_usage') DESC) FROM sources_usage_evidence`).Scan(&raw))
	require.NotContains(t, string(raw), "private-")
	var rows []service.UsageEvidence
	require.NoError(t, json.Unmarshal(raw, &rows))
	require.Len(t, rows, 2)
	require.Equal(t, observed, rows[0].StreamUsage)
	require.Nil(t, rows[1].StreamUsage)
}
