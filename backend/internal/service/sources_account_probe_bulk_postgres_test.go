//go:build integration

package service

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

// Interleave an independent edit after repository hydration but before the
// service has taken its short write locks. No timing or network assumptions.
type probeBatchRepository struct {
	AccountRepository
	afterRead func([]*Account)
}

func (r probeBatchRepository) GetByIDs(ctx context.Context, ids []int64) ([]*Account, error) {
	accounts, err := r.AccountRepository.GetByIDs(ctx, ids)
	if err == nil {
		r.afterRead(accounts)
	}
	return accounts, err
}

func probeBatchPostgres(t *testing.T) *sql.DB {
	t.Helper()
	db := imageBufferPostgres(t)
	for _, name := range []string{"001_init.sql", "003_subscription.sql", "005_schema_parity.sql",
		"020_add_temp_unschedulable.sql", "030_add_account_expires_at.sql",
		"052_add_group_sort_order.sql", "306_sources_account_probes.sql", "307_sources_account_probe_receipts.sql",
		"308_sources_account_probe_pools.sql", "309_sources_account_probe_defaults.sql", "310_sources_account_quality_visibility.sql",
		"320_sources_account_probe_usage.sql"} {
		raw, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		_, err = db.ExecContext(t.Context(), string(raw))
		require.NoError(t, err, name)
	}
	return db
}

func TestProbeBatchActionsPostgres(t *testing.T) {
	db := probeBatchPostgres(t)
	exec := func(t *testing.T, query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), query, args...)
		require.NoError(t, err)
	}
	exec(t, `INSERT INTO accounts(name,platform,type) SELECT 'fixture','openai','apikey' FROM generate_series(1,4)`)
	fresh := func(t *testing.T) (*AccountQualityService, *ProbeBank, *ProbeBank) {
		t.Helper()
		exec(t, `TRUNCATE sources_account_probe_runs, sources_account_probe_plans, sources_probe_banks;
			UPDATE accounts SET status='active', schedulable=true, credentials='{}'`)
		f := &qualityPGFixture{db: db}
		s := f.service()
		t.Cleanup(func() { require.Zero(t, f.calls.Load()) })
		newBank := func(name string) *ProbeBank {
			b, err := s.SaveBank(t.Context(), 0, ProbeBank{Name: name, Version: "v1",
				Questions: []ProbeQuestion{{Code: "q", Title: "fixture", Prompt: "fixture", Answer: "fixture"}}})
			require.NoError(t, err)
			return b
		}
		a, b := newBank("first"), newBank("second")
		// Exercise both a pre-pool row and an explicit rotation.
		exec(t, `INSERT INTO sources_account_probe_plans
			(account_id,bank_id,bank_ids,model,enabled,interval_minutes,guard_enabled,next_run_at,
			 wrong_streak,streak_bank_revision,streak_model)
			VALUES (1,$1,'{}','first-text',true,17,true,now()+interval '5 minutes',1,1,'first-text'),
			(2,$1,ARRAY[$1,$2]::bigint[],'second-text',true,60,true,now()+interval '7 minutes',1,1,'second-text'),
			(3,$2,'{}','third-text',false,37,false,NULL,0,0,'')`, a.ID, b.ID)
		return s, a, b
	}
	plan := func(t *testing.T, id int64) *ProbePlan {
		t.Helper()
		p, err := readProbePlan(t.Context(), db, id, false)
		require.NoError(t, err)
		return p
	}
	preview := func(t *testing.T, s *AccountQualityService, in ProbeBatchInput) *ProbeBatchPreview {
		t.Helper()
		v, err := s.PreviewProbePlans(t.Context(), in)
		require.NoError(t, err)
		return v
	}
	apply := func(t *testing.T, s *AccountQualityService, in ProbeBatchInput) *ProbeBatchPreview {
		t.Helper()
		v := preview(t, s, in)
		require.Positive(t, v.Updates+v.Creates)
		_, err := s.ApplyProbePlans(t.Context(), in, v.ChangeID, false)
		require.ErrorIs(t, err, errProbeInvalid)
		out, err := s.ApplyProbePlans(t.Context(), in, v.ChangeID, true)
		require.NoError(t, err)
		require.Equal(t, v, out)
		_, err = s.ApplyProbePlans(t.Context(), in, v.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		again := preview(t, s, in)
		require.Equal(t, len(v.Items), again.Skips)
		require.Zero(t, again.DailyRuns)
		return out
	}

	t.Run("guard switches preserve evidence, cadence and dormant plans", func(t *testing.T) {
		s, _, _ := fresh(t)
		first, second, off := plan(t, 1), plan(t, 2), plan(t, 3)
		for _, action := range []string{"guard_off", "guard_on"} {
			in := ProbeBatchInput{AccountIDs: []int64{4, 3, 2, 1}, ExistingAction: action,
				IntervalMinutes: 3, Model: "ignored", GuardEnabled: action == "guard_off", BankIDs: []int64{-1}}
			v := apply(t, s, in)
			require.Equal(t, 2, v.Updates)
			require.Equal(t, 85+24, v.DailyRuns)
			require.Equal(t, "disabled", v.Items[2].Reason)
			require.Equal(t, "no_plan", v.Items[3].Reason)
			for i, before := range []*ProbePlan{first, second} {
				item := v.Items[i]
				require.Equal(t, action, item.ExistingAction)
				require.Equal(t, []string{"guard_enabled"}, item.ChangedFields)
				require.True(t, item.Enabled)
				require.Equal(t, before.IntervalMinutes, item.IntervalMinutes)
				before.Revision++
				before.GuardEnabled = action == "guard_on"
				require.Equal(t, before, plan(t, item.AccountID))
			}
			require.Equal(t, off, plan(t, 3))
			require.Nil(t, plan(t, 4))
		}
	})

	t.Run("disable and enable use stored settings, not the dialog interval", func(t *testing.T) {
		s, _, _ := fresh(t)
		before := []*ProbePlan{plan(t, 1), plan(t, 2)}
		in := ProbeBatchInput{AccountIDs: []int64{1, 2}, ExistingAction: "disable", IntervalMinutes: 3}
		v := apply(t, s, in)
		require.Zero(t, v.DailyRuns)
		for i, p := range before {
			require.False(t, v.Items[i].Enabled)
			require.Equal(t, []string{"enabled"}, v.Items[i].ChangedFields)
			p.Revision++
			p.Enabled, p.NextRunAt = false, nil
			require.Equal(t, p, plan(t, v.Items[i].AccountID))
		}
		in.ExistingAction = "enable"
		v = apply(t, s, in)
		require.Equal(t, 85+24, v.DailyRuns)
		for i, p := range before {
			require.True(t, v.Items[i].Enabled)
			got := plan(t, v.Items[i].AccountID)
			require.NotNil(t, got.NextRunAt)
			require.WithinDuration(t, time.Now().Add(time.Duration(p.IntervalMinutes)*time.Minute), *got.NextRunAt, 5*time.Second)
			p.Revision++
			p.Enabled, p.NextRunAt = true, got.NextRunAt
			require.Equal(t, p, got)
		}
		require.False(t, plan(t, 3).Enabled)
	})

	t.Run("replace reports per-plan differences and only restarts changed grading identities", func(t *testing.T) {
		s, a, b := fresh(t)
		first, off := plan(t, 1), plan(t, 3)
		in := ProbeBatchInput{AllOpenAI: true, ExistingAction: "replace", IntervalMinutes: 17,
			Model: "first-text", BankIDs: []int64{a.ID}, CreateMissing: true}
		v := apply(t, s, in)
		require.Equal(t, 1, v.Creates)
		require.Equal(t, 2, v.Updates)
		require.Equal(t, 3*85, v.DailyRuns)
		require.Equal(t, []string{"guard_enabled"}, v.Items[0].ChangedFields)
		require.Equal(t, []string{"bank_ids", "model", "interval_minutes", "guard_enabled"}, v.Items[1].ChangedFields)
		require.Equal(t, "disabled", v.Items[2].Reason)
		require.Equal(t, "create", v.Items[3].Action)
		require.Zero(t, v.Items[3].IntervalMinutes)
		require.True(t, v.Items[3].Enabled)
		first.Revision++
		first.GuardEnabled = false
		require.Equal(t, first, plan(t, 1))
		var legacy bool
		require.NoError(t, db.QueryRowContext(t.Context(), `SELECT bank_ids='{}' FROM sources_account_probe_plans WHERE account_id=1`).Scan(&legacy))
		require.True(t, legacy)
		require.Equal(t, off, plan(t, 3))
		for _, id := range []int64{2, 4} {
			got := plan(t, id)
			require.Equal(t, a.ID, got.BankID)
			require.Equal(t, in.BankIDs, got.BankIDs)
			require.Equal(t, in.Model, got.Model)
			require.Equal(t, in.IntervalMinutes, got.IntervalMinutes)
			require.Zero(t, got.WrongStreak)
			require.Zero(t, got.streakBankRevision)
			require.Empty(t, got.streakModel)
			require.True(t, got.Enabled)
			require.False(t, got.GuardEnabled)
			require.WithinDuration(t, time.Now().Add(17*time.Minute), *got.NextRunAt, 5*time.Second)
		}
		in.CreateMissing, in.AllOpenAI, in.AccountIDs = false, false, []int64{1}
		in.BankIDs = []int64{b.ID, a.ID}
		v = apply(t, s, in)
		require.Equal(t, []string{"bank_ids"}, v.Items[0].ChangedFields)
		got := plan(t, 1)
		require.Equal(t, []int64{a.ID, b.ID}, got.BankIDs)
		require.Zero(t, got.WrongStreak)
		require.Equal(t, first.NextRunAt, got.NextRunAt)
	})

	t.Run("never enable paused, held, unavailable or incompatible accounts", func(t *testing.T) {
		s, _, _ := fresh(t)
		exec(t, `UPDATE sources_account_probe_plans SET enabled=false,next_run_at=NULL;
			UPDATE sources_account_probe_plans SET isolated=true,isolated_at=now() WHERE account_id=1;
			UPDATE sources_account_probe_plans SET paused_reason='model_unavailable' WHERE account_id=2`)
		in := ProbeBatchInput{AllOpenAI: true, ExistingAction: "enable", IntervalMinutes: 3}
		for _, tc := range []struct{ query, reason string }{
			{"UPDATE accounts SET status='disabled' WHERE id=3", "unavailable"},
			{"UPDATE accounts SET status='active',schedulable=false WHERE id=3", "unavailable"},
			{"UPDATE accounts SET schedulable=true WHERE id=3; UPDATE sources_account_probe_plans SET model='fixture-audio' WHERE account_id=3", "model_unavailable"},
		} {
			exec(t, tc.query)
			v := preview(t, s, in)
			require.Equal(t, 4, v.Skips)
			require.Equal(t, "isolated", v.Items[0].Reason)
			require.Equal(t, "paused", v.Items[1].Reason)
			require.Equal(t, tc.reason, v.Items[2].Reason)
			require.Equal(t, "no_plan", v.Items[3].Reason)
		}
	})

	t.Run("retained bank revisions, effective models and action are bound to approval", func(t *testing.T) {
		ctx := t.Context()
		s, _, b := fresh(t)
		in := ProbeBatchInput{AccountIDs: []int64{1, 2}, ExistingAction: "guard_off", IntervalMinutes: 3}
		v := preview(t, s, in)
		other := in
		other.ExistingAction = "disable"
		_, err := s.ApplyProbePlans(ctx, other, v.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		_, err = s.SaveBank(ctx, b.ID, *b)
		require.NoError(t, err)
		_, err = s.ApplyProbePlans(ctx, in, v.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		mapped := "actual-a"
		s.accounts = probeBatchRepository{s.accounts, func(accounts []*Account) {
			accounts[0].Credentials["model_mapping"] = map[string]any{"first-text": mapped}
		}}
		v = preview(t, s, in)
		mapped = "actual-b"
		v2 := preview(t, s, in)
		require.Equal(t, v.Items, v2.Items)
		require.NotEqual(t, v.ChangeID, v2.ChangeID)
		_, err = s.ApplyProbePlans(ctx, in, v.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		mapped = "fixture-audio"
		require.Equal(t, "model_unavailable", preview(t, s, in).Items[0].Reason)
		require.True(t, plan(t, 1).GuardEnabled)
		require.True(t, plan(t, 2).GuardEnabled)
	})

	t.Run("two confirmations of one mixed page commit once", func(t *testing.T) {
		s, a, _ := fresh(t)
		in := ProbeBatchInput{ExistingAction: "interval", AccountIDs: []int64{1, 2, 4}, IntervalMinutes: 9,
			CreateMissing: true, Model: "new-text", BankIDs: []int64{a.ID}}
		exec(t, `UPDATE sources_account_probe_plans SET isolated=true,isolated_at=now() WHERE account_id=2`)
		first, held := plan(t, 1), plan(t, 2)
		v := preview(t, s, in)
		require.Equal(t, []string{"interval_minutes"}, v.Items[0].ChangedFields)
		require.Equal(t, "isolated", v.Items[1].Reason)
		require.Equal(t, "create", v.Items[2].Action)
		require.Equal(t, 320, v.DailyRuns)

		start, results := make(chan struct{}), make(chan error, 2)
		for range 2 {
			go func() {
				<-start
				_, err := s.ApplyProbePlans(t.Context(), in, v.ChangeID, true)
				results <- err
			}()
		}
		close(start)
		one, two := <-results, <-results
		if one != nil {
			one, two = two, one
		}
		require.NoError(t, one)
		require.ErrorIs(t, two, errProbeConflict)
		got := plan(t, 1)
		first.Revision++
		first.IntervalMinutes, first.NextRunAt = 9, got.NextRunAt
		require.Equal(t, first, got)
		require.Equal(t, held, plan(t, 2))
		require.EqualValues(t, 1, plan(t, 4).Revision)
	})

	for _, tc := range []struct{ name, query string }{
		{"manual stop", "UPDATE accounts SET schedulable=false WHERE id=2"},
		{"mapping edit", `UPDATE accounts SET credentials='{"model_mapping":{"second-text":"new-target"}}' WHERE id=2`},
		{"new hold without revision bump", "UPDATE sources_account_probe_plans SET isolated=true,isolated_at=now() WHERE account_id=2"},
		{"new pending probe", `INSERT INTO sources_account_probe_runs
			(account_id,request_key,bank_id,bank_name,bank_version,bank_revision,category,question,model,source,status)
			SELECT account_id,'fixture',bank_id,'fixture','v1',1,'','{}',model,'manual','running'
			FROM sources_account_probe_plans WHERE account_id=2`},
	} {
		t.Run("concurrent "+tc.name+" rejects the entire batch", func(t *testing.T) {
			s, _, _ := fresh(t)
			in := ProbeBatchInput{AccountIDs: []int64{1, 2}, ExistingAction: "guard_off", IntervalMinutes: 3}
			before, v := plan(t, 1), preview(t, s, in)
			s.accounts = probeBatchRepository{s.accounts, func([]*Account) { exec(t, tc.query) }}
			_, err := s.ApplyProbePlans(t.Context(), in, v.ChangeID, true)
			require.ErrorIs(t, err, errProbeConflict)
			require.Equal(t, before, plan(t, 1))
			require.True(t, plan(t, 2).GuardEnabled)
		})
	}

	t.Run("large guard updates stop at a stale continuation and resume without replay", func(t *testing.T) {
		ctx := t.Context()
		s, bank, _ := fresh(t)
		const total = probePlanBatchSize + 1
		exec(t, `INSERT INTO accounts(id,name,platform,type)
			SELECT id,'fixture','openai','apikey' FROM generate_series(5,$1::int) id`, total)
		exec(t, `TRUNCATE sources_account_probe_plans`)
		exec(t, `INSERT INTO sources_account_probe_plans(account_id,bank_id,model,enabled,interval_minutes,next_run_at)
			SELECT id,$1,'fixture-text',true,60,now()+interval '1 hour' FROM accounts`, bank.ID)
		s.accounts = &qualityFleetFixture{maxRead: 250}
		in := ProbeBatchInput{AllOpenAI: true, ExistingAction: "guard_on", IntervalMinutes: 3}
		first := preview(t, s, in)
		require.Equal(t, probePlanBatchSize, first.Updates)
		require.EqualValues(t, probePlanBatchSize, first.NextAfterID)
		require.Equal(t, probePlanBatchSize*24, first.DailyRuns)
		tail := in
		tail.AfterAccountID = first.NextAfterID
		last := preview(t, s, tail)
		require.Equal(t, 1, last.Updates)
		require.Zero(t, last.NextAfterID)
		ack, err := s.ApplyProbePlans(ctx, in, first.ChangeID, true)
		require.NoError(t, err)
		require.Equal(t, first.ChangeID, ack.ChangeID)
		exec(t, `UPDATE sources_account_probe_plans SET revision=revision+1 WHERE account_id=$1`, total)
		_, err = s.ApplyProbePlans(ctx, tail, last.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		require.False(t, plan(t, total).GuardEnabled)
		require.Equal(t, 1, apply(t, s, tail).Updates)
		var count int
		require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM sources_account_probe_plans
			WHERE enabled AND guard_enabled AND interval_minutes=60 AND revision=2`).Scan(&count))
		require.Equal(t, probePlanBatchSize, count)
		require.EqualValues(t, 3, plan(t, total).Revision)
	})
}
