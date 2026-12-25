//go:build integration

package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func healthPostgres(t *testing.T) *AccountOperationsService {
	t.Helper()
	db := imageBufferPostgres(t)
	for _, name := range []string{"001_init.sql", "005_schema_parity.sql", "020_add_temp_unschedulable.sql",
		"030_add_account_expires_at.sql", "154_account_spark_shadow.sql", "314_sources_ops_health.sql", "314_sources_ops_health.sql"} {
		raw, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		tx, err := db.BeginTx(t.Context(), nil)
		require.NoError(t, err)
		_, err = tx.ExecContext(t.Context(), string(raw))
		if err != nil {
			_ = tx.Rollback()
		}
		require.NoError(t, err, name)
		require.NoError(t, tx.Commit(), name)
	}
	return &AccountOperationsService{db: db}
}

func healthExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), query, args...)
	require.NoError(t, err)
}

func healthTarget(id, rev int64) HealthPolicyTarget {
	return HealthPolicyTarget{ID: id, Revision: &rev}
}

func TestHealthLifecyclePostgres(t *testing.T) {
	s := healthPostgres(t)
	ctx := t.Context()
	healthExec(t, s.db, `INSERT INTO accounts(name, platform, type, credentials, error_message) VALUES
		('private-fixture-name','fixture','apikey','{"api_key":"secret-fixture-value"}','private-fixture-error'),
		('fixture-b','fixture','apikey','{"api_key":"   "}',NULL),
		('fixture-c','fixture','unrecognized','{"other":"unknown-fixture-value"}',NULL);
		INSERT INTO groups(name) VALUES ('group-a'),('group-b');
		INSERT INTO account_groups(account_id,group_id) VALUES (1,1),(1,2),(2,1);
		UPDATE accounts SET expires_at=now()-interval '1 day' WHERE id=1`)
	filter := HealthPageFilter{Page: 1, PageSize: 1}
	rows, total, err := s.ListHealthAccounts(ctx, filter)
	require.NoError(t, err)
	require.EqualValues(t, 3, total)
	require.Len(t, rows, 1)
	require.Equal(t, healthUnknown, rows[0].UpstreamAuth)
	require.Equal(t, "off", rows[0].EffectivePolicy.Mode)
	require.Equal(t, "not_checked", rows[0].Reason)
	require.NoError(t, s.TickHealth(ctx))
	events, _, err := s.ListHealthEvents(ctx, filter)
	require.NoError(t, err)
	require.Empty(t, events)

	in := HealthPolicyInput{Scope: "group", Targets: []HealthPolicyTarget{healthTarget(1, 0), healthTarget(2, 0)}, Mode: "on", IntervalMinutes: 10}
	count, err := s.SaveHealthPolicies(ctx, 1, in)
	require.NoError(t, err)
	require.Equal(t, 2, count)
	groups, total, err := s.ListHealthGroups(ctx, filter)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Equal(t, "on", groups[0].Policy.Mode)

	// A stale target rolls back even the earlier valid target's edit.
	in.Targets = []HealthPolicyTarget{healthTarget(1, 1), healthTarget(2, 0)}
	in.IntervalMinutes = 5
	_, err = s.SaveHealthPolicies(ctx, 1, in)
	require.ErrorIs(t, err, errHealthRevision)
	in.Targets = []HealthPolicyTarget{healthTarget(2, 1)}
	count, err = s.SaveHealthPolicies(ctx, 1, in)
	require.NoError(t, err)
	require.Equal(t, 1, count)

	override := HealthPolicyInput{Scope: "account", Targets: []HealthPolicyTarget{healthTarget(2, 0), healthTarget(99, 0)}, Mode: "off", IntervalMinutes: 60}
	_, err = s.SaveHealthPolicies(ctx, 1, override)
	require.ErrorIs(t, err, errHealthMissing)
	override.Targets = override.Targets[:1]
	_, err = s.SaveHealthPolicies(ctx, 1, override)
	require.NoError(t, err)

	// Two callers of the minute task still record one due check.
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- s.TickHealth(ctx) }()
	}
	for range 2 {
		require.NoError(t, <-results)
	}
	rows, total, err = s.ListHealthAccounts(ctx, HealthPageFilter{Page: 1, PageSize: 5, GroupID: 1, Platform: "other"})
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Equal(t, healthExpired, rows[0].State)
	require.Equal(t, "other", rows[0].Platform)
	require.Equal(t, healthUnknown, rows[0].UpstreamAuth)
	require.Equal(t, 5, rows[0].EffectivePolicy.IntervalMinutes)
	require.EqualValues(t, 2, *rows[0].EffectivePolicy.SourceGroupID)
	require.Equal(t, []int64{1, 2}, rows[0].GroupIDs)
	require.Equal(t, "not_checked", rows[1].Reason)
	require.Equal(t, "off", rows[1].EffectivePolicy.Mode)
	wire, err := json.Marshal(rows)
	require.NoError(t, err)
	for _, value := range []string{"private-fixture-name", "secret-fixture-value", "private-fixture-error", "unknown-fixture-value"} {
		require.NotContains(t, string(wire), value)
	}
	filter.AccountID, filter.PageSize = 1, 5
	events, total, err = s.ListHealthEvents(ctx, filter)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, "scheduled_check", events[0].Kind)

	out, err := s.CheckHealthAccount(ctx, 2, 1)
	require.NoError(t, err)
	require.Equal(t, healthMissing, out.State)
	out, err = s.CheckHealthAccount(ctx, 3, 1)
	require.NoError(t, err)
	require.Equal(t, healthUnknown, out.State)

	healthExec(t, s.db, `UPDATE accounts SET expires_at=now()+interval '1 day' WHERE id=1;
		UPDATE sources_ops_health_observations SET checked_at=now()-interval '1 day' WHERE account_id=1`)
	rows, total, err = s.ListHealthAccounts(ctx, HealthPageFilter{Page: 1, PageSize: 5, AccountID: 1, State: "unknown"})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, "observation_stale", rows[0].Reason)
	require.NoError(t, s.TickHealth(ctx))
	events, _, err = s.ListHealthEvents(ctx, filter)
	require.NoError(t, err)
	require.Equal(t, "recovered", events[0].Kind)
	require.Equal(t, healthHealthy, *events[0].State)

	override.Targets, override.Mode = []HealthPolicyTarget{healthTarget(2, 1)}, "inherit"
	_, err = s.SaveHealthPolicies(ctx, 1, override)
	require.NoError(t, err)
	rows, _, err = s.ListHealthAccounts(ctx, HealthPageFilter{Page: 1, PageSize: 5, AccountID: 2})
	require.NoError(t, err)
	require.Equal(t, "inherit", rows[0].Policy.Mode)
	require.Equal(t, "on", rows[0].EffectivePolicy.Mode)
	require.EqualValues(t, 2, rows[0].Policy.Revision)
	healthExec(t, s.db, `UPDATE accounts SET deleted_at=now() WHERE id=2`)
	_, err = s.CheckHealthAccount(ctx, 2, 1)
	require.ErrorIs(t, err, errHealthMissing)
}

func TestHealthSchedulingClaimsAndUnconfirmedResultsPostgres(t *testing.T) {
	s := healthPostgres(t)
	ctx := t.Context()
	healthExec(t, s.db, `INSERT INTO accounts(name,platform,type)
		VALUES ('fixture-a','fixture','apikey'),('fixture-b','fixture','apikey'),('fixture-c','fixture','apikey'),('fixture-d','fixture','apikey')`)
	in := HealthPolicyInput{Scope: "account", Targets: []HealthPolicyTarget{healthTarget(1, 0), healthTarget(2, 0), healthTarget(3, 0), healthTarget(4, 0)},
		Mode: "on", IntervalMinutes: 1, PauseOnInvalid: true}
	_, err := s.SaveHealthPolicies(ctx, 1, in)
	require.NoError(t, err)

	check := func(id int64, actor int64, restore bool, schedule healthSchedule) (HealthCheckResult, error) {
		return s.observeHealthAccount(ctx, id, actor, restore, schedule)
	}
	ensureValid := func(actionCtx context.Context, owner, account int64, enable bool, expected bool) {
		t.Helper()
		tx, err := s.db.BeginTx(actionCtx, nil)
		require.NoError(t, err)
		defer tx.Rollback()
		got, err := s.ValidateHealthScheduling(actionCtx, tx, owner, account, enable)
		require.NoError(t, err)
		require.Equal(t, expected, got)
	}
	calls := 0
	skipped := func(actionCtx context.Context, subsystem string, owner, account int64, enable bool) (bool, error) {
		calls++
		require.Equal(t, "health", subsystem)
		require.Equal(t, account, owner)
		require.False(t, enable)
		ensureValid(actionCtx, owner, account, enable, true)
		return false, nil // The shared scheduler kept its last candidate.
	}
	_, err = check(1, 1, false, skipped)
	require.NoError(t, err)
	require.Zero(t, calls)
	healthExec(t, s.db, `UPDATE sources_ops_health_observations SET checked_at=now()-interval '2 minutes' WHERE account_id=1`)
	out, err := check(1, 0, false, skipped)
	require.NoError(t, err)
	require.Equal(t, "skipped", out.SchedulingResult)
	healthExec(t, s.db, `UPDATE sources_ops_health_observations SET checked_at=now()-interval '2 minutes' WHERE account_id=1`)
	_, err = check(1, 0, false, skipped)
	require.NoError(t, err)
	require.Equal(t, 1, calls)
	_, err = check(1, 1, true, skipped)
	require.ErrorIs(t, err, errHealthRestore)

	fixedBeforeDispatch := func(actionCtx context.Context, _ string, owner, account int64, enable bool) (bool, error) {
		healthExec(t, s.db, `UPDATE accounts SET credentials='{"api_key":"fixture"}'::jsonb WHERE id=$1`, account)
		ensureValid(actionCtx, owner, account, enable, false)
		return false, nil
	}
	out, err = check(2, 0, false, fixedBeforeDispatch)
	require.NoError(t, err)
	require.Equal(t, "skipped", out.SchedulingResult)

	uncertain := func(actionCtx context.Context, _ string, owner, account int64, enable bool) (bool, error) {
		ensureValid(actionCtx, owner, account, enable, true)
		return false, errors.New("synthetic uncertain commit")
	}
	out, err = check(3, 0, false, uncertain)
	require.ErrorIs(t, err, errHealthAction)
	require.Equal(t, "unconfirmed", out.SchedulingResult)
	healthExec(t, s.db, `UPDATE sources_ops_health_observations SET checked_at=now()-interval '2 minutes' WHERE account_id=3`)
	_, err = check(3, 0, false, skipped)
	require.NoError(t, err)
	require.Equal(t, 1, calls)

	healthExec(t, s.db, `UPDATE accounts SET credentials='{"api_key":"fixture"}'::jsonb,schedulable=false WHERE id=3`)
	out, err = check(3, 1, true, uncertain)
	require.ErrorIs(t, err, errHealthAction)
	require.Equal(t, "unconfirmed", out.SchedulingResult)
	_, err = check(3, 1, true, skipped)
	require.ErrorIs(t, err, errHealthRestore)
	applied := func(actionCtx context.Context, _ string, owner, account int64, enable bool) (bool, error) {
		ensureValid(actionCtx, owner, account, enable, true)
		healthExec(t, s.db, `UPDATE accounts SET schedulable=$2 WHERE id=$1`, account, enable)
		return true, nil
	}
	out, err = check(4, 0, false, applied)
	require.NoError(t, err)
	require.Equal(t, "applied", out.SchedulingResult)
	healthExec(t, s.db, `UPDATE accounts SET credentials='{"api_key":"fixture"}'::jsonb WHERE id=4;
		UPDATE sources_ops_health_observations SET checked_at=now()-interval '2 minutes' WHERE account_id=4`)
	out, err = check(4, 0, false, applied)
	require.NoError(t, err)
	require.Equal(t, "applied", out.SchedulingResult)
	account, _, err := s.ListHealthAccounts(ctx, HealthPageFilter{Page: 1, PageSize: 5, AccountID: 4})
	require.NoError(t, err)
	require.True(t, account[0].Schedulable)
	require.False(t, account[0].PausePossible)

	events, _, err := s.ListHealthEvents(ctx, HealthPageFilter{Page: 1, PageSize: 10, AccountID: 3})
	require.NoError(t, err)
	require.Equal(t, "restore", events[0].Kind)
	require.Equal(t, "unconfirmed", *events[0].Result)
}
