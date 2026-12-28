//go:build integration

package handler

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func personalKey(t *testing.T, db *sql.DB, user int64) int64 {
	t.Helper()
	var key int64
	require.NoError(t, db.QueryRow("INSERT INTO api_keys(user_id,key,name) VALUES($1,$2,'personal') RETURNING id", user, uuid.NewString()).Scan(&key))
	return key
}

func spendKeys(db *sql.DB) *service.APIKeyService {
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	return service.NewAPIKeyService(nil, repository.NewUserRepository(client, db), nil, nil, nil, nil, &config.Config{})
}

func spendCount(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(query, args...).Scan(&n))
	return n
}

func recoverPersonal(t *testing.T, db *sql.DB, user int64) bool {
	t.Helper()
	tx, err := db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	var busy bool
	_, err = tx.Exec("SELECT id FROM users WHERE id=$1 FOR UPDATE", user)
	require.NoError(t, err)
	require.NoError(t, tx.QueryRow("SELECT sources_personal_spend_busy($1)", user).Scan(&busy))
	require.NoError(t, tx.Commit())
	return busy
}

func TestPersonalRecoveryDeleteFailurePostgres(t *testing.T) {
	f := fundsFixture(t)
	ctx := t.Context()
	user, err := f.users.GetByID(ctx, f.owner)
	require.NoError(t, err)
	key := personalKey(t, f.db, f.owner)
	keys := spendKeys(f.db)
	f.want(t, f.owner, "deposit", 0, f.amount(8), 200)
	f.cfg.Billing.InflightReservation.Enabled = false
	plan := f.plan(t, true)
	f.exec(t, "UPDATE sources_team_settings SET enabled=false")
	f.exec(t, `CREATE FUNCTION stop_clear() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic'; END $$;
 CREATE TRIGGER block_clear BEFORE DELETE ON sources_personal_spends FOR EACH ROW EXECUTE FUNCTION stop_clear()`)
	admit := func(cost float64) func() {
		c, done, err := keys.BeginPersonalSpend(ctx, f.owner, key)
		require.NoError(t, err)
		_, release, err := reserveInflightBalanceCtx(c, f.billing, &countingEstimator{priced: true, cost: cost}, &service.APIKey{ID: key, User: user, UserID: f.owner}, nil, service.InflightEstimateRequest{})
		require.NoError(t, err)
		release()
		return done
	}
	finish := admit(2)
	require.True(t, recoverPersonal(t, f.db, f.owner))
	finish()
	finish()
	require.Equal(t, 1, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spends WHERE phase='closed' AND estimate=0"))
	require.False(t, recoverPersonal(t, f.db, f.owner))
	admit(0.01)()
	f.exec(t, "DROP TRIGGER block_clear ON sources_personal_spends")
	f.exec(t, "UPDATE sources_personal_spends SET created_at=now()-interval '1 week'")
	require.False(t, recoverPersonal(t, f.db, f.owner))
	require.False(t, recoverPersonal(t, f.db, f.owner))
	require.Zero(t, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spends"))
	require.Equal(t, 2, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spend_receipts WHERE outcome='unsent'"))
	result, err := f.pay.ExecuteRefund(ctx, plan)
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Zero(t, f.money(t, f.owner))
}

func TestPersonalRecoveryCrashPostgres(t *testing.T) {
	// The child process gets only an ephemeral private socket as its working
	// directory, no DSN, password or existing server configuration.
	if os.Getenv("TEAM_SPEND_TEST_CHILD") == "1" {
		dir, err := os.Getwd()
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(filepath.Base(dir), "team-pg-"))
		db, err := sql.Open("postgres", fmt.Sprintf("host='%s' dbname=postgres user=fixture sslmode=disable", dir))
		require.NoError(t, err)
		var uid, kid int64
		require.NoError(t, db.QueryRow("SELECT user_id,id FROM api_keys WHERE name='personal'").Scan(&uid, &kid))
		keys := spendKeys(db)
		repo := service.NewUsageBillingLaneCombiner(repository.NewUsageBillingRepository(nil, db))
		for _, state := range []string{"unsent", "charged", "unknown"} {
			c, _, err := keys.BeginPersonalSpend(t.Context(), uid, kid)
			require.NoError(t, err)
			if state == "unsent" {
				continue
			}
			require.NoError(t, service.BeginPersonalDispatch(c))
			if state == "unknown" {
				service.ObservePersonalDispatch(c, 504)
				continue
			}
			service.ObservePersonalDispatch(c, 200)
			task, _ := wrapUsageRecordTaskContext(c, func(worker context.Context) {
				cmd := &service.UsageBillingCommand{APIKeyID: kid, UserID: uid, RequestID: uuid.NewString(), BalanceCost: 1}
				for _, applied := range []bool{true, false} {
					result, err := repo.Apply(worker, cmd)
					require.NoError(t, err)
					require.Equal(t, applied, result.Applied)
				}
			})
			task(t.Context())
		}
		// Deliberately leave the handler references outstanding on process exit.
		return
	}
	db, restart := restartableTeamDatabase(t)
	fixture := trialWithDatabase(t, db)
	personalKey(t, db, fixture.owner)
	var dir string
	require.NoError(t, db.QueryRow("SHOW unix_socket_directories").Scan(&dir))
	exe, err := os.Executable()
	require.NoError(t, err)
	proc := exec.CommandContext(t.Context(), exe, "-test.run=^TestPersonalRecoveryCrashPostgres$")
	proc.Dir = dir
	proc.Env = []string{"TEAM_SPEND_TEST_CHILD=1", "PATH=" + os.Getenv("PATH")}
	out, err := proc.CombinedOutput()
	require.NoError(t, err, "%s", out)
	require.Equal(t, 3, spendCount(t, db, "SELECT count(*) FROM sources_personal_spends"))
	// Verify the committed association also survives dedup archival.
	fixture.exec(t, `WITH moved AS (DELETE FROM usage_billing_dedup RETURNING request_id,api_key_id,request_fingerprint,created_at)
 INSERT INTO usage_billing_dedup_archive(request_id,api_key_id,request_fingerprint,created_at) SELECT * FROM moved`)
	fixture.db = restart()
	fixture.h.DB = fixture.db
	f := fundsForTrial(t, fixture)
	for range 2 {
		require.True(t, recoverPersonal(t, f.db, f.owner))
	}
	require.Equal(t, 1, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spends WHERE phase='unknown'"))
	require.Equal(t, 1, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_dispatches WHERE outcome='unknown'"))
	require.Equal(t, 1, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spend_receipts WHERE outcome='unsent' AND recovered"))
	require.Equal(t, 1, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spend_receipts WHERE outcome='charged' AND recovered AND billing_fingerprint IS NOT NULL"))
	require.Equal(t, 9., f.money(t, f.owner))
	f.exec(t, "UPDATE sources_personal_spends SET created_at=now()-interval '1 year'")
	f.want(t, f.owner, "deposit", 0, f.amount(1), 409)
	_, err = f.pay.ExecuteRefund(t.Context(), f.plan(t, true))
	require.ErrorIs(t, err, sourcesteams.ErrBusy)
	require.Equal(t, 9., f.money(t, f.owner))
}

func TestPersonalRecoveryDatabaseRestartPostgres(t *testing.T) {
	db, restart := restartableTeamDatabase(t)
	f := trialWithDatabase(t, db)
	keys := spendKeys(db)
	k := personalKey(t, db, f.owner)
	c, done, err := keys.BeginPersonalSpend(t.Context(), f.owner, k)
	require.NoError(t, err)
	// An open request is protected even when its timestamp appears old.
	f.exec(t, "UPDATE sources_personal_spends SET created_at=now()-interval '1 week'")
	require.True(t, recoverPersonal(t, db, f.owner))
	f.db = restart()
	f.h.DB = f.db
	require.Error(t, service.BeginPersonalDispatch(c))
	done()
	f.want(t, f.owner, "deposit", 0, f.amount(1), 200)
	require.Zero(t, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spends"))
	require.Equal(t, 1, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spend_receipts WHERE recovered AND outcome='unsent'"))
}

func TestPersonalRecoveryTransportPostgres(t *testing.T) {
	f := fundsFixture(t)
	keys := spendKeys(f.db)
	k := personalKey(t, f.db, f.owner)
	ctx := t.Context()
	code := make(chan int, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status := <-code
		w.WriteHeader(status)
		if status == 429 {
			_, _ = w.Write([]byte(`{"error":{"message":"fixture"}}`))
		}
	}))
	defer server.Close()
	upstream := repository.NewHTTPUpstream(f.cfg)
	for _, status := range []int{429, 200, 504} {
		c, done, err := keys.BeginPersonalSpend(ctx, f.owner, k)
		require.NoError(t, err)
		require.False(t, service.PersonalEstimateRequired(c))
		req, err := http.NewRequestWithContext(c, "POST", server.URL, nil)
		require.NoError(t, err)
		code <- status
		response, err := upstream.Do(req, "", f.owner, 1)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		if status == 200 {
			repo := repository.NewUsageBillingRepository(nil, f.db)
			result, err := repo.Apply(c, &service.UsageBillingCommand{UserID: f.owner, APIKeyID: k, RequestID: uuid.NewString(), BalanceCost: 1})
			require.NoError(t, err)
			require.True(t, result.Applied)
		}
		done()
		require.Equal(t, status == 504, recoverPersonal(t, f.db, f.owner))
	}
	require.Equal(t, 1, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spend_receipts WHERE outcome='rejected'"))
	require.Equal(t, 1, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spends WHERE phase='unknown'"))
	require.Equal(t, 9., f.money(t, f.owner))
}

func TestPersonalRecoveryBatchAndRollbackPostgres(t *testing.T) {
	f := fundsFixture(t)
	keys := spendKeys(f.db)
	k := personalKey(t, f.db, f.owner)
	ctx := t.Context()
	repo := repository.NewUsageBillingRepository(nil, f.db)
	cmds := make([]*service.UsageBillingCommand, 2)
	done := make([]func(), 2)
	for i := range cmds {
		s, finish, err := keys.BeginPersonalSpend(ctx, f.owner, k)
		require.NoError(t, err)
		require.NoError(t, service.BeginPersonalDispatch(s))
		service.ObservePersonalDispatch(s, 200)
		cmds[i] = &service.UsageBillingCommand{APIKeyID: k, UserID: f.owner, RequestID: uuid.NewString(), BalanceCost: 1, PersonalSpendID: service.PersonalSpendID(s, f.owner), PersonalDispatchSeq: service.PersonalDispatchSequence(s)}
		done[i] = finish
	}
	f.exec(t, `CREATE FUNCTION fixture_link_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'fixture';END $$;
	CREATE TRIGGER link_failure BEFORE UPDATE ON sources_personal_spends FOR EACH ROW WHEN (NEW.phase='charged') EXECUTE FUNCTION fixture_link_failure()`)
	_, err := repo.ApplyBatch(ctx, cmds)
	require.Error(t, err)
	require.Equal(t, 10., f.money(t, f.owner))
	require.Zero(t, spendCount(t, f.db, "SELECT count(*) FROM usage_billing_dedup"))
	f.exec(t, "DROP TRIGGER link_failure ON sources_personal_spends")
	for _, first := range []bool{true, false} {
		results, err := repo.ApplyBatch(ctx, cmds)
		require.NoError(t, err)
		for _, result := range results {
			require.Equal(t, first, result.Result.Applied)
		}
	}
	f.exec(t, "UPDATE sources_personal_spends SET billing_fingerprint='invalid' WHERE request_id=$1", cmds[0].PersonalSpendID)
	for _, finish := range done {
		finish()
		finish()
	}
	require.True(t, recoverPersonal(t, f.db, f.owner))
	require.Equal(t, 1, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spends WHERE phase='charged'"))
	require.Equal(t, 8., f.money(t, f.owner))
	f.exec(t, "UPDATE sources_personal_spends SET billing_fingerprint=$1 WHERE request_id=$2", cmds[0].RequestFingerprint, cmds[0].PersonalSpendID)
	require.False(t, recoverPersonal(t, f.db, f.owner))
	require.False(t, recoverPersonal(t, f.db, f.owner))
	require.Equal(t, 2, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spend_receipts WHERE outcome='charged'"))
	require.Equal(t, 1, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spend_receipts WHERE outcome='charged' AND recovered"))
	f.exec(t, "INSERT INTO sources_personal_spends(user_id,request_id) VALUES($1,$2)", f.owner, uuid.NewString())
	require.True(t, recoverPersonal(t, f.db, f.owner))
}

func TestPersonalRecoveryConcurrentFundsPostgres(t *testing.T) {
	f := fundsFixture(t)
	ctx := t.Context()
	keys := spendKeys(f.db)
	plan := f.plan(t, false)
	_, done, err := keys.BeginPersonalSpend(ctx, f.owner)
	require.NoError(t, err)
	var wg sync.WaitGroup
	gate := make(chan struct{})
	var refundErr error
	var transfer trialResponse
	wg.Go(func() { <-gate; _, refundErr = f.pay.ExecuteRefund(ctx, plan) })
	wg.Go(func() { <-gate; transfer = f.request(f.owner, "deposit", 0, f.amount(10)) })
	close(gate)
	wg.Wait()
	require.ErrorIs(t, refundErr, sourcesteams.ErrBusy)
	require.Equal(t, http.StatusConflict, transfer.code)
	require.Equal(t, 10., f.money(t, f.owner))
	done()
	require.False(t, recoverPersonal(t, f.db, f.owner))
	f.want(t, f.owner, "deposit", 0, f.amount(10), 200)
	require.Zero(t, f.money(t, f.owner))
	_, _, err = keys.BeginPersonalSpend(ctx, f.owner)
	require.ErrorIs(t, err, service.ErrInsufficientBalance)
}

// Synthetic local latency, not a throughput target. Run serial and concurrent
// admission separately. No network requests or paid usage are generated.
func TestPersonalRecoveryCostPostgres(t *testing.T) {
	f := fundsFixture(t)
	keys := spendKeys(f.db)
	const samples = 100
	// Local reference for the prior two-statement transaction + DELETE.
	// Keep the old query shape inside an isolated test, never in production.
	legacy := make([]time.Duration, samples)
	for i := range legacy {
		start := time.Now()
		id := uuid.NewString()
		tx, err := f.db.Begin()
		require.NoError(t, err)
		_, err = tx.Exec("INSERT INTO sources_personal_spends(user_id,request_id) SELECT id,$2 FROM users WHERE id=$1 AND balance>0 FOR SHARE", f.owner, id)
		require.NoError(t, err)
		var funded bool
		require.NoError(t, tx.QueryRow("SELECT EXISTS(SELECT 1 FROM sources_team_ledger l JOIN sources_teams t ON t.id=l.team_id WHERE actor_user_id=$1 AND action='deposit' AND t.deleted_at IS NULL)", f.owner).Scan(&funded))
		require.NoError(t, tx.Commit())
		f.exec(t, "DELETE FROM sources_personal_spends WHERE user_id=$1 AND request_id=$2", f.owner, id)
		legacy[i] = time.Since(start)
	}
	sort.Slice(legacy, func(i, j int) bool { return legacy[i] < legacy[j] })
	t.Logf("synthetic previous SQL pattern p50=%v p95=%v", legacy[49], legacy[94])
	for _, workers := range []int{1, 4} {
		durations := make([]time.Duration, samples)
		errs := make([]error, samples)
		var wg sync.WaitGroup
		start := time.Now()
		for worker := range workers {
			wg.Go(func() {
				for i := worker; i < samples; i += workers {
					began := time.Now()
					_, done, err := keys.BeginPersonalSpend(t.Context(), f.owner)
					errs[i] = err
					done()
					durations[i] = time.Since(began)
				}
			})
		}
		wg.Wait()
		elapsed := time.Since(start)
		for _, err := range errs {
			require.NoError(t, err)
		}
		sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
		t.Logf("synthetic registration + cleanup workers=%d p50=%v p95=%v rate=%.0f/s", workers, durations[49], durations[94], samples/elapsed.Seconds())
	}
	require.Zero(t, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spends"))
	require.Equal(t, 2*samples, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spend_receipts"))
}

// The first partial deposit commits while registration is queued on the
// same user. A ledger lookup in the locking statement would miss the deposit.
func TestPersonalRegistrationWaitsForDepositPostgres(t *testing.T) {
	f := fundsFixture(t)
	tx, err := f.db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	var pid int
	require.NoError(t, tx.QueryRow("UPDATE users SET balance=balance-1 WHERE id=$1 RETURNING pg_backend_pid()", f.owner).Scan(&pid))
	keys := spendKeys(f.db)
	var wg sync.WaitGroup
	var funded bool
	var admissionErr error
	wg.Go(func() {
		ctx, done, err := keys.BeginPersonalSpend(t.Context(), f.owner)
		admissionErr = err
		funded = service.PersonalEstimateRequired(ctx)
		done()
	})
	require.Eventually(t, func() bool {
		var blocked bool
		err := f.db.QueryRow("SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))", pid).Scan(&blocked)
		return err == nil && blocked
	}, 2*time.Second, 10*time.Millisecond)
	_, err = tx.Exec(`INSERT INTO sources_team_ledger(team_id,actor_user_id,action,amount,team_balance_after,ref_id)
		VALUES($1,$2,'deposit',1,1,$3)`, f.team, f.owner, uuid.NewString())
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	wg.Wait()
	require.NoError(t, admissionErr)
	require.True(t, funded)
}

func TestPersonalRegistrationPendingHistoryPostgres(t *testing.T) {
	f := fundsFixture(t)
	ctx := t.Context()
	plan := f.plan(t, true)
	const pending = 20000
	f.exec(t, `INSERT INTO sources_personal_spends(user_id,request_id,phase,owner_lock)
		SELECT $1,gen_random_uuid(),'unknown',i FROM generate_series(1,$2) i`, f.owner, pending)
	// Fail deterministically if admission falls back to the exhaustive sweep.
	var original string
	require.NoError(t, f.db.QueryRow("SELECT pg_get_functiondef('sources_personal_spend_busy(bigint)'::regprocedure)").Scan(&original))
	f.exec(t, `CREATE OR REPLACE FUNCTION sources_personal_spend_busy(target bigint) RETURNS boolean LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'unexpected admission sweep'; END $$`)
	keys := spendKeys(f.db)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() {
			_, done, err := keys.BeginPersonalSpend(ctx, f.owner)
			errs[i] = err
			done()
		})
	}
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	f.exec(t, original)
	require.Equal(t, pending, spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spends WHERE phase='unknown'"))
	require.Equal(t, len(errs), spendCount(t, f.db, "SELECT count(*) FROM sources_personal_spend_receipts WHERE outcome='unsent' AND NOT recovered"))
	f.want(t, f.owner, "deposit", 0, f.amount(1), 409)
	_, err := f.pay.ExecuteRefund(ctx, plan)
	require.ErrorIs(t, err, sourcesteams.ErrBusy)
}

func TestPersonalRecoveryPricedAdmissionPostgres(t *testing.T) {
	f := fundsFixture(t)
	f.cfg.Billing.InflightReservation.Enabled = false
	f.want(t, f.owner, "deposit", 0, f.amount(1), 200)
	ctx := t.Context()
	user, err := f.users.GetByID(ctx, f.owner)
	require.NoError(t, err)
	live, err := f.billing.ReserveInflight(ctx, user, nil, nil, 1)
	require.NoError(t, err)
	defer live.HandlerDone()
	key := personalKey(t, f.db, f.owner)
	f.exec(t, `INSERT INTO sources_personal_spends(user_id,request_id,phase,owner_lock,estimate,api_key_id,billing_request_id,billing_fingerprint)
		SELECT $1,gen_random_uuid(),phase,42,1,$2,ref,'proof' FROM (VALUES
			('admitted','unsent'), ('rejected','rejected'), ('charged','verified'),
			('charged','missing'), ('unknown','unknown'), ('sent','sent'), ('legacy_unknown','legacy')
		) AS history(phase,ref)`, f.owner, key)
	f.exec(t, `INSERT INTO usage_billing_dedup_archive(request_id,api_key_id,request_fingerprint,created_at)
		VALUES('verified',$1,'proof',now())`, key)
	// A live peer and every unresolved or unproven estimate must still count.
	fit, err := f.billing.ReserveInflight(ctx, user, nil, nil, 4)
	require.NoError(t, err)
	defer fit.HandlerDone()
	require.Equal(t, 3, spendCount(t, f.db, `SELECT count(*) FROM sources_personal_spend_receipts
		WHERE recovered AND billing_request_id IN ('unsent','rejected','verified')`))
	_, err = f.billing.ReserveInflight(ctx, user, nil, nil, 0.01)
	require.ErrorIs(t, err, service.ErrInsufficientBalance)
	require.Equal(t, 4, spendCount(t, f.db, `SELECT count(*) FROM sources_personal_spends WHERE estimate=1
		AND billing_request_id IN ('missing','unknown','sent','legacy')`))
}
