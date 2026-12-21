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
	for _, name := range []string{"001_init.sql", "003_subscription.sql", "005_schema_parity.sql",
		"033_ops_monitoring_vnext.sql", "034_ops_upstream_error_events.sql", "232_add_usage_log_upstream_request_id.sql",
		"292_sources_request_timings.sql", "292_sources_request_timings.sql",
		"300_sources_timing_collection.sql", "300_sources_timing_collection.sql"} {
		sqlFile, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		_, err = db.Exec(string(sqlFile))
		require.NoError(t, err, name)
	}
	// The remaining parts of the pricing migration concern unrelated tables.
	_, err = db.Exec(`ALTER TABLE usage_logs ADD COLUMN billing_snapshot JSONB;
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

func get[T any](t *testing.T, g http.Handler, suffix string) T {
	t.Helper()
	w := request(g, "GET", path+suffix)
	require.Equal(t, http.StatusOK, w.Code, suffix)
	for _, blocked := range []string{"PRIVATE", "api_key_id", "user_id", "request_headers", "request_body", "error_message", "reported_headers", "upstream_errors"} {
		require.NotContains(t, w.Body.String(), blocked)
	}
	var env struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    T      `json:"data"`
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
