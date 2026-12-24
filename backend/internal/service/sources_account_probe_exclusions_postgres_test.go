//go:build integration

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProbeGroupExclusionIntegration(t *testing.T) {
	ctx, db := t.Context(), probeBatchPostgres(t)
	_, err := db.ExecContext(ctx, `INSERT INTO accounts(id,name,platform,type) SELECT i,'fixture','openai','apikey' FROM generate_series(1,4) i;
 INSERT INTO groups(id,name,platform) VALUES (1,'opt-out','openai'),(2,'normal','openai');
 INSERT INTO account_groups(account_id,group_id) VALUES (1,1),(2,2),(3,1),(3,2),(4,1)`)
	require.NoError(t, err)
	f := &qualityPGFixture{db: db, answer: "a"}
	s := f.service()
	bank, err := s.SaveBank(ctx, 0, ProbeBank{Name: "set", Version: "v1", Questions: []ProbeQuestion{{Code: "q", Title: "title", Prompt: "text", Answer: "a"}}})
	require.NoError(t, err)
	f.bank = bank
	plan := ProbePlan{Enabled: true, GuardEnabled: true, BankID: bank.ID, Model: "text", IntervalMinutes: 15}
	running, err := s.SavePlan(ctx, 4, plan, true)
	require.NoError(t, err)
	in := ProbeBatchInput{GroupIDs: []int64{1, 2}, CreateMissing: true, ExistingAction: "interval", IntervalMinutes: 15, Model: "text", BankIDs: []int64{bank.ID}}
	stale, err := s.PreviewProbePlans(ctx, in)
	require.NoError(t, err)
	require.Equal(t, 3, stale.Creates)
	_, err = s.SaveVisibility(ctx, AccountQualityVisibility{ProbeExcludedGroupIDs: []int64{1}, MetricsExcludedGroupIDs: []int64{1, 2}})
	require.NoError(t, err)
	_, err = s.ApplyProbePlans(ctx, in, stale.ChangeID, true)
	require.ErrorIs(t, err, errProbeConflict)
	_, err = s.SavePlan(ctx, 1, plan, true)
	require.ErrorIs(t, err, errProbeGroupExcluded)
	_, err = s.Run(ctx, 1, ProbeRunInput{BankID: bank.ID, Model: plan.Model, Key: f.key(1), ConfirmCost: true})
	require.ErrorIs(t, err, errProbeGroupExcluded)
	// No usage or ops tables in this fixture: even a single metrics read fails.
	data, err := s.Batch(ctx, []int64{1, 2, 3, 4}, true)
	require.NoError(t, err)
	require.False(t, data.MetricsUnavailable)
	for _, v := range data.Rows {
		require.True(t, v.MetricsHidden)
		require.Nil(t, v.Metrics)
		require.Empty(t, v.MetricsStatus)
	}
	require.True(t, data.Rows[1].ProbeHidden)
	require.False(t, data.Rows[3].ProbeHidden)
	require.True(t, data.Rows[4].Scheduled)
	require.True(t, data.Rows[4].GuardEnabled)
	for _, scope := range []ProbeBatchInput{in, {AllOpenAI: true}, {AccountIDs: []int64{1, 2, 3, 4}}} {
		q := in
		q.GroupIDs, q.AllOpenAI, q.AccountIDs = scope.GroupIDs, scope.AllOpenAI, scope.AccountIDs
		v, err := s.PreviewProbePlans(ctx, q)
		require.NoError(t, err)
		require.Equal(t, 2, v.Creates)
		require.Equal(t, 2, v.Skips)
		require.Equal(t, "excluded", v.Items[0].Reason)
		require.Equal(t, "excluded", v.Items[3].Reason)
	}
	v, err := s.PreviewProbePlans(ctx, in)
	require.NoError(t, err)
	_, err = s.ApplyProbePlans(ctx, in, v.ChangeID, true)
	require.NoError(t, err)
	for _, id := range []int64{2, 3, 4} {
		p, err := readProbePlan(ctx, db, id, false)
		require.NoError(t, err)
		require.True(t, p.Enabled)
		if id == 4 {
			require.Equal(t, running.Revision, p.Revision)
		}
	}
	stop := ProbeBatchInput{AccountIDs: []int64{4}, ExistingAction: "disable", IntervalMinutes: 3}
	v, err = s.PreviewProbePlans(ctx, stop)
	require.NoError(t, err)
	require.Equal(t, 1, v.Updates)
	_, err = s.ApplyProbePlans(ctx, stop, v.ChangeID, true)
	require.NoError(t, err)
	p, err := readProbePlan(ctx, db, 4, false)
	require.NoError(t, err)
	require.False(t, p.Enabled)
	require.Zero(t, f.calls.Load())
}
