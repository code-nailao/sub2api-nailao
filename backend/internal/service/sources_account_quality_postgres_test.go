//go:build integration

package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

// Exercise the real probe transport and grader, but never construct a network
// client. Account reads return fresh objects, including during concurrent runs.
type qualityPGFixture struct {
	AccountRepository
	HTTPUpstream
	db           *sql.DB
	svc          *AccountQualityService
	bank         *ProbeBank
	plan         *ProbePlan
	calls        atomic.Int32
	answer       string
	status       int
	cutStream    bool
	usage        string
	requestID    string
	transportErr error
	onFirst      func(*http.Request)
}

func (f *qualityPGFixture) GetByID(ctx context.Context, id int64) (*Account, error) {
	a := &Account{Credentials: map[string]any{"api_key": "placeholder", "base_url": "https://fixture.invalid/v1"}}
	if f.requestID != "" {
		a.Extra = map[string]any{AccountExtraUpstreamRequestIDHeader: "X-Oneapi-Request-Id"}
	}
	err := f.db.QueryRowContext(ctx, `SELECT id, platform, type, status, schedulable, updated_at, rate_limit_reset_at, overload_until, temp_unschedulable_until FROM accounts
		WHERE id=$1 AND deleted_at IS NULL`, id).Scan(&a.ID, &a.Platform, &a.Type, &a.Status, &a.Schedulable, &a.UpdatedAt, &a.RateLimitResetAt, &a.OverloadUntil, &a.TempUnschedulableUntil)
	return a, err
}

func (f *qualityPGFixture) GetByIDs(ctx context.Context, ids []int64) ([]*Account, error) {
	var accounts []*Account
	for _, id := range ids {
		a, err := f.GetByID(ctx, id)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, err
		}
		a.Name = fmt.Sprintf("fixture-%d", id)
		accounts = append(accounts, a)
	}
	return accounts, nil
}

func (f *qualityPGFixture) DoWithTLS(req *http.Request, _ string, _ int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	if f.calls.Add(1) == 1 && f.onFirst != nil {
		f.onFirst(req)
	}
	if f.transportErr != nil {
		return nil, f.transportErr
	}
	if f.cutStream {
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	}
	if f.status != 0 {
		return &http.Response{StatusCode: f.status, Body: http.NoBody}, nil
	}
	wire := fmt.Sprintf("data: {\"type\":\"response.output_text.delta\",\"delta\":%q}\n\n", f.answer) +
		"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"" + f.usage + "}}\n\n"
	header := http.Header{}
	if f.requestID != "" {
		header.Set("X-Oneapi-Request-Id", f.requestID)
	}
	return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(strings.NewReader(wire))}, nil
}

func (f *qualityPGFixture) service() *AccountQualityService {
	return newAccountQualityService(f.db, &AccountTestService{accountRepo: f, httpUpstream: f, cfg: &config.Config{}}, nil)
}

func (f *qualityPGFixture) key(n int) string {
	return fmt.Sprintf("%016x%016x", f.bank.ID, n)
}

func (f *qualityPGFixture) input(key string) ProbeRunInput {
	return ProbeRunInput{BankID: f.bank.ID, Model: f.plan.Model, Key: key, ConfirmCost: true}
}

func (f *qualityPGFixture) run(t *testing.T, n int) *ProbeRun {
	t.Helper()
	r, err := f.svc.Run(t.Context(), 1, f.input(f.key(n)))
	require.NoError(t, err)
	return r
}

func (f *qualityPGFixture) details(t *testing.T, id int64) *ProbeDetails {
	t.Helper()
	d, err := f.svc.Details(t.Context(), id)
	require.NoError(t, err)
	return d
}

func TestAccountQualityPostgres(t *testing.T) {
	db := imageBufferPostgres(t)
	for _, name := range []string{"001_init.sql", "003_subscription.sql", "005_schema_parity.sql",
		"020_add_temp_unschedulable.sql", "030_add_account_expires_at.sql",
		"306_sources_account_probes.sql", "307_sources_account_probe_receipts.sql", "308_sources_account_probe_pools.sql", "309_sources_account_probe_defaults.sql", "310_sources_account_quality_visibility.sql",
		"306_sources_account_probes.sql", "307_sources_account_probe_receipts.sql", "308_sources_account_probe_pools.sql", "309_sources_account_probe_defaults.sql", "310_sources_account_quality_visibility.sql",
		"320_sources_account_probe_usage.sql", "320_sources_account_probe_usage.sql"} {
		raw, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		_, err = db.ExecContext(t.Context(), string(raw))
		require.NoError(t, err, name)
	}
	_, err := db.ExecContext(t.Context(), `INSERT INTO accounts(name,platform,type)
		SELECT 'fixture','openai','apikey' FROM generate_series(1,4)`)
	require.NoError(t, err)

	fresh := func(t *testing.T) *qualityPGFixture {
		t.Helper()
		ctx := t.Context()
		_, err := db.ExecContext(ctx, `TRUNCATE sources_account_probe_defaults, sources_account_probe_receipts, sources_account_probe_runs, sources_account_probe_usage, sources_account_probe_plans, sources_probe_banks;
			UPDATE accounts SET schedulable=true`)
		require.NoError(t, err)
		f := &qualityPGFixture{db: db, answer: "fixture-output"}
		f.svc = f.service()
		f.bank, err = f.svc.SaveBank(ctx, 0, ProbeBank{
			Name: "fixture-bank", Version: "v1", Category: "fixture-category",
			Questions: []ProbeQuestion{{Code: "Q1", Title: "fixture-title", Prompt: "fixture-prompt", Answer: "fixture-expected"}},
		})
		require.NoError(t, err)
		f.plan, err = f.svc.SavePlan(ctx, 1, ProbePlan{BankID: f.bank.ID, Model: "fixture-text",
			Enabled: true, GuardEnabled: true, IntervalMinutes: 60}, true)
		require.NoError(t, err)
		return f
	}

	t.Run("probe meter is final, idempotent and independent of history rotation", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		f.usage = `,"usage":{"input_tokens":9,"output_tokens":4,"total_tokens":13,"input_tokens_details":{"cached_tokens":3}}`
		r := f.run(t, 1)
		require.Equal(t, "incorrect", r.Status)
		require.NotNil(t, r.Usage)
		require.Equal(t, int64(3), *r.Usage.CacheReadTokens)
		require.Nil(t, r.Usage.CacheWriteTokens)
		require.Equal(t, r.Usage, f.details(t, 1).History[0].Usage)
		require.Equal(t, r.Usage, f.run(t, 1).Usage)
		require.EqualValues(t, 1, f.calls.Load())
		require.Equal(t, 1, f.details(t, 1).Plan.WrongStreak)
		f.usage = `,"usage":{"input_tokens":7,"output_tokens":1,"total_tokens":9}`
		f.answer = f.bank.Questions[0].Answer
		next := f.run(t, 2)
		require.Equal(t, "passed", next.Status)
		require.Nil(t, next.Usage)
		require.Nil(t, f.details(t, 1).History[0].Usage)
		f.usage = ""
		for i := 3; i <= accountProbeHistorySize+1; i++ {
			require.Nil(t, f.run(t, i).Usage)
		}
		var rolled bool
		require.NoError(t, db.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT 1 FROM sources_account_probe_runs WHERE id=$1)", r.ID).Scan(&rolled))
		require.True(t, rolled)
		var total, reads, writes int
		require.NoError(t, db.QueryRowContext(ctx, `SELECT total_tokens,cache_read_tokens,COALESCE(cache_write_tokens,-1)
			FROM sources_account_probe_usage WHERE run_id=$1 AND account_id=$2`, r.ID, r.AccountID).Scan(&total, &reads, &writes))
		require.Equal(t, []int{13, 3, -1}, []int{total, reads, writes})
		for _, name := range []string{"sources_account_probe_usage", "usage_logs"} {
			var count int
			require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM "+name).Scan(&count))
			if name == "usage_logs" {
				require.Zero(t, count)
			} else {
				require.Equal(t, 1, count)
			}
		}
	})

	t.Run("probe meter drops contradictory prediction counts without changing the answer", func(t *testing.T) {
		f := fresh(t)
		f.usage = `,"usage":{"input_tokens":2,"output_tokens":2,"total_tokens":4,` +
			`"output_tokens_details":{"accepted_prediction_tokens":2,"rejected_prediction_tokens":1}}`
		f.answer = f.bank.Questions[0].Answer
		r := f.run(t, 1)
		require.Equal(t, "passed", r.Status)
		require.Nil(t, r.Usage)
		require.Nil(t, f.details(t, 1).History[0].Usage)
		require.EqualValues(t, 1, f.calls.Load())
	})

	t.Run("private receipt digest is optional and never enters the probe response", func(t *testing.T) {
		f := fresh(t)
		f.usage = `,"usage":{"input_tokens":9,"output_tokens":4,"total_tokens":13}`
		for i, value := range []string{"", "fixture.receipt:one", "invalid,duplicate"} {
			f.requestID = value
			run := f.run(t, i+1)
			require.NotNil(t, run.Usage)
			var digest []byte
			require.NoError(t, db.QueryRowContext(t.Context(),
				"SELECT upstream_request_digest FROM sources_account_probe_usage WHERE run_id=$1", run.ID).Scan(&digest))
			if i == 1 {
				want := sha256.Sum256([]byte(value))
				require.Equal(t, want[:], digest)
				history, err := json.Marshal(f.details(t, 1))
				require.NoError(t, err)
				require.NotContains(t, string(history), value)
				require.NotContains(t, string(history), "upstream_request_digest")
			} else {
				require.Nil(t, digest)
			}
			require.Equal(t, run.Usage, f.run(t, i+1).Usage)
			require.Equal(t, int32(i+1), f.calls.Load())
		}
	})

	t.Run("optional usage failure cannot change the grade or cause another send", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		_, err := db.ExecContext(ctx, "ALTER TABLE sources_account_probe_usage ADD CONSTRAINT reject_fixture CHECK(false)")
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := db.ExecContext(context.Background(), "ALTER TABLE sources_account_probe_usage DROP CONSTRAINT reject_fixture")
			require.NoError(t, err)
		})
		f.usage = `,"usage":{"input_tokens":2,"output_tokens":2,"total_tokens":4}`
		f.answer = f.bank.Questions[0].Answer
		r := f.run(t, 1)
		require.Equal(t, "passed", r.Status)
		require.Nil(t, r.Usage)
		require.Equal(t, r.ID, f.run(t, 1).ID)
		require.EqualValues(t, 1, f.calls.Load())
		details := f.details(t, 1)
		require.True(t, details.Plan.Enabled)
		require.Equal(t, 1, details.Plan.CorrectStreak)
		require.Nil(t, details.History[0].Usage)
	})

	t.Run("optional usage lock cannot roll back the grade or isolation", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		require.Equal(t, "incorrect", f.run(t, 1).Status)
		f.usage = `,"usage":{"input_tokens":2,"output_tokens":2,"total_tokens":4}`

		// SHARE permits the history read but blocks the optional INSERT.
		blocker, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = blocker.Rollback() }()
		_, err = blocker.ExecContext(ctx, "LOCK TABLE sources_account_probe_usage IN SHARE MODE")
		require.NoError(t, err)

		start := time.Now()
		r := f.run(t, 2)
		require.Less(t, time.Since(start), 3*time.Second)
		require.Equal(t, "incorrect", r.Status)
		require.Equal(t, "isolated", r.GuardAction)
		require.Nil(t, r.Usage)
		details := f.details(t, 1)
		require.Len(t, details.History, 2)
		require.Equal(t, *r, details.History[0])
		require.True(t, details.Plan.Enabled)
		require.True(t, details.Plan.Isolated)
		require.Equal(t, 2, details.Plan.WrongStreak)
		require.Equal(t, *r, *f.run(t, 2))
		require.EqualValues(t, 2, f.calls.Load())
	})

	t.Run("optional usage restores transaction timeouts on success and statement timeout", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		first, second := f.run(t, 1), f.run(t, 2)
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		// Check the settings during the INSERT as well as after it returns.
		_, err = tx.ExecContext(ctx, `SET LOCAL lock_timeout='1234ms'; SET LOCAL statement_timeout='3456ms';
			ALTER TABLE sources_account_probe_usage ADD CONSTRAINT fixture_meter_budget
			CHECK (current_setting('lock_timeout')='150ms' AND current_setting('statement_timeout')='500ms')`)
		require.NoError(t, err)
		checkTimeouts := func() {
			t.Helper()
			var lock, statement string
			require.NoError(t, tx.QueryRowContext(ctx, `SELECT current_setting('lock_timeout'),
				current_setting('statement_timeout')`).Scan(&lock, &statement))
			require.Equal(t, "1234ms", lock)
			require.Equal(t, "3456ms", statement)
		}
		first.Usage = &ProbeUsage{InputTokens: 2, OutputTokens: 1, TotalTokens: 3}
		require.NoError(t, saveProbeUsage(ctx, tx, first, nil))
		require.NotNil(t, first.Usage)
		checkTimeouts()

		// The mandatory work may already have used most of its deadline.
		short, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
		defer cancel()
		second.Usage = first.Usage
		require.NoError(t, saveProbeUsage(short, tx, second, nil))
		require.Nil(t, second.Usage)
		checkTimeouts()

		// Slow execution without lock contention needs a separate statement budget.
		_, err = tx.ExecContext(ctx, `CREATE FUNCTION pg_temp.slow_probe_meter() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN PERFORM pg_sleep(1.5); RETURN NEW; END $$;
			CREATE TRIGGER slow_probe_meter BEFORE INSERT ON sources_account_probe_usage
			FOR EACH ROW EXECUTE FUNCTION pg_temp.slow_probe_meter()`)
		require.NoError(t, err)
		second.Usage = first.Usage
		require.NoError(t, saveProbeUsage(ctx, tx, second, nil))
		require.Nil(t, second.Usage)
		checkTimeouts()
		var onlyRun int64
		require.NoError(t, tx.QueryRowContext(ctx, "SELECT (SELECT run_id FROM sources_account_probe_usage)").Scan(&onlyRun))
		require.Equal(t, first.ID, onlyRun)
	})

	t.Run("concurrent bank edits, deletion protection and immutable history", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		first := f.run(t, 1)
		require.Equal(t, "incorrect", first.Status)
		require.Equal(t, 1, f.details(t, 1).Plan.WrongStreak)
		require.Equal(t, f.bank.Questions[0], first.Question)
		require.Equal(t, f.answer, first.Output)

		// Two editors start from the same revision, each with a distinct question.
		start := make(chan struct{})
		var wg sync.WaitGroup
		var saved [2]*ProbeBank
		var errs [2]error
		for i := range saved {
			wg.Go(func() {
				edit := *f.bank
				edit.Name, edit.Version = fmt.Sprintf("edited-%d", i), "v2"
				edit.Questions = []ProbeQuestion{{Code: "Q2", Title: "new", Prompt: edit.Name, Answer: "new"}}
				<-start
				saved[i], errs[i] = f.svc.SaveBank(ctx, edit.ID, edit)
			})
		}
		close(start)
		wg.Wait()
		winner := 0
		if errs[0] != nil {
			winner = 1
		}
		require.NoError(t, errs[winner])
		require.ErrorIs(t, errs[1-winner], errProbeConflict)
		current := saved[winner]
		require.Equal(t, f.bank.Revision+1, current.Revision)
		require.Equal(t, fmt.Sprintf("edited-%d", winner), current.Name)
		require.Equal(t, current.Name, current.Questions[0].Prompt)
		require.Equal(t, "v2", current.Version)
		banks, err := f.svc.Banks(ctx)
		require.NoError(t, err)
		require.Equal(t, []ProbeBank{*current}, banks)
		require.Equal(t, *first, *f.run(t, 1), "an edit must not cause a fresh draw for the same request")
		require.EqualValues(t, 1, f.calls.Load())
		require.Zero(t, f.details(t, 1).Plan.WrongStreak)
		require.ErrorIs(t, f.svc.DeleteBank(ctx, current.ID, f.bank.Revision), errProbeConflict)
		require.Equal(t, "PROBE_BANK_IN_USE", infraerrors.Reason(f.svc.DeleteBank(ctx, current.ID, current.Revision)))

		off := *f.plan
		off.Enabled, off.GuardEnabled = false, false
		_, err = f.svc.SavePlan(ctx, 1, off, false)
		require.NoError(t, err)
		require.NoError(t, f.svc.DeleteBank(ctx, current.ID, current.Revision))
		banks, err = f.svc.Banks(ctx)
		require.NoError(t, err)
		require.Empty(t, banks)
		d := f.details(t, 1)
		require.Nil(t, d.Plan)
		require.Equal(t, []ProbeRun{*first}, d.History)
		require.Equal(t, f.bank.Name, d.History[0].BankName)
		require.Equal(t, f.bank.Version, d.History[0].BankVersion)
		require.Equal(t, f.bank.Revision, d.History[0].BankRevision)
		require.Equal(t, f.bank.Category, d.History[0].Category)
	})

	t.Run("reservation precedes dispatch and cancellation freezes retries across instances", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		peer := f.service()
		key := f.key(1)
		_, err := f.svc.Run(ctx, 1, ProbeRunInput{BankID: f.bank.ID, Model: f.plan.Model, Key: key})
		require.ErrorIs(t, err, errProbeInvalid)
		require.Empty(t, f.details(t, 1).History)
		require.Zero(t, f.calls.Load())

		// Keep the first call in flight until the second instance has observed
		// the committed draw. A disconnect must not lose the uncertain receipt.
		sent := make(chan *http.Request, 1)
		f.onFirst = func(req *http.Request) {
			sent <- req
			<-req.Context().Done()
		}
		caller, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		var run *ProbeRun
		var runErr error
		go func() {
			defer close(done)
			run, runErr = f.svc.Run(caller, 1, f.input(key))
		}()
		defer func() {
			cancel()
			<-done
		}()
		select {
		case req := <-sent:
			body, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			require.Contains(t, string(body), f.bank.Questions[0].Prompt)
			for _, private := range []string{f.bank.Questions[0].Answer, f.bank.Name, f.bank.Category, f.bank.Questions[0].Title} {
				require.NotContains(t, string(body), private)
			}
		case <-done:
			t.Fatalf("ended before dispatch: %v", runErr)
		case <-time.After(5 * time.Second):
			t.Fatal("no dispatch")
		}
		d, err := peer.Details(ctx, 1)
		require.NoError(t, err)
		require.Len(t, d.History, 1)
		pending := d.History[0]
		require.Equal(t, "running", pending.Status)
		require.Equal(t, f.bank.Questions[0], pending.Question)
		same, err := peer.Run(ctx, 1, f.input(key))
		require.NoError(t, err)
		require.Equal(t, pending, *same)
		_, err = peer.Run(ctx, 1, ProbeRunInput{BankID: f.bank.ID, Model: "other-model", Key: key, ConfirmCost: true})
		require.ErrorIs(t, err, errProbeConflict)
		nextKey := f.key(2)
		_, err = peer.Run(ctx, 1, f.input(nextKey))
		require.ErrorIs(t, err, errProbeInProgress)
		cancel()
		<-done
		require.NoError(t, runErr)
		require.Equal(t, pending.ID, run.ID)
		require.Equal(t, "unknown", run.Status)
		require.Equal(t, "canceled", run.ErrorCode)

		d = f.details(t, 1)
		require.False(t, d.Plan.Enabled)
		require.Nil(t, d.Plan.NextRunAt)
		require.Equal(t, "unknown_result", d.Plan.PausedReason)
		require.Equal(t, *run, *f.run(t, 1))
		_, err = peer.Run(ctx, 1, f.input(nextKey))
		require.ErrorIs(t, err, errProbeUnresolved)
		restart := *d.Plan
		restart.Enabled = true
		_, err = peer.SavePlan(ctx, 1, restart, true)
		require.ErrorIs(t, err, errProbeUnresolved)
		require.ErrorIs(t, peer.Acknowledge(ctx, 2, run.ID), errProbeConflict)
		require.NoError(t, peer.Acknowledge(ctx, 1, run.ID))
		require.ErrorIs(t, peer.Acknowledge(ctx, 1, run.ID), errProbeConflict)
		require.NoError(t, peer.runDue(ctx))
		d = f.details(t, 1)
		require.False(t, d.Plan.Enabled)
		require.Nil(t, d.Plan.NextRunAt)
		require.Empty(t, d.Plan.PausedReason)
		require.NotNil(t, f.run(t, 1).ReviewedAt)
		batch, err := f.svc.Batch(ctx, []int64{1}, false)
		require.NoError(t, err)
		require.True(t, batch.Rows[1].Recent[0].Reviewed)
		require.EqualValues(t, 1, f.calls.Load())
		require.NotEqual(t, run.ID, f.run(t, 2).ID)
		require.EqualValues(t, 2, f.calls.Load())
	})

	t.Run("guard requires consecutive grades and batch has summaries only", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		n := 0
		check := func(status string, wrong, correct int, isolated bool, action string) {
			t.Helper()
			n++
			f.status, f.answer = 0, "fixture-output"
			switch status {
			case "error":
				f.status = http.StatusTooManyRequests
			case "passed":
				f.answer = f.bank.Questions[0].Answer
			}
			r := f.run(t, n)
			require.Equal(t, status, r.Status)
			require.Equal(t, action, r.GuardAction)
			d := f.details(t, 1)
			require.Equal(t, action, d.History[0].GuardAction)
			require.Equal(t, wrong, d.Plan.WrongStreak)
			require.Equal(t, correct, d.Plan.CorrectStreak)
			require.Equal(t, isolated, d.Plan.Isolated)
			require.True(t, d.Plan.Enabled)
		}
		check("incorrect", 1, 0, false, "")
		check("error", 0, 0, false, "")
		check("incorrect", 1, 0, false, "")
		edit := *f.plan
		edit.IntervalMinutes++
		saved, err := f.svc.SavePlan(ctx, 1, edit, true)
		require.NoError(t, err)
		require.Zero(t, saved.WrongStreak)
		_, err = f.svc.SavePlan(ctx, 1, edit, true)
		require.ErrorIs(t, err, errProbeConflict)
		check("incorrect", 1, 0, false, "")
		check("incorrect", 2, 0, true, "isolated")
		check("passed", 0, 1, true, "")
		check("error", 0, 0, true, "")
		check("passed", 0, 1, true, "")
		check("passed", 0, 2, true, "")
		check("passed", 0, 3, false, "restored")
		check("incorrect", 1, 0, false, "")
		require.EqualValues(t, n, f.calls.Load())

		batch, err := f.svc.Batch(ctx, []int64{1, 2, 1}, false)
		require.NoError(t, err)
		require.Len(t, batch.Rows, 2)
		require.Empty(t, batch.Rows[2].Recent)
		row := batch.Rows[1]
		require.True(t, row.Scheduled)
		require.Equal(t, 1, row.WrongStreak)
		require.Len(t, row.Recent, 5)
		for i, want := range []string{"incorrect", "passed", "passed", "passed", "error"} {
			require.Equal(t, want, row.Recent[i].Status)
		}
		require.NotNil(t, row.Recent[0].FirstTokenMS)
		raw, err := json.Marshal(batch)
		require.NoError(t, err)
		q := f.bank.Questions[0]
		for _, hidden := range []string{q.Code, q.Title, q.Prompt, q.Answer, f.answer, f.bank.Name,
			`"question"`, `"prompt"`, `"answer"`, `"output"`} {
			require.NotContains(t, string(raw), hidden)
		}
	})

	t.Run("temporary windows defer one slot without a draw or catch-up", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		exec := func(q string, args ...any) {
			t.Helper()
			_, err := db.ExecContext(ctx, q, args...)
			require.NoError(t, err)
		}
		defer exec("UPDATE accounts SET rate_limit_reset_at=NULL,overload_until=NULL,temp_unschedulable_until=NULL WHERE id=1")
		exec("UPDATE sources_account_probe_plans SET next_run_at=now()-interval '1 day',isolated=true,isolated_at=now(),correct_streak=2 WHERE account_id=1")
		before := f.details(t, 1).Plan
		page, err := f.svc.duePage(ctx, dueQualityProbe{})
		require.NoError(t, err)
		require.Len(t, page, 1)
		old := page[0]
		stale, err := f.GetByID(ctx, 1)
		require.NoError(t, err)
		f.svc.accounts = staleProbeAccount{AccountRepository: f, stale: stale}
		until := time.Now().UTC().Truncate(time.Microsecond).Add(time.Hour)
		exec("UPDATE accounts SET rate_limit_reset_at=$1,overload_until=$2,temp_unschedulable_until=$3 WHERE id=1", until.Add(-time.Minute), until, until.Add(-2*time.Minute))
		require.NoError(t, f.svc.scheduled(ctx, old))
		require.ErrorIs(t, f.svc.scheduled(ctx, old), errProbeConflict)
		check := func(want time.Time) {
			t.Helper()
			require.NoError(t, f.svc.runDue(ctx))
			d := f.details(t, 1)
			require.NotNil(t, d.Plan.NextRunAt)
			require.True(t, want.Equal(*d.Plan.NextRunAt))
			expected := *before
			expected.NextRunAt = d.Plan.NextRunAt
			require.Equal(t, &expected, d.Plan)
			require.Empty(t, d.History)
			require.Zero(t, f.calls.Load())
		}
		check(until)
		// Move the previous deadline into the past and extend a different window.
		for _, column := range []string{"rate_limit_reset_at", "temp_unschedulable_until"} {
			exec("UPDATE sources_account_probe_plans SET next_run_at=now()-interval '1 minute' WHERE account_id=1")
			until = until.Add(time.Hour)
			exec("UPDATE accounts SET "+column+"=$1 WHERE id=1", until)
			check(until)
		}
		// A stale repository hold must not suppress the now eligible locked row.
		stale.TempUnschedulableUntil = &until
		exec("UPDATE accounts SET rate_limit_reset_at=now(),overload_until=NULL,temp_unschedulable_until=now()-interval '1 second' WHERE id=1")
		require.NoError(t, f.svc.runDue(ctx))
		require.Zero(t, f.calls.Load(), "clearing a hold early must not pull forward the saved due time")
		exec("UPDATE sources_account_probe_plans SET next_run_at=now() WHERE account_id=1")
		next, err := f.svc.duePage(ctx, old)
		require.NoError(t, err)
		require.Empty(t, next, "one scan must retain its initial cutoff")
		f.answer = f.bank.Questions[0].Answer
		require.NoError(t, f.svc.runDue(ctx))
		require.NoError(t, f.svc.runDue(ctx))
		d := f.details(t, 1)
		require.Len(t, d.History, 1)
		require.Equal(t, "scheduled", d.History[0].Source)
		require.EqualValues(t, 1, f.calls.Load())
		require.True(t, d.Plan.Enabled)
		require.WithinDuration(t, time.Now().Truncate(time.Minute).Add(time.Hour), *d.Plan.NextRunAt, time.Minute)
	})

	t.Run("temporary holds never override hard stops or change manual probes", func(t *testing.T) {
		ctx := t.Context()
		exec := func(q string) { t.Helper(); _, err := db.ExecContext(ctx, q); require.NoError(t, err) }
		const clear = "UPDATE accounts SET status='active',schedulable=true,expires_at=NULL,extra='{}',rate_limit_reset_at=NULL WHERE id=1"
		defer exec(clear)
		for _, set := range []string{"schedulable=false", "status='disabled'", "expires_at=now()-interval '1 hour'", `extra='{"quota_limit":1,"quota_used":1}'`, "schedulable=true"} {
			exec(clear)
			f := fresh(t)
			exec("UPDATE accounts SET rate_limit_reset_at=now()+interval '1 hour'," + set + " WHERE id=1")
			exec("UPDATE sources_account_probe_plans SET next_run_at=now() WHERE account_id=1")
			if set == "schedulable=true" {
				exec("UPDATE sources_account_probe_plans SET bank_ids=ARRAY[bank_id,bank_id+1] WHERE account_id=1")
			}
			require.NoError(t, f.svc.runDue(ctx))
			d := f.details(t, 1)
			require.False(t, d.Plan.Enabled, set)
			require.Nil(t, d.Plan.NextRunAt)
			require.Zero(t, f.calls.Load())
			if set == "schedulable=true" {
				require.Equal(t, "bank_missing", d.Plan.PausedReason)
			} else {
				require.Equal(t, "account_unavailable", d.Plan.PausedReason)
			}
		}
		exec(clear)
		f := fresh(t)
		exec("UPDATE accounts SET overload_until=now()+interval '1 hour' WHERE id=1")
		defer exec("UPDATE accounts SET overload_until=NULL WHERE id=1")
		require.Equal(t, "manual", f.run(t, 1).Source)
		require.Equal(t, "manual", f.run(t, 1).Source)
		require.EqualValues(t, 1, f.calls.Load())
	})

	t.Run("runDue advances once and recovers only stale reservations", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		f.answer = f.bank.Questions[0].Answer
		plan := *f.plan
		plan.Revision = 0
		for _, id := range []int64{2, 3, 4} {
			_, err := f.svc.SavePlan(ctx, id, plan, true)
			require.NoError(t, err)
		}
		// Simulate a crash between commit and finish, then overlap two scanners.
		a, err := f.GetByID(ctx, 2)
		require.NoError(t, err)
		claim, err := f.svc.claim(ctx, a, []int64{f.bank.ID}, plan.Model, f.key(1), nil)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `UPDATE sources_account_probe_plans SET next_run_at=now()-interval '1 day'
			WHERE account_id IN (1,2,3); UPDATE accounts SET schedulable=false WHERE id=3`)
		require.NoError(t, err)
		peer := f.service()
		scan := make(chan error, 1)
		go func() { scan <- f.svc.runDue(ctx) }()
		err = peer.runDue(ctx)
		require.NoError(t, <-scan)
		require.NoError(t, err)
		d := f.details(t, 1)
		require.Len(t, d.History, 1)
		require.Equal(t, "scheduled", d.History[0].Source)
		require.Equal(t, "passed", d.History[0].Status)
		require.NotNil(t, d.Plan.NextRunAt)
		require.True(t, d.Plan.NextRunAt.After(d.History[0].StartedAt))
		require.Equal(t, "running", f.details(t, 2).History[0].Status)
		disabled := f.details(t, 3)
		require.Empty(t, disabled.History)
		require.False(t, disabled.Plan.Enabled)
		require.Equal(t, "account_unavailable", disabled.Plan.PausedReason)
		require.Empty(t, f.details(t, 4).History)

		_, err = db.ExecContext(ctx, `UPDATE sources_account_probe_runs SET started_at=now()-interval '3 minutes' WHERE id=$1`, claim.run.ID)
		require.NoError(t, err)
		require.NoError(t, peer.runDue(ctx))
		_, err = f.svc.finish(ctx, claim, AccountProbeObservation{Model: plan.Model, Output: f.answer})
		require.ErrorIs(t, err, errProbeConflict, "a late response cannot overwrite a recovered run")
		stale := f.details(t, 2)
		require.Len(t, stale.History, 1)
		require.Equal(t, "unknown", stale.History[0].Status)
		require.Equal(t, "interrupted", stale.History[0].ErrorCode)
		require.False(t, stale.Plan.Enabled)
		require.Equal(t, "unknown_result", stale.Plan.PausedReason)
		require.Nil(t, stale.Plan.NextRunAt)
		require.Len(t, f.details(t, 1).History, 1)
		require.EqualValues(t, 1, f.calls.Load())
	})

	t.Run("rotates one bank per request and guards the exact pool", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		other, err := f.svc.SaveBank(ctx, 0, ProbeBank{Name: "second", Version: "v1", Questions: []ProbeQuestion{
			{Code: "Q2", Title: "alternative", Prompt: "alternative", Answer: "expected"},
			{Code: "Q3", Title: "extra", Prompt: "extra", Answer: "expected"},
		}})
		require.NoError(t, err)
		other, err = f.svc.SaveBank(ctx, other.ID, *other)
		require.NoError(t, err)
		require.NotEqual(t, other.Revision, f.bank.Revision)
		edit := *f.plan
		edit.BankID, edit.BankIDs = other.ID, []int64{other.ID, f.bank.ID}
		saved, err := f.svc.SavePlan(ctx, 1, edit, true)
		require.NoError(t, err)
		require.Equal(t, []int64{f.bank.ID, other.ID}, saved.BankIDs)
		require.Equal(t, f.bank.ID, saved.BankID)
		require.Equal(t, "PROBE_BANK_IN_USE", infraerrors.Reason(f.svc.DeleteBank(ctx, other.ID, other.Revision)))
		single := f.run(t, 1)
		require.Equal(t, "incorrect", single.Status)
		require.Zero(t, f.details(t, 1).Plan.WrongStreak, "a manual subset cannot affect this pool")
		draw := func(n int) *ProbeRun {
			in := f.input(f.key(n))
			in.BankIDs = saved.BankIDs
			r, err := f.svc.Run(ctx, 1, in)
			require.NoError(t, err)
			require.EqualValues(t, n, f.calls.Load())
			return r
		}
		first := draw(2)
		require.Equal(t, f.bank.ID, first.BankID)
		_, err = f.svc.Run(ctx, 1, f.input(f.key(2)))
		require.ErrorIs(t, err, errProbeConflict)
		reversed := f.input(f.key(2))
		reversed.BankIDs, reversed.BankID = edit.BankIDs, edit.BankID
		retry, err := f.svc.Run(ctx, 1, reversed)
		require.NoError(t, err)
		require.Equal(t, first.ID, retry.ID)
		require.EqualValues(t, 2, f.calls.Load())
		require.Equal(t, 1, f.details(t, 1).Plan.WrongStreak)
		_, err = db.ExecContext(ctx, "UPDATE sources_account_probe_plans SET next_run_at=now()-interval '1 minute' WHERE account_id=1")
		require.NoError(t, err)
		require.NoError(t, f.svc.runDue(ctx))
		d := f.details(t, 1)
		second := d.History[0]
		require.Equal(t, other.ID, second.BankID)
		require.Equal(t, "scheduled", second.Source)
		require.Equal(t, "isolated", second.GuardAction)
		require.True(t, d.Plan.Isolated)
		require.NotNil(t, d.Plan.IsolatedAt)
		require.EqualValues(t, 3, f.calls.Load())
		f.answer = f.bank.Questions[0].Answer
		require.Equal(t, f.bank.ID, draw(4).BankID)
		require.Equal(t, 1, f.details(t, 1).Plan.CorrectStreak)
		f.answer = "expected"
		fifth := draw(5)
		require.Equal(t, other.ID, fifth.BankID)
		require.NotEqual(t, second.Question.Code, fifth.Question.Code)
		require.Equal(t, 2, f.details(t, 1).Plan.CorrectStreak)
		f.answer = f.bank.Questions[0].Answer
		require.Equal(t, "restored", draw(6).GuardAction)
		require.Nil(t, f.details(t, 1).Plan.IsolatedAt)
		f.answer = "wrong"
		draw(7)
		require.Equal(t, 1, f.details(t, 1).Plan.WrongStreak)

		// Change a different pool member while the next request is in flight.
		a, err := f.GetByID(ctx, 1)
		require.NoError(t, err)
		claim, err := f.svc.claim(ctx, a, saved.BankIDs, saved.Model, f.key(8), nil)
		require.NoError(t, err)
		require.Equal(t, f.bank.ID, claim.run.BankID)
		_, err = f.svc.SaveBank(ctx, other.ID, *other)
		require.NoError(t, err)
		_, err = f.svc.finish(ctx, claim, AccountProbeObservation{Model: saved.Model, Output: "wrong"})
		require.NoError(t, err)
		d = f.details(t, 1)
		require.Zero(t, d.Plan.WrongStreak)
		require.False(t, d.Plan.Isolated)
		require.Equal(t, "incorrect", d.History[0].Status)
	})

	t.Run("invalid or missing selections never dispatch", func(t *testing.T) {
		f := fresh(t)
		for i, ids := range [][]int64{{}, {0}, {f.bank.ID, f.bank.ID}, {f.bank.ID, -1}, {f.bank.ID, f.bank.ID + 1}, make([]int64, probeBankLimit+1)} {
			in := f.input(f.key(i))
			in.BankIDs = ids
			_, err := f.svc.Run(t.Context(), 1, in)
			require.Error(t, err)
			plan := *f.plan
			plan.BankIDs = ids
			_, err = f.svc.SavePlan(t.Context(), 1, plan, true)
			require.Error(t, err)
		}
		require.Empty(t, f.details(t, 1).History)
		require.Zero(t, f.calls.Load())
	})

	t.Run("unsent scheduled draw is not replayed and the next interval remains eligible", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		due := func() dueQualityProbe {
			t.Helper()
			_, err := db.ExecContext(ctx, "UPDATE sources_account_probe_plans SET next_run_at=now()-interval '1 minute' WHERE account_id=1")
			require.NoError(t, err)
			page, err := f.svc.duePage(ctx, dueQualityProbe{})
			require.NoError(t, err)
			require.Len(t, page, 1)
			return page[0]
		}
		f.onFirst = MarkHTTPUpstreamDeliveryObservable
		f.transportErr = io.ErrUnexpectedEOF
		first := due()
		require.NoError(t, f.svc.scheduled(ctx, first))
		d := f.details(t, 1)
		require.Len(t, d.History, 1)
		require.Equal(t, "error", d.History[0].Status)
		require.Equal(t, "not_sent", d.History[0].ErrorCode)
		require.True(t, d.Plan.Enabled)
		require.Empty(t, d.Plan.PausedReason)
		require.NotNil(t, d.Plan.NextRunAt)
		require.Zero(t, d.Plan.WrongStreak)
		require.NoError(t, f.svc.scheduled(ctx, first))
		require.NoError(t, f.svc.runDue(ctx))
		require.EqualValues(t, 1, f.calls.Load())
		f.transportErr = nil
		f.answer = f.bank.Questions[0].Answer
		require.NoError(t, f.svc.scheduled(ctx, due()))
		d = f.details(t, 1)
		require.Len(t, d.History, 2)
		require.Equal(t, "passed", d.History[0].Status)
		require.Equal(t, "not_sent", d.History[1].ErrorCode)
		require.EqualValues(t, 2, f.calls.Load())
	})

	t.Run("late timeout preserves stop and revision fences", func(t *testing.T) {
		for _, stop := range []bool{true, false} {
			ctx, f := t.Context(), fresh(t)
			f.transportErr = context.DeadlineExceeded
			f.onFirst = func(*http.Request) {
				// Simulate a committed stop or revision change after claim, before finish.
				if stop {
					_, err := db.ExecContext(ctx, "UPDATE accounts SET schedulable=false WHERE id=1; UPDATE sources_account_probe_plans SET enabled=false,guard_enabled=false,next_run_at=NULL WHERE account_id=1")
					require.NoError(t, err)
				}
				_, err := db.ExecContext(ctx, "UPDATE sources_account_probe_plans SET revision=revision+1 WHERE account_id=1")
				require.NoError(t, err)
			}
			r := f.run(t, 1)
			require.Equal(t, "error", r.Status)
			require.Empty(t, r.GuardAction)
			require.NoError(t, f.svc.Acknowledge(ctx, 1, r.ID))
			plan := f.details(t, 1).Plan
			require.Equal(t, !stop, plan.Enabled)
			require.Equal(t, f.plan.Revision+1, plan.Revision)
			require.Zero(t, plan.WrongStreak)
			if stop {
				require.Nil(t, plan.NextRunAt)
			}
		}
	})

	t.Run("unmatched and unguarded timeouts retain only bounded snapshots", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		f.transportErr = context.DeadlineExceeded
		in := f.input(f.key(1))
		in.Model = "other-text"
		r, err := f.svc.Run(ctx, 1, in)
		require.NoError(t, err)
		require.Equal(t, "timeout", r.ErrorCode)
		require.Zero(t, f.details(t, 1).Plan.WrongStreak)
		f.plan.GuardEnabled = false
		_, err = f.svc.SavePlan(ctx, 1, *f.plan, true)
		require.NoError(t, err)
		for i := range accountProbeHistorySize {
			f.run(t, i+2)
		}
		d := f.details(t, 1)
		require.Len(t, d.History, accountProbeHistorySize)
		require.Zero(t, d.Plan.WrongStreak)
		require.False(t, d.Plan.Isolated)
		require.Error(t, f.svc.Acknowledge(ctx, 1, r.ID))
		before := f.calls.Load()
		_, err = f.service().Run(ctx, 1, in)
		require.Error(t, err)
		require.Equal(t, before, f.calls.Load())
	})

	t.Run("matching timeout and mismatch pairs isolate and recover", func(t *testing.T) {
		type result struct {
			status int
			err    error
		}
		mismatch, local := result{}, result{err: context.DeadlineExceeded}
		request, gateway := result{status: http.StatusRequestTimeout}, result{status: http.StatusGatewayTimeout}
		for _, pair := range [][2]result{
			{local, local}, {mismatch, local}, {local, mismatch},
			{request, mismatch}, {mismatch, gateway}, {local, request}, {gateway, local}, {request, gateway},
		} {
			ctx, f := t.Context(), fresh(t)
			f.status, f.transportErr = pair[0].status, pair[0].err
			first := f.run(t, 1)
			require.Empty(t, first.GuardAction)
			require.Equal(t, 1, f.details(t, 1).Plan.WrongStreak)
			f.status, f.transportErr = pair[1].status, pair[1].err
			_, err := db.ExecContext(ctx, "UPDATE sources_account_probe_plans SET next_run_at=now() WHERE account_id=1")
			require.NoError(t, err)
			require.NoError(t, f.svc.runDue(ctx))
			d := f.details(t, 1)
			batch, err := f.svc.Batch(ctx, []int64{1}, false)
			require.NoError(t, err)
			for i, outcome := range pair {
				if outcome.status == 0 {
					continue
				}
				row := d.History[1-i]
				require.Equal(t, "error", row.Status)
				require.Equal(t, fmt.Sprintf("upstream_%d", outcome.status), row.ErrorCode)
				require.Equal(t, row.ErrorCode, batch.Rows[1].Recent[1-i].ErrorCode)
				require.ErrorIs(t, f.svc.Acknowledge(ctx, 1, row.ID), errProbeConflict)
			}
			f.status = 0
			require.Equal(t, "isolated", d.History[0].GuardAction)
			require.True(t, d.Plan.Isolated)
			require.True(t, d.Plan.Enabled)
			require.Equal(t, 2, d.Plan.WrongStreak)
			f.answer = f.bank.Questions[0].Answer
			f.transportErr = nil
			f.run(t, 2)
			f.run(t, 3)
			f.transportErr = context.DeadlineExceeded
			require.Equal(t, "error", f.run(t, 4).Status)
			d = f.details(t, 1)
			require.True(t, d.Plan.Isolated)
			require.Zero(t, d.Plan.CorrectStreak)
			require.Equal(t, 1, d.Plan.WrongStreak)
			f.transportErr = nil
			f.run(t, 5)
			f.run(t, 6)
			require.True(t, f.details(t, 1).Plan.Isolated)
			require.Equal(t, "restored", f.run(t, 7).GuardAction)
		}
	})

	t.Run("timeout is reviewable without blocking or reopening", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		f.run(t, 1)
		require.Equal(t, "isolated", f.run(t, 2).GuardAction)
		f.answer = f.bank.Questions[0].Answer
		f.run(t, 3)
		f.transportErr = context.DeadlineExceeded
		r := f.run(t, 4)
		require.Equal(t, "error", r.Status)
		require.Equal(t, "timeout", r.ErrorCode)
		require.Equal(t, r.ID, f.run(t, 4).ID)
		d := f.details(t, 1)
		require.True(t, d.Plan.Isolated)
		require.Zero(t, d.Plan.CorrectStreak)
		require.Equal(t, f.plan.NextRunAt, d.Plan.NextRunAt)
		_, err := db.ExecContext(ctx, "UPDATE sources_account_probe_plans SET next_run_at=now()-interval '1 day' WHERE account_id=1")
		require.NoError(t, err)
		require.NoError(t, f.svc.runDue(ctx))
		require.NoError(t, f.svc.runDue(ctx))
		d = f.details(t, 1)
		require.Equal(t, "scheduled", d.History[0].Source)
		require.Equal(t, "error", d.History[0].Status)
		require.True(t, d.Plan.Enabled)
		require.True(t, d.Plan.NextRunAt.After(time.Now()))
		batch, err := f.svc.Batch(ctx, []int64{1}, false)
		require.NoError(t, err)
		require.Equal(t, "error", batch.Rows[1].Recent[0].Status)
		require.Equal(t, "timeout", batch.Rows[1].Recent[0].ErrorCode)
		require.NoError(t, f.svc.Acknowledge(ctx, 1, d.History[0].ID))
		require.Equal(t, d.Plan, f.details(t, 1).Plan)
		require.EqualValues(t, 5, f.calls.Load())
		f.transportErr = context.Canceled
		u := f.run(t, 5)
		require.Equal(t, "unknown", u.Status)
		_, err = db.ExecContext(ctx, "UPDATE sources_account_probe_runs SET error_code='timeout' WHERE id=$1", u.ID)
		require.NoError(t, err)
		paused := f.details(t, 1)
		require.Equal(t, "unknown_result", paused.Plan.PausedReason)
		require.NoError(t, f.svc.Acknowledge(ctx, 1, r.ID))
		require.Error(t, f.svc.Acknowledge(ctx, 1, r.ID))
		after := f.details(t, 1)
		require.Equal(t, paused.Plan, after.Plan)
		require.Nil(t, after.History[0].ReviewedAt)
		require.NotNil(t, after.History[2].ReviewedAt)
		_, err = f.svc.Run(ctx, 1, f.input(f.key(6)))
		require.Error(t, err)
		require.EqualValues(t, 6, f.calls.Load())
	})
	t.Run("explicit failures retain receipts and the next independent draw", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		require.Equal(t, "incorrect", f.run(t, 1).Status)
		for i, status := range []int{http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusTooManyRequests, http.StatusForbidden} {
			f.status = status
			run := f.run(t, i+2)
			require.Equal(t, "error", run.Status)
			require.Equal(t, fmt.Sprintf("upstream_%d", status), run.ErrorCode)
			require.Equal(t, run, f.run(t, i+2))
			require.EqualValues(t, i+2, f.calls.Load(), "receipt must not resubmit")
			d := f.details(t, 1)
			require.True(t, d.Plan.Enabled)
			require.True(t, d.Plan.GuardEnabled)
			require.Empty(t, d.Plan.PausedReason)
			require.Zero(t, d.Plan.WrongStreak)
			require.False(t, d.Plan.Isolated)
			require.Equal(t, *f.plan.NextRunAt, *d.Plan.NextRunAt)
		}
		_, err := f.db.ExecContext(ctx, "UPDATE sources_account_probe_plans SET next_run_at=now() WHERE account_id=1")
		require.NoError(t, err)
		f.status = http.StatusServiceUnavailable
		require.NoError(t, f.svc.runDue(ctx))
		d := f.details(t, 1)
		require.Equal(t, "scheduled", d.History[0].Source)
		require.Equal(t, "upstream_503", d.History[0].ErrorCode)
		require.True(t, d.Plan.Enabled)
		require.True(t, d.Plan.NextRunAt.After(time.Now()))
		require.NoError(t, f.svc.runDue(ctx))
		require.EqualValues(t, 6, f.calls.Load(), "no immediate retry")
		f.status = 0
		f.answer = f.bank.Questions[0].Answer
		require.Equal(t, "passed", f.run(t, 8).Status)
		require.Equal(t, 1, f.details(t, 1).Plan.CorrectStreak)
	})

	t.Run("uncertainty cannot silently release a routing hold", func(t *testing.T) {
		f := fresh(t)
		f.run(t, 1)
		require.Equal(t, "isolated", f.run(t, 2).GuardAction)
		f.cutStream = true
		unknown := f.run(t, 3)
		require.Equal(t, "unknown", unknown.Status)
		disabled := *f.details(t, 1).Plan
		disabled.GuardEnabled = false
		_, err := f.svc.SavePlan(t.Context(), 1, disabled, false)
		require.ErrorIs(t, err, errProbeUnresolved)
		require.NoError(t, f.svc.Acknowledge(t.Context(), 1, unknown.ID))
		current := f.details(t, 1).Plan
		require.True(t, current.Isolated)
		require.NotNil(t, current.IsolatedAt)
		require.True(t, current.GuardEnabled)
		require.False(t, current.Enabled)
		current.GuardEnabled = false
		off, err := f.svc.SavePlan(t.Context(), 1, *current, false)
		require.NoError(t, err)
		require.False(t, off.Isolated)
		require.Nil(t, off.IsolatedAt)
		require.EqualValues(t, 3, f.calls.Load())
	})

	t.Run("global defaults are independent of existing and unconfigured accounts", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		blank, err := f.svc.Defaults(ctx)
		require.NoError(t, err)
		require.Equal(t, 3, blank.IntervalMinutes)
		require.Zero(t, blank.Revision)
		require.Empty(t, blank.BankIDs)
		in := ProbeDefaults{Model: "new-model", BankIDs: []int64{f.bank.ID}, IntervalMinutes: 3, GuardEnabled: true}
		saved, err := f.svc.SaveDefaults(ctx, in)
		require.NoError(t, err)
		require.EqualValues(t, 1, saved.Revision)
		_, err = f.svc.SaveDefaults(ctx, in)
		require.ErrorIs(t, err, errProbeConflict)
		require.Equal(t, f.plan, f.details(t, 1).Plan)
		d := f.details(t, 2)
		require.Nil(t, d.Plan)
		require.Equal(t, saved, d.Defaults)
		require.Zero(t, f.calls.Load())
		off := *f.plan
		off.Enabled, off.GuardEnabled = false, false
		_, err = f.svc.SavePlan(ctx, 1, off, false)
		require.NoError(t, err)
		require.Equal(t, "PROBE_BANK_IN_USE", infraerrors.Reason(f.svc.DeleteBank(ctx, f.bank.ID, f.bank.Revision)))
		saved.IntervalMinutes = 15
		next, err := f.svc.SaveDefaults(ctx, *saved)
		require.NoError(t, err)
		require.EqualValues(t, 2, next.Revision)
		require.Equal(t, 15, f.details(t, 2).Defaults.IntervalMinutes)
		_, err = f.svc.SaveDefaults(ctx, *saved)
		require.ErrorIs(t, err, errProbeConflict)
	})

	t.Run("only confirmed current batch updates intervals and creates plans", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		f.run(t, 1)
		f.run(t, 2)
		f.answer = f.bank.Questions[0].Answer
		f.run(t, 3)
		before := f.details(t, 1).Plan
		require.True(t, before.Isolated)
		off, err := f.svc.SavePlan(ctx, 3, ProbePlan{BankID: f.bank.ID, Model: "untouched", IntervalMinutes: 20}, false)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, "UPDATE accounts SET schedulable=false WHERE id=4")
		require.NoError(t, err)
		other, err := f.svc.SaveBank(ctx, 0, ProbeBank{Name: "alt", Version: "v1", Questions: f.bank.Questions})
		require.NoError(t, err)
		in := ProbeBatchInput{AllOpenAI: true, CreateMissing: true, IntervalMinutes: 3, Model: "new-text",
			BankIDs: []int64{f.bank.ID, other.ID}, GuardEnabled: false}
		preview, err := f.svc.PreviewProbePlans(ctx, in)
		require.NoError(t, err)
		require.Len(t, preview.Items, 4)
		require.Equal(t, 1, preview.Creates)
		require.Equal(t, 2, preview.Updates)
		require.Equal(t, 1, preview.Skips)
		require.Equal(t, 960, preview.DailyRuns)
		require.Equal(t, "unavailable", preview.Items[3].Reason)
		require.Nil(t, f.details(t, 2).Plan)
		_, err = f.svc.ApplyProbePlans(ctx, in, preview.ChangeID, false)
		require.ErrorIs(t, err, errProbeInvalid)
		altered := in
		altered.IntervalMinutes = 5
		_, err = f.svc.ApplyProbePlans(ctx, altered, preview.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		_, err = f.svc.SaveBank(ctx, other.ID, *other)
		require.NoError(t, err)
		_, err = f.svc.ApplyProbePlans(ctx, in, preview.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		require.Nil(t, f.details(t, 2).Plan)
		require.Equal(t, before, f.details(t, 1).Plan)
		preview, err = f.svc.PreviewProbePlans(ctx, in)
		require.NoError(t, err)
		lock, err := beginProbeTx(ctx, db, 2)
		require.NoError(t, err)
		_, err = f.svc.ApplyProbePlans(ctx, in, preview.ChangeID, true)
		require.NoError(t, lock.Rollback())
		require.ErrorIs(t, err, errProbeConflict)
		require.Equal(t, before, f.details(t, 1).Plan)
		out, err := f.svc.ApplyProbePlans(ctx, in, preview.ChangeID, true)
		require.NoError(t, err)
		require.Equal(t, preview, out)
		current := f.details(t, 1).Plan
		before.Revision++
		before.IntervalMinutes, before.NextRunAt = 3, current.NextRunAt
		require.Equal(t, before, current)
		require.True(t, current.Isolated)
		require.Equal(t, 1, current.CorrectStreak)
		newPlan := f.details(t, 2).Plan
		require.Equal(t, in.Model, newPlan.Model)
		require.Equal(t, in.BankIDs, newPlan.BankIDs)
		require.True(t, newPlan.Enabled)
		require.False(t, newPlan.GuardEnabled)
		off.Revision++
		off.IntervalMinutes = 3
		require.Equal(t, off, f.details(t, 3).Plan)
		require.Nil(t, f.details(t, 4).Plan)
		_, err = f.svc.ApplyProbePlans(ctx, in, preview.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		require.EqualValues(t, 3, f.calls.Load(), "batch writes cannot dispatch manual probes")
	})

	t.Run("selected batch never opts in pending or unselected accounts", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		for _, in := range []ProbeBatchInput{
			{IntervalMinutes: 3}, {AllOpenAI: true, AccountIDs: []int64{1}, IntervalMinutes: 3},
			{IntervalMinutes: 3, AccountIDs: []int64{1, 1}}, {IntervalMinutes: 3, AccountIDs: []int64{-1}},
			{IntervalMinutes: 3, AccountIDs: make([]int64, probePlanBatchSize+1)},
			{IntervalMinutes: 3, AccountIDs: []int64{1, 3}, AfterAccountID: 2},
			{IntervalMinutes: 3, AllOpenAI: true, AfterAccountID: -1},
			{IntervalMinutes: 2, AllOpenAI: true}, {IntervalMinutes: 3, AllOpenAI: true, CreateMissing: true},
		} {
			_, err := f.svc.PreviewProbePlans(ctx, in)
			require.Error(t, err)
		}
		in := ProbeBatchInput{AccountIDs: []int64{2, 1}, IntervalMinutes: 3}
		preview, err := f.svc.PreviewProbePlans(ctx, in)
		require.NoError(t, err)
		require.Equal(t, 1, preview.Updates)
		require.Equal(t, "no_plan", preview.Items[1].Reason)
		a, err := f.GetByID(ctx, 2)
		require.NoError(t, err)
		claim, err := f.svc.claim(ctx, a, []int64{f.bank.ID}, f.plan.Model, f.key(1), nil)
		require.NoError(t, err)
		_, err = f.svc.ApplyProbePlans(ctx, in, preview.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		in.CreateMissing = true
		in.Model, in.BankIDs = f.plan.Model, []int64{f.bank.ID}
		preview, err = f.svc.PreviewProbePlans(ctx, in)
		require.NoError(t, err)
		require.Equal(t, "busy", preview.Items[1].Reason)
		_, err = f.svc.finish(ctx, claim, AccountProbeObservation{Model: f.plan.Model, ErrorCode: "incomplete"})
		require.NoError(t, err)
		preview, err = f.svc.PreviewProbePlans(ctx, in)
		require.NoError(t, err)
		require.Equal(t, "unknown", preview.Items[1].Reason)
		_, err = f.svc.ApplyProbePlans(ctx, in, preview.ChangeID, true)
		require.NoError(t, err)
		require.Equal(t, 3, f.details(t, 1).Plan.IntervalMinutes)
		for _, id := range []int64{2, 3, 4} {
			require.Nil(t, f.details(t, id).Plan)
		}
		require.Zero(t, f.calls.Load())
	})

	t.Run("large selections page without truncation and retain committed batches", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		const total = probePlanBatchSize + 1
		_, err := db.ExecContext(ctx, `INSERT INTO accounts(id,name,platform,type)
			SELECT id,'fixture','openai','apikey' FROM generate_series(5,$1::integer) id`, total)
		require.NoError(t, err)
		t.Cleanup(func() { _, err := db.Exec("DELETE FROM accounts WHERE id>4"); require.NoError(t, err) })
		repo := &qualityFleetFixture{maxRead: 250}
		f.svc.accounts = repo
		in := ProbeBatchInput{AllOpenAI: true, CreateMissing: true, Model: "fixture-text", BankIDs: []int64{f.bank.ID}, IntervalMinutes: 3}
		first, err := f.svc.PreviewProbePlans(ctx, in)
		require.NoError(t, err)
		require.Len(t, first.Items, probePlanBatchSize)
		require.EqualValues(t, probePlanBatchSize, first.NextAfterID)
		require.Equal(t, probePlanBatchSize-1, first.Creates)
		require.Equal(t, 1, first.Updates)
		require.Equal(t, probePlanBatchSize*480, first.DailyRuns)
		remainder := in
		remainder.AfterAccountID = first.NextAfterID
		last, err := f.svc.PreviewProbePlans(ctx, remainder)
		require.NoError(t, err)
		require.Zero(t, last.NextAfterID)
		require.Len(t, last.Items, 1)
		require.EqualValues(t, total, last.Items[0].AccountID)
		require.Equal(t, 1, last.Creates)
		require.Equal(t, total*480, first.DailyRuns+last.DailyRuns)
		require.Equal(t, 41, repo.fetches, "read only one page of credentials at a time")

		// Direct callers can page an explicit list in any order too. The
		// normal UI slices it first, so request bodies stay bounded.
		picked := in
		picked.AllOpenAI = false
		for id := total; id > 0; id-- {
			picked.AccountIDs = append(picked.AccountIDs, int64(id))
		}
		selected, err := f.svc.PreviewProbePlans(ctx, picked)
		require.NoError(t, err)
		require.Equal(t, first.NextAfterID, selected.NextAfterID)
		require.Equal(t, first.Items, selected.Items)
		require.NotEqual(t, first.ChangeID, selected.ChangeID)
		picked.AfterAccountID = selected.NextAfterID
		tail, err := f.svc.PreviewProbePlans(ctx, picked)
		require.NoError(t, err)
		require.Equal(t, last.Items, tail.Items)
		require.Zero(t, tail.NextAfterID)
		picked.AfterAccountID, picked.AccountIDs = 0, picked.AccountIDs[1:]
		exact, err := f.svc.PreviewProbePlans(ctx, picked)
		require.NoError(t, err)
		require.Zero(t, exact.NextAfterID, "no empty trailing page at the boundary")
		require.Len(t, exact.Items, probePlanBatchSize)

		count := func(want int) {
			t.Helper()
			var n int
			require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM sources_account_probe_plans WHERE enabled AND interval_minutes=3").Scan(&n))
			require.Equal(t, want, n)
		}
		count(0)
		_, err = f.svc.ApplyProbePlans(ctx, in, first.ChangeID, true)
		require.NoError(t, err)
		count(probePlanBatchSize)
		_, err = f.svc.ApplyProbePlans(ctx, remainder, first.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		_, err = f.svc.ApplyProbePlans(ctx, remainder, last.ChangeID, false)
		require.ErrorIs(t, err, errProbeInvalid)
		count(probePlanBatchSize)
		_, err = f.svc.ApplyProbePlans(ctx, remainder, last.ChangeID, true)
		require.NoError(t, err)
		count(total)
		_, err = f.svc.ApplyProbePlans(ctx, remainder, last.ChangeID, true)
		require.ErrorIs(t, err, errProbeConflict)
		count(total)
		require.Zero(t, f.calls.Load(), "batch writes do not initiate probes")
	})

	t.Run("tick drains beyond one page without revisiting busy rows or duplicating draws", func(t *testing.T) {
		ctx, f := t.Context(), fresh(t)
		const total = probeDuePageSize + 4
		_, err := db.ExecContext(ctx, `INSERT INTO accounts(id,name,platform,type)
			SELECT id,'fixture','openai','apikey' FROM generate_series(5,$1::integer) id`, total)
		require.NoError(t, err)
		t.Cleanup(func() { _, err := db.Exec("DELETE FROM accounts WHERE id>4"); require.NoError(t, err) })
		_, err = db.ExecContext(ctx, `INSERT INTO sources_account_probe_plans (account_id,bank_id,model,enabled,next_run_at)
			SELECT id,$1,$2,true,now()-interval '1 minute' FROM accounts
			ON CONFLICT(account_id) DO UPDATE SET next_run_at=EXCLUDED.next_run_at`, f.bank.ID, f.plan.Model)
		require.NoError(t, err)
		a, err := f.GetByID(ctx, 1)
		require.NoError(t, err)
		_, err = f.svc.claim(ctx, a, []int64{f.bank.ID}, f.plan.Model, f.key(1), nil)
		require.NoError(t, err)
		// Account 1 is in flight; 2 is briefly locked. Neither should
		// obstruct higher account IDs with an identical due timestamp.
		busy, err := beginProbeTx(ctx, db, 2)
		require.NoError(t, err)
		defer func() { _ = busy.Rollback() }()
		expiring, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		require.NoError(t, f.svc.runDue(expiring))
		require.Zero(t, f.calls.Load())
		require.NoError(t, f.svc.runDue(ctx))
		require.EqualValues(t, total-2, f.calls.Load())
		require.Empty(t, f.details(t, 2).History)
		require.Len(t, f.details(t, total).History, 1)
		require.NoError(t, busy.Rollback())
		require.NoError(t, f.svc.runDue(ctx))
		require.EqualValues(t, total-1, f.calls.Load())
		require.Len(t, f.details(t, 2).History, 1)
		require.Equal(t, "running", f.details(t, 1).History[0].Status)
		var draws, distinct int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*),count(DISTINCT account_id) FROM sources_account_probe_runs").Scan(&draws, &distinct))
		require.Equal(t, total, draws)
		require.Equal(t, draws, distinct)
	})

	t.Run("reviewed request survives history rollover", func(t *testing.T) {
		f := fresh(t)
		f.cutStream = true
		unknown := f.run(t, 1)
		require.Equal(t, "unknown", unknown.Status)
		require.NoError(t, f.svc.Acknowledge(t.Context(), 1, unknown.ID))
		f.cutStream = false
		for i := range accountProbeHistorySize {
			f.run(t, i+2)
		}
		require.Len(t, f.details(t, 1).History, accountProbeHistorySize)
		before := f.calls.Load()
		retry, err := f.service().Run(t.Context(), 1, f.input(f.key(1)))
		require.Equal(t, before, f.calls.Load(), "a pruned receipt must not allow another submission")
		if err != nil {
			require.Contains(t, []int{http.StatusConflict, http.StatusGone}, infraerrors.Code(err))
		} else {
			require.Equal(t, unknown.ID, retry.ID)
			require.Equal(t, "unknown", retry.Status)
		}
	})
}

type qualityFleetFixture struct {
	AccountRepository
	fetches, maxRead int
}

func (f *qualityFleetFixture) GetByIDs(_ context.Context, ids []int64) ([]*Account, error) {
	f.fetches++
	if len(ids) > f.maxRead {
		return nil, fmt.Errorf("too many accounts in one read: %d", len(ids))
	}
	out := make([]*Account, 0, len(ids))
	for _, id := range ids {
		out = append(out, &Account{ID: id, Name: "fixture", Status: StatusActive, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Schedulable: true})
	}
	return out, nil
}
