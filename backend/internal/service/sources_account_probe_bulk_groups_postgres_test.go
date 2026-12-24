//go:build integration

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProbeBatchGroupsPostgres(t *testing.T) {
	db := probeBatchPostgres(t)
	exec := func(t *testing.T, query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), query, args...)
		require.NoError(t, err)
	}
	f := &qualityPGFixture{db: db}
	t.Cleanup(func() { require.Zero(t, f.calls.Load()) })
	bank, err := f.service().SaveBank(t.Context(), 0, ProbeBank{Name: "fixture", Version: "v1",
		Questions: []ProbeQuestion{{Code: "q", Title: "fixture", Prompt: "fixture", Answer: "fixture"}}})
	require.NoError(t, err)
	exec(t, `INSERT INTO accounts(id,name,platform,type)
			SELECT id,'fixture','openai','apikey' FROM generate_series(1,7) id;
		UPDATE accounts SET platform='other' WHERE id=5;
		UPDATE accounts SET deleted_at=now() WHERE id=6;
		UPDATE accounts SET schedulable=false WHERE id=7`)
	fresh := func(t *testing.T) (*AccountQualityService, ProbeBatchInput) {
		t.Helper()
		exec(t, `DELETE FROM sources_account_probe_plans;
			DELETE FROM account_groups;
			DELETE FROM groups;
			INSERT INTO groups(id,name,platform,sort_order) VALUES
				(1,'last','openai',20), (2,'first','openai',1), (3,'empty','openai',1),
				(4,'inactive','openai',2), (5,'removed','openai',3), (6,'other','other',4);
			UPDATE groups SET status='disabled' WHERE id=4;
			UPDATE groups SET deleted_at=now() WHERE id=5;
			INSERT INTO account_groups(account_id,group_id) VALUES
				(1,1),(1,2),(2,1),(3,2),(4,4),(4,5),(4,6),(5,1),(6,2),(7,1)`)
		return f.service(), ProbeBatchInput{GroupIDs: []int64{1, 3, 2}, ExistingAction: "interval",
			CreateMissing: true, Model: "new-text", BankIDs: []int64{bank.ID}, IntervalMinutes: 15}
	}
	preview := func(t *testing.T, s *AccountQualityService, in ProbeBatchInput) *ProbeBatchPreview {
		t.Helper()
		v, err := s.PreviewProbePlans(t.Context(), in)
		require.NoError(t, err)
		require.NotNil(t, v.GroupScope)
		require.Len(t, v.GroupScope.ScopeID, 64)
		return v
	}
	plan := func(t *testing.T, id int64) *ProbePlan {
		t.Helper()
		p, err := readProbePlan(t.Context(), db, id, false)
		require.NoError(t, err)
		return p
	}

	t.Run("ordered groups, distinct accounts, and no implicit guard replacement", func(t *testing.T) {
		ctx := t.Context()
		s, in := fresh(t)
		exec(t, `INSERT INTO sources_account_probe_plans
			(account_id,bank_id,model,enabled,interval_minutes,guard_enabled,next_run_at)
			VALUES (1,$1,'kept-text',true,60,true,now())`, bank.ID)
		v := preview(t, s, in)
		require.Equal(t, []ProbeBatchGroup{{2, "first"}, {3, "empty"}, {1, "last"}}, v.GroupScope.Groups)
		require.Equal(t, 4, v.GroupScope.AccountCount)
		require.Len(t, v.Items, 4)
		for i, id := range []int64{1, 2, 3, 7} {
			require.Equal(t, id, v.Items[i].AccountID)
		}
		require.Equal(t, 2, v.Creates)
		require.Equal(t, 1, v.Updates)
		require.Equal(t, "unavailable", v.Items[3].Reason)
		require.Equal(t, 3*96, v.DailyRuns)
		require.Nil(t, plan(t, 2))
		_, err := s.ApplyProbePlans(ctx, in, v.ChangeID, false)
		require.ErrorIs(t, err, errProbeInvalid)
		other := in
		other.GroupIDs = []int64{1, 2} // Same union without the empty group is a different approval.
		_, err = s.ApplyProbePlans(ctx, other, v.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		other.GroupIDs, other.AccountIDs = nil, []int64{1, 2, 3, 7}
		_, err = s.ApplyProbePlans(ctx, other, v.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		in.GroupIDs = []int64{3, 2, 1}
		ack, err := s.ApplyProbePlans(ctx, in, v.ChangeID, true)
		require.NoError(t, err)
		require.Equal(t, v, ack)
		require.True(t, plan(t, 1).GuardEnabled)
		require.Equal(t, "kept-text", plan(t, 1).Model)
		require.Equal(t, 15, plan(t, 1).IntervalMinutes)
		for _, id := range []int64{2, 3} {
			require.True(t, plan(t, id).Enabled)
			require.False(t, plan(t, id).GuardEnabled)
		}
		for _, id := range []int64{4, 5, 6, 7} {
			require.Nil(t, plan(t, id))
		}
		_, err = s.ApplyProbePlans(ctx, in, v.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		guard := ProbeBatchInput{GroupIDs: []int64{2}, ExistingAction: "guard_on", IntervalMinutes: 3}
		g := preview(t, s, guard)
		require.Equal(t, 1, g.Updates)
		_, err = s.ApplyProbePlans(ctx, guard, g.ChangeID, true)
		require.NoError(t, err)
		require.False(t, plan(t, 2).GuardEnabled)
		require.True(t, plan(t, 3).GuardEnabled)
		require.Equal(t, 15, plan(t, 3).IntervalMinutes)
		exec(t, "UPDATE sources_account_probe_plans SET isolated=true,isolated_at=now() WHERE account_id=3")
		guard.ExistingAction = ""
		require.Equal(t, "isolated", preview(t, s, guard).Items[1].Reason)
	})

	t.Run("invalid selection fails closed and a valid empty group stays empty", func(t *testing.T) {
		s, in := fresh(t)
		for _, id := range []int64{4, 5, 6, 99} {
			for _, selection := range [][]int64{{id}, {1, id}} {
				in.GroupIDs = selection
				_, err := s.PreviewProbePlans(t.Context(), in)
				require.ErrorIs(t, err, errProbeInvalid)
			}
		}
		in.GroupIDs = []int64{3}
		v := preview(t, s, in)
		require.Empty(t, v.Items)
		require.Zero(t, v.GroupScope.AccountCount)
		require.Zero(t, v.NextAfterID)
		ack, err := s.ApplyProbePlans(t.Context(), in, v.ChangeID, true)
		require.NoError(t, err)
		require.Equal(t, v, ack)
		require.Nil(t, plan(t, 1))
	})

	for _, tc := range []struct{ name, query string }{
		{"group disabled", "UPDATE groups SET status='disabled' WHERE id=2"},
		{"group renamed", "UPDATE groups SET name='renamed' WHERE id=2"},
		{"group removed", "UPDATE groups SET deleted_at=now() WHERE id=2"},
		{"platform changed", "UPDATE groups SET platform='other' WHERE id=2"},
		{"overlapping edge removed", "DELETE FROM account_groups WHERE account_id=1 AND group_id=1"},
		{"new member", "INSERT INTO account_groups(account_id,group_id) VALUES(4,2)"},
	} {
		t.Run(tc.name+" invalidates approval", func(t *testing.T) {
			s, in := fresh(t)
			v := preview(t, s, in)
			exec(t, tc.query)
			_, err := s.ApplyProbePlans(t.Context(), in, v.ChangeID, true)
			require.ErrorIs(t, err, errProbeConflict)
			require.Nil(t, plan(t, 1))
		})
	}

	t.Run("unbind during eligibility and outstanding edge edit reject all writes", func(t *testing.T) {
		ctx := t.Context()
		s, in := fresh(t)
		v := preview(t, s, in)
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		_, err = tx.ExecContext(ctx, "DELETE FROM account_groups WHERE account_id=2")
		require.NoError(t, err)
		_, err = s.ApplyProbePlans(ctx, in, v.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		require.NoError(t, tx.Rollback())
		s.accounts = probeBatchRepository{s.accounts, func([]*Account) {
			exec(t, "DELETE FROM account_groups WHERE account_id=2")
		}}
		_, err = s.ApplyProbePlans(ctx, in, v.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		require.Nil(t, plan(t, 1))
		require.Nil(t, plan(t, 2))
	})

	t.Run("group pagination binds the entire union across independent approvals", func(t *testing.T) {
		ctx := t.Context()
		s, in := fresh(t)
		const total = probePlanBatchSize + 1
		exec(t, `DELETE FROM account_groups;
			UPDATE accounts SET platform='openai',deleted_at=NULL,schedulable=true`)
		exec(t, `INSERT INTO accounts(id,name,platform,type)
			SELECT id,'fixture','openai','apikey' FROM generate_series(8,$1::int) id`, total+1)
		exec(t, `INSERT INTO account_groups(account_id,group_id)
			SELECT id,1 FROM accounts WHERE id<=$1 UNION ALL
			SELECT id,2 FROM accounts WHERE id<=$1 AND id%2=0`, total)
		repo := &qualityFleetFixture{maxRead: 250}
		s.accounts = repo
		first := preview(t, s, in)
		require.Equal(t, total, first.GroupScope.AccountCount)
		require.Equal(t, probePlanBatchSize, first.Creates)
		require.EqualValues(t, probePlanBatchSize, first.NextAfterID)
		tail := in
		tail.AfterAccountID = first.NextAfterID
		last := preview(t, s, tail)
		require.Equal(t, first.GroupScope, last.GroupScope)
		require.Len(t, last.Items, 1)
		require.EqualValues(t, total, last.Items[0].AccountID)
		require.Zero(t, last.NextAfterID)
		require.Equal(t, 41, repo.fetches)

		// Swap only the last member: the first page, count and cursor all
		// look identical, but the old approval must not even commit page one.
		exec(t, `UPDATE account_groups SET account_id=$1 WHERE account_id=$2`, total+1, total)
		_, err := s.ApplyProbePlans(ctx, in, first.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		require.Nil(t, plan(t, 1))
		review := preview(t, s, in)
		require.NotEqual(t, first.GroupScope.ScopeID, review.GroupScope.ScopeID)
		last = preview(t, s, tail)
		require.Equal(t, review.GroupScope, last.GroupScope)
		_, err = s.ApplyProbePlans(ctx, in, review.ChangeID, true)
		require.NoError(t, err)
		require.EqualValues(t, 1, plan(t, 1).Revision)
		require.Nil(t, plan(t, total+1))
		require.Equal(t, last.ChangeID, preview(t, s, tail).ChangeID)

		// A change before the cursor still invalidates the tail, even when
		// every account remains a member of at least one selected group.
		exec(t, `DELETE FROM account_groups WHERE account_id=2 AND group_id=2`)
		_, err = s.ApplyProbePlans(ctx, tail, last.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		require.Nil(t, plan(t, total+1))
		review = preview(t, s, in)
		last = preview(t, s, tail)
		require.Equal(t, probePlanBatchSize, review.Skips)
		require.Equal(t, review.GroupScope, last.GroupScope)
		ack, err := s.ApplyProbePlans(ctx, tail, last.ChangeID, true)
		require.NoError(t, err)
		require.Equal(t, last, ack)
		require.Nil(t, plan(t, total))
		require.True(t, plan(t, total+1).Enabled)
		require.EqualValues(t, 1, plan(t, 1).Revision)
		exec(t, `DELETE FROM account_groups WHERE account_id=$1`, tail.AfterAccountID)
		_, err = s.PreviewProbePlans(ctx, tail)
		require.ErrorIs(t, err, errProbeConflict)
	})
}
