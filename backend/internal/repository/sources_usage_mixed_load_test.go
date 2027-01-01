//go:build dashboardpg && usageperf

package repository

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
)

const (
	mixedTerms = 16
	mixedModel = "fixture-sparse"
	wireModel  = "gpt-5.1"
)

type mixedUsageFixture struct {
	db                  *sql.DB
	cache               *redis.Client
	usage               *service.UsageService
	resolve             usagestats.RequestAliasResolver
	writer, reader      *sourcesinflight.Store
	gateway             *service.OpenAIGatewayService
	normal, passthrough *service.Account
	key                 *service.APIKey
	owners, keys        [2]int64
	history             [2][mixedTerms]int64
	start, end          time.Time
	wire                string
}

func newMixedUsageFixture(t *testing.T, ctx context.Context) *mixedUsageFixture {
	t.Helper()
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(oldMode) })
	db := sourcesTemporaryPostgres(t)
	require.NoError(t, ApplyMigrations(ctx, db))
	db.SetMaxOpenConns(8)
	f := &mixedUsageFixture{db: db, start: time.Now().UTC().Add(-7 * 24 * time.Hour), end: time.Now().UTC()}
	run := func(query string, args ...any) {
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
	account := insert("INSERT INTO accounts(name,platform,type) VALUES ('fixture','openai','apikey') RETURNING id")
	pass := insert("INSERT INTO accounts(name,platform,type) VALUES ('fixture-pass','openai','apikey') RETURNING id")
	for i := range f.owners {
		f.owners[i] = insert("INSERT INTO users(email,password_hash,balance) VALUES ($1,'',100) RETURNING id", fmt.Sprintf("mixed-fixture-%d", i))
		f.keys[i] = insert("INSERT INTO api_keys(user_id,key,name) VALUES ($1,$2,'fixture') RETURNING id",
			f.owners[i], fmt.Sprintf("mixed-fixture-key-%d", i))
		run(`INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,model,created_at)
			SELECT $1,$2,$3,'local:background-'||n,'fixture',$4::timestamptz - n * interval '1 minute'
			FROM generate_series(1,12000)n`, f.owners[i], f.keys[i], account, f.end)
		for term := range mixedTerms {
			f.history[i][term] = insert(`INSERT INTO usage_logs
				(user_id,api_key_id,account_id,request_id,model,message_id_digest,created_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
				f.owners[i], f.keys[i], account, "client:"+mixedID(term), mixedModel,
				timing.MessageIDDigest(mixedMessage(term)), f.end.Add(-time.Duration(2-i)*time.Minute))
		}
	}
	run(`INSERT INTO sources_timing_samples(slot,reason,slow,api_key_id,account_id,request_id,stream,outcome,attempt_count)
		SELECT n,'slow',true,$1,$2,'unrelated-'||n,true,'completed',1 FROM generate_series(1,2048)n`, f.keys[0], account)
	run("ANALYZE usage_logs, sources_timing_samples")
	run("UPDATE sources_timing_policy SET normal_percent=0 WHERE singleton")
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	repo := newUsageLogRepositoryWithSQL(client, db)
	f.usage = service.NewUsageService(repo, nil, nil, nil)
	diagnostics := sourcesdiagnostics.New(db)
	t.Cleanup(diagnostics.Stop)
	f.resolve = diagnostics.ResolveUsageLogID

	cached, err := tcredis.Run(ctx, "redis:8.4-alpine", testcontainers.CustomizeRequestOption(func(req *testcontainers.GenericContainerRequest) error {
		req.ExposedPorts = []string{"127.0.0.1::6379/tcp"}
		return nil
	}))
	require.NoError(t, err)
	t.Cleanup(func() {
		stop, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		require.NoError(t, cached.Terminate(stop))
	})
	addr, err := cached.ConnectionString(ctx)
	require.NoError(t, err)
	options, err := redis.ParseURL(addr)
	require.NoError(t, err)
	cache := redis.NewClient(options)
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	require.NoError(t, cache.Ping(ctx).Err())
	f.cache = cache
	f.writer, f.reader = sourcesinflight.New(cache), sourcesinflight.NewReader(cache)
	t.Cleanup(func() { require.NoError(t, f.writer.Close()) })
	t.Cleanup(func() { require.NoError(t, f.reader.Close()) })

	f.normal = &service.Account{ID: account, Name: "fixture", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Concurrency: 1, Schedulable: true, Credentials: map[string]any{"api_key": "mixed-fixture-upstream"}}
	passthrough := *f.normal
	passthrough.ID, passthrough.Name = pass, "fixture-pass"
	passthrough.Extra = map[string]any{"openai_passthrough": true}
	f.passthrough = &passthrough
	f.key = &service.APIKey{ID: f.keys[0], UserID: f.owners[0], Key: "mixed-fixture-key-0", User: &service.User{ID: f.owners[0]}}
	cfg := &config.Config{}
	cfg.Default.RateMultiplier = 1
	f.gateway = service.NewOpenAIGatewayService(nil, repo, NewUsageBillingRepository(client, db), nil, nil, nil, nil, cfg,
		nil, nil, service.NewBillingService(cfg, nil), nil, nil, &mixedStreamUpstream{}, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
	t.Cleanup(f.gateway.CloseOpenAIWSPool)
	const delta = "event: response.output_text.delta\ndata: " +
		`{"type":"response.output_text.delta","item_id":"msg_mixed_stream","response_id":"resp_mixed_stream","delta":"fixture-visible"}` + "\n\n"
	const chunks = 96
	const terminalFormat = "event: response.completed\ndata: " +
		`{"type":"response.completed","response":{"id":"resp_mixed_stream","object":"response","status":"completed","model":"gpt-5.1","output":[{"type":"message","role":"assistant","status":"completed","id":"msg_mixed_stream","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":8,"output_tokens":4}}}` + "\n\n"
	f.wire = strings.Repeat(delta, chunks) + fmt.Sprintf(terminalFormat, strings.Repeat("fixture-visible", chunks))
	return f
}

func mixedID(term int) string      { return fmt.Sprintf("mixed-fixture-%02d", term) }
func mixedMessage(term int) string { return fmt.Sprintf("msg_mixed_%02d", term) }

// Hold a fixed population in the index during the timed workload. Forwarded
// streams use a different ID range and model so their count can't change the
// expected result for a query as they start and finish.
func (f *mixedUsageFixture) seedLive(t *testing.T) {
	t.Helper()
	for owner := range f.owners {
		for term := range 96 {
			model := "fixture-background"
			if term == 0 {
				model = mixedModel
			}
			l := f.writer.Begin(sourcesinflight.Start{UserID: f.owners[owner], APIKeyID: f.keys[owner],
				Model: model, RequestID: "client:" + mixedID(term), Stream: true})
			require.NotNil(t, l)
			l.Attempt(f.normal.ID, f.normal.Name)
			l.Streaming()
			t.Cleanup(l.End)
		}
	}
}

type mixedSample struct {
	name                            string
	started                         time.Time
	elapsed, queue, visible, settle time.Duration
	unavailable, truncated          bool
	err                             error
}

func (f *mixedUsageFixture) historyRead(ctx context.Context, scope, kind string, term int) mixedSample {
	s := mixedSample{name: "history/" + scope + "/" + kind}
	var filter usagestats.UsageLogFilters
	var want []int64
	var coverage string
	switch scope {
	case "personal":
		filter.UserID = f.owners[0]
		filter.StartTime, filter.EndTime = &f.start, &f.end
		want = []int64{f.history[0][term]}
	case "admin":
		want = []int64{f.history[1][term], f.history[0][term]}
	case "restricted":
		ctx = adminaccess.WithPrincipal(ctx, &adminaccess.Principal{Policy: adminaccess.Policy{GlobalPermissions: []string{"usage.read"}}})
	}
	switch kind {
	case "message":
		if scope == "personal" {
			filter.PersonalRequestID = mixedMessage(term)
		} else {
			filter.RequestLookup = mixedMessage(term)
		}
		if scope != "restricted" {
			coverage = usagestats.MessageUsageOnly
		}
	case "prefix":
		filter.RequestPrefix = mixedID(term)
		filter.StartTime, filter.EndTime = &f.start, &f.end
	case "missing":
		if scope == "personal" {
			filter.PersonalRequestID = "msg_missing_" + mixedID(term)
		} else {
			filter.RequestLookup = "msg_missing_" + mixedID(term)
		}
		want = nil
		coverage = usagestats.MessageRecentDiagnostics
	}
	page := pagination.PaginationParams{Page: 1, PageSize: 20, SortBy: "created_at", SortOrder: "desc"}
	s.started = time.Now()
	rows, meta, err := f.usage.ListWithRequestAliases(ctx, page, &filter, f.resolve)
	s.elapsed = time.Since(s.started)
	if err != nil {
		s.err = err
		return s
	}
	if filter.RequestMatch != nil && filter.RequestMatch.Incomplete && kind == "missing" && len(rows) == 0 {
		s.unavailable = true
		return s
	}
	got := make([]int64, 0, len(rows))
	for _, row := range rows {
		got = append(got, row.ID)
		if row.MessageIDDigest() != nil || kind == "message" && filter.RequestAliases[row.ID] != "message" {
			s.err = fmt.Errorf("unexpected message projection for %s", s.name)
			return s
		}
	}
	if meta == nil || meta.TotalIsLowerBound || meta.Total != int64(len(want)) || !slices.Equal(got, want) {
		s.err = fmt.Errorf("wrong rows or total for %s (term %d)", s.name, term)
	} else if coverage != "" && (filter.RequestMatch == nil || filter.RequestMatch.Incomplete ||
		filter.RequestMatch.Coverage != coverage || len(filter.RequestMatch.Revision) != 64) {
		s.err = fmt.Errorf("wrong message coverage for %s", s.name)
	}
	return s
}

func (f *mixedUsageFixture) liveRead(ctx context.Context, admin bool, kind string, term int, active bool) mixedSample {
	scope := "personal"
	if admin {
		scope = "admin"
	}
	s := mixedSample{name: "live/" + scope + "/" + kind}
	var query, wantID, model string
	switch kind {
	case "id":
		wantID = "client:" + mixedID(term)
		query = "request_id=" + mixedID(term)
	case "prefix":
		wantID = "client:" + mixedID(term)
		query = "request_prefix=" + mixedID(term)
	case "missing":
		query = "request_id=missing-" + mixedID(term)
	case "sparse":
		query, model, wantID = "model="+mixedModel, mixedModel, "client:"+mixedID(0)
	}
	filter, ok := sourcesinflight.Parse(query, f.owners[0], admin)
	if !ok {
		s.err = fmt.Errorf("invalid fixture query for %s", s.name)
		return s
	}
	s.started = time.Now()
	snapshot := f.reader.List(ctx, filter)
	s.elapsed = time.Since(s.started)
	s.unavailable, s.truncated = !snapshot.Available, snapshot.Truncated
	got := make([]int64, 0, len(snapshot.Items))
	for _, row := range snapshot.Items {
		if !active || wantID == "" || row.RequestID != wantID || (model != "" && row.Model != model) {
			s.err = fmt.Errorf("non-matching row for %s", s.name)
			return s
		}
		if slices.Contains(got, row.APIKeyID) {
			s.err = fmt.Errorf("duplicate fixture owner in %s", s.name)
			return s
		}
		got = append(got, row.APIKeyID)
		if admin {
			accountOK := row.AccountID == f.normal.ID && row.AccountName == f.normal.Name && row.AttemptCount == 1
			ownerOK := row.APIKeyID == f.keys[0] && row.UserID == f.owners[0] || row.APIKeyID == f.keys[1] && row.UserID == f.owners[1]
			if !accountOK || !ownerOK {
				s.err = fmt.Errorf("incorrect admin view for %s", s.name)
				return s
			}
		} else if row.APIKeyID != f.keys[0] || row.UserID != 0 || row.AdminDetails != (sourcesinflight.AdminDetails{}) {
			s.err = fmt.Errorf("foreign or admin fields in %s", s.name)
			return s
		}
	}
	if s.unavailable && len(got) != 0 {
		s.err = fmt.Errorf("unavailable snapshot had rows for %s", s.name)
	}
	if !s.unavailable && !s.truncated {
		var want []int64
		if active && wantID != "" {
			want = f.keys[:1]
			if admin {
				want = f.keys[:]
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			s.err = fmt.Errorf("wrong result size or owner for %s (term %d)", s.name, term)
		}
	}
	return s
}

type mixedStreamWireKey struct{}

type mixedStreamWire struct {
	data  string
	calls int
}

type mixedStreamUpstream struct{ service.HTTPUpstream }

func (*mixedStreamUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	wire, ok := req.Context().Value(mixedStreamWireKey{}).(*mixedStreamWire)
	if !ok {
		return nil, fmt.Errorf("no synthetic upstream response configured")
	}
	wire.calls++
	return &http.Response{Request: req, StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: io.NopCloser(strings.NewReader(wire.data))}, nil
}

type mixedStreamRecorder struct {
	*httptest.ResponseRecorder
	visible             time.Time
	disconnect, refused bool
}

func (w *mixedStreamRecorder) Write(b []byte) (int, error) {
	if w.disconnect && !w.visible.IsZero() {
		w.refused = true
		return 0, io.ErrClosedPipe
	}
	return w.ResponseRecorder.Write(b)
}

func (w *mixedStreamRecorder) WriteString(s string) (int, error) {
	if w.disconnect && !w.visible.IsZero() {
		w.refused = true
		return 0, io.ErrClosedPipe
	}
	return w.ResponseRecorder.WriteString(s)
}

func (w *mixedStreamRecorder) Flush() {
	w.ResponseRecorder.Flush()
	if w.visible.IsZero() && bytes.Contains(w.Body.Bytes(), []byte(`"delta":"fixture-visible"`)) {
		w.visible = time.Now()
	}
}

func (f *mixedUsageFixture) forward(ctx context.Context, id string, pass bool) mixedSample {
	return f.forwardStream(ctx, id, pass, mixedStreamCase{wire: f.wire})
}

type mixedStreamCase struct {
	kind, wire string
}

func (f *mixedUsageFixture) forwardStream(ctx context.Context, id string, pass bool, sample mixedStreamCase) mixedSample {
	account, mode := f.normal, "normal"
	if pass {
		account, mode = f.passthrough, "passthrough"
	}
	s := mixedSample{name: "forward/" + mode}
	if sample.kind != "" {
		s.name += "/" + sample.kind
	}
	wire := &mixedStreamWire{data: sample.wire}
	ctx = context.WithValue(ctx, mixedStreamWireKey{}, wire)
	ctx = context.WithValue(ctx, ctxkey.ClientRequestID, id)
	l := f.writer.Begin(sourcesinflight.Start{UserID: f.key.UserID, APIKeyID: f.key.ID,
		Model: wireModel, RequestID: "client:" + id, Stream: true})
	if l == nil {
		s.err = fmt.Errorf("cannot observe synthetic stream")
		return s
	}
	defer l.End()
	l.Attempt(account.ID, account.Name)
	trace, timingRecorder := timing.Start(sourcesinflight.WithLease(ctx, l))
	payload := []byte(`{"model":"gpt-5.1","input":"fixture","stream":true}`)
	w := &mixedStreamRecorder{ResponseRecorder: httptest.NewRecorder(), disconnect: sample.kind == "disconnect"}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequestWithContext(trace, http.MethodPost, "/v1/responses", bytes.NewReader(payload))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("api_key", f.key)
	service.SetOpenAIHTTPResponseOwner(c, f.key.UserID, f.key.ID)
	s.started = time.Now()
	timingRecorder.BeginForward(account.ID, s.started, nil)
	result, err := f.gateway.Forward(trace, c, account, payload)
	s.elapsed = time.Since(s.started)
	service.ObserveResponsesForward(trace, timingRecorder, result, err)
	_, streamError := service.GetOpsStreamError(c)
	final := timing.Final{UserID: f.key.UserID, APIKeyID: f.key.ID, AccountID: account.ID, StatusCode: c.Writer.Status(), Stream: true, StreamError: streamError}
	proof := timingRecorder.UsageMessage(trace, final)
	timingRecorder.Finish(trace, final)
	if wire.calls != 1 || w.visible.IsZero() || w.Code != http.StatusOK {
		s.err = fmt.Errorf("expected one accepted upstream stream and a visible text flush")
		return s
	}
	s.visible = w.visible.Sub(s.started)
	body := w.Body.Bytes()
	completions := bytes.Count(body, []byte(`"type":"response.completed"`))
	failures := bytes.Count(body, []byte(`"type":"response.failed"`))
	if sample.kind == "failure" {
		var retry *service.UpstreamFailoverError
		if err == nil || result != nil || proof != nil || completions != 0 || failures != 1 ||
			(errors.As(err, &retry) && (retry.ShouldRetryNextAccount() || retry.RetryableOnSameAccount)) {
			s.err = fmt.Errorf("unmetered failure must end once without completing, retrying or billing")
		}
		return s
	}
	if err != nil {
		s.err = err
		return s
	}
	wantProof := sample.kind == "" || sample.kind == "tool"
	// The conflict fixture preserves the outer event and nested failure on the
	// wire. Verify the failed metering outcome separately after settlement.
	wantCompletions := 1
	if w.disconnect {
		wantCompletions = 0
	}
	if result == nil || (!w.disconnect && result.ClientDisconnect) || w.refused != w.disconnect ||
		completions != wantCompletions || failures != 0 ||
		(sample.kind == "conflict" && !bytes.Contains(body, []byte(`"status":"failed"`))) ||
		result.Usage.InputTokens != 8 || result.Usage.OutputTokens != 4 || (proof != nil) != wantProof ||
		(sample.kind == "tool" && !bytes.Contains(body, []byte(`"type":"response.function_call_arguments.delta"`))) {
		s.err = fmt.Errorf("forward did not preserve the fixture output, usage, terminal proof or single upstream call")
		return s
	}
	done := l.Settle()
	defer done()
	settle := time.Now()
	s.err = f.gateway.RecordUsage(sourcesinflight.WithSettlement(ctx, l), &service.OpenAIRecordUsageInput{
		Result: result, Message: proof, User: f.key.User, APIKey: f.key, Account: account, InboundEndpoint: "/v1/responses"})
	s.settle = time.Since(settle)
	return s
}

type mixedJob func() mixedSample

// An arrival wave releases all jobs at once. The queue metric measures wait
// for a driver worker; database/sql reports real pool waits separately.
func runMixedWave(jobs []mixedJob, parallel int) ([]mixedSample, time.Duration) {
	out := make([]mixedSample, len(jobs))
	slots := make(chan struct{}, parallel)
	start := make(chan struct{})
	var entered time.Time
	var wg sync.WaitGroup
	for i, job := range jobs {
		wg.Go(func() {
			<-start
			slots <- struct{}{}
			queued := time.Since(entered)
			out[i] = job()
			out[i].queue = queued
			<-slots
		})
	}
	entered = time.Now()
	close(start)
	wg.Wait()
	return out, time.Since(entered)
}

func reportMixed(t *testing.T, all []mixedSample, elapsed time.Duration, poolWaitCount int64, poolWait time.Duration) {
	t.Helper()
	names := make(map[string][]mixedSample)
	for _, s := range all {
		names[s.name] = append(names[s.name], s)
	}
	t.Logf("operations=%d wall=%s throughput=%.1f/s db_pool_waits=%d db_pool_wait=%s",
		len(all), elapsed.Round(time.Millisecond), float64(len(all))/elapsed.Seconds(), poolWaitCount, poolWait.Round(time.Microsecond))
	order := make([]string, 0, len(names))
	for name := range names {
		order = append(order, name)
	}
	slices.Sort(order)
	for _, name := range order {
		var latency, queued, visible, settle []time.Duration
		var unavailable, truncated, failed int
		for _, s := range names[name] {
			latency, queued = append(latency, s.elapsed), append(queued, s.queue)
			if s.visible > 0 {
				visible = append(visible, s.visible)
			}
			if s.settle > 0 {
				settle = append(settle, s.settle)
			}
			if s.unavailable {
				unavailable++
			}
			if s.truncated {
				truncated++
			}
			if s.err != nil {
				failed++
				t.Errorf("%s: %v", s.name, s.err)
			}
		}
		slices.Sort(queued)
		t.Logf("%s n=%d latency(p50/p95/p99)=%s queue_p95=%s first_visible(p50/p95/p99)=%s settlement(p50/p95/p99)=%s unavailable=%d truncated=%d failed=%d",
			name, len(latency), mixedQuantiles(latency), mixedQuantile(queued, 95), mixedQuantiles(visible), mixedQuantiles(settle), unavailable, truncated, failed)
	}
}

func mixedQuantiles(values []time.Duration) string {
	if len(values) == 0 {
		return "-"
	}
	slices.Sort(values)
	return fmt.Sprintf("%s/%s/%s", mixedQuantile(values, 50), mixedQuantile(values, 95), mixedQuantile(values, 99))
}

func mixedQuantile(values []time.Duration, pct int) time.Duration {
	return values[(len(values)*pct+99)/100-1].Round(time.Microsecond)
}

// Count forwards whose actual streaming interval overlaps a history or live
// read. Sharing the same wave alone doesn't prove any overlap.
func mixedOverlap(samples []mixedSample, readGroup string) int {
	n := 0
	for _, forward := range samples {
		if !strings.HasPrefix(forward.name, "forward/") || forward.elapsed == 0 {
			continue
		}
		for _, read := range samples {
			if strings.HasPrefix(read.name, readGroup) && read.elapsed > 0 &&
				forward.started.Before(read.started.Add(read.elapsed)) &&
				read.started.Before(forward.started.Add(forward.elapsed)) {
				n++
				break
			}
		}
	}
	return n
}

func TestSourcesUsageCombinedLoad(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	f := newMixedUsageFixture(t, ctx)
	require.Eventually(t, func() bool {
		s := f.liveRead(ctx, true, "missing", 0, false)
		return s.err == nil && !s.unavailable && !s.truncated
	}, 5*time.Second, 25*time.Millisecond)

	for _, scenario := range []struct {
		name                 string
		active               bool
		jobs, workers, waves int
	}{
		{"idle", false, 16, 4, 16},
		{"mixed", true, 16, 4, 16},
		{"burst", true, 64, 20, 4},
	} {
		if scenario.name == "mixed" {
			f.seedLive(t)
			require.Eventually(t, func() bool {
				for term := range mixedTerms {
					s := f.liveRead(ctx, true, "id", term, true)
					if s.err != nil || s.unavailable || s.truncated {
						return false
					}
				}
				return true
			}, 8*time.Second, 25*time.Millisecond)
		}
		t.Run(scenario.name, func(t *testing.T) {
			historical := []struct{ scope, kind string }{
				{"personal", "message"}, {"admin", "message"}, {"restricted", "message"},
				{"personal", "prefix"}, {"admin", "prefix"}, {"personal", "missing"}, {"admin", "missing"},
			}
			live := []string{"id", "prefix", "missing", "sparse"}
			var probes []mixedSample
			for _, probe := range historical {
				probes = append(probes, f.historyRead(ctx, probe.scope, probe.kind, 0))
			}
			for _, probe := range live {
				for _, admin := range []bool{false, true} {
					probes = append(probes, f.liveRead(ctx, admin, probe, 0, scenario.active))
				}
			}
			for _, s := range probes {
				require.NoError(t, s.err, s.name)
				require.False(t, s.unavailable || s.truncated, s.name)
			}

			var all []mixedSample
			var elapsed time.Duration
			var streams int
			before := f.db.Stats()
			for wave := range scenario.waves {
				jobs := make([]mixedJob, 0, scenario.jobs)
				for i := range scenario.jobs {
					term := wave*(scenario.jobs/16) + i/16
					lane := i % 16
					switch {
					case lane < len(historical):
						probe := historical[lane]
						jobs = append(jobs, func() mixedSample { return f.historyRead(ctx, probe.scope, probe.kind, term) })
					case lane <= 14:
						probe, admin := live[(lane-7)/2], lane%2 == 0
						jobs = append(jobs, func() mixedSample { return f.liveRead(ctx, admin, probe, term, scenario.active) })
					case scenario.active:
						// Add both forwarding modes to every mixed arrival wave.
						for _, pass := range []bool{false, true} {
							id := fmt.Sprintf("wire-%s-%d", scenario.name, streams)
							streams++
							jobs = append(jobs, func() mixedSample { return f.forward(ctx, id, pass) })
						}
					}
				}
				samples, duration := runMixedWave(jobs, scenario.workers)
				all, elapsed = append(all, samples...), elapsed+duration
			}
			after := f.db.Stats()
			reportMixed(t, all, elapsed, after.WaitCount-before.WaitCount, after.WaitDuration-before.WaitDuration)
			if scenario.active {
				historyOverlap, liveOverlap := mixedOverlap(all, "history/"), mixedOverlap(all, "live/")
				require.Positive(t, historyOverlap, "fixture did not run forwarding and history reads together")
				require.Positive(t, liveOverlap, "fixture did not run forwarding and live reads together")
				t.Logf("forward_overlap_with_history=%d forward_overlap_with_live=%d", historyOverlap, liveOverlap)
			}
			f.verifyBilling(t, ctx, scenario.name, streams)
		})
	}
	t.Run("stream-edges", func(t *testing.T) { f.checkStreamEdges(t, ctx) })
	t.Run("redis-recovery", func(t *testing.T) { f.checkCacheRecovery(t, ctx) })
}

// Keep the success-only baseline intact. Exercise each boundary in parallel
// with fresh historical and live lookups, measuring actual overlap.
func (f *mixedUsageFixture) checkStreamEdges(t *testing.T, ctx context.Context) {
	t.Helper()
	deltas, terminal, ok := strings.Cut(f.wire, "event: response.completed\n")
	require.True(t, ok)
	const call = `{"type":"function_call","name":"sample","call_id":"call_mixed","arguments":"{}","status":"completed"}`
	const tool = `data: {"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","name":"sample","call_id":"call_mixed"}}` + "\n\n" +
		`data: {"type":"response.function_call_arguments.delta","output_index":1,"delta":"{}"}` + "\n\n" +
		`data: {"type":"response.output_item.done","output_index":1,"item":` + call + "}\n\n"
	cases := []mixedStreamCase{
		{"failure", deltas + `data: {"type":"response.failed","response":{"status":"failed","error":{"message":"fixture failure"}}}` + "\n\n"},
		{"disconnect", f.wire},
		{"tool", deltas + tool + "event: response.completed\n" + strings.Replace(terminal, `],"usage":`, `,`+call+`],"usage":`, 1)},
		{"conflict", strings.Replace(f.wire, `"status":"completed"`, `"status":"failed"`, 1)},
	}
	for _, sample := range cases {
		t.Run(sample.kind, func(t *testing.T) {
			var all []mixedSample
			var elapsed time.Duration
			before := f.db.Stats()
			const waves = 8
			for i := range waves {
				jobs := []mixedJob{
					func() mixedSample { return f.historyRead(ctx, "personal", "message", i) },
					func() mixedSample { return f.historyRead(ctx, "admin", "prefix", i) },
					func() mixedSample { return f.liveRead(ctx, false, "id", i, true) },
					func() mixedSample { return f.liveRead(ctx, true, "sparse", i, true) },
				}
				for j, pass := range []bool{false, true} {
					id := fmt.Sprintf("edge-%s-%d-%d", sample.kind, i, j)
					jobs = append(jobs, func() mixedSample { return f.forwardStream(ctx, id, pass, sample) })
				}
				batch, duration := runMixedWave(jobs, len(jobs))
				all, elapsed = append(all, batch...), elapsed+duration
			}
			after := f.db.Stats()
			reportMixed(t, all, elapsed, after.WaitCount-before.WaitCount, after.WaitDuration-before.WaitDuration)
			require.Positive(t, mixedOverlap(all, "history/"))
			require.Positive(t, mixedOverlap(all, "live/"))
			f.verifyEdgeBilling(t, ctx, sample.kind, waves)
		})
	}
}

func (f *mixedUsageFixture) verifyEdgeBilling(t *testing.T, ctx context.Context, kind string, waves int) {
	t.Helper()
	for j, account := range []*service.Account{f.normal, f.passthrough} {
		var logs, claims, verified int
		var digest *string
		if kind == "tool" {
			digest = new(timing.MessageIDDigest("msg_mixed_stream"))
		}
		reason, terminal := "completed", "response.completed"
		if kind == "conflict" {
			reason, terminal = "failed", "response.failed"
		}
		require.NoError(t, f.db.QueryRowContext(ctx, `
			WITH expected AS (
				SELECT 'client:edge-' || $1::text || '-' || i || '-' || $2::text AS request_id
				FROM generate_series(0, $3::int - 1) AS i
			)
			SELECT count(u.id), count(d.request_id), count(*) FILTER (WHERE
				u.user_id=$5 AND u.account_id=$6 AND u.input_tokens=8 AND u.output_tokens=4 AND u.actual_cost>0
				AND u.message_digest_checked AND u.message_id_digest IS NOT DISTINCT FROM $7::text
				AND e.basis->'stream_usage' @> jsonb_build_object('protocol','responses','terminal_usage',true,
					'terminal_event',$8::text,'end_reason',$9::text,'downstream_aborted',$10::boolean))
			FROM expected x
			LEFT JOIN usage_logs u ON u.api_key_id=$4 AND u.request_id=x.request_id
			LEFT JOIN usage_billing_dedup d ON d.api_key_id=$4 AND d.request_id=x.request_id
			LEFT JOIN sources_usage_evidence e ON e.event_id=sha256(convert_to(u.api_key_id::text || ':' || u.request_id,'UTF8'))
			`, kind, fmt.Sprint(j), waves, f.key.ID, f.key.UserID, account.ID,
			digest, terminal, reason, kind == "disconnect").Scan(&logs, &claims, &verified))
		want := waves
		if kind == "failure" {
			want = 0
		}
		require.Equal(t, want, logs)
		require.Equal(t, want, claims)
		require.Equal(t, want, verified)
	}
}

func (f *mixedUsageFixture) checkCacheRecovery(t *testing.T, ctx context.Context) {
	t.Helper()
	filter, ok := sourcesinflight.Parse("request_id="+mixedID(0), f.owners[0], false)
	require.True(t, ok)
	var live string
	require.Eventually(t, func() bool {
		s := f.reader.List(ctx, filter)
		if !s.Available || s.Truncated || len(s.Items) != 1 {
			return false
		}
		live = s.Items[0].LiveID
		return live != ""
	}, 5*time.Second, 25*time.Millisecond)
	// Stall only the disposable Redis server. Production read, lease and
	// settlement budgets are left in place.
	began := time.Now()
	require.NoError(t, f.cache.Do(ctx, "CLIENT", "PAUSE", 1500, "ALL").Err())
	jobs := []mixedJob{
		func() mixedSample { return f.liveRead(ctx, false, "id", 0, true) },
		func() mixedSample { return f.historyRead(ctx, "personal", "message", 0) },
		func() mixedSample { return f.forward(ctx, "wire-redis-recovery-0", false) },
		func() mixedSample { return f.forward(ctx, "wire-redis-recovery-1", true) },
	}
	samples, _ := runMixedWave(jobs, len(jobs))
	for _, s := range samples {
		require.NoError(t, s.err, s.name)
	}
	require.True(t, samples[0].unavailable, "a paused cache must not appear to have an empty complete snapshot")
	require.False(t, samples[1].unavailable, "the PostgreSQL history read must remain available")
	f.verifyBilling(t, ctx, "redis-recovery", 2)
	require.Eventually(t, func() bool {
		s := f.reader.List(ctx, filter)
		return s.Available && !s.Truncated && len(s.Items) == 1 && s.Items[0].LiveID == live &&
			s.Items[0].APIKeyID == f.keys[0] && s.Items[0].AdminDetails == (sourcesinflight.AdminDetails{})
	}, 8*time.Second, 25*time.Millisecond)
	t.Logf("redis_unavailable_read=%s redis_snapshot_recovered_by=%s",
		samples[0].elapsed, time.Since(began))
}

func (f *mixedUsageFixture) verifyBilling(t *testing.T, ctx context.Context, scenario string, streams int) {
	t.Helper()
	prefix := "client:wire-" + scenario + "-%"
	var normal, pass, valid, claims int
	require.NoError(t, f.db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE account_id=$4),
		count(*) FILTER (WHERE account_id=$5),
		count(*) FILTER (WHERE message_id_digest=$3 AND message_digest_checked AND input_tokens=8 AND output_tokens=4 AND actual_cost>0)
		FROM usage_logs WHERE request_id LIKE $1 AND api_key_id=$2`,
		prefix, f.key.ID, timing.MessageIDDigest("msg_mixed_stream"), f.normal.ID, f.passthrough.ID).Scan(&normal, &pass, &valid))
	require.NoError(t, f.db.QueryRowContext(ctx, `SELECT count(*) FROM usage_billing_dedup
		WHERE request_id LIKE $1 AND api_key_id=$2`, prefix, f.key.ID).Scan(&claims))
	require.Equal(t, streams/2, normal, "ordinary streams must all be recorded exactly once")
	require.Equal(t, streams/2, pass, "passthrough streams must all be recorded exactly once")
	require.Equal(t, streams, valid, "stream rows must contain usable message evidence, tokens and cost")
	require.Equal(t, streams, claims, "each synthetic stream must have exactly one billing claim")
	var evidence int
	require.NoError(t, f.db.QueryRowContext(ctx, `SELECT count(*) FROM sources_usage_evidence e JOIN usage_logs u
		ON e.event_id = sha256(convert_to(u.api_key_id::text || ':' || u.request_id,'UTF8'))
		WHERE u.request_id LIKE $1 AND u.api_key_id=$2 AND
		e.basis @> '{"input_tokens":8,"output_tokens":4,"stream_usage":{"protocol":"responses","terminal_usage":true,
		"terminal_event":"response.completed","end_reason":"completed","downstream_aborted":false}}'`, prefix, f.key.ID).Scan(&evidence))
	require.Equal(t, streams, evidence, "terminal and metering evidence must agree with the committed usage")
}
