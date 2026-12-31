//go:build integration || dashboardpg

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestSourcesUsageEvidenceManagedSearchPostgres(t *testing.T) {
	ctx, db := t.Context(), sourcesTemporaryPostgres(t)
	sql, err := migrations.FS.ReadFile("318_sources_usage_evidence.sql")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, string(sql))
	require.NoError(t, err)
	cmd := func(key string, search *service.ManagedSearchEvidence) *service.UsageBillingCommand {
		return &service.UsageBillingCommand{APIKeyID: 1, RequestID: key, Evidence: &service.UsageEvidence{
			Version: 1, Kind: "usage", ManagedSearch: search,
		}}
	}
	none, two := 0, 2
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	require.NoError(t, retainUsageEvidenceBatch(ctx, tx, []*service.UsageBillingCommand{
		cmd("legacy", nil),
		cmd("unknown", &service.ManagedSearchEvidence{Declared: true}),
		cmd("unused", &service.ManagedSearchEvidence{Declared: true, Complete: true, CompletedCalls: &none}),
		cmd("used", &service.ManagedSearchEvidence{Declared: true, Complete: true, CompletedCalls: &two}),
	}, []bool{true, true, true, true}))
	require.NoError(t, retainUsageEvidenceBatch(ctx, tx, []*service.UsageBillingCommand{
		cmd("legacy", &service.ManagedSearchEvidence{Declared: true, Complete: true, CompletedCalls: &two}), cmd("used", nil),
	}, []bool{true, true}))
	require.NoError(t, tx.Commit())
	var data string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT jsonb_agg(basis->'managed_search'
		ORDER BY (basis ? 'managed_search'), (basis->'managed_search' ? 'completed_calls'),
		basis->'managed_search'->'completed_calls')::text FROM sources_usage_evidence`).Scan(&data))
	require.JSONEq(t, `[null,{"declared":true,"complete":false},
		{"declared":true,"complete":true,"completed_calls":0},
		{"declared":true,"complete":true,"completed_calls":2}]`, data)
}
