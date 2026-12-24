//go:build integration

package repository

import (
	"context"
	"math"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestStopSchedulingAlsoStopsProbe(t *testing.T) {
	ctx := t.Context()
	tx := testEntTx(t)
	client := tx.Client()
	repo := newAccountRepositoryWithSQL(client, tx, nil)
	var bank int64
	require.NoError(t, scanSingleRow(ctx, tx, `INSERT INTO sources_probe_banks(name,version,questions)
		VALUES('fixture','v1','[]') RETURNING id`, nil, &bank))
	seed := func(platform string, isolated bool) int64 {
		t.Helper()
		a := mustCreateAccount(t, client, &service.Account{Name: "fixture", Platform: platform, Type: service.AccountTypeAPIKey})
		_, err := tx.ExecContext(ctx, `INSERT INTO sources_account_probe_plans
			(account_id,bank_id,bank_ids,model,enabled,guard_enabled,next_run_at,interval_minutes,isolated,isolated_at,wrong_streak)
			VALUES ($1,$2,ARRAY[$2::bigint],'text',true,true,now(),7,$3,CASE WHEN $3 THEN now() END,1)`, a.ID, bank, isolated)
		require.NoError(t, err)
		return a.ID
	}
	check := func(id int64, schedule, enabled, guard, isolated bool, reason string, revision int64) {
		t.Helper()
		var ok bool
		err := scanSingleRow(ctx, tx, `SELECT a.schedulable=$2 AND p.enabled=$3 AND (p.next_run_at IS NOT NULL)=$3
			AND p.guard_enabled=$4 AND p.isolated=$5 AND (p.isolated_at IS NOT NULL)=$5
			AND p.paused_reason=$6 AND p.revision=$7 AND p.interval_minutes=7 AND p.model='text'
			AND p.bank_id=$8 AND p.bank_ids=ARRAY[$8::bigint] AND (p.enabled OR (p.wrong_streak=0 AND p.correct_streak=0))
			FROM accounts a JOIN sources_account_probe_plans p ON p.account_id=a.id WHERE a.id=$1`,
			[]any{id, schedule, enabled, guard, isolated, reason, revision, bank}, &ok)
		require.NoError(t, err)
		require.True(t, ok, "unexpected plan state for synthetic row %d", id)
	}
	single := seed(service.PlatformOpenAI, false)
	held := seed(service.PlatformOpenAI, true)
	normal := seed(service.PlatformOpenAI, false)
	pending := seed(service.PlatformOpenAI, false)
	other := seed(service.PlatformAnthropic, false)
	untouched := seed(service.PlatformOpenAI, false)
	_, err := tx.ExecContext(ctx, `UPDATE sources_account_probe_plans SET enabled=false,next_run_at=NULL,
		paused_reason='unknown_result',wrong_streak=0 WHERE account_id=$1`, pending)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `INSERT INTO sources_account_probe_runs
		(account_id,request_key,source,status,bank_id,bank_name,bank_version,bank_revision,category,question,model)
		VALUES ($1,'old','scheduled','unknown',$3,'fixture','v1',1,'','{}','text'),
		($2,'sent','scheduled','running',$3,'fixture','v1',1,'','{}','text')`, pending, normal, bank)
	require.NoError(t, err)

	// A caller-owned transaction must cover both writes and the outbox.
	outer := newAccountRepositoryWithSQL(testEntClient(t), integrationDB, nil)
	scoped := dbent.NewTxContext(ctx, tx)
	_, err = tx.ExecContext(ctx, "SAVEPOINT before_toggle")
	require.NoError(t, err)
	require.NoError(t, outer.SetSchedulable(scoped, single, false))
	check(single, false, false, false, false, "", 2)
	_, err = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT before_toggle")
	require.NoError(t, err)
	check(single, true, true, true, false, "", 1)

	require.NoError(t, repo.SetSchedulable(ctx, single, false))
	require.NoError(t, repo.SetSchedulable(ctx, single, false))
	check(single, false, false, false, false, "", 2)
	require.NoError(t, repo.SetSchedulable(ctx, single, true))
	check(single, true, false, false, false, "", 2)
	off := false
	n, err := repo.BulkUpdate(ctx, []int64{normal, held, other, pending}, service.AccountBulkUpdate{Schedulable: &off})
	require.NoError(t, err)
	require.Equal(t, int64(4), n)
	check(normal, false, false, false, false, "", 2)
	check(held, false, false, true, true, "account_unavailable", 2)
	check(pending, false, false, true, false, "unknown_result", 1)
	check(other, false, true, true, false, "", 1)
	check(untouched, true, true, true, false, "", 1)
	on := true
	_, err = repo.BulkUpdate(ctx, []int64{held, normal}, service.AccountBulkUpdate{Schedulable: &on})
	require.NoError(t, err)
	check(held, true, false, true, true, "account_unavailable", 2)
	check(normal, true, false, false, false, "", 2)
	var preserved bool
	require.NoError(t, scanSingleRow(ctx, tx, `SELECT count(*)=2 AND bool_and(reviewed_at IS NULL)
		FROM sources_account_probe_runs WHERE (account_id=$1 AND status='unknown') OR (account_id=$2 AND status='running')`,
		[]any{pending, normal}, &preserved))
	require.True(t, preserved)
}

func TestStopSchedulingOwnedTransaction(t *testing.T) {
	ctx := t.Context()
	client := testEntClient(t)
	cache := &schedulerCacheRecorder{}
	repo := newAccountRepositoryWithSQL(client, integrationDB, cache)
	a := mustCreateAccount(t, client, &service.Account{Name: "fixture", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey})
	var bank int64
	t.Cleanup(func() {
		_, _ = integrationDB.ExecContext(context.Background(), "DELETE FROM scheduler_outbox WHERE account_id=$1", a.ID)
		_, _ = integrationDB.ExecContext(context.Background(), "DELETE FROM accounts WHERE id=$1", a.ID)
		_, _ = integrationDB.ExecContext(context.Background(), "DELETE FROM sources_probe_banks WHERE id=$1", bank)
	})
	require.NoError(t, integrationDB.QueryRowContext(ctx, `INSERT INTO sources_probe_banks(name,version,questions) VALUES('fixture','v1','[]') RETURNING id`).Scan(&bank))
	_, err := integrationDB.ExecContext(ctx, `INSERT INTO sources_account_probe_plans(account_id,bank_id,model,enabled,next_run_at,revision)
		VALUES($1,$2,'text',true,now(),$3)`, a.ID, bank, int64(math.MaxInt64))
	require.NoError(t, err)
	// Overflow deliberately rejects the second write, proving that an
	// error does not publish the account stop or an invalidation.
	require.Error(t, repo.SetSchedulable(ctx, a.ID, false))
	require.Empty(t, cache.setAccounts)
	got, err := repo.GetByID(ctx, a.ID)
	require.NoError(t, err)
	require.True(t, got.Schedulable)
	_, err = integrationDB.ExecContext(ctx, `UPDATE sources_account_probe_plans SET revision=1 WHERE account_id=$1`, a.ID)
	require.NoError(t, err)
	require.NoError(t, repo.SetSchedulable(ctx, a.ID, false))
	require.Len(t, cache.setAccounts, 1)
	require.False(t, cache.setAccounts[0].Schedulable)
	var ok bool
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT NOT enabled AND next_run_at IS NULL AND revision=2 FROM sources_account_probe_plans WHERE account_id=$1`, a.ID).Scan(&ok))
	require.True(t, ok)
}
