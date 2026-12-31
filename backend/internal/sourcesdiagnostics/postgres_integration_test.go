//go:build integration

package sourcesdiagnostics

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

// Never use an existing database, network listener or external DSN.
func temporaryDB(t *testing.T) *sql.DB {
	t.Helper()
	root, err := os.MkdirTemp("", "d-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	data := filepath.Join(root, "data")
	bin, err := exec.Command("pg_config", "--bindir").Output()
	require.NoError(t, err)
	run := func(tool string, args ...string) {
		t.Helper()
		cmd := exec.Command(filepath.Join(strings.TrimSpace(string(bin)), tool), args...)
		cmd.Env = []string{"LC_ALL=C", "HOME=" + root, "PATH=" + os.Getenv("PATH")}
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v (%s)", tool, err, output)
		}
	}
	run("initdb", "-D", data, "-U", "diagnostics_test", "--no-sync", "--encoding=UTF8", "--auth-local=trust", "--auth-host=reject")
	run("pg_ctl", "-D", data, "-l", filepath.Join(root, "log"), "-o", "-h '' -k "+root, "-w", "start")
	t.Cleanup(func() { run("pg_ctl", "-D", data, "-m", "fast", "-w", "stop") })
	t.Setenv("PGPASSFILE", os.DevNull)
	db, err := sql.Open("postgres", "host="+root+" dbname=postgres user=diagnostics_test sslmode=disable statement_timeout=5000")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	for _, name := range []string{"001_init.sql", "003_subscription.sql", "005_schema_parity.sql", "027_usage_billing_consistency.sql",
		"033_ops_monitoring_vnext.sql", "034_ops_upstream_error_events.sql", "232_add_usage_log_upstream_request_id.sql",
		"292_sources_request_timings.sql", "292_sources_request_timings.sql",
		"300_sources_timing_collection.sql", "300_sources_timing_collection.sql", "326_sources_usage_message_digest.sql"} {
		sqlFile, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		_, err = db.Exec(string(sqlFile))
		require.NoError(t, err, name)
	}
	// The remaining parts of the pricing migration concern unrelated tables.
	_, err = db.Exec(`ALTER TABLE usage_logs ADD COLUMN billing_snapshot JSONB;
 CREATE INDEX idx_usage_logs_group_created_at_not_null ON usage_logs (group_id,created_at) WHERE group_id IS NOT NULL;
 INSERT INTO users(email,password_hash) VALUES ('fixture','');
 INSERT INTO api_keys(user_id,key,name) VALUES(1,'fixture','fixture');
 INSERT INTO accounts(name,platform,type) VALUES('fixture','fixture','fixture');
 INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,upstream_request_id,model,
 stream,input_tokens,output_tokens,actual_cost,duration_ms,first_token_ms,created_at) VALUES
 (1,1,1,'client:shared','final-id','model-a',true,10,0,0.0123456789,5,0,now()),
 (1,1,1,'local:legacy',null,'model-b',false,1,0,0,0,null,now()-interval '1 hour'),
 (1,1,1,'client:expired',null,'model-c',false,1,1,0,1,1,now()-interval '8 days');
 INSERT INTO ops_error_logs(api_key_id,account_id,request_id,client_request_id,model,stream,
 status_code,upstream_status_code,error_phase,error_type,error_message,error_body,request_body,
 request_headers,upstream_errors,auth_latency_ms,routing_latency_ms,created_at) VALUES
 (1,1,'gateway-id','shared','model-a',true,200,503,'upstream','upstream_error','PRIVATE','PRIVATE',
 '{"input":"PRIVATE"}','{"authorization":"PRIVATE"}',
 '[{"at_unix_ms":1000,"kind":"failover","upstream_request_id":"previous-id","upstream_status_code":503,
    "account_id":2,"message":"PRIVATE","detail":"PRIVATE","reported_headers":{"x":"PRIVATE"}}]',1,3,now()),
 (1,1,'legacy',null,'model-b',false,502,503,'network','api_error','PRIVATE','PRIVATE',null,null,
 '[{"kind":"PRIVATE","stage":"PRIVATE","upstream_request_id":"historical-id","message":"PRIVATE"}]',0,null,now()-interval '1 hour'),
 (null,null,'unlinked',null,'PRIVATE TEXT',false,401,null,'PRIVATE','PRIVATE','PRIVATE','PRIVATE',null,null,
 '{"malformed":"PRIVATE"}',null,null,now()-interval '2 hours')`)
	require.NoError(t, err)
	return db
}

var detailUsageFields = []string{
	"usage_log_id", "user_id", "user_email", "username", "cache_read_tokens", "cache_creation_tokens",
}

func get[T any](t *testing.T, g http.Handler, suffix string) T {
	t.Helper()
	w := request(g, "GET", path+suffix)
	require.Equal(t, http.StatusOK, w.Code, suffix)
	body := w.Body.String()
	for _, blocked := range []string{"PRIVATE", "api_key_id", "password_hash", "credentials", "request_headers", "request_body", "error_message", "reported_headers", "upstream_errors"} {
		require.NotContains(t, body, blocked)
	}
	var env struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    T      `json:"data"`
	}
	if _, isDetail := any(env.Data).(detail); !isDetail {
		for _, field := range detailUsageFields {
			require.NotContains(t, body, `"`+field+`":`)
		}
	}
	decoder := json.NewDecoder(w.Body)
	decoder.DisallowUnknownFields()
	require.NoError(t, decoder.Decode(&env))
	require.Zero(t, env.Code)
	return env.Data
}

func TestDiagnosticPostgres(t *testing.T) {
	db := temporaryDB(t)
	h := New(db)
	defer h.Stop()
	ctx := context.WithValue(context.Background(), ctxkey.RequestID, "gateway-id")
	ctx = context.WithValue(ctx, ctxkey.ClientRequestID, "shared")
	ctx, r := timing.Start(ctx)
	require.NotNil(t, r)
	r.AuthDone()
	r.BeginForward(2, time.Now(), nil)
	r.BeginHTTP((&http.Request{}).WithContext(ctx), time.Now())
	r.EndHTTP(503, "previous-id", 1)
	r.EndForward("", false, true, false)
	r.BeginForward(1, time.Now(), nil)
	r.BeginHTTP((&http.Request{}).WithContext(ctx), time.Now())
	r.EndHTTP(200, "final-id", 0)
	r.Terminal(timing.Completed, true)
	r.EndForward("client:shared", false, false, false)
	r.Finish(ctx, timing.Final{APIKeyID: 1, UserID: 1, AccountID: 1, Stream: true, StatusCode: 200})
	h.enqueue(timing.Snapshot{RequestID: "timing-only", StartedAt: time.Now(), APIKeyID: 1, AccountID: 2, StatusCode: 499, Outcome: timing.Canceled})
	h.Stop()
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_timing_samples").Scan(&count))
	require.Equal(t, 2, count)
	g := router(h, domain.RoleAdmin)
	for _, query := range []string{
		"?request_id=gateway-id", "?request_id=shared", "?request_id=client:shared", "?request_id=final-id",
		"?upstream_request_id=previous-id", "?upstream_request_id=final-id&account_id=1",
		"?zero_output=true", "?zero_output=true&errors_only=true", "?hours=1&account_id=1",
	} {
		p := get[page](t, g, query)
		require.Len(t, p.Items, 1, query)
		v := p.Items[0]
		require.Equal(t, []string{trace, usage, ops}, v.Sources, query)
		require.Equal(t, "0.0123456789", *v.Cost)
		require.Equal(t, "USD", *v.Currency)
		require.Equal(t, "balance", *v.Billing)
		require.True(t, v.HasError)
		require.Equal(t, timing.Completed, v.Outcome)
		require.Equal(t, new("fixture"), v.AccountName)
		require.Nil(t, v.GroupID)
		require.Nil(t, v.GroupName)
		require.True(t, *v.Zero)
		require.Zero(t, *v.Token)
		require.Nil(t, v.Visible)
		require.Equal(t, 200, *v.UpstreamStatus)
	}
	d := get[detail](t, g, "/t1?timezone=UTC")
	require.Len(t, d.Attempts, 2)
	require.Len(t, d.Events, 2)
	require.Equal(t, "failover", *d.Events[0].Kind)
	require.Equal(t, 503, *d.Events[0].UpstreamStatus)
	require.Equal(t, "upstream_error", *d.Events[1].Kind)
	observed := map[string]string{}
	for _, st := range d.Timeline {
		require.NotNil(t, st.MS)
		observed[st.Name] = *st.Source
	}
	require.Equal(t, ops, observed["routing"])
	require.Equal(t, trace, observed["upstream"])
	require.Equal(t, usage, observed["first_token"])
	require.NotContains(t, observed, "first_visible")
	require.Equal(t, "gateway-id", *d.RequestID)
	require.Equal(t, "client:shared", *d.UsageID)
	require.Equal(t, new("1"), d.UsageLogID)
	require.Equal(t, new(int64(1)), d.UserID)
	require.Equal(t, new("fixture"), d.UserEmail)
	require.Nil(t, d.Username)
	require.Equal(t, new("fixture"), d.AccountName)
	require.Equal(t, new(int64(0)), d.CacheReadTokens)
	require.Equal(t, new(int64(0)), d.CacheCreationTokens)
	require.Equal(t, "previous-id", *d.Attempts[0].UpstreamID)
	require.Equal(t, "final-id", *d.Attempts[1].UpstreamID)
	require.Equal(t, 2, *d.Count)
	require.Empty(t, get[page](t, g, "?upstream_request_id=gateway-id").Items)
	require.Empty(t, get[page](t, g, "?request_id=shared&account_id=2").Items)
	require.Empty(t, get[page](t, g, "?request_id=expired").Items)
	require.Equal(t, 404, request(g, "GET", path+"/u3").Code)
	require.Equal(t, 404, request(g, "GET", path+"/e999").Code)
	legacy := get[page](t, g, "?upstream_request_id=historical-id")
	require.Len(t, legacy.Items, 1)
	old := get[detail](t, g, "/"+legacy.Items[0].ID)
	require.Equal(t, []string{usage, ops}, old.Sources)
	require.Nil(t, old.Zero)
	require.Nil(t, old.StartedAt)
	require.Equal(t, timing.Unknown, old.Outcome)
	require.Zero(t, *old.Output)
	require.Zero(t, *old.Total)
	require.Nil(t, old.Events[0].At)
	require.Equal(t, "historical-id", *old.Events[0].UpstreamID)
	require.Equal(t, "api_error", *old.Events[1].Kind)
	require.Nil(t, old.Events[0].Kind)
	require.Nil(t, old.Events[0].Phase)
	require.Equal(t, ops, *old.Timeline[0].Source)
	require.Equal(t, "auth", old.Timeline[0].Name)
	require.Empty(t, get[page](t, g, "?request_id=legacy&zero_output=true").Items)
	isolated := get[detail](t, g, "/e3")
	require.Nil(t, isolated.Cost)
	require.Nil(t, isolated.Model)
	require.Nil(t, isolated.Events[0].Kind)
	require.Empty(t, isolated.Attempts)
	require.Len(t, get[page](t, g, "?errors_only=true").Items, 4)
	first := get[page](t, g, "?page_size=2")
	second := get[page](t, g, "?page_size=2&page=2")
	require.True(t, first.More)
	require.False(t, second.More)
	require.Len(t, second.Items, 2)
	require.False(t, first.Items[1].CreatedAt.Before(second.Items[0].CreatedAt))
	_, err := db.Exec(`UPDATE sources_timing_samples SET created_at=now()-interval '8 days' WHERE id=1`)
	require.NoError(t, err)
	require.Equal(t, 404, request(g, "GET", path+"/t1").Code)
	n, err := h.expire(context.Background())
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM usage_logs").Scan(&count))
	require.Equal(t, 3, count)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM ops_error_logs").Scan(&count))
	require.Equal(t, 3, count)
}

func TestDetailUsageContextPostgres(t *testing.T) {
	db := temporaryDB(t)
	h := New(db)
	defer h.Stop()
	g := router(h, domain.RoleAdmin)
	// The second usage row records a different user from the Key owner.
	_, err := db.Exec(`
    UPDATE users SET email='owner@example.invalid', username='Fixture Owner', password_hash='PRIVATE' WHERE id=1;
    INSERT INTO users (id,email,username,password_hash)
        VALUES (2,'other@example.invalid','Fixture Other','PRIVATE');
    INSERT INTO api_keys (id,user_id,key,name)
        VALUES (2,1,'PRIVATE-SECOND-KEY','fixture'), (3,2,'PRIVATE-THIRD-KEY','fixture');
    UPDATE accounts SET name='Fixture Account', credentials='{"key":"PRIVATE"}' WHERE id=1;
    UPDATE usage_logs SET id=9007199254740993, cache_read_tokens=7, created_at=now() WHERE id=1;
    INSERT INTO usage_logs (user_id,api_key_id,account_id,request_id,upstream_request_id,model,cache_creation_tokens)
        VALUES (2,2,1,'client:shared','final-id','model-second',11);
    INSERT INTO sources_request_timings (api_key_id,account_id,request_id,client_request_id,upstream_request_id,stream,outcome,attempt_count)
        VALUES (1,1,'gateway-id','shared','final-id',true,'completed',1),
               (2,1,'second-request','shared','final-id',true,'completed',1),
               (3,1,'unmatched-request','shared','final-id',true,'completed',1),
               (1,1,'shared',NULL,'final-id',true,'completed',1)`)
	require.NoError(t, err)

	for _, suffix := range []string{"/t1", "/e1", "/u9007199254740993"} {
		d := get[detail](t, g, suffix)
		require.Equal(t, new("9007199254740993"), d.UsageLogID)
		require.Equal(t, new(int64(1)), d.UserID)
		require.Equal(t, new("owner@example.invalid"), d.UserEmail)
		require.Equal(t, new("Fixture Owner"), d.Username)
		require.Equal(t, new("Fixture Account"), d.AccountName)
		require.Equal(t, new(int64(7)), d.CacheReadTokens)
		require.Equal(t, new(int64(0)), d.CacheCreationTokens)
		require.Equal(t, new(int64(1)), d.Account)
		require.Equal(t, new("model-a"), d.Model)
		require.Equal(t, new(int64(10)), d.Input)
		require.Equal(t, new(int64(0)), d.Output)
		require.Equal(t, new("client:shared"), d.UsageID)
	}
	other := get[detail](t, g, "/t2")
	require.Equal(t, new("4"), other.UsageLogID)
	require.Equal(t, new(int64(2)), other.UserID)
	require.Equal(t, new("other@example.invalid"), other.UserEmail)
	require.Equal(t, new("Fixture Other"), other.Username)
	require.Equal(t, new(int64(0)), other.CacheReadTokens)
	require.Equal(t, new(int64(11)), other.CacheCreationTokens)
	require.Len(t, get[page](t, g, "?request_id=client:shared").Items, 3)

	requireNullContext := func(suffix string) {
		t.Helper()
		w := request(g, http.MethodGet, path+suffix)
		require.Equal(t, http.StatusOK, w.Code, suffix)
		var response struct {
			Data map[string]json.RawMessage `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
		for _, field := range detailUsageFields {
			require.Equal(t, "null", string(response.Data[field]), "%s %s", suffix, field)
		}
	}
	requireNullContext("/t3") // Same client ID and upstream ID on another Key.
	requireNullContext("/t4") // Same text in the local and client ID namespaces.
	require.Equal(t, new("Fixture Account"), get[detail](t, g, "/t3").AccountName)

	_, err = db.Exec(`
    UPDATE accounts SET deleted_at=now() WHERE id=1;
    UPDATE users SET deleted_at=now() WHERE id=1;
    DELETE FROM usage_logs WHERE id=4;
    `)
	require.NoError(t, err)
	historical := get[detail](t, g, "/t1")
	require.Equal(t, new("Fixture Account"), historical.AccountName)
	require.Equal(t, new("9007199254740993"), historical.UsageLogID)
	require.Equal(t, new("owner@example.invalid"), historical.UserEmail)
	requireNullContext("/t2")

	_, err = db.Exec(`
    INSERT INTO sources_request_timings (api_key_id,account_id,request_id,client_request_id,stream,outcome,attempt_count)
        VALUES (1,1,'duplicate-request','shared',true,'completed',1)`)
	require.NoError(t, err)
	requireNullContext("/t1")
	requireNullContext("/e1")
	require.Equal(t, new("9007199254740993"), get[detail](t, g, "/u9007199254740993").UsageLogID)
}

func TestGroupFilteredPostgres(t *testing.T) {
	db := temporaryDB(t)
	h := New(db)
	defer h.Stop()
	g := router(h, domain.RoleAdmin)
	_, err := db.Exec(`
    INSERT INTO groups (id,name) VALUES (1,'Historical A'),(2,'Historical B'),(3,'Current Binding');
    UPDATE api_keys SET group_id=3 WHERE id=1;
    INSERT INTO api_keys (id,user_id,key,name,group_id) VALUES (2,1,'PRIVATE-OTHER-KEY','fixture',3);
    INSERT INTO account_groups (account_id,group_id) VALUES (1,3);
    UPDATE usage_logs SET group_id=1,created_at=now()-interval '12 minutes' WHERE id=1;
    UPDATE ops_error_logs SET group_id=2,created_at=now()-interval '11 minutes' WHERE id=1;

    INSERT INTO usage_logs (user_id,api_key_id,account_id,group_id,request_id,model,created_at)
        VALUES (1,1,1,1,'local:usage-only','fixture',now()-interval '3 minutes'),
               (1,1,1,NULL,'local:error-fallback','fixture',now()-interval '5 minutes'),
               (1,2,1,2,'client:shared','fixture',now()-interval '7 minutes');
    INSERT INTO ops_error_logs (api_key_id,account_id,group_id,request_id,client_request_id,error_phase,error_type,created_at)
        VALUES (1,1,1,'error-timing','error-shared','upstream','upstream_error',now()-interval '10 minutes'),
               (1,NULL,1,'standalone-error',NULL,'routing','upstream_error',now()-interval '4 minutes'),
               (1,1,1,'error-fallback',NULL,'upstream','upstream_error',now()-interval '6 minutes'),
               (1,NULL,99,'missing-group',NULL,'routing','upstream_error',now()-interval '8 minutes');
    INSERT INTO sources_timing_samples (reason,slot,slow,api_key_id,account_id,request_id,client_request_id,stream,
                                        outcome,status_code,zero_output,attempt_count,created_at)
        VALUES ('critical',0,true,1,1,'gateway-id','shared',true,'completed',200,true,1,now()-interval '1 minute');
    INSERT INTO sources_request_timings (api_key_id,account_id,request_id,client_request_id,stream,outcome,attempt_count,created_at)
        VALUES (1,1,'error-timing','error-shared',true,'failed',1,now()-interval '2 minutes'),
               (2,1,'other-key','shared',true,'completed',1,now()-interval '7 minutes'),
               (1,2,'other-account','shared',true,'completed',1,now()-interval '7 minutes');

    INSERT INTO usage_logs (user_id,api_key_id,account_id,group_id,request_id,model)
        SELECT 1,1,1,2,'local:filler-'||i,'fixture' FROM generate_series(1,1100) i;
    INSERT INTO sources_timing_samples (reason,slot,slow,api_key_id,account_id,request_id,stream,outcome,zero_output,attempt_count)
        SELECT 'error',i,true,1,1,'filler-'||i,true,'failed',true,1 FROM generate_series(1,1100) i;
    ANALYZE usage_logs;
    ANALYZE ops_error_logs;
    ANALYZE sources_timing_samples;`)
	require.NoError(t, err)

	checkPage := func(query string, want ...string) page {
		t.Helper()
		p := get[page](t, g, "?"+query)
		ids := make([]string, 0, len(p.Items))
		for _, item := range p.Items {
			ids = append(ids, item.ID)
		}
		require.Equal(t, append([]string{}, want...), ids, query)
		return p
	}
	require.True(t, checkPage("group_id=1&page_size=2", "t1", "t2").More)
	require.True(t, checkPage("group_id=1&page_size=2&page=2", "u4", "e5").More)
	require.False(t, checkPage("group_id=1&page_size=2&page=3", "u5").More)
	checkPage("group_id=1&sampled_only=true", "t1", "t2")
	checkPage("group_id=1&errors_only=true", "t1", "t2", "e5", "u5")
	checkPage("group_id=1&slow_only=true&zero_output=true&errors_only=true", "t1")
	checkPage("group_id=1&account_id=1", "t1", "t2", "u4", "u5")
	checkPage("group_id=1&account_id=2")
	checkPage("group_id=3")
	checkPage("group_id=1&request_id=client:shared", "t1")
	checkPage("group_id=2&request_id=client:shared", "t3")
	checkPage("group_id=1&request_id=gateway-id&zero_output=true", "t1")
	checkPage("group_id=1&upstream_request_id=previous-id&slow_only=true", "t1")
	checkPage("group_id=2&upstream_request_id=previous-id")
	checkPage("group_id=1&request_id=local:error-fallback", "u5")
	checkPage("group_id=99", "e7")
	for _, p := range []page{checkPage("group_id=1&page_size=2", "t1", "t2"),
		get[page](t, g, "?request_id=client:shared&account_id=1")} {
		for _, item := range p.Items {
			require.Equal(t, new("fixture"), item.AccountName)
			require.NotNil(t, item.GroupID)
			if *item.GroupID == 1 {
				require.Equal(t, new("Historical A"), item.GroupName)
			} else {
				require.Equal(t, new(int64(2)), item.GroupID)
				require.Equal(t, new("Historical B"), item.GroupName)
			}
		}
	}

	for _, id := range []string{"t1", "u1", "e1", "t2", "u5", "e5"} {
		d := get[detail](t, g, "/"+id)
		require.Equal(t, new(int64(1)), d.GroupID, id)
		require.Equal(t, new("Historical A"), d.GroupName, id)
	}
	unattributed := get[detail](t, g, "/t4")
	require.Nil(t, unattributed.GroupID)
	require.Nil(t, unattributed.GroupName)
	require.Equal(t, new(int64(2)), unattributed.Account)
	require.Nil(t, unattributed.AccountName)
	errorTiming := get[detail](t, g, "/t2")
	require.Nil(t, errorTiming.UsageLogID)
	require.Equal(t, new("fixture"), errorTiming.AccountName)
	missingGroup := get[detail](t, g, "/e7")
	require.Equal(t, new(int64(99)), missingGroup.GroupID)
	require.Nil(t, missingGroup.GroupName)

	// Run the same filters with the dense-group query, including evidence
	// from an error recorded outside the usage observation's time band.
	_, err = db.Exec(`
    UPDATE ops_error_logs SET created_at=now()-interval '45 minutes' WHERE id=6;
    INSERT INTO usage_logs (user_id,api_key_id,account_id,group_id,request_id,model,created_at)
        SELECT 1,1,1,1,'local:dense-filler-'||i,'fixture',now()-interval '10 hours'
        FROM generate_series(1,520) i`)
	require.NoError(t, err)
	require.True(t, checkPage("group_id=1&page_size=2", "t1", "t2").More)
	require.True(t, checkPage("group_id=1&page_size=2&page=2", "u4", "e5").More)
	require.True(t, checkPage("group_id=1&page_size=2&page=3", "u5", "u1626").More)
	checkPage("group_id=1&errors_only=true", "t1", "t2", "e5", "u5")
	checkPage("group_id=1&slow_only=true&zero_output=true&errors_only=true", "t1")

	_, err = db.Exec(`
    INSERT INTO sources_request_timings (api_key_id,account_id,request_id,client_request_id,stream,outcome,attempt_count)
        VALUES (1,1,'duplicate-request','shared',true,'completed',1)`)
	require.NoError(t, err)
	checkPage("group_id=1&request_id=client:shared", "u1")
	checkPage("group_id=1&request_id=client:shared&sampled_only=true")
	checkPage("group_id=2&request_id=client:shared", "t3", "e1")
	getTiming := get[detail](t, g, "/t1")
	require.Nil(t, getTiming.GroupID)
	require.Nil(t, getTiming.GroupName)
}

func TestGroupSearchScopesPostgres(t *testing.T) {
	db := temporaryDB(t)
	h := New(db)
	defer h.Stop()
	g := router(h, domain.RoleAdmin)
	_, err := db.Exec(`
    INSERT INTO groups (id,name) VALUES (1,'Target Group'),(2,'Other Group');
    UPDATE usage_logs SET group_id=1,created_at=now()-interval '1 hour' WHERE id=1;
    INSERT INTO api_keys (id,user_id,key,name)
        SELECT i,1,'fixture-key-'||i,'fixture' FROM generate_series(2,81) i;
    INSERT INTO usage_logs (user_id,api_key_id,account_id,group_id,request_id,model)
        SELECT 1,i,1,CASE WHEN i=81 THEN 1 ELSE 2 END,'client:shared','fixture' FROM generate_series(2,81) i;
    INSERT INTO sources_request_timings (api_key_id,account_id,request_id,client_request_id,stream,outcome,attempt_count)
        VALUES (1,1,'gateway-id','shared',true,'completed',1);
    INSERT INTO sources_request_timings (api_key_id,account_id,request_id,client_request_id,stream,outcome,attempt_count)
        SELECT i,1,'gateway-'||i,'shared',true,'completed',1 FROM generate_series(2,81) i;`)
	require.NoError(t, err)
	for _, query := range []string{"request_id=gateway-id", "upstream_request_id=final-id"} {
		p := get[page](t, g, "?group_id=1&"+query)
		require.Len(t, p.Items, 1)
		require.Equal(t, "t1", p.Items[0].ID)
		require.Equal(t, new("Target Group"), p.Items[0].GroupName)
	}
	d := get[detail](t, g, "/t1")
	require.Equal(t, new("1"), d.UsageLogID)
	require.Equal(t, new("Target Group"), d.GroupName)

	p := get[page](t, g, "?group_id=1&request_id=client:shared&page_size=1")
	require.Len(t, p.Items, 1)
	require.Equal(t, "t81", p.Items[0].ID)
	require.True(t, p.More)
	second := get[page](t, g, "?group_id=1&request_id=client:shared&page_size=1&page=2")
	require.Len(t, second.Items, 1)
	require.Equal(t, "t1", second.Items[0].ID)
	require.False(t, second.More)
}

func TestTimingBoundsPostgres(t *testing.T) {
	db := temporaryDB(t)
	h := New(db)
	defer h.Stop()
	g := router(h, domain.RoleAdmin)
	ctx := context.Background()
	old := timing.Snapshot{APIKeyID: 1, AccountID: 1, RequestID: "old", Outcome: timing.Completed, StartedAt: time.Now(), ZeroOutput: new(true), FirstTokenMs: new(int64(4)),
		AttemptCount: 1, Attempts: []timing.Attempt{{Index: 1, AccountID: 1, UpstreamRequestID: "old-attempt", StatusCode: 200}}}
	require.NoError(t, h.insert(ctx, []sample{{Snapshot: old, lane: zero, Reason: "zero"}}))
	// Advance directly to a slot collision without depending on a background purge.
	_, err := db.Exec(`UPDATE sources_timing_budget SET lanes='{}';
    SELECT setval(pg_get_serial_sequence('sources_request_timings','id'),50000)`)
	require.NoError(t, err)
	next := timing.Snapshot{APIKeyID: 2, AccountID: 2, RequestID: "new", Outcome: timing.Failed, StartedAt: time.Now(), StatusCode: 503, ClientRequestID: "PRIVATE TEXT", UpstreamRequestID: "sk-PRIVATE"}
	require.NoError(t, h.insert(ctx, []sample{{Snapshot: next, lane: zero, Reason: "zero"}}))
	require.Equal(t, 404, request(g, "GET", path+"/t1").Code)
	replacement := get[detail](t, g, "/t50001")
	require.Equal(t, "new", *replacement.RequestID)
	require.Nil(t, replacement.Zero)
	require.Nil(t, replacement.Token)
	require.Empty(t, replacement.Attempts)
	require.True(t, replacement.HasError)
	var raw string
	require.NoError(t, db.QueryRow("SELECT row_to_json(t)::text FROM sources_timing_samples t").Scan(&raw))
	require.NotContains(t, raw, "PRIVATE")
	require.NotContains(t, raw, "old-attempt")
	require.NotContains(t, raw, "user_id")
	require.NotContains(t, raw, "cost")
	require.EqualValues(t, 1, h.metrics.evicted.Load())
	_, err = db.Exec(`INSERT INTO sources_request_timings(created_at,api_key_id,request_id,stream,outcome,attempt_count)
        SELECT now()-interval '25 hours',1,'expired-'||i,true,'unknown',0 FROM generate_series(1,$1) i`, purgeBatch+1)
	require.NoError(t, err)
	require.Empty(t, get[page](t, g, "?hours=168&request_id=expired-1").Items)
	for _, expected := range []int64{purgeBatch, 1, 0} {
		n, err := h.expire(ctx)
		require.NoError(t, err)
		require.Equal(t, expected, n)
	}
	var n int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_timing_samples").Scan(&n))
	require.Equal(t, 1, n)
}

func TestBoundedSearchPostgres(t *testing.T) {
	db := temporaryDB(t)
	h := New(db)
	defer h.Stop()
	g := router(h, domain.RoleAdmin)
	_, err := db.Exec(`
      INSERT INTO ops_error_logs (request_id,account_id,error_phase,error_type,upstream_errors)
      SELECT 'fixture-'||i,2,'network','request_error',
        jsonb_build_array(jsonb_build_object('upstream_request_id','earlier-'||i,'message','PRIVATE'),
        jsonb_build_object('upstream_request_id','later-'||i,'kind','retry'))
      FROM generate_series(1,1100) i;
      INSERT INTO sources_request_timings (api_key_id,account_id,request_id,stream,outcome,attempt_count)
      SELECT 2,3,'timing-'||i,false,'completed',0 FROM generate_series(1,1500) i;
      ANALYZE sources_request_timings;`)
	require.NoError(t, err)
	a := get[page](t, g, "?account_id=2&page_size=50")
	b := get[page](t, g, "?account_id=2&page_size=50&page=2")
	require.True(t, a.More)
	require.False(t, a.Truncated)
	require.Equal(t, "fixture-1100", *a.Items[0].RequestID)
	require.Equal(t, "fixture-1050", *b.Items[0].RequestID)
	require.Equal(t, "fixture-1001", *b.Items[49].RequestID)
	last := get[page](t, g, "?account_id=2&page_size=50&page=20")
	require.False(t, last.More)
	require.True(t, last.Truncated)
	missed := get[page](t, g, "?upstream_request_id=earlier-1")
	require.Empty(t, missed.Items)
	require.True(t, missed.Truncated)
	older := get[page](t, g, "?request_id=fixture-1")
	require.Len(t, older.Items, 1)
	earlier := get[page](t, g, "?upstream_request_id=earlier-1099")
	require.Len(t, earlier.Items, 1)
	require.Equal(t, "fixture-1099", *earlier.Items[0].RequestID)
	sampled := get[page](t, g, "?request_id=timing-1")
	require.Len(t, sampled.Items, 1)
	require.Equal(t, "timing-1", *sampled.Items[0].RequestID)
	require.Nil(t, sampled.Items[0].Cost)
}
