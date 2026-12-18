package sourcesdiagnostics

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const path = "/api/v1/admin/connections"

func router(h *Handler, role string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	g := gin.New()
	admin := g.Group("/api/v1/admin", func(c *gin.Context) {
		if role != "" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
			c.Set(string(middleware.ContextKeyUserRole), role)
		}
	})
	h.Register(admin)
	return g
}

func request(g http.Handler, method, url string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	g.ServeHTTP(w, httptest.NewRequest(method, url, nil))
	return w
}

func TestAdminReads(t *testing.T) {
	h := New(nil)
	for _, suffix := range []string{"", "/t1"} {
		for _, tt := range []struct {
			role string
			code int
		}{{"", 401}, {domain.RoleUser, 403}, {domain.RoleAdmin, 503}} {
			g := router(h, tt.role)
			w := request(g, "GET", path+suffix)
			require.Equal(t, tt.code, w.Code)
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			require.Equal(t, 404, request(g, "POST", path+suffix).Code)
			require.Equal(t, 404, request(g, "GET", "/api/v1/connections"+suffix).Code)
		}
	}
}

func TestFilterValidation(t *testing.T) {
	g := router(New(nil), domain.RoleAdmin)
	for _, s := range []string{"/0", "/e0", "/z1", "/u-1", "/t01", "/t9223372036854775808", "/t1?hours=1",
		"?page=0", "?page=21", "?page_size=51", "?page_size=-1", "?hours=169", "?hours=0", "?account_id=0",
		"?account_id=1&account_id=2", "?account_id=oops", "?zero_output=1", "?errors_only=off",
		"?request_id=", "?request_id=client:sk-PRIVATE", "?request_id=abc%0Axyz", "?request_id=" + strings.Repeat("a", 129),
		"?upstream_request_id=bad%40id", "?request_id=a&upstream_request_id=b", "?request_id=%", "?user_id=1"} {
		w := request(g, "GET", path+s)
		require.Equal(t, http.StatusBadRequest, w.Code, s)
		require.NotContains(t, w.Body.String(), "PRIVATE")
	}
	f, ok := parseFilter("request_id=local:fixture&timezone=UTC&zero_output=true&errors_only=false", "")
	require.True(t, ok)
	require.Equal(t, filter{request: "local:fixture", hours: 168, page: 1, size: 20, zero: true}, f)
	f, ok = parseFilter("hours=1&page_size=50&page=20&upstream_request_id=fixture&account_id=3&errors_only=true", "")
	require.True(t, ok)
	require.Equal(t, filter{hours: 1, page: 20, size: 50, upstream: "fixture", account: 3, errors: true}, f)
}

func TestDatabaseErrorsArePrivate(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		mock.ExpectClose()
		require.NoError(t, db.Close())
	})
	h := New(db)
	defer h.Stop()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT row_to_json").WillReturnError(errors.New("PRIVATE"))
	mock.ExpectRollback()
	w := request(router(h, domain.RoleAdmin), "GET", path)
	require.Equal(t, 503, w.Code)
	require.NotContains(t, w.Body.String(), "PRIVATE")
	require.NoError(t, mock.ExpectationsWereMet())
	for i := 0; i < cap(h.queries); i++ {
		h.queries <- struct{}{}
	}
	require.Equal(t, 503, request(router(h, domain.RoleAdmin), "GET", path).Code)
}

func TestBoundedQueueAndShutdown(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		mock.ExpectClose()
		require.NoError(t, db.Close())
	})
	h := &Handler{db: db, queue: make(chan timing.Snapshot, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	h.unregister = timing.Register(h.enqueue)
	ctx, rec := timing.Start(ctx)
	require.NotNil(t, rec)
	rec.Finish(ctx, timing.Final{APIKeyID: 1, StatusCode: 200})
	h.offer(timing.Snapshot{APIKeyID: 1})
	require.Equal(t, uint64(1), h.dropped.Load())
	require.Len(t, h.queue, 1)
	mock.ExpectExec("INSERT INTO sources_request_timings").WillReturnResult(sqlmock.NewResult(1, 1))
	h.workers.Go(h.writeLoop)
	h.Stop()
	h.Stop()
	h.offer(timing.Snapshot{APIKeyID: 1})
	_, after := timing.Start(context.Background())
	require.Nil(t, after)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestConcurrentStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	h := &Handler{queue: make(chan timing.Snapshot, queueSize), cancel: cancel, unregister: func() {}}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 512 {
				h.offer(timing.Snapshot{APIKeyID: 1})
			}
		})
	}
	wg.Go(h.Stop)
	wg.Go(h.Stop)
	wg.Wait()
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.Equal(t, 4096, len(h.queue)+int(h.dropped.Load()))
}

func TestCorrelationScope(t *testing.T) {
	for _, tt := range []struct {
		key, account int64
		client       string
		joined       bool
	}{
		{1, 1, "shared", true}, {2, 1, "shared", false}, {1, 2, "shared", false}, {0, 1, "shared", false}, {1, 1, "", false},
	} {
		obs := &record{source: trace, ID: 1, seed: true, Snapshot: timing.Snapshot{APIKeyID: tt.key, AccountID: tt.account, ClientRequestID: tt.client}}
		bill := &record{source: usage, ID: 2, Snapshot: timing.Snapshot{APIKeyID: 1, AccountID: 1, UsageRequestID: "client:shared"}, ActualCost: new("0")}
		r := reader{f: filter{detail: "t1"}, rows: map[string]*record{"t1": obs, "u2": bill}}
		data, err := r.render()
		require.NoError(t, err)
		view, ok := data.(detail)
		require.True(t, ok)
		require.Equal(t, tt.joined, view.Cost != nil)
		duplicate := *obs
		duplicate.ID = 3
		duplicate.seed = false
		r.rows["t3"] = &duplicate
		data, err = r.render()
		require.NoError(t, err)
		view, ok = data.(detail)
		require.True(t, ok)
		require.Nil(t, view.Cost)
	}
}

func TestQueryTimeout(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	// Context expiry can let the driver roll the transaction back on a separate goroutine.
	defer func() { _ = db.Close() }()
	h := New(db)
	defer h.Stop()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT row_to_json").WillDelayFor(time.Second).WillReturnError(sql.ErrNoRows)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = h.read(ctx, filter{hours: 1, page: 1, size: 1})
	require.Error(t, err)
	require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
}

func TestSamplingBudgets(t *testing.T) {
	var b sampler
	epoch := time.Unix(1000, 0)
	admit := func(s timing.Snapshot, now time.Time) int {
		n := 0
		for range 10000 {
			if b.allow(&s, now) {
				n++
			}
		}
		return n
	}
	normal := timing.Snapshot{Outcome: timing.Completed, StatusCode: 200}
	retry := timing.Snapshot{Outcome: timing.Completed, StatusCode: 200, AttemptCount: 2}
	empty := timing.Snapshot{Outcome: timing.Completed, StatusCode: 200, ZeroOutput: new(true)}
	// Independent budgets leave space even when ordinary traffic and errors spike.
	require.Equal(t, 6, admit(normal, epoch))
	require.Equal(t, 12, admit(retry, epoch))
	require.Equal(t, 12, admit(empty, epoch))
	require.Equal(t, 0, admit(normal, epoch.Add(5*time.Second)))
	require.Equal(t, 1, admit(timing.Snapshot{StatusCode: 503}, epoch.Add(5*time.Second)))
	require.Equal(t, 1, admit(empty, epoch.Add(5*time.Second)))
	require.Equal(t, 1, admit(normal, epoch.Add(10*time.Second)))
	require.Equal(t, 6, admit(normal, epoch.Add(time.Hour)))
	for _, s := range []timing.Snapshot{{Outcome: timing.Canceled}, {Outcome: timing.Failed}, {Outcome: timing.Incomplete}} {
		require.True(t, b.allow(&s, epoch.Add(time.Hour)))
	}
	var low sampler
	for i := range 100 {
		require.True(t, low.allow(&normal, epoch.Add(time.Duration(i)*10*time.Second)))
	}
}

func TestSamplingUnderConcurrentLoad(t *testing.T) {
	var b sampler
	var wg sync.WaitGroup
	now := time.Now()
	accepted := make(chan struct{}, 64)
	for range 16 {
		wg.Go(func() {
			s := timing.Snapshot{Outcome: timing.Completed, ZeroOutput: new(true)}
			for range 1024 {
				if b.allow(&s, now) {
					select {
					case accepted <- struct{}{}:
					default:
					}
				}
			}
		})
	}
	wg.Wait()
	require.Len(t, accepted, 12)
}

func BenchmarkSaturatedSampling(b *testing.B) {
	h := &Handler{queue: make(chan timing.Snapshot, queueSize)}
	s := timing.Snapshot{APIKeyID: 1, Outcome: timing.Completed, StatusCode: 200}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			h.enqueue(s)
		}
	})
}
