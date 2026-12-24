//go:build integration

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// Simulate a confirmed admin stop after reading account eligibility but
// before the probe service enters its transaction.
type staleProbeAccount struct {
	AccountRepository
	stale *Account
}

func (f staleProbeAccount) GetByID(context.Context, int64) (*Account, error) {
	return f.stale, nil
}

func TestProbeStopBetweenReadAndWrite(t *testing.T) {
	ctx, db := t.Context(), probeBatchPostgres(t)
	_, err := db.ExecContext(ctx, `INSERT INTO accounts(name,platform,type) VALUES ('fixture','openai','apikey')`)
	require.NoError(t, err)
	f := &qualityPGFixture{db: db, answer: "ok"}
	s := f.service()
	bank, err := s.SaveBank(ctx, 0, ProbeBank{Name: "bank", Version: "v1", Questions: []ProbeQuestion{{Code: "q", Title: "test", Prompt: "text", Answer: "ok"}}})
	require.NoError(t, err)
	p := ProbePlan{BankID: bank.ID, Model: "text", Enabled: true, GuardEnabled: true, IntervalMinutes: 3}
	a, err := f.GetByID(ctx, 1)
	require.NoError(t, err)
	s.accounts = staleProbeAccount{AccountRepository: f, stale: a}
	_, err = db.ExecContext(ctx, "UPDATE accounts SET schedulable=false WHERE id=1")
	require.NoError(t, err)
	_, err = s.SavePlan(ctx, 1, p, true)
	require.ErrorIs(t, err, errProbeAccount)
	details, err := s.Details(ctx, 1)
	require.NoError(t, err)
	require.Nil(t, details.Plan)
	_, err = db.ExecContext(ctx, "UPDATE accounts SET schedulable=true WHERE id=1")
	require.NoError(t, err)
	saved, err := s.SavePlan(ctx, 1, p, true)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "UPDATE sources_account_probe_plans SET next_run_at=now()-interval '1 minute' WHERE account_id=1")
	require.NoError(t, err)
	due, err := s.duePage(ctx, dueQualityProbe{})
	require.NoError(t, err)
	require.Len(t, due, 1)

	_, err = db.ExecContext(ctx, "UPDATE accounts SET temp_unschedulable_until=now()+interval '1 hour' WHERE id=1")
	require.NoError(t, err)
	// A concurrent uncommitted stop must not dispatch or consume a draw.
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, "UPDATE accounts SET schedulable=false WHERE id=1")
	require.NoError(t, err)
	require.ErrorIs(t, s.scheduled(ctx, due[0]), errProbeConflict)
	_, err = s.SavePlan(ctx, 1, *saved, true)
	require.ErrorIs(t, err, errProbeConflict)
	require.NoError(t, tx.Commit())
	require.NoError(t, s.scheduled(ctx, due[0]))
	details, err = s.Details(ctx, 1)
	require.NoError(t, err)
	require.False(t, details.Plan.Enabled)
	require.Nil(t, details.Plan.NextRunAt)
	require.Empty(t, details.History)
	require.Zero(t, f.calls.Load())
}
