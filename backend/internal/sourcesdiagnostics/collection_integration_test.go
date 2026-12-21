//go:build integration

package sourcesdiagnostics

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/stretchr/testify/require"
)

func putPolicy(g http.Handler, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, path+"/collection", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	g.ServeHTTP(w, req)
	return w
}

func TestCollectionPolicyPostgres(t *testing.T) {
	db := temporaryDB(t)
	h := New(db)
	defer h.Stop()
	g := router(h, domain.RoleAdmin)
	ctx := context.Background()
	p := get[collection](t, g, "/collection?timezone=UTC")
	baseline := testPolicy()
	baseline.NormalPercent = 1
	require.Equal(t, baseline, p.policy)
	require.Nil(t, p.Stats.UpdatedAt)
	other := &Handler{db: db, queue: make(chan sample, queueSize)}
	other.refresh(ctx)
	const base = `{"version":1,"normal_percent":0,"slow_seconds":7,"critical_seconds":25,"retention_hours":48,"capacity":250000`
	section := base + `,"focus_account_id":1,"focus_minutes":15}`
	for _, invalid := range []string{
		strings.Replace(section, "normal_percent", "unknown", 1),
		strings.Replace(section, "normal_percent\":0", "normal_percent\":null", 1),
		strings.Replace(section, "slow_seconds\":7", "slow_seconds\":25", 1),
		strings.Replace(section, "retention_hours\":48", "retention_hours\":169", 1),
		strings.Replace(section, "capacity\":250000", "capacity\":2000001", 1),
		strings.Replace(section, "version\":1", "version\":1,\"version\":1", 1),
		section + "{}", section + strings.Repeat(" ", 2048),
		base + `,"focus_minutes":5}`, base + `,"focus_account_id":1}`,
		base + `,"focus_account_id":-1,"focus_minutes":15}`,
		base + `,"focus_account_id":0,"focus_minutes":15}`,
		base + `,"focus_account_id":1,"focus_minutes":0}`,
		base + `,"focus_account_id":1,"focus_minutes":59}`,
	} {
		require.Equal(t, 400, putPolicy(g, invalid).Code, invalid)
	}
	require.Equal(t, 404, putPolicy(g, base+`,"focus_account_id":999,"focus_minutes":15}`).Code)
	require.Equal(t, 400, request(g, "GET", path+"/collection?request_id=test").Code)
	require.Equal(t, 200, putPolicy(g, section).Code)
	require.Equal(t, 409, putPolicy(g, section).Code)
	saved := get[collection](t, g, "/collection")
	require.EqualValues(t, 2, saved.Version)
	require.Equal(t, 7, saved.SlowSeconds)
	require.Equal(t, 25, saved.CriticalSeconds)
	require.Equal(t, 0, saved.NormalPercent)
	require.Equal(t, 48, saved.RetentionHours)
	require.Equal(t, 250000, saved.Capacity)
	require.EqualValues(t, 1, *saved.FocusAccount)
	require.WithinDuration(t, time.Now().Add(15*time.Minute), *saved.FocusUntil, 5*time.Second)
	other.refresh(ctx)
	require.EqualValues(t, 2, other.config.Load().Version)
	other.enqueue(timing.Snapshot{APIKeyID: 1, AccountID: 1, Stream: true})
	require.Len(t, other.queue, 1)
	require.Equal(t, focus, (<-other.queue).lane)
	other.enqueue(timing.Snapshot{APIKeyID: 1, AccountID: 2, Stream: true})
	require.Len(t, other.queue, 0)

	edit := strings.Replace(base, `"version":1`, `"version":2`, 1) + "}"
	require.Equal(t, 200, putPolicy(g, edit).Code)
	require.Equal(t, saved.FocusUntil, get[collection](t, g, "/collection").FocusUntil)
	stop := strings.Replace(base, `"version":1`, `"version":3`, 1) + `,"focus_account_id":0,"focus_minutes":0}`
	require.Equal(t, 200, putPolicy(g, stop).Code)
	other.refresh(ctx)
	require.Nil(t, other.config.Load().FocusUntil)
	require.Nil(t, get[collection](t, g, "/collection").FocusAccount)
	other.enqueue(timing.Snapshot{APIKeyID: 1, AccountID: 1, Stream: true})
	require.Empty(t, other.queue)
	other.flushHealth(ctx)
	require.EqualValues(t, 2, get[collection](t, g, "/collection").Stats.Filtered)

	// Concurrent edits cannot both advance the same revision.
	edit = strings.Replace(section, `"version":1`, `"version":4`, 1)
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for range 2 {
		wg.Go(func() { results <- putPolicy(g, edit).Code })
	}
	wg.Wait()
	require.ElementsMatch(t, []int{200, 409}, []int{<-results, <-results})
	_, err := db.Exec("UPDATE sources_timing_policy SET focus_until=now()-interval '1 second'")
	require.NoError(t, err)
	require.Nil(t, get[collection](t, g, "/collection").FocusUntil)
	fresh := &Handler{db: db}
	fresh.refresh(ctx)
	require.Nil(t, fresh.config.Load().FocusAccount)
}

func TestTimingCoveragePostgres(t *testing.T) {
	db := temporaryDB(t)
	h := New(db)
	defer h.Stop()
	ctx := context.Background()
	g := router(h, domain.RoleAdmin)
	// Coexist with a legacy writer, including time-limited historical rows.
	_, err := db.Exec(`
        INSERT INTO sources_request_timings(api_key_id,account_id,request_id,stream,outcome,attempt_count)
        VALUES(1,4,'old-only',true,'completed',1);
        INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,model,stream,duration_ms,first_token_ms)
        VALUES (1,1,1,'client:usage-only','model-b',true,22500,21000),
               (1,1,1,'client:slow','model-b',true,18990,12010);
    `)
	require.NoError(t, err)
	r := exampleTiming()
	r.RequestID = "trace-slow"
	r.ClientRequestID = "slow"
	r.UsageRequestID = "client:slow"
	h.enqueue(r.Snapshot)
	h.enqueue(timing.Snapshot{APIKeyID: 1, AccountID: 1, Stream: true, StatusCode: 503, Outcome: timing.Failed, RequestID: "failed", StartedAt: time.Now()})
	h.Stop()
	require.Equal(t, "partial", get[detail](t, g, "/t1").Coverage)
	p := get[page](t, g, "?sampled_only=true")
	require.Len(t, p.Items, 3)
	require.Equal(t, 24, p.Retention)
	p = get[page](t, g, "?slow_only=true")
	require.Len(t, p.Items, 1)
	require.Equal(t, "full", p.Items[0].Coverage)
	require.Equal(t, "slow", *p.Items[0].Reason)
	require.Equal(t, "t2", p.Items[0].ID)
	require.True(t, p.Items[0].Slow)
	require.Empty(t, get[page](t, g, "?slow_only=true&errors_only=true").Items)
	require.Empty(t, get[page](t, g, "?slow_only=true&request_id=client:usage-only").Items)
	require.Empty(t, get[page](t, g, "?sampled_only=true&request_id=client:usage-only").Items)
	d := get[detail](t, g, "/t2")
	require.Equal(t, []string{trace, usage}, d.Sources)
	require.Equal(t, ms(19000), d.Forward)
	require.Equal(t, ms(19050), d.Gateway)
	require.Equal(t, ms(12015), d.Semantic)
	require.Equal(t, ms(12015), d.Attempts[0].Semantic)
	require.Equal(t, r.gatewayIntervals(), d.Intervals)
	d = get[detail](t, g, "/u4")
	require.Equal(t, "usage", d.Coverage)
	require.Equal(t, []interval{{"wait_first", 21000}, {"after_first", 1500}}, d.Intervals)
	require.Nil(t, d.Gateway)
	require.Nil(t, d.Status)
	require.EqualValues(t, 2, get[collection](t, g, "/collection").Stats.Written)

	_, err = db.Exec(`
        UPDATE sources_timing_samples SET created_at=now()-interval '30 hours' WHERE id=2;
        UPDATE sources_request_timings SET created_at=now()-interval '30 hours';
        UPDATE sources_timing_policy SET retention_hours=48, version=version+1;
    `)
	require.NoError(t, err)
	h.refresh(ctx)
	require.Equal(t, 404, request(g, http.MethodGet, path+"/t1").Code)
	require.Equal(t, 200, request(g, http.MethodGet, path+"/t2").Code)
	_, err = db.Exec(`
        UPDATE sources_timing_policy SET capacity=50000,retention_hours=24,version=version+1;
        UPDATE sources_timing_samples SET slot=49999 WHERE id=3;
    `)
	require.NoError(t, err)
	n, err := h.expire(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 3, n)
	h.flushHealth(ctx)
	stats := get[collection](t, g, "/collection").Stats
	require.EqualValues(t, 1, stats.Evicted)
	require.EqualValues(t, 2, stats.Expired)
	require.Equal(t, 404, request(g, http.MethodGet, path+"/t2").Code)
	require.Equal(t, "usage", get[detail](t, g, "/u5").Coverage)
}

func TestGlobalAdmissionPostgres(t *testing.T) {
	db := temporaryDB(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	results := make(chan error, 6)
	for worker := range cap(results) {
		wg.Go(func() {
			h := &Handler{db: db}
			batch := make([]sample, batchSize)
			for i := range batch {
				batch[i] = sample{lane: ordinary, Reason: "normal", Snapshot: timing.Snapshot{APIKeyID: 1, AccountID: 1, RequestID: fmt.Sprintf("test-%d-%d", worker, i), StartedAt: time.Now()}}
			}
			err := h.insert(ctx, batch)
			h.flushHealth(ctx)
			results <- err
		})
	}
	wg.Wait()
	close(results)
	for err := range results {
		require.NoError(t, err)
	}
	h := &Handler{db: db}
	stats := health{}
	require.NoError(t, h.readHealth(ctx, &stats))
	require.EqualValues(t, 6*batchSize, stats.Limited+stats.Written)
	require.GreaterOrEqual(t, stats.Written, int64(batchSize))
	require.LessOrEqual(t, stats.Written, int64(batchSize+pools[ordinary].burst+1))
	require.Zero(t, stats.Evicted)
	var count int64
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_timing_samples").Scan(&count))
	require.Equal(t, stats.Written, count)
	require.NoError(t, h.insert(ctx, []sample{{lane: critical, Reason: "critical", Slow: true, Snapshot: exampleTiming().Snapshot}}))
	require.EqualValues(t, 1, h.metrics.written.Load())
}

func TestNamespacedUsageLinkDoesNotSearchUnrelatedAttempts(t *testing.T) {
	db := temporaryDB(t)
	h := New(db)
	defer h.Stop()
	g := router(h, domain.RoleAdmin)
	_, err := db.Exec(`
    INSERT INTO sources_request_timings(api_key_id,account_id,request_id,stream,outcome,attempt_count)
        SELECT 1,1,'local-'||i,true,'completed',2 FROM generate_series(1,300) i;
    INSERT INTO sources_request_timings(api_key_id,account_id,request_id,client_request_id,stream,outcome,attempt_count)
        VALUES(1,1,'shared','other',true,'completed',1),(1,4,'other','legacy',false,'failed',1);
    INSERT INTO ops_error_logs(request_id,error_type,error_phase,upstream_errors)
        SELECT 'unrelated-'||i,'api_error','upstream','[]' FROM generate_series(1,300) i;
    `)
	require.NoError(t, err)
	for _, id := range []string{"client:shared", "local:legacy"} {
		results := get[page](t, g, "?request_id="+id)
		require.False(t, results.Truncated)
		require.Len(t, results.Items, 1)
		require.Equal(t, id, *results.Items[0].UsageID)
		require.Equal(t, []string{usage, ops}, results.Items[0].Sources)
	}
}

func TestPartialExpansionDoesNotAttachUnverifiedBilling(t *testing.T) {
	db := temporaryDB(t)
	h := New(db)
	defer h.Stop()
	_, err := db.Exec(`
    INSERT INTO sources_request_timings(api_key_id,account_id,request_id,client_request_id,stream,outcome,attempt_count,created_at)
    VALUES(1,1,'first','shared',true,'completed',1,now()-interval '3 minutes');
    INSERT INTO sources_request_timings(api_key_id,account_id,request_id,client_request_id,stream,outcome,attempt_count,created_at)
    SELECT 100+i,1,'other-'||i,'shared',true,'completed',1,now()-interval '1 minute' FROM generate_series(1,40)i;
    INSERT INTO sources_request_timings(api_key_id,account_id,request_id,client_request_id,stream,outcome,attempt_count)
    VALUES(1,1,'last','shared',true,'completed',1)`)
	require.NoError(t, err)
	g := router(h, domain.RoleAdmin)
	d := get[detail](t, g, "/t42")
	require.Equal(t, []string{trace}, d.Sources)
	require.Nil(t, d.Cost)
	require.Nil(t, d.Input)
	require.Equal(t, "last", *d.RequestID)
	p := get[page](t, g, "?request_id=last")
	require.True(t, p.Truncated)
	require.Len(t, p.Items, 1)
	require.Nil(t, p.Items[0].Cost)
}

func TestCombinedSignalFilterBeforeCandidateLimit(t *testing.T) {
	db := temporaryDB(t)
	h := New(db)
	defer h.Stop()
	_, err := db.Exec(`
    INSERT INTO sources_timing_samples(reason,slot,slow,api_key_id,account_id,request_id,stream,outcome,attempt_count,status_code,created_at)
    VALUES ('error',5,true,1,1,'older-failure',true,'failed',1,503,now()-interval '2 minutes');
    INSERT INTO sources_timing_samples(reason,slot,slow,api_key_id,account_id,request_id,stream,outcome,attempt_count,status_code)
    SELECT 'slow',i,true,1,1,'recent-'||i,true,'completed',1,200 FROM generate_series(1,80)i`)
	require.NoError(t, err)
	p := get[page](t, router(h, domain.RoleAdmin), "?slow_only=true&errors_only=true")
	require.Len(t, p.Items, 1)
	require.Equal(t, "older-failure", *p.Items[0].RequestID)
	require.False(t, p.Truncated)
}
