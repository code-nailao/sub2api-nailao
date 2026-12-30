//go:build integration

package repository

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

type hubLedgerFixture struct {
	service.HubLedger
	base service.HubTask
	rows *hubFixtureRows
}

// HubReserve and HubFinish commit their own transactions. Track the exact
// synthetic owners, including auxiliary candidates created by a subtest.
type hubFixtureRows struct {
	users, groups, accounts pq.Int64Array
	originalKeyHash         string
}

func (f *hubFixtureRows) cleanup(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tx, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	// Revocation can replace the stored key. The DELETE trigger also
	// invalidates the final key, so remove both hashes after deleting it.
	var keys pq.Int64Array
	var hashes pq.StringArray
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT ARRAY(SELECT id FROM api_keys WHERE user_id=ANY($1)),
        ARRAY(SELECT encode(sha256(convert_to(key,'UTF8')),'hex') FROM api_keys WHERE user_id=ANY($1))`, f.users).Scan(&keys, &hashes))
	hashes = append(hashes, f.originalKeyHash)
	remove := func(query string, args ...any) {
		t.Helper()
		_, err := tx.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	remove(`DELETE FROM sources_usage_evidence WHERE event_id IN
        (SELECT sha256(convert_to(api_key_id::text || ':model-hub:' || id,'UTF8'))
         FROM sources_model_hub_tasks WHERE group_id=ANY($1))`, f.groups)
	remove(`DELETE FROM sources_model_hub_review_events WHERE task_id IN
        (SELECT id FROM sources_model_hub_tasks WHERE group_id=ANY($1))`, f.groups)
	remove("DELETE FROM sources_model_hub_tasks WHERE group_id=ANY($1)", f.groups)
	remove("DELETE FROM sources_model_hub_catalog WHERE group_id=ANY($1)", f.groups)
	remove("DELETE FROM sources_model_hub_bindings WHERE group_id=ANY($1)", f.groups)
	remove("DELETE FROM usage_logs WHERE api_key_id=ANY($1)", keys)
	remove("DELETE FROM usage_billing_dedup WHERE api_key_id=ANY($1)", keys)
	remove("DELETE FROM usage_billing_dedup_archive WHERE api_key_id=ANY($1)", keys)
	remove("DELETE FROM usage_group_daily_rollups WHERE group_id=ANY($1)", f.groups)
	remove("DELETE FROM api_keys WHERE user_id=ANY($1)", f.users)
	remove("DELETE FROM users WHERE id=ANY($1)", f.users)
	remove("DELETE FROM accounts WHERE id=ANY($1)", f.accounts)
	remove("DELETE FROM groups WHERE id=ANY($1)", f.groups)
	// Bulk updates leave the scalar identifiers NULL and use a JSON array.
	remove(`DELETE FROM scheduler_outbox WHERE account_id=ANY($1) OR group_id=ANY($2)
        OR (event_type=$3 AND account_id IS NULL AND group_id IS NULL
            AND payload->'account_ids'=jsonb_build_array(($1::bigint[])[1]))`,
		f.accounts, f.groups, service.SchedulerOutboxEventAccountBulkChanged)
	remove("DELETE FROM auth_cache_invalidation_outbox WHERE cache_key=ANY($1)", hashes)
	require.NoError(t, tx.Commit())
}

func newHubLedgerFixture(t *testing.T) hubLedgerFixture {
	t.Helper()
	c := testEntClient(t)
	rows := &hubFixtureRows{}
	t.Cleanup(func() { rows.cleanup(t) })
	group := mustCreateGroup(t, c, &service.Group{
		Name: uuid.NewString(), Platform: service.PlatformOpenAI, RateMultiplier: 2,
	})
	rows.groups = append(rows.groups, group.ID)
	user := mustCreateUser(t, c, &service.User{Balance: 20, Concurrency: 4})
	rows.users = append(rows.users, user.ID)
	key := mustCreateApiKey(t, c, &service.APIKey{
		UserID: user.ID, GroupID: &group.ID, Quota: 20, RateLimit5h: 20, RateLimit1d: 20, RateLimit7d: 20,
	})
	rows.originalKeyHash = service.HashUsageRequestPayload([]byte(key.Key))
	account := mustCreateAccount(t, c, &service.Account{
		Name: uuid.NewString(), Type: service.AccountTypeAPIKey, Platform: group.Platform, Concurrency: 4,
		Credentials: map[string]any{"base_url": "https://fixture.invalid/api/v1", "api_key": uuid.NewString()},
		Extra:       map[string]any{"quota_limit": 20, "quota_daily_limit": 20, "quota_weekly_limit": 20},
	})
	rows.accounts = append(rows.accounts, account.ID)
	_, err := c.AccountGroup.Create().SetAccountID(account.ID).SetGroupID(group.ID).Save(t.Context())
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(t.Context(), "INSERT INTO sources_model_hub_bindings(group_id,account_ids) VALUES ($1,ARRAY[$2::bigint])", group.ID, account.ID)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(t.Context(), "UPDATE groups SET allow_image_generation=true WHERE id=$1", group.ID)
	require.NoError(t, err)
	digest := service.HubBindingDigest([]string{service.HubAccountRef(account)})
	_, err = integrationDB.ExecContext(t.Context(), `INSERT INTO sources_model_hub_catalog(group_id,binding_digest,synced_at,paused,models)
        VALUES ($1,$2,now(),false,'[
            {"id":"fixture-video","capability":"video","enabled":true,"verified":true,"available":true,"max_cost":"2"},
            {"id":"fixture-text","capability":"text","enabled":true,"verified":true,"available":true,"max_cost":"2","params":{"stream":true}},
            {"id":"fixture-image","capability":"image","enabled":true,"verified":true,"available":true,"max_cost":"2"}
        ]')`, group.ID, digest)
	require.NoError(t, err)
	hold, err := service.HubHold("2", group.RateMultiplier)
	require.NoError(t, err)
	return hubLedgerFixture{
		rows:      rows,
		HubLedger: NewUsageBillingRepository(c, integrationDB).(service.HubLedger),
		base: service.HubTask{
			CatalogRevision: 1, CatalogDigest: digest,
			UserID: user.ID, KeyID: key.ID, GroupID: group.ID, AccountID: account.ID,
			UserConcurrency: user.Concurrency, AccountConcurrency: account.Concurrency, AccountRef: service.HubAccountRef(account),
			Capability: "video", Path: "/videos", Model: "fixture-video", Rate: group.RateMultiplier,
			AccountRate: 1, MaxCost: "2", Hold: hold, State: "reserved", NextAt: time.Now().Add(time.Hour),
		},
	}
}

func (f hubLedgerFixture) task() service.HubTask {
	task := f.base
	task.ID = "hub_" + uuid.NewString()
	task.Fingerprint = service.HashUsageRequestPayload([]byte(task.ID))
	return task
}

func (f hubLedgerFixture) send(t *testing.T) service.HubTask {
	t.Helper()
	draft := f.task()
	task, created, err := f.HubReserve(t.Context(), &draft)
	require.NoError(t, err)
	require.True(t, created)
	task.State = "sending"
	require.NoError(t, f.HubUpdate(t.Context(), task, "reserved"))
	return *task
}

func (f hubLedgerFixture) checkMoney(t *testing.T, available, frozen, used float64) {
	t.Helper()
	var balance, held, quota, h5, d1, d7, account, daily, weekly float64
	require.NoError(t, integrationDB.QueryRowContext(t.Context(), `SELECT u.balance, u.frozen_balance,
		k.quota_used, k.usage_5h, k.usage_1d, k.usage_7d, COALESCE(a.extra->>'quota_used', '0'),
		COALESCE(a.extra->>'quota_daily_used', '0'), COALESCE(a.extra->>'quota_weekly_used', '0')
		FROM users u JOIN api_keys k ON k.user_id=u.id CROSS JOIN accounts a
		WHERE u.id=$1 AND k.id=$2 AND a.id=$3`, f.base.UserID, f.base.KeyID, f.base.AccountID).
		Scan(&balance, &held, &quota, &h5, &d1, &d7, &account, &daily, &weekly))
	require.Equal(t, available, balance)
	require.Equal(t, frozen, held)
	require.Equal(t, []float64{used, used, used, used}, []float64{quota, h5, d1, d7})
	raw := used / f.base.Rate
	require.Equal(t, []float64{raw, raw, raw}, []float64{account, daily, weekly})
}

// Race independent copies of each command, as two processes would after a retry.
func hubRace(t *testing.T, loser error, run func(int) (bool, error)) int {
	t.Helper()
	start := make(chan struct{})
	var wg sync.WaitGroup
	var applied [2]bool
	var errs [2]error
	for i := range 2 {
		wg.Go(func() {
			<-start
			applied[i], errs[i] = run(i)
		})
	}
	close(start)
	wg.Wait()
	require.NotEqual(t, applied[0], applied[1], "exactly one operation must win, errors %v", errs)
	win := 0
	if applied[1] {
		win = 1
	}
	require.NoError(t, errs[win])
	require.ErrorIs(t, errs[1-win], loser)
	return win
}

func TestSourcesModelHubReserveConcurrentLimits(t *testing.T) {
	for _, tc := range []struct {
		name, scope, setup string
		want               error
	}{
		{"balance", "user", "UPDATE users SET balance=7 WHERE id=$1", service.ErrHubFunds},
		{"key", "key", "UPDATE api_keys SET quota=8,quota_used=1 WHERE id=$1", service.ErrHubFunds},
		{"5h", "key", "UPDATE api_keys SET rate_limit_5h=8,usage_5h=1,window_5h_start=now() WHERE id=$1", service.ErrHubFunds},
		{"1d", "key", "UPDATE api_keys SET rate_limit_1d=8,usage_1d=1,window_1d_start=now() WHERE id=$1", service.ErrHubFunds},
		{"7d", "key", "UPDATE api_keys SET rate_limit_7d=8,usage_7d=1,window_7d_start=now() WHERE id=$1", service.ErrHubFunds},
		{"user", "user", "UPDATE users SET concurrency=1 WHERE id=$1", service.ErrHubBusy},
		{"account", "account", "UPDATE accounts SET concurrency=1 WHERE id=$1", service.ErrHubBusy},
		{"account quota", "account", `UPDATE accounts SET extra='{"quota_limit":4,"quota_used":1}' WHERE id=$1`, service.ErrHubBusy},
		{"account daily", "account", `UPDATE accounts SET extra='{"quota_daily_limit":3}' WHERE id=$1`, service.ErrHubBusy},
		{"account weekly", "account", `UPDATE accounts SET extra='{"quota_weekly_limit":3}' WHERE id=$1`, service.ErrHubBusy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			f := newHubLedgerFixture(t)
			id := f.base.KeyID
			switch tc.scope {
			case "user":
				id = f.base.UserID
				if tc.want == service.ErrHubBusy {
					f.base.UserConcurrency = 1
				}
			case "account":
				id = f.base.AccountID
				if tc.name == "account" {
					f.base.AccountConcurrency = 1
				}
			}
			_, err := integrationDB.ExecContext(ctx, tc.setup, id)
			require.NoError(t, err)
			tasks := [2]service.HubTask{f.task(), f.task()}
			// Vary the other dimension to exercise each lock independently.
			switch tc.scope {
			case "user":
				tasks[1] = newHubLedgerFixture(t).task()
				key := mustCreateApiKey(t, testEntClient(t), &service.APIKey{UserID: id, GroupID: &tasks[1].GroupID})
				tasks[1].UserID, tasks[1].KeyID, tasks[1].UserConcurrency = id, key.ID, f.base.UserConcurrency
			case "account":
				other := mustCreateUser(t, testEntClient(t), &service.User{Balance: 20, Concurrency: f.base.UserConcurrency})
				f.rows.users = append(f.rows.users, other.ID)
				key := mustCreateApiKey(t, testEntClient(t), &service.APIKey{UserID: other.ID, GroupID: &f.base.GroupID})
				tasks[1].UserID, tasks[1].KeyID = other.ID, key.ID
			}
			winner := hubRace(t, tc.want, func(i int) (bool, error) {
				_, created, err := f.HubReserve(ctx, &tasks[i])
				return created, err
			})
			_, err = f.HubGet(ctx, tasks[1-winner].ID)
			require.ErrorIs(t, err, service.ErrHubMissing)
			won, err := f.HubGet(ctx, tasks[winner].ID)
			require.NoError(t, err)
			won.Result = "cancelled"
			ok, err := f.HubFinish(ctx, won, nil, nil, true)
			require.NoError(t, err)
			require.True(t, ok)
			_, created, err := f.HubReserve(ctx, &tasks[1-winner])
			require.NoError(t, err)
			require.True(t, created, "release must free capacity")
		})
	}
}

func TestSourcesModelHubOwnershipAndIdempotency(t *testing.T) {
	ctx := t.Context()
	f, other := newHubLedgerFixture(t), newHubLedgerFixture(t)
	task := f.task()
	for name, change := range map[string]func(*service.HubTask){
		"foreign user": func(x *service.HubTask) { x.UserID = other.base.UserID },
		"foreign key":  func(x *service.HubTask) { x.KeyID = other.base.KeyID },
		"foreign group": func(x *service.HubTask) {
			x.GroupID, x.AccountID, x.AccountRef = other.base.GroupID, other.base.AccountID, other.base.AccountRef
			x.CatalogDigest = other.base.CatalogDigest
		},
		"unbound account":    func(x *service.HubTask) { x.AccountID, x.AccountRef = other.base.AccountID, other.base.AccountRef },
		"changed credential": func(x *service.HubTask) { x.AccountRef = other.base.AccountRef },
		"smaller hold":       func(x *service.HubTask) { x.Hold /= 2 },
	} {
		x := task
		change(&x)
		_, _, err := f.HubReserve(ctx, &x)
		require.ErrorIs(t, err, service.ErrHubConflict, name)
	}
	f.checkMoney(t, 20, 0, 0)
	other.checkMoney(t, 20, 0, 0)
	hubRace(t, nil, func(_ int) (bool, error) {
		x := task
		_, created, err := f.HubReserve(ctx, &x)
		return created, err
	})
	f.checkMoney(t, 16, 4, 0)
	replay, created, err := f.HubReserve(ctx, &task)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, task.ID, replay.ID)
	different := task
	different.Fingerprint = other.task().Fingerprint
	_, _, err = f.HubReserve(ctx, &different)
	require.ErrorIs(t, err, service.ErrHubConflict)
	foreign := other.task()
	foreign.ID, foreign.Fingerprint = task.ID, task.Fingerprint
	_, _, err = f.HubReserve(ctx, &foreign)
	require.ErrorIs(t, err, service.ErrHubConflict)
	f.checkMoney(t, 16, 4, 0)
	other.checkMoney(t, 20, 0, 0)
}

func TestSourcesModelHubTaskRecoveryAndBinding(t *testing.T) {
	ctx := t.Context()
	f := newHubLedgerFixture(t)
	task := f.send(t)
	stale := task
	task.State, task.UpstreamID = "running", uuid.NewString()
	require.NoError(t, f.HubUpdate(ctx, &task, "sending"))
	stale.State = "review"
	require.ErrorIs(t, f.HubUpdate(ctx, &stale, "sending"), service.ErrHubConflict)
	stale = task
	task.NextAt = time.Now().Add(-time.Minute)
	require.NoError(t, f.HubUpdate(ctx, &task, "running"))
	stale.State = "review"
	require.ErrorIs(t, f.HubUpdate(ctx, &stale, "running"), service.ErrHubConflict)
	rebuilt := NewUsageBillingRepository(testEntClient(t), integrationDB).(service.HubLedger)
	match := func(x service.HubTask) bool { return x.ID == task.ID }
	due, err := rebuilt.HubDue(ctx, 100)
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(due, match))
	task.State, task.Reason = "review", "unverified"
	require.NoError(t, rebuilt.HubUpdate(ctx, &task, "running"))
	due, err = rebuilt.HubDue(ctx, 100)
	require.NoError(t, err)
	require.False(t, slices.ContainsFunc(due, match))
	review, err := rebuilt.HubReview(ctx, 100, "")
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(review, match))
	f.checkMoney(t, 16, 4, 0)
	second := f.send(t)
	second.State = "review"
	require.NoError(t, rebuilt.HubUpdate(ctx, &second, "sending"))
	second.State, second.UpstreamID = "running", task.UpstreamID
	second.ReviewAudit = "admin:bind:123:" + strings.Repeat("a", 64)
	require.ErrorIs(t, rebuilt.HubUpdate(ctx, &second, "review"), service.ErrHubConflict)
	task.Result = "cancelled"
	task.ReviewAudit = "admin:release:123:" + strings.Repeat("a", 64)
	hubRace(t, nil, func(_ int) (bool, error) {
		x := task
		return rebuilt.HubFinish(ctx, &x, nil, nil, true)
	})
	f.checkMoney(t, 16, 4, 0)
	released, err := f.HubGet(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, "released", released.State)
	var auditRows int
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT count(*) FROM sources_model_hub_review_events WHERE task_id=$1 AND audit=$2", task.ID, task.ReviewAudit).Scan(&auditRows))
	require.Equal(t, 1, auditRows)
	second.ReviewAudit = ""
	second.UpstreamID = uuid.NewString()
	require.ErrorIs(t, rebuilt.HubUpdate(ctx, &second, "review"), service.ErrHubConflict)
	task.ReviewAudit = ""
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT count(*) FROM sources_model_hub_review_events WHERE task_id=$1", second.ID).Scan(&auditRows))
	require.Zero(t, auditRows, "a rejected binding must roll back the audit insert too")
	task.State = "running"
	require.ErrorIs(t, rebuilt.HubUpdate(ctx, &task, "review"), service.ErrHubConflict)
}

func hubTestBill(t *testing.T, task *service.HubTask) (*service.UsageBillingCommand, *service.UsageLog) {
	t.Helper()
	cmd, usage, err := service.HubBilling(task, service.HubReceipt{
		ID: task.UpstreamID, Model: task.Model, Status: "completed", Cost: "1.25000000", Outputs: 1,
	})
	require.NoError(t, err)
	return cmd, usage
}

// Exercise the real usage_logs image-size constraint through both capture paths.
// A receipt has an output count and a cost, but no measured image dimensions.
func TestSourcesModelHubImageSettlement(t *testing.T) {
	for _, path := range []string{"synchronous", "review"} {
		t.Run(path, func(t *testing.T) {
			ctx := t.Context()
			f := newHubLedgerFixture(t)
			f.base.Capability, f.base.Path, f.base.Model = "image", "/images/generations", "fixture-image"
			task := f.send(t)
			task.UpstreamID = uuid.NewString()
			wantAudits := 0
			if path == "review" {
				// A previous capture failed after the output had been verified.
				task.State, task.Result, task.Reason = "review", "completed", "settlement_pending"
				task.Outputs, task.Cost = 1, "1.25000000"
				require.NoError(t, f.HubUpdate(ctx, &task, "sending"))
				stored, err := f.HubGet(ctx, task.ID)
				require.NoError(t, err)
				task = *stored
				require.Equal(t, 1, task.Outputs)
				require.Equal(t, "1.25000000", task.Cost)
				task.ReviewAudit = "admin:query:123:" + strings.Repeat("b", 64)
				wantAudits = 1
			}
			f.checkMoney(t, 16, 4, 0)
			cmd, usage := hubTestBill(t, &task)
			replay := task
			first, err := f.HubFinish(ctx, &task, cmd, usage, false)
			require.NoError(t, err)
			require.True(t, first)
			again, err := f.HubFinish(ctx, &replay, cmd, usage, false)
			require.NoError(t, err)
			require.False(t, again)
			f.checkMoney(t, 17.5, 0, 2.5)

			var size, source, mode string
			var audits int
			require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT l.image_size,l.image_size_source,l.billing_mode,
                (SELECT count(*) FROM sources_model_hub_review_events e WHERE e.task_id=h.id)
                FROM sources_model_hub_tasks h JOIN usage_logs l ON l.id=h.usage_log_id AND l.api_key_id=h.api_key_id
                JOIN usage_billing_dedup d ON d.request_id=l.request_id AND d.api_key_id=l.api_key_id
                WHERE h.id=$1 AND l.request_id=$2 AND h.state='settled' AND h.result='completed'
                    AND l.image_count=1 AND l.video_count=0 AND h.outputs=l.image_count
                    AND l.total_cost=h.cost::numeric AND l.actual_cost=h.actual`, task.ID, cmd.RequestID).
				Scan(&size, &source, &mode, &audits))
			require.Equal(t, service.ImageBillingSize2K, size)
			require.Equal(t, service.ImageSizeSourceDefault, source)
			require.Equal(t, string(service.BillingModePerRequest), mode)
			require.Equal(t, wantAudits, audits)
			evidence := readUsageEvidence(t, task.KeyID, cmd.RequestID)
			require.Equal(t, cmd.Evidence, evidence)
			require.Equal(t, 1, evidence.ImageCount)
			require.Equal(t, size, evidence.ImageSize)
		})
	}
}

func TestSourcesModelHubFinishAtomic(t *testing.T) {
	ctx := t.Context()
	f := newHubLedgerFixture(t)
	task := f.send(t)
	task.State, task.UpstreamID = "running", uuid.NewString()
	require.NoError(t, f.HubUpdate(ctx, &task, "sending"))
	cmd, usage := hubTestBill(t, &task)
	for name, change := range map[string]func(*service.HubTask, *service.UsageBillingCommand, *service.UsageLog){
		"exceeds hold": func(x *service.HubTask, _ *service.UsageBillingCommand, _ *service.UsageLog) {
			x.Cost, x.Actual = "3", 6
		},
		"wrong binding": func(x *service.HubTask, _ *service.UsageBillingCommand, _ *service.UsageLog) {
			x.UpstreamID = uuid.NewString()
		},
		"wrong key": func(_ *service.HubTask, b *service.UsageBillingCommand, _ *service.UsageLog) { b.APIKeyID++ },
		"double debit": func(_ *service.HubTask, b *service.UsageBillingCommand, _ *service.UsageLog) {
			b.BalanceCost = task.Actual
		},
		"wrong usage": func(_ *service.HubTask, _ *service.UsageBillingCommand, u *service.UsageLog) { u.UserID++ },
	} {
		x, b, u := task, *cmd, *usage
		change(&x, &b, &u)
		ok, err := f.HubFinish(ctx, &x, &b, &u, false)
		require.Error(t, err, name)
		require.False(t, ok, name)
	}
	// A colliding log prevents the final write after the billing claim. Money,
	// native quotas and evidence must all roll back with the unfinished task.
	collision := *usage
	collision.ActualCost = 0
	inserted, err := (&usageLogRepository{}).createSingle(ctx, integrationDB, &collision)
	require.NoError(t, err)
	require.True(t, inserted)
	ok, err := f.HubFinish(ctx, &task, cmd, usage, false)
	require.Error(t, err)
	require.False(t, ok)
	f.checkMoney(t, 16, 4, 0)
	require.Nil(t, readUsageEvidence(t, task.KeyID, cmd.RequestID))
	var claims int
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT count(*) FROM usage_billing_dedup WHERE request_id=$1 AND api_key_id=$2", cmd.RequestID, task.KeyID).Scan(&claims))
	require.Zero(t, claims)
	_, err = integrationDB.ExecContext(ctx, "DELETE FROM usage_logs WHERE id=$1", collision.ID)
	require.NoError(t, err)
	rebuilt := NewUsageBillingRepository(testEntClient(t), integrationDB).(service.HubLedger)
	retry, err := rebuilt.HubGet(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, "running", retry.State)
	cmd, usage = hubTestBill(t, retry)
	hubRace(t, nil, func(_ int) (bool, error) {
		x, b, u := *retry, *cmd, *usage
		return rebuilt.HubFinish(ctx, &x, &b, &u, false)
	})
	f.checkMoney(t, 17.5, 0, 2.5)
	stored, err := f.HubGet(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, "settled", stored.State)
	require.Equal(t, "1.25000000", stored.Cost)
	require.Equal(t, 2.5, stored.Actual)
	require.NotNil(t, cmd.Evidence)
	require.Equal(t, cmd.Evidence, readUsageEvidence(t, task.KeyID, cmd.RequestID))
	var n int
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT count(*) FROM sources_model_hub_tasks h
		JOIN usage_logs l ON l.id=h.usage_log_id AND l.api_key_id=h.api_key_id AND l.user_id=h.user_id
			AND l.account_id=h.account_id AND l.group_id=h.group_id AND l.actual_cost=h.actual
		JOIN usage_billing_dedup d ON d.request_id=l.request_id AND d.api_key_id=l.api_key_id
		WHERE h.id=$1 AND l.request_id=$2`, task.ID, cmd.RequestID).Scan(&n))
	require.Equal(t, 1, n)
	task.Result, task.Cost, task.Actual = "cancelled", "", 0
	released, err := f.HubFinish(ctx, &task, nil, nil, true)
	require.ErrorIs(t, err, service.ErrHubConflict)
	require.False(t, released)
	f.checkMoney(t, 17.5, 0, 2.5)
}

func TestSourcesModelHubExpiredWindowsAndKey(t *testing.T) {
	ctx := t.Context()
	f := newHubLedgerFixture(t)
	_, err := integrationDB.ExecContext(ctx, `UPDATE api_keys SET expires_at=now()-interval '1 minute',
		usage_5h=rate_limit_5h, usage_1d=rate_limit_1d, usage_7d=rate_limit_7d,
		window_5h_start=now()-interval '6 hours', window_1d_start=now()-interval '2 days',
		window_7d_start=now()-interval '8 days' WHERE id=$1`, f.base.KeyID)
	require.NoError(t, err)
	draft := f.task()
	_, _, err = f.HubReserve(ctx, &draft)
	require.ErrorIs(t, err, service.ErrHubConflict)
	_, err = integrationDB.ExecContext(ctx, "UPDATE api_keys SET expires_at=NULL WHERE id=$1", f.base.KeyID)
	require.NoError(t, err)
	task := f.send(t)
	task.UpstreamID = uuid.NewString()
	cmd, usage := hubTestBill(t, &task)
	ok, err := f.HubFinish(ctx, &task, cmd, usage, false)
	require.NoError(t, err)
	require.True(t, ok)
	f.checkMoney(t, 17.5, 0, 2.5)
}

func TestSourcesModelHubFinishReleaseRace(t *testing.T) {
	ctx := t.Context()
	f := newHubLedgerFixture(t)
	// A surplus hold must never make a second terminal operation possible.
	_ = f.send(t)
	task := f.send(t)
	task.State, task.UpstreamID = "running", uuid.NewString()
	require.NoError(t, f.HubUpdate(ctx, &task, "sending"))
	cancel := task
	cancel.Result = "failed"
	cmd, usage := hubTestBill(t, &task)
	win := hubRace(t, service.ErrHubConflict, func(i int) (bool, error) {
		if i == 0 {
			return f.HubFinish(ctx, &task, cmd, usage, false)
		}
		return f.HubFinish(ctx, &cancel, nil, nil, true)
	})
	saved, err := f.HubGet(ctx, task.ID)
	require.NoError(t, err)
	if win == 0 {
		require.Equal(t, "settled", saved.State)
		f.checkMoney(t, 13.5, 4, 2.5)
	} else {
		require.Equal(t, "released", saved.State)
		f.checkMoney(t, 16, 4, 0)
		require.Nil(t, readUsageEvidence(t, task.KeyID, cmd.RequestID))
	}
}

func TestSourcesModelHubAdmissionAndPriceSnapshot(t *testing.T) {
	ctx := t.Context()
	f := newHubLedgerFixture(t)
	draft := f.task()
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := integrationDB.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	reject := func(want error) {
		t.Helper()
		_, _, err := f.HubReserve(ctx, &draft)
		require.ErrorIs(t, err, want)
		f.checkMoney(t, 20, 0, 0)
	}
	exec("INSERT INTO user_platform_quotas(user_id,platform,daily_limit_usd) VALUES ($1,$2,0)", draft.UserID, service.PlatformOpenAI)
	reject(service.ErrHubPlatformQuota)
	exec("UPDATE user_platform_quotas SET deleted_at=now() WHERE user_id=$1", draft.UserID)
	exec("UPDATE sources_model_hub_bindings SET account_ids='{}' WHERE group_id=$1", draft.GroupID)
	reject(service.ErrHubConflict)
	exec("UPDATE sources_model_hub_bindings SET account_ids=ARRAY[$1::bigint] WHERE group_id=$2", draft.AccountID, draft.GroupID)
	exec("UPDATE users SET restrict_public_groups=true WHERE id=$1", draft.UserID)
	reject(service.ErrHubConflict)
	exec("INSERT INTO user_allowed_groups(user_id,group_id) VALUES ($1,$2)", draft.UserID, draft.GroupID)
	exec("INSERT INTO user_group_rate_multipliers(user_id,group_id,rate_multiplier) VALUES ($1,$2,1)", draft.UserID, draft.GroupID)
	reject(service.ErrHubConflict)
	f.base.Rate, f.base.Hold = 1, 2
	task := f.send(t)
	exec("UPDATE user_group_rate_multipliers SET rate_multiplier=3 WHERE user_id=$1", draft.UserID)
	task.UpstreamID = uuid.NewString()
	cmd, usage := hubTestBill(t, &task)
	ok, err := f.HubFinish(ctx, &task, cmd, usage, false)
	require.NoError(t, err)
	require.True(t, ok)
	f.checkMoney(t, 18.75, 0, 1.25)
}

func TestSourcesModelHubKnownCostCannotBeReleased(t *testing.T) {
	ctx := t.Context()
	f := newHubLedgerFixture(t)
	task := f.send(t)
	task.State, task.UpstreamID, task.Cost = "review", uuid.NewString(), "1.25000000"
	require.NoError(t, f.HubUpdate(ctx, &task, "sending"))
	original, err := f.HubGet(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, "1.25000000", original.Cost)
	changed := *original
	changed.Cost = "1"
	require.ErrorIs(t, f.HubUpdate(ctx, &changed, "review"), service.ErrHubConflict)
	cancel := *original
	cancel.Result, cancel.Cost = "failed", ""
	cancel.ReviewAudit = "admin:release:123:" + strings.Repeat("a", 64)
	released, err := f.HubFinish(ctx, &cancel, nil, nil, true)
	require.ErrorIs(t, err, service.ErrHubConflict)
	require.False(t, released)
	f.checkMoney(t, 16, 4, 0)
	var n int
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT count(*) FROM sources_model_hub_review_events WHERE task_id=$1", task.ID).Scan(&n))
	require.Zero(t, n)
}

func TestSourcesModelHubEvidenceConflictAndUnlimitedQuotas(t *testing.T) {
	ctx := t.Context()
	f := newHubLedgerFixture(t)
	_, err := integrationDB.ExecContext(ctx, `UPDATE api_keys SET quota=0, rate_limit_5h=0,
		rate_limit_1d=0, rate_limit_7d=0 WHERE id=$1`, f.base.KeyID)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, "UPDATE accounts SET extra='{}' WHERE id=$1", f.base.AccountID)
	require.NoError(t, err)
	task := f.send(t)
	task.UpstreamID = uuid.NewString()
	cmd, usage := hubTestBill(t, &task)
	var event []byte
	require.NoError(t, integrationDB.QueryRowContext(ctx, `INSERT INTO sources_usage_evidence(event_id,basis)
		VALUES (sha256(convert_to($1::bigint::text || ':' || $2, 'UTF8')), '{"kind":"conflict"}')
		RETURNING event_id`, task.KeyID, cmd.RequestID).Scan(&event))
	ok, err := f.HubFinish(ctx, &task, cmd, usage, false)
	require.ErrorIs(t, err, service.ErrHubConflict)
	require.False(t, ok)
	f.checkMoney(t, 16, 4, 0)
	retained := readUsageEvidence(t, task.KeyID, cmd.RequestID)
	require.NotNil(t, retained)
	require.Equal(t, "conflict", retained.Kind)
	_, err = integrationDB.ExecContext(ctx, "DELETE FROM sources_usage_evidence WHERE event_id=$1", event)
	require.NoError(t, err)
	ok, err = f.HubFinish(ctx, &task, cmd, usage, false)
	require.NoError(t, err)
	require.True(t, ok)
	f.checkMoney(t, 17.5, 0, 0)
	require.Equal(t, cmd.Evidence, readUsageEvidence(t, task.KeyID, cmd.RequestID))
}

func TestSourcesModelHubRespectsPersonalEstimates(t *testing.T) {
	ctx := t.Context()
	f := newHubLedgerFixture(t)
	marker := uuid.NewString()
	_, err := integrationDB.ExecContext(ctx, `INSERT INTO sources_personal_spends(user_id,request_id,phase,estimate)
        VALUES ($1,$2,'unknown',17)`, f.base.UserID, marker)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.Exec("DELETE FROM sources_personal_spends WHERE user_id=$1 AND request_id=$2", f.base.UserID, marker)
		require.NoError(t, err)
	})
	draft := f.task()
	_, created, err := f.HubReserve(ctx, &draft)
	require.ErrorIs(t, err, service.ErrHubFunds)
	require.False(t, created)
	f.checkMoney(t, 20, 0, 0)

	// A hold that exactly fits the remaining funds must leave the marker intact.
	_, err = integrationDB.ExecContext(ctx, "UPDATE users SET balance=21 WHERE id=$1", draft.UserID)
	require.NoError(t, err)
	_, created, err = f.HubReserve(ctx, &draft)
	require.NoError(t, err)
	require.True(t, created)
	f.checkMoney(t, 17, 4, 0)
	var protected bool
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT phase='unknown' AND estimate=17
        FROM sources_personal_spends WHERE user_id=$1 AND request_id=$2`, draft.UserID, marker).Scan(&protected))
	require.True(t, protected)
}

func TestSourcesModelHubCatalogAdmission(t *testing.T) {
	for _, tc := range []struct{ name, sql string }{
		{"missing", "DELETE FROM sources_model_hub_catalog WHERE group_id=$1"},
		{"edited", "UPDATE sources_model_hub_catalog SET revision=revision+1 WHERE group_id=$1"},
		{"rebound", "UPDATE sources_model_hub_catalog SET binding_digest='changed' WHERE group_id=$1"},
		{"paused", "UPDATE sources_model_hub_catalog SET paused=true WHERE group_id=$1"},
		{"expired", "UPDATE sources_model_hub_catalog SET synced_at=now()-interval '24 hours' WHERE group_id=$1"},
		{"future", "UPDATE sources_model_hub_catalog SET synced_at=now()+interval '1 hour' WHERE group_id=$1"},
		{"model withdrawn", `UPDATE sources_model_hub_catalog SET models=jsonb_set(models,'{0,enabled}','false') WHERE group_id=$1`},
		{"ceiling changed", `UPDATE sources_model_hub_catalog SET models=jsonb_set(models,'{0,max_cost}','"3"') WHERE group_id=$1`},
		{"media disabled", "UPDATE groups SET allow_image_generation=false WHERE id=$1"},
		{"privacy required", "UPDATE groups SET require_privacy_set=true WHERE id=$1"},
		{"exclusive", "UPDATE groups SET is_exclusive=true WHERE id=$1"},
		{"model allowlist", `UPDATE groups SET model_allowlist='{"enabled":true,"models":["other-*"]}' WHERE id=$1`},
		{"account mapping", `UPDATE accounts SET credentials=credentials||'{"model_mapping":{"fixture-video":"alternate"}}'
            WHERE id IN (SELECT account_id FROM account_groups WHERE group_id=$1)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			f := newHubLedgerFixture(t)
			draft := f.task()
			_, err := integrationDB.ExecContext(ctx, tc.sql, draft.GroupID)
			require.NoError(t, err)
			_, created, err := f.HubReserve(ctx, &draft)
			require.ErrorIs(t, err, service.ErrHubConflict)
			require.False(t, created)
			f.checkMoney(t, 20, 0, 0)
		})
	}
}

func TestSourcesModelHubCatalogLockAndReplay(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	f := newHubLedgerFixture(t)
	draft := f.task()
	edit, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = edit.Rollback() }()
	_, err = edit.ExecContext(ctx, `UPDATE sources_model_hub_catalog SET paused=true,revision=revision+1 WHERE group_id=$1`, draft.GroupID)
	require.NoError(t, err)
	// The edit has not committed. Reading its previous version without a
	// shared row lock would wrongly admit this queued request.
	_, _, err = f.HubReserve(ctx, &draft)
	require.ErrorIs(t, err, service.ErrHubConflict)
	require.NoError(t, edit.Rollback())
	held, created, err := f.HubReserve(ctx, &draft)
	require.NoError(t, err)
	require.True(t, created)
	_, err = integrationDB.ExecContext(ctx, "UPDATE sources_model_hub_catalog SET paused=true,revision=revision+1 WHERE group_id=$1", draft.GroupID)
	require.NoError(t, err)
	saved, created, err := f.HubReserve(ctx, &draft)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, held.ID, saved.ID)
	f.checkMoney(t, 16, 4, 0)
	held.Result = "cancelled"
	ok, err := f.HubFinish(ctx, held, nil, nil, true)
	require.NoError(t, err)
	require.True(t, ok)
	f.checkMoney(t, 20, 0, 0)
}

func TestSourcesModelHubCatalogPeerRotation(t *testing.T) {
	ctx := t.Context()
	f := newHubLedgerFixture(t)
	draft := f.task()
	peer := mustCreateAccount(t, testEntClient(t), &service.Account{
		Name: uuid.NewString(), Type: service.AccountTypeAPIKey, Platform: service.PlatformOpenAI,
		Credentials: map[string]any{"base_url": "https://fixture.invalid/api/v1", "api_key": uuid.NewString()},
	})
	f.rows.accounts = append(f.rows.accounts, peer.ID)
	_, err := testEntClient(t).AccountGroup.Create().SetAccountID(peer.ID).SetGroupID(draft.GroupID).Save(ctx)
	require.NoError(t, err)
	draft.CatalogDigest = service.HubBindingDigest([]string{service.HubAccountRef(peer), draft.AccountRef})
	_, err = integrationDB.ExecContext(ctx, "UPDATE sources_model_hub_bindings SET account_ids=array_append(account_ids,$2::bigint) WHERE group_id=$1", draft.GroupID, peer.ID)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, "UPDATE sources_model_hub_catalog SET binding_digest=$2 WHERE group_id=$1", draft.GroupID, draft.CatalogDigest)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `UPDATE accounts SET credentials=jsonb_set(credentials,'{api_key}',to_jsonb($2::text)) WHERE id=$1`, peer.ID, uuid.NewString())
	require.NoError(t, err)
	_, _, err = f.HubReserve(ctx, &draft)
	require.ErrorIs(t, err, service.ErrHubConflict)
	f.checkMoney(t, 20, 0, 0)
	_, err = integrationDB.ExecContext(ctx, `UPDATE accounts SET credentials=jsonb_set(credentials,'{api_key}',to_jsonb($2::text)) WHERE id=$1`, peer.ID, peer.Credentials["api_key"])
	require.NoError(t, err)
	_, created, err := f.HubReserve(ctx, &draft)
	require.NoError(t, err)
	require.True(t, created)
}

func TestSourcesModelHubStreamPolicyAfterQueue(t *testing.T) {
	ctx := t.Context()
	f := newHubLedgerFixture(t)
	draft := f.task()
	draft.Capability, draft.Path, draft.Model = "text", "/chat/completions", "fixture-text"
	_, err := integrationDB.ExecContext(ctx, `UPDATE groups SET disable_non_streaming=true,
        model_allowlist='{"enabled":true,"models":["FIXTURE-*"]}' WHERE id=$1`, draft.GroupID)
	require.NoError(t, err)
	_, _, err = f.HubReserve(ctx, &draft)
	require.ErrorIs(t, err, service.ErrHubConflict)
	_, err = integrationDB.ExecContext(ctx, "UPDATE groups SET disable_non_streaming=false WHERE id=$1", draft.GroupID)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `UPDATE accounts SET extra=extra||'{"supports_non_streaming":false}' WHERE id=$1`, draft.AccountID)
	require.NoError(t, err)
	_, _, err = f.HubReserve(ctx, &draft)
	require.ErrorIs(t, err, service.ErrHubConflict)
	draft.Stream = true
	_, created, err := f.HubReserve(ctx, &draft)
	require.NoError(t, err)
	require.True(t, created)
	media := f.task()
	_, created, err = f.HubReserve(ctx, &media)
	require.NoError(t, err)
	require.True(t, created)
}

func TestSourcesModelHubReviewCursorSurvivesRelease(t *testing.T) {
	ctx := t.Context()
	f := newHubLedgerFixture(t)
	first, second := f.send(t), f.send(t)
	for _, task := range []*service.HubTask{&first, &second} {
		task.State = "review"
		require.NoError(t, f.HubUpdate(ctx, task, "sending"))
	}
	firstPage, err := f.HubReview(ctx, 1, "")
	require.NoError(t, err)
	require.Len(t, firstPage, 1)
	cursor := firstPage[0]
	require.Equal(t, second.ID, cursor.ID)
	cursor.Result = "cancelled"
	cursor.ReviewAudit = "admin:release:123:" + strings.Repeat("a", 64)
	ok, err := f.HubFinish(ctx, &cursor, nil, nil, true)
	require.NoError(t, err)
	require.True(t, ok)
	next, err := f.HubReview(ctx, 1, cursor.ID)
	require.NoError(t, err)
	require.Len(t, next, 1)
	require.Equal(t, first.ID, next[0].ID)
}
