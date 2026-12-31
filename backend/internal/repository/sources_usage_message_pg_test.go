//go:build integration || dashboardpg

package repository

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type usageMessageUpstream struct {
	service.HTTPUpstream
	reply string
}

func (u *usageMessageUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	contentType := "application/json"
	if strings.HasPrefix(u.reply, "event:") {
		contentType = "text/event-stream"
	}
	return &http.Response{Request: req, StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {contentType}, "X-Request-Id": {"synthetic-trace"}}, Body: io.NopCloser(strings.NewReader(u.reply))}, nil
}

// Exercise the same prepared values in each existing SQL writer. The
// gateway normally uses the best-effort batch.
type messageUsageWriter struct {
	*usageLogRepository
	mode         string
	beforeInsert func()
}

func (w *messageUsageWriter) CreateBestEffort(ctx context.Context, row *service.UsageLog) error {
	if w.beforeInsert != nil {
		hook := w.beforeInsert
		w.beforeInsert = nil
		hook()
	}
	switch w.mode {
	case "legacy":
		// Simulate the old column list after a real billing claim. Neither
		// message column existed in that writer.
		_, err := w.sql.ExecContext(ctx, `INSERT INTO usage_logs
            (user_id,api_key_id,account_id,request_id,model,actual_cost)
            VALUES ($1,$2,$3,$4,$5,$6)`, row.UserID, row.APIKeyID, row.AccountID, row.RequestID, row.Model, row.ActualCost)
		return err
	case "single":
		_, err := w.createSingle(ctx, w.sql, row)
		return err
	case "batch":
		_, err := w.Create(ctx, row)
		return err
	case "no-result":
		return execUsageLogInsertNoResult(ctx, w.sql, prepareUsageLogInsert(row))
	default:
		return w.usageLogRepository.CreateBestEffort(ctx, row)
	}
}

// Count only the usage repository reads. Entity hydration has its own Ent
// client and the resolver is separately observed below.
type messageReadCounter struct {
	sqlExecutor
	queries []string
	args    []any
}

func (c *messageReadCounter) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	c.queries = append(c.queries, query)
	c.args = args
	return c.sqlExecutor.QueryContext(ctx, query, args...)
}

func TestSourcesUsageMessagePostgres(t *testing.T) {
	ctx := t.Context()
	db := sourcesTemporaryPostgres(t)
	require.NoError(t, ApplyMigrations(ctx, db))
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	insert := func(query string, args ...any) int64 {
		t.Helper()
		var id int64
		require.NoError(t, db.QueryRowContext(ctx, query, args...).Scan(&id))
		return id
	}
	owner := insert("INSERT INTO users(email,password_hash,balance) VALUES ('fixture-owner','',100) RETURNING id")
	foreign := insert("INSERT INTO users(email,password_hash) VALUES ('fixture-foreign','') RETURNING id")
	accountID := insert("INSERT INTO accounts(name,platform,type) VALUES ('fixture','fixture','fixture') RETURNING id")
	makeKey := func(user int64, name string) int64 {
		return insert("INSERT INTO api_keys(user_id,key,name) VALUES ($1,$2,'fixture') RETURNING id", user, name)
	}
	keyText := strings.Repeat("d4Q", 10)
	first := makeKey(owner, keyText)
	second := makeKey(owner, "fixture-second")
	other := makeKey(foreign, "fixture-other")
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	repo := &messageUsageWriter{usageLogRepository: newUsageLogRepositoryWithSQL(client, db)}
	counter := &messageReadCounter{sqlExecutor: db}
	usage := service.NewUsageService(newUsageLogRepositoryWithSQL(client, counter), nil, nil, nil)
	cfg := &config.Config{}
	cfg.Default.RateMultiplier = 1
	upstream := &usageMessageUpstream{}
	gateway := service.NewOpenAIGatewayService(nil, repo, NewUsageBillingRepository(client, db), nil, nil, nil, nil, cfg,
		nil, nil, service.NewBillingService(cfg, nil), nil, nil, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
	defer gateway.CloseOpenAIWSPool()
	user := &service.User{ID: owner}
	key := &service.APIKey{ID: first, UserID: owner, User: user, Key: keyText}
	account := &service.Account{ID: accountID, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Concurrency: 1, Schedulable: true, Credentials: map[string]any{"api_key": strings.Repeat("x5q", 10)}}

	// Discard every diagnostic sample. Drive the actual wire parser, detached
	// usage task, billing claim, best-effort batch and insert-only dedup.
	exec("UPDATE sources_timing_policy SET normal_percent=0 WHERE singleton")
	unsampled := sourcesdiagnostics.New(db)
	defer unsampled.Stop()
	send := func(billing, message string) {
		t.Helper()
		worker := context.WithValue(ctx, ctxkey.ClientRequestID, billing)
		httpCtx, r := timing.Start(worker)
		payload := []byte(`{"model":"gpt-5.1","input":"fixture","stream":false}`)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequestWithContext(httpCtx, http.MethodPost, "/v1/responses", bytes.NewReader(payload))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set("api_key", key)
		service.SetOpenAIHTTPResponseOwner(c, owner, first)
		r.BeginForward(accountID, time.Now(), nil)
		upstream.reply = fmt.Sprintf(`{"id":"resp_fixture","object":"response","status":"completed","model":"gpt-5.1","output":[{"type":"message","role":"assistant","status":"completed","id":%q,"content":[{"type":"output_text","text":"fixture"}]}],"usage":{"input_tokens":8,"output_tokens":4}}`, message)
		conflict := message == "msg_first"
		if conflict {
			wrap := func(body string) string {
				return "event: response.completed\ndata: " + `{"type":"response.completed","response":` + body + "}\n\n"
			}
			upstream.reply = wrap(strings.Replace(upstream.reply, "completed", "failed", 1)) + wrap(strings.Replace(upstream.reply, message, "msg_second", 1))
		}
		result, err := gateway.Forward(httpCtx, c, account, payload)
		require.NoError(t, err)
		service.ObserveResponsesForward(httpCtx, r, result, err)
		final := timing.Final{UserID: owner, APIKeyID: first, AccountID: accountID, StatusCode: c.Writer.Status()}
		proof := r.UsageMessage(httpCtx, final)
		if conflict {
			require.Nil(t, proof)
		} else {
			require.NotNil(t, proof)
		}
		r.Finish(httpCtx, final)
		require.NoError(t, gateway.RecordUsage(worker, &service.OpenAIRecordUsageInput{Result: result, Message: proof, User: user, APIKey: key, Account: account, InboundEndpoint: "/v1/responses"}))
	}
	send("original", "msg_original")
	repo.mode = "single"
	send("original", "msg_duplicate")
	send("single", "msg_single")
	repo.mode = "batch"
	send("middle", "msg_middle")
	repo.mode = "no-result"
	send("head", "msg_head")
	unsampled.Stop()
	var original int64
	var digest string
	var chargedOnce bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT id, message_id_digest,
        (SELECT balance FROM users WHERE id=$1)=100-(SELECT sum(actual_cost) FROM usage_logs WHERE user_id=$1)
        AND actual_cost>0 AND (SELECT count(*) FROM usage_billing_dedup WHERE api_key_id=$2)=4
        AND NOT EXISTS(SELECT FROM sources_timing_samples)
        FROM usage_logs WHERE request_id='client:original' AND api_key_id=$2`, owner, first).Scan(&original, &digest, &chargedOnce))
	require.True(t, chargedOnce)
	require.Equal(t, timing.MessageIDDigest("msg_original"), digest)
	// Reposition real writes in the synthetic timeline. No digest is
	// prepopulated for these rows, including the one at position 257.
	exec(`UPDATE usage_logs SET created_at=now()-CASE request_id
        WHEN 'client:original' THEN interval '9 days' WHEN 'client:single' THEN interval '10 days' WHEN 'client:middle' THEN interval '1 hour' ELSE interval '0' END`)
	exec(`INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,model,created_at)
        SELECT $1,$2,$3,'local:background-'||n,'fixture',now()-n*interval '1 second' FROM generate_series(1,255)n`, owner, first, accountID)
	exec(`INSERT INTO sources_timing_samples(slot,reason,slow,api_key_id,account_id,request_id,stream,outcome,attempt_count)
        SELECT n,'slow',true,$1,$2,'unrelated-'||n,false,'completed',1 FROM generate_series(1,257)n`, first, accountID)
	diagnostics := sourcesdiagnostics.New(db)
	defer diagnostics.Stop()
	resolutions := 0
	resolve := func(ctx context.Context, f usagestats.UsageLogFilters) (usagestats.RequestAliases, error) {
		resolutions++
		return diagnostics.ResolveUsageLogID(ctx, f)
	}
	lookup := func(f usagestats.UsageLogFilters, params pagination.PaginationParams, want ...int64) usagestats.UsageLogFilters {
		t.Helper()
		counter.queries = nil
		rows, _, err := usage.ListWithRequestAliases(ctx, params, &f, resolve)
		require.NoError(t, err)
		require.Len(t, rows, len(want))
		for i, id := range want {
			require.Equal(t, id, rows[i].ID)
			require.Nil(t, rows[i].MessageIDDigest())
		}
		return f
	}
	wide := pagination.PaginationParams{Page: 1, PageSize: 20, SortBy: "created_at", SortOrder: "desc"}
	for _, tc := range []struct {
		term     string
		position int
	}{{"head", 1}, {"middle", 257}, {"original", 258}, {"single", 259}} {
		var id int64
		require.NoError(t, db.QueryRowContext(ctx, `SELECT id FROM (SELECT id,row_number() OVER (ORDER BY created_at DESC,id DESC) AS pos FROM usage_logs) ranked WHERE pos=$1`, tc.position).Scan(&id))
		for _, filter := range []usagestats.UsageLogFilters{{UserID: owner, PersonalRequestID: "msg_" + tc.term}, {RequestLookup: "msg_" + tc.term}} {
			got := lookup(filter, wide, id)
			require.Equal(t, "message", got.RequestAliases[id])
			require.Equal(t, usagestats.MessageUsageOnly, got.RequestMatch.Coverage)
			require.Len(t, got.RequestMatch.Revision, 64)
			require.Len(t, counter.queries, 1)
			require.Contains(t, counter.queries[0], "message_id_digest =")
			require.Contains(t, counter.queries[0], "request_id = ANY")
		}
	}
	require.Zero(t, resolutions)
	require.Equal(t, usagestats.MessageRecentDiagnostics, lookup(usagestats.UsageLogFilters{RequestLookup: "msg_duplicate"}, wide).RequestMatch.Coverage)
	require.Equal(t, 1, resolutions)

	// Synthetic collisions cover different keys, namespaces and visibility.
	add := func(uid, k int64, billing string, upstream, digest any, model string) int64 {
		return insert(`INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,upstream_request_id,message_id_digest,model)
            VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, uid, k, accountID, billing, upstream, digest, model)
	}
	sibling := add(owner, second, "client:original", nil, digest, "a")
	direct := add(owner, second, "client:msg_original", nil, nil, "b")
	viaUpstream := add(owner, first, "trace-only", "msg_original", nil, "c")
	hidden := add(foreign, other, "client:original", nil, digest, "d")
	admin := usagestats.UsageLogFilters{RequestLookup: "msg_original"}
	personal := usagestats.UsageLogFilters{UserID: owner, PersonalRequestID: "msg_original"}
	all := lookup(admin, wide, hidden, viaUpstream, direct, sibling, original)
	require.Equal(t, usagestats.RequestAliases{hidden: "message", sibling: "message", original: "message"}, all.RequestAliases)
	own := lookup(personal, wide, direct, sibling, original)
	require.Equal(t, usagestats.RequestAliases{sibling: "message", original: "message"}, own.RequestAliases)
	small := wide
	small.PageSize = 1
	for i, id := range []int64{direct, sibling, original} {
		small.Page = i + 1
		got := lookup(personal, small, id)
		require.Equal(t, own.RequestMatch.Revision, got.RequestMatch.Revision)
		require.Len(t, counter.queries, 2)
	}
	ordered := wide
	ordered.SortBy, ordered.SortOrder = "model", "asc"
	lookup(admin, ordered, sibling, direct, viaUpstream, hidden, original)
	scoped := personal
	scoped.APIKeyID = first
	lookup(scoped, wide, original)
	scoped = admin
	scoped.UsageLogID = sibling
	lookup(scoped, wide, sibling)
	require.Equal(t, 1, resolutions)
	start := time.Now().Add(-time.Hour)
	scoped = personal
	scoped.StartTime = &start
	scoped.APIKeyID = first
	lookup(scoped, wide)
	scoped = admin
	scoped.AccountID = accountID + 1
	lookup(scoped, wide)
	lookup(usagestats.UsageLogFilters{RequestLookup: "msg_Original"}, wide)
	require.Equal(t, 4, resolutions)
	restricted := adminaccess.WithPrincipal(ctx, &adminaccess.Principal{})
	rows, _, err := usage.ListWithRequestAliases(restricted, wide, &admin, resolve)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, direct, rows[0].ID)
	require.Nil(t, admin.RequestMatch)
	require.Equal(t, 4, resolutions)

	// Only a matching typed final attempt can recover a NULL historical row.
	legacy := add(owner, second, "client:legacy", nil, nil, "fixture")
	add(owner, first, "client:wrong", nil, timing.MessageIDDigest("msg_other"), "fixture")
	for i, billing := range []string{"legacy", "wrong"} {
		k := []int64{second, first}[i]
		exec(`INSERT INTO sources_timing_samples(slot,reason,slow,api_key_id,account_id,client_request_id,usage_request_id,stream,status_code,outcome,attempt_count,attempts)
            VALUES ($1,'slow',true,$2,$3,$4::text,'client:'||$4::text,false,200,'completed',1,
            jsonb_build_array(jsonb_build_object('index',1,'account_id',$3::bigint,'status_code',200,'outcome','completed',
            'response_id_digest',$5::text,'message_id_digest',$6::text)))`, 300+i, k, accountID, billing, timing.ResultIDDigest("resp_legacy"), timing.MessageIDDigest("msg_legacy"))
	}
	old := lookup(usagestats.UsageLogFilters{UserID: owner, PersonalRequestID: "msg_legacy"}, wide, legacy)
	require.Equal(t, "message", old.RequestAliases[legacy])
	require.Equal(t, usagestats.MessageRecentDiagnostics, old.RequestMatch.Coverage)
	require.Len(t, old.RequestMatch.Revision, 64)
	// A direct result on another key skips diagnostic-only matches without
	// representing that bounded history as a complete search.
	recent := add(owner, first, "client:recent", nil, timing.MessageIDDigest("msg_legacy"), "fixture")
	old = lookup(usagestats.UsageLogFilters{UserID: owner, PersonalRequestID: "msg_legacy"}, wide, recent)
	require.Equal(t, usagestats.MessageUsageOnly, old.RequestMatch.Coverage)
	require.Equal(t, 5, resolutions)
	lookup(usagestats.UsageLogFilters{UserID: owner, APIKeyID: second, PersonalRequestID: "msg_legacy"}, wide, legacy)
	require.Equal(t, 6, resolutions)

	// The real combined probe (not a standalone digest-only prototype)
	// should use the partial index with normal planner settings.
	exec(`INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,model)
        SELECT $1,$2,$3,'fixture-volume-'||n,'fixture' FROM generate_series(1,4096)n`, owner, first, accountID)
	exec("ANALYZE usage_logs")
	for _, f := range []usagestats.UsageLogFilters{{RequestLookup: "msg_head"}, {UserID: owner, PersonalRequestID: "msg_head"}} {
		_, _, err := usage.ListWithRequestAliases(ctx, wide, &f, resolve)
		require.NoError(t, err)
		var plan string
		require.NoError(t, db.QueryRowContext(ctx, "EXPLAIN (ANALYZE, FORMAT JSON) "+counter.queries[len(counter.queries)-1], counter.args...).Scan(&plan))
		require.Contains(t, plan, usageMessageIndex)
	}
	// Admin fast paging must keep classifying matches outside the bounded
	// export set, and personal searches must reject an unbounded export.
	exec(`INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,model,message_id_digest)
        SELECT $1,$2,$3,'fixture-large-'||n,'fixture',$4 FROM generate_series(1,1002)n`, owner, first, accountID, timing.MessageIDDigest("msg_large"))
	large := usagestats.UsageLogFilters{RequestLookup: "msg_large"}
	small.Page = 1002
	rows, page, err := usage.ListWithRequestAliases(ctx, small, &large, resolve)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.EqualValues(t, 1002, page.Total)
	require.Equal(t, "message", large.RequestAliases[rows[0].ID])
	require.True(t, large.RequestMatch.Incomplete)
	require.Empty(t, large.RequestMatch.Revision)
	large = usagestats.UsageLogFilters{UserID: owner, PersonalRequestID: "msg_large"}
	_, _, err = usage.ListWithRequestAliases(ctx, wide, &large, resolve)
	require.ErrorIs(t, err, usagestats.ErrRequestTooBroad)
	require.Equal(t, 6, resolutions)

	// Deterministic interleaving: A has committed its billing claim but
	// has not inserted its usage. B loses that claim and inserts first.
	// Only B is sampled. Its message must never be attributed to A.
	diagnostics.Stop()
	ignoreA := timing.Register(func(timing.Snapshot) {})
	defer ignoreA()
	repo.mode = "single"
	repo.beforeInsert = func() {
		ignoreA()
		exec("UPDATE sources_timing_policy SET focus_account_id=$1, focus_until=now()+interval '5 minutes' WHERE singleton", accountID)
		collectB := sourcesdiagnostics.New(db)
		defer collectB.Stop()
		send("raced", "msg_loser")
	}
	send("raced", "msg_winner")
	var raced int64
	var persisted sql.NullString
	var checked bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT id,message_id_digest,message_digest_checked FROM usage_logs WHERE api_key_id=$1 AND request_id='client:raced'", first).Scan(&raced, &persisted, &checked))
	require.True(t, checked)
	require.False(t, persisted.Valid)
	var onlyB bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*)=1 AND bool_and(attempts->-1->>'message_id_digest'=$1) AND
        (SELECT count(*)=1 FROM usage_billing_dedup WHERE request_id='client:raced' AND api_key_id=$2)
        FROM sources_timing_samples WHERE usage_request_id='client:raced'`, timing.MessageIDDigest("msg_loser"), first).Scan(&onlyB))
	require.True(t, onlyB)
	diagnostics = sourcesdiagnostics.New(db)
	defer diagnostics.Stop()
	diagnosticOnly, err := diagnostics.ResolveUsageLogID(ctx, usagestats.UsageLogFilters{RequestLookup: "msg_loser"})
	require.NoError(t, err)
	require.Empty(t, diagnosticOnly)
	// Check the page boundary independently, including a stale resolver.
	poisoned := usagestats.UsageLogFilters{RequestLookup: "msg_loser"}
	rows, _, err = usage.ListWithRequestAliases(ctx, wide, &poisoned, func(context.Context, usagestats.UsageLogFilters) (usagestats.RequestAliases, error) {
		return usagestats.RequestAliases{raced: "message"}, nil
	})
	require.NoError(t, err)
	require.Empty(t, rows)
	for _, id := range []string{"msg_loser", "msg_winner"} {
		lookup(usagestats.UsageLogFilters{RequestLookup: id}, wide)
		lookup(usagestats.UsageLogFilters{UserID: owner, PersonalRequestID: id}, wide)
	}
	lookup(usagestats.UsageLogFilters{RequestLookup: "client:raced"}, wide, raced)
	lookup(usagestats.UsageLogFilters{RequestLookup: "resp_fixture"}, wide, raced)

	// Keep successful HTTP delivery and metering of the first item, but
	// persist no result evidence from either contradictory completion.
	repo.mode = ""
	for _, pass := range []bool{false, true} {
		account.Extra = map[string]any{"openai_passthrough": pass}
		billing := fmt.Sprintf("conflict-%t", pass)
		send(billing, "msg_first")
		var rejected bool
		require.NoError(t, db.QueryRowContext(ctx, `SELECT message_digest_checked AND message_id_digest IS NULL
            AND input_tokens=8 AND output_tokens=4 AND actual_cost>0
            FROM usage_logs WHERE api_key_id=$1 AND request_id=$2`, first, "client:"+billing).Scan(&rejected))
		require.True(t, rejected)
	}
	lookup(usagestats.UsageLogFilters{RequestLookup: "msg_first"}, wide)
	lookup(usagestats.UsageLogFilters{RequestLookup: "msg_second"}, wide)

	t.Run("new duplicate sample cannot identify a legacy usage row", func(t *testing.T) {
		diagnostics.Stop()
		account.Extra = nil
		discard := timing.Register(func(timing.Snapshot) {})
		defer discard()
		repo.mode = "legacy"
		send("cross-version", "msg_old_owner")
		discard()
		var originalID int64
		var balance string
		require.NoError(t, db.QueryRowContext(ctx, `SELECT id,(SELECT balance::text FROM users WHERE id=$1)
            FROM usage_logs WHERE user_id=$1 AND api_key_id=$2 AND account_id=$3
            AND request_id='client:cross-version' AND actual_cost>0
            AND message_id_digest IS NULL AND message_digest_checked IS NULL`, owner, first, accountID).Scan(&originalID, &balance))

		// Only the losing, newer request is sampled. Its HTTP result is
		// valid and belongs to exactly the same key, account and billing ID.
		_, err := db.ExecContext(ctx, "UPDATE sources_timing_policy SET normal_percent=100, focus_account_id=NULL, focus_until=NULL WHERE singleton")
		require.NoError(t, err)
		collect := sourcesdiagnostics.New(db)
		defer collect.Stop()
		repo.mode = "single"
		send("cross-version", "msg_new_duplicate")
		collect.Stop()
		var unchanged bool
		require.NoError(t, db.QueryRowContext(ctx, `SELECT
            (SELECT count(*)=1 AND bool_and(id=$1 AND message_id_digest IS NULL AND message_digest_checked IS NULL)
               FROM usage_logs WHERE request_id='client:cross-version' AND api_key_id=$2)
            AND (SELECT balance::text=$3 FROM users WHERE id=$4)
            AND (SELECT count(*)=1 FROM usage_billing_dedup WHERE request_id='client:cross-version' AND api_key_id=$2)
            AND (SELECT count(*)=1 AND bool_and(attempts->-1->>'message_id_digest'=$5 AND api_key_id=$2 AND account_id=$6
                   AND attempts->-1->'usage_msg_writer'='true'::jsonb)
               FROM sources_timing_samples WHERE usage_request_id='client:cross-version')`,
			originalID, first, balance, owner, timing.MessageIDDigest("msg_new_duplicate"), accountID).Scan(&unchanged))
		require.True(t, unchanged)
		diagnostics = sourcesdiagnostics.New(db)
		defer diagnostics.Stop()
		lookup(usagestats.UsageLogFilters{RequestLookup: "client:cross-version"}, wide, originalID)
		resp := lookup(usagestats.UsageLogFilters{RequestLookup: "resp_fixture", UsageLogID: originalID}, wide, originalID)
		require.Equal(t, "response", resp.RequestAliases[originalID])
		for _, filter := range []usagestats.UsageLogFilters{
			{RequestLookup: "msg_new_duplicate"},
			{UserID: owner, PersonalRequestID: "msg_new_duplicate"},
		} {
			aliases, err := diagnostics.ResolveUsageLogID(ctx, filter)
			require.NoError(t, err)
			require.Empty(t, aliases, "a sample from the duplicate must not prove ownership of the original")
			lookup(filter, wide)
		}

		// Only an absent key can identify a legacy sample. An unknown value
		// must never turn a current sample into attribution evidence.
		for _, value := range []string{"false", "null", `"future"`} {
			_, err := db.ExecContext(ctx, `UPDATE sources_timing_samples SET
                attempts=jsonb_set(attempts,'{-1,usage_msg_writer}',$1::jsonb)
                WHERE usage_request_id='client:cross-version'`, value)
			require.NoError(t, err)
			aliases, err := diagnostics.ResolveUsageLogID(ctx, usagestats.UsageLogFilters{RequestLookup: "msg_new_duplicate"})
			require.NoError(t, err)
			require.Empty(t, aliases)
		}

		// Model an unmarked old sample for the earlier, explicitly NULL
		// current row. The usage-side decision must still block it.
		_, err = db.ExecContext(ctx, `UPDATE sources_timing_samples SET attempts=attempts #- '{-1,usage_msg_writer}'
            WHERE usage_request_id='client:raced'`)
		require.NoError(t, err)
		aliases, err := diagnostics.ResolveUsageLogID(ctx, usagestats.UsageLogFilters{RequestLookup: "msg_loser"})
		require.NoError(t, err)
		require.Empty(t, aliases)
	})
}
