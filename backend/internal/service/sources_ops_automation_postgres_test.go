//go:build integration

package service

import (
	"database/sql"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func automationTestPostgres(t *testing.T) *sql.DB {
	t.Helper()
	db := probeBatchPostgres(t)
	for _, name := range []string{"020_add_temp_unschedulable.sql", "030_add_account_expires_at.sql", "036_scheduler_outbox.sql",
		"037_add_account_rate_multiplier.sql", "067_add_account_load_factor.sql", "154_account_spark_shadow.sql",
		"270_sources_request_speed.sql", "313_sources_ops_automation.sql", "316_sources_ops_holds.sql"} {
		raw, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		_, err = db.ExecContext(t.Context(), string(raw))
		require.NoError(t, err, name)
	}
	return db
}

func automationTestExec(t *testing.T, db *sql.DB, statement string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), statement, args...)
	require.NoError(t, err)
}

func TestAutomationPreviewAndSavePostgres(t *testing.T) {
	ctx, db := t.Context(), automationTestPostgres(t)
	s := &AccountOperationsService{db: db}
	automationTestExec(t, db, `INSERT INTO accounts (name,platform,type,credentials) VALUES
		('fixture-first','openai','oauth','{"access_token":"synth-credential"}'),('fixture-second','openai','apikey','{}');
		INSERT INTO groups (name, platform) VALUES ('fixture-group','openai');
		INSERT INTO account_groups (account_id,group_id) VALUES (1,1),(2,1)`)
	in := AutomationPlanRequest{AccountID: 1, Schedule: AutomationSchedule{Mode: "relative", TimeZone: "UTC", AfterMinutes: 15, DurationMinutes: 60}}
	preview, err := s.PreviewAutomationPlan(ctx, 7, in)
	require.NoError(t, err)
	require.False(t, preview.CanSave)
	require.Equal(t, "disabled", preview.Reason)
	require.NoError(t, s.TickAutomation(ctx))
	assertNoPlans := func() {
		var count int
		require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM sources_ops_automation_plans`).Scan(&count))
		require.Zero(t, count)
	}
	assertNoPlans()
	config := defaultAutomationConfig()
	config.TimerEnabled = true
	config.Templates = []AutomationTemplate{{Enabled: true, AuthType: AccountTypeOAuth, Concurrency: 4, Priority: 44, LoadFactor: 5}}
	config, err = s.SaveAutomationConfig(ctx, 7, config)
	require.NoError(t, err)
	require.EqualValues(t, 1, config.Revision)
	stale := config
	stale.Revision = 0
	_, err = s.SaveAutomationConfig(ctx, 7, stale)
	require.ErrorIs(t, err, errAutomationStale)
	rate := 0.75
	create := &CreateAccountInput{Type: AccountTypeOAuth, GroupIDs: []int64{1}, RateMultiplier: &rate, Credentials: map[string]any{"fixture": "fixture"}}
	require.NoError(t, s.ApplyAutomationTemplate(ctx, create))
	require.Equal(t, 4, create.Concurrency)
	require.Equal(t, 44, create.Priority)
	require.Equal(t, 5, *create.LoadFactor)
	require.Equal(t, &rate, create.RateMultiplier)
	require.Equal(t, []int64{1}, create.GroupIDs)
	require.Equal(t, "fixture", create.Credentials["fixture"])

	automationTestExec(t, db, `UPDATE accounts SET schedulable=false WHERE id=2`)
	preview, err = s.PreviewAutomationPlan(ctx, 7, in)
	require.NoError(t, err)
	require.False(t, preview.CanSave)
	require.Equal(t, []int64{1}, preview.GroupRisks)
	require.Equal(t, "last_candidate", preview.Reason)
	automationTestExec(t, db, `UPDATE accounts SET schedulable=true WHERE id=2`)
	preview, err = s.PreviewAutomationPlan(ctx, 7, in)
	require.NoError(t, err)
	require.True(t, preview.CanSave)
	encoded, err := json.Marshal(preview)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "synth-credential")
	assertNoPlans()

	confirm := AutomationPlanConfirmation{AutomationPlanRequest: in, IssuedAt: preview.IssuedAt, Confirmation: preview.Confirmation}
	_, err = s.SaveAutomationPlan(ctx, 7, confirm)
	require.ErrorIs(t, err, errAutomationInvalid)
	confirm.Confirm = true
	_, err = s.SaveAutomationPlan(ctx, 8, confirm)
	require.ErrorIs(t, err, errAutomationStale)
	forged := confirm
	forged.Schedule.AfterMinutes++
	_, err = s.SaveAutomationPlan(ctx, 7, forged)
	require.ErrorIs(t, err, errAutomationStale)
	assertNoPlans()

	var plans [2]AutomationPlan
	var errs [2]error
	var wg sync.WaitGroup
	for index := range plans {
		wg.Go(func() { plans[index], errs[index] = s.SaveAutomationPlan(ctx, 7, confirm) })
	}
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	plan := plans[0]
	require.Equal(t, plan.ID, plans[1].ID)
	require.Equal(t, "scheduled", plan.State)
	list, total, err := s.ListAutomationPlans(ctx, AutomationQuery{AccountID: 1, State: "scheduled", Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, list, 1)
	_, err = s.UpdateAutomationPlan(ctx, 7, plan.ID, plan.Revision+1, false)
	require.ErrorIs(t, err, errAutomationStale)
	canceled, err := s.UpdateAutomationPlan(ctx, 7, plan.ID, plan.Revision, false)
	require.NoError(t, err)
	require.Equal(t, "canceled", canceled.State)
	_, total, err = s.ListAutomationAudit(ctx, AutomationQuery{Action: "plan_saved", Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)

	// Group and account edits between authorization and execution require a
	// new preview; the background may not touch an old account configuration.
	preview, err = s.PreviewAutomationPlan(ctx, 7, in)
	require.NoError(t, err)
	require.True(t, preview.CanSave)
	plan, err = s.SaveAutomationPlan(ctx, 7, AutomationPlanConfirmation{AutomationPlanRequest: in, IssuedAt: preview.IssuedAt, Confirmation: preview.Confirmation, Confirm: true})
	require.NoError(t, err)
	automationTestExec(t, db, `UPDATE sources_ops_automation_plans SET execute_at=now()-interval '1 minute' WHERE id=$1`, plan.ID)
	automationTestExec(t, db, `UPDATE accounts SET priority=10 WHERE id=1`)
	require.NoError(t, s.TickAutomation(ctx))
	var schedulable bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT schedulable FROM accounts WHERE id=1`).Scan(&schedulable))
	require.True(t, schedulable)
	logs, _, err := s.ListAutomationAudit(ctx, AutomationQuery{AccountID: 1, Action: "pause_skipped", Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.Len(t, logs, 1)
	require.Equal(t, "account_changed", logs[0].Reason)
}

func TestAutomationPromotionPostgres(t *testing.T) {
	ctx, db := t.Context(), automationTestPostgres(t)
	s := &AccountOperationsService{db: db}
	automationTestExec(t, db, `INSERT INTO groups (name,platform) VALUES ('fixture-group','openai');
		INSERT INTO accounts (name,platform,type) VALUES ('fixture-old','openai','oauth')`)
	config := defaultAutomationConfig()
	config.Promotion = AutomationPromotionPolicy{Enabled: true, GroupIDs: []int64{1}, Successes: 2, Step: 1, Maximum: 4, CooldownMinutes: 1}
	config, err := s.SaveAutomationConfig(ctx, 7, config)
	require.NoError(t, err)
	automationTestExec(t, db, `UPDATE sources_ops_automation_policy SET changed_at=now()-interval '10 minutes';
		UPDATE accounts SET created_at=now()-interval '11 minutes' WHERE id=1;
		INSERT INTO accounts (name,platform,type,created_at) VALUES ('fixture-new','openai','oauth',now()-interval '5 minutes');
		INSERT INTO account_groups (account_id,group_id) VALUES (1,1),(2,1)`)
	require.NoError(t, s.RefreshAutomationRuntime(ctx))
	for _, id := range []int64{1, 2} {
		input := &OpenAIRecordUsageInput{Account: &Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 3},
			Result: &OpenAIForwardResult{Usage: OpenAIUsage{OutputTokens: 9}}, PricingAt: time.Now().Add(-2 * time.Minute)}
		usage := &UsageLog{AccountID: id, APIKeyID: 1, GroupID: new(int64(1)), Model: "fixture-text", RequestID: "fixture-one"}
		require.NoError(t, s.RecordAutomationCompletion(ctx, input, usage, true))
		require.NoError(t, s.RecordAutomationCompletion(ctx, input, usage, true))
		usage.RequestID = "fixture-two"
		require.NoError(t, s.RecordAutomationCompletion(ctx, input, usage, false))
		require.NoError(t, s.RecordAutomationCompletion(ctx, input, usage, true))
	}
	var count int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM sources_ops_automation_completions`).Scan(&count))
	require.Equal(t, 4, count)
	require.NoError(t, s.TickAutomation(ctx))
	require.NoError(t, s.TickAutomation(ctx))
	var oldValue, newValue int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT (SELECT concurrency FROM accounts WHERE id=1),(SELECT concurrency FROM accounts WHERE id=2)`).Scan(&oldValue, &newValue))
	require.Equal(t, 3, oldValue)
	require.Equal(t, 4, newValue)
	records, total, err := s.ListAutomationAudit(ctx, AutomationQuery{Action: "promotion_applied", Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, records, 1)
	require.Equal(t, config.Revision, records[0].PolicyRevision)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM usage_logs`).Scan(&count))
	require.Zero(t, count)
}

func TestAutomationAdmissionEvidencePostgres(t *testing.T) {
	ctx, db := t.Context(), automationTestPostgres(t)
	automationTestExec(t, db, `INSERT INTO accounts (name,platform,type,schedulable) VALUES ('fixture-initial','openai','oauth',false);
		INSERT INTO sources_probe_banks (name,version,questions) VALUES ('fixture-bank','v1','[]');
		INSERT INTO sources_ops_automation_plans (account_id,actor_id,policy_revision,kind,state,spec,account_fence,group_ids,hold_started_at)
		VALUES (1,7,1,'admission','awaiting_probe','{"admission":{"enabled":true,"model":"fixture-text","bank_ids":[1],"maximum_age_minutes":60}}','fixture-fence','{}',now()-interval '10 minutes');
		INSERT INTO sources_account_probe_runs (account_id,request_key,source,status,bank_id,bank_name,bank_version,bank_revision,category,question,model,bank_ids)
		VALUES (1,'fixture','manual','passed',1,'fixture-bank','v1',1,'fixture','{}','fixture-text','{1}')`)
	plan, err := scanAutomationPlan(db.QueryRowContext(ctx, `SELECT `+automationPlanFields+` FROM sources_ops_automation_plans WHERE id=1`))
	require.NoError(t, err)
	target, err := readAutomationTarget(ctx, db, 1)
	require.NoError(t, err)
	proof := func(expected int64, expectedReason string) {
		t.Helper()
		id, reason, err := readAutomationAdmissionEvidence(ctx, db, plan, target, time.Now())
		require.NoError(t, err)
		require.Equal(t, expected, id)
		require.Equal(t, expectedReason, reason)
	}
	proof(0, "probe_stale")
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	require.NoError(t, StampAutomationProbeClaim(ctx, tx, &Account{ID: 1, Type: AccountTypeOAuth, Platform: PlatformOpenAI, UpdatedAt: target.version}, 1, 0))
	require.NoError(t, tx.Commit())
	proof(1, "")
	automationTestExec(t, db, `UPDATE sources_account_probe_runs SET status='unknown' WHERE id=1`)
	proof(0, "probe_unresolved")
	automationTestExec(t, db, `UPDATE sources_account_probe_runs SET status='incorrect',reviewed_at=now() WHERE id=1`)
	proof(0, "probe_not_passed")
	automationTestExec(t, db, `UPDATE sources_account_probe_runs SET status='passed' WHERE id=1;
		UPDATE sources_probe_banks SET revision=2 WHERE id=1`)
	proof(0, "probe_stale")
}

func TestAutomationOwnedHoldPostgres(t *testing.T) {
	ctx, db := t.Context(), automationTestPostgres(t)
	s := &AccountOperationsService{db: db}
	automationTestExec(t, db, `INSERT INTO accounts(name,platform,type,credentials) VALUES ('first','openai','oauth','{}'),('second','openai','oauth','{}');
 INSERT INTO groups(name,platform) VALUES ('fixture','openai');
 INSERT INTO account_groups(account_id,group_id) VALUES(1,1),(2,1)`)
	config := defaultAutomationConfig()
	config.TimerEnabled = true
	_, err := s.SaveAutomationConfig(ctx, 7, config)
	require.NoError(t, err)
	pause := func() int64 {
		in := AutomationPlanRequest{AccountID: 1, Schedule: AutomationSchedule{Mode: "relative", TimeZone: "UTC", AfterMinutes: 15, DurationMinutes: 60}}
		preview, err := s.PreviewAutomationPlan(ctx, 7, in)
		require.NoError(t, err)
		plan, err := s.SaveAutomationPlan(ctx, 7, AutomationPlanConfirmation{AutomationPlanRequest: in, IssuedAt: preview.IssuedAt, Confirmation: preview.Confirmation, Confirm: true})
		require.NoError(t, err)
		automationTestExec(t, db, `UPDATE sources_ops_automation_plans SET execute_at=now()-interval '1 minute' WHERE id=$1`, plan.ID)
		require.NoError(t, s.TickAutomation(ctx))
		var owner int64
		require.NoError(t, db.QueryRow("SELECT owner_id FROM sources_ops_holds WHERE account_id=1").Scan(&owner))
		require.Equal(t, plan.ID, owner)
		return owner
	}
	check := func(want bool) {
		var enabled bool
		require.NoError(t, db.QueryRow("SELECT schedulable FROM accounts WHERE id=1").Scan(&enabled))
		require.Equal(t, want, enabled)
	}
	automationTestExec(t, db, `INSERT INTO sources_probe_banks(name,version,questions) VALUES ('fixture','v1','[]');
 INSERT INTO sources_account_probe_plans(account_id,bank_id,model,enabled,next_run_at,guard_enabled)
 VALUES(1,1,'fixture',true,now(),true)`)
	checkStopped := func() {
		t.Helper()
		var stopped bool
		require.NoError(t, db.QueryRow(`SELECT NOT enabled AND next_run_at IS NULL AND NOT guard_enabled AND revision=2
            FROM sources_account_probe_plans WHERE account_id=1`).Scan(&stopped))
		require.True(t, stopped)
	}
	id := pause()
	checkStopped()
	check(false)
	automationTestExec(t, db, `UPDATE sources_ops_automation_plans SET execute_at=now()-interval '1 minute' WHERE id=$1`, id)
	require.NoError(t, s.TickAutomation(ctx))
	check(true)
	checkStopped()
	id = pause()
	automationTestExec(t, db, `UPDATE accounts SET schedulable=false,updated_at=clock_timestamp() WHERE id=1`)
	automationTestExec(t, db, `UPDATE sources_ops_automation_plans SET execute_at=now()-interval '1 minute' WHERE id=$1`, id)
	require.NoError(t, s.TickAutomation(ctx))
	check(false)
}

func TestAutomationAdmissionOwnerTransactionPostgres(t *testing.T) {
	ctx, db := t.Context(), automationTestPostgres(t)
	ops := &AccountOperationsService{db: db}
	cli := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	automationTestExec(t, db, `INSERT INTO groups(name,platform) VALUES ('fixture','openai');
 INSERT INTO sources_ops_automation_policy(singleton,revision,config,changed_at) VALUES (true,1,'{}',now())`)
	cfg := defaultAutomationConfig()
	cfg.Revision = 1
	cfg.Admission = AutomationAdmissionPolicy{Enabled: true, Model: "fixture-text", BankIDs: []int64{1}, GroupIDs: []int64{1}, MaximumAgeMinutes: 60}
	for _, commit := range []bool{false, true} {
		tx, err := cli.Tx(ctx)
		require.NoError(t, err)
		txctx := dbent.NewTxContext(ctx, tx)
		_, err = tx.Client().ExecContext(txctx, `INSERT INTO accounts(id,name,platform,type,credentials,schedulable) VALUES (1,'fixture','openai','oauth','{}',false);
 INSERT INTO account_groups(account_id,group_id) VALUES(1,1)`)
		require.NoError(t, err)
		require.NoError(t, ops.RegisterAutomationAdmission(txctx, 1, 0, cfg, ops.RegisterOperationalAdmissionOwner))
		if commit {
			require.NoError(t, tx.Commit())
		} else {
			require.NoError(t, tx.Rollback())
		}
		for _, table := range []string{"accounts", "account_groups", "sources_ops_automation_plans", "sources_ops_holds", "sources_ops_automation_audit"} {
			var count int
			require.NoError(t, db.QueryRow("SELECT count(*) FROM "+table).Scan(&count))
			if commit {
				require.Equal(t, 1, count, table)
			} else {
				require.Zero(t, count, table)
			}
		}
	}
}
