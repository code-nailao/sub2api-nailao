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
	for _, suffix := range []string{"", "/t1", "/collection"} {
		for _, tt := range []struct {
			role string
			code int
		}{{"", 401}, {domain.RoleUser, 403}, {domain.RoleAdmin, 503}} {
			g := router(h, tt.role)
			w := request(g, "GET", path+suffix)
			require.Equal(t, tt.code, w.Code)
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			require.Equal(t, 404, request(g, "POST", path+suffix).Code)
			if suffix == "/collection" {
				require.Equal(t, tt.code, request(g, "PUT", path+suffix).Code)
			}
			require.Equal(t, 404, request(g, "GET", "/api/v1/connections"+suffix).Code)
		}
	}
}

func TestFilterValidation(t *testing.T) {
	g := router(New(nil), domain.RoleAdmin)
	for _, s := range []string{"/0", "/e0", "/z1", "/u-1", "/t01", "/t9223372036854775808", "/t1?hours=1",
		"?page=0", "?page=21", "?page_size=51", "?page_size=-1", "?hours=169", "?hours=0", "?account_id=0",
		"?account_id=1&account_id=2", "?account_id=oops", "?slow_only=1", "?sampled_only=on", "?zero_output=1", "?errors_only=off",
		"?group_id=0", "?group_id=-1", "?group_id=1.5", "?group_id=", "?group_id=9223372036854775808", "?group_id=1&group_id=2", "/t1?group_id=1",
		"?request_id=", "?request_id=client:sk-PRIVATE", "?request_id=abc%0Axyz", "?request_id=" + strings.Repeat("a", 129),
		"?upstream_request_id=bad%40id", "?request_id=a&upstream_request_id=b", "?request_id=%", "?user_id=1"} {
		w := request(g, "GET", path+s)
		require.Equal(t, http.StatusBadRequest, w.Code, s)
		require.NotContains(t, w.Body.String(), "PRIVATE")
	}
	f, ok := parseFilter("request_id=local:fixture&timezone=UTC&zero_output=true&errors_only=false", "")
	require.True(t, ok)
	require.Equal(t, filter{request: "local:fixture", hours: 168, page: 1, size: 20, zero: true}, f)
	f, ok = parseFilter("hours=1&page_size=50&page=20&upstream_request_id=fixture&account_id=3&group_id=4&errors_only=true", "")
	require.True(t, ok)
	require.Equal(t, filter{hours: 1, page: 20, size: 50, upstream: "fixture", account: 3, group: 4, errors: true}, f)
}

func TestDatabaseErrorsArePrivate(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		mock.ExpectClose()
		require.NoError(t, db.Close())
	})
	mock.ExpectQuery("SELECT version").WillReturnError(sql.ErrNoRows)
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
	h := &Handler{db: db, queue: make(chan sample, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	h.publish(testPolicy())
	h.cancel = cancel
	h.unregister = timing.Register(h.enqueue)
	ctx, rec := timing.Start(ctx)
	require.NotNil(t, rec)
	rec.Finish(ctx, timing.Final{APIKeyID: 1, StatusCode: 200})
	h.offer(sample{Snapshot: timing.Snapshot{APIKeyID: 1}})
	require.Equal(t, int64(1), h.metrics.queueDropped.Load())
	require.Len(t, h.queue, 1)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT lanes").WillReturnRows(sqlmock.NewRows([]string{"lanes", "now", "retention_hours", "capacity"}).AddRow("{}", time.Now(), 24, 500000))
	mock.ExpectQuery("WITH incoming").WillReturnRows(sqlmock.NewRows([]string{"replaced"}).AddRow(0))
	mock.ExpectCommit()
	mock.ExpectExec("WITH stale").WithArgs(0, 0, 1, 0, 1, 0, 0).WillReturnResult(sqlmock.NewResult(1, 1))
	h.workers.Go(h.writeLoop)
	h.Stop()
	h.Stop()
	h.offer(sample{Snapshot: timing.Snapshot{APIKeyID: 1}})
	_, after := timing.Start(context.Background())
	require.Nil(t, after)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestConcurrentStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	h := &Handler{queue: make(chan sample, queueSize), cancel: cancel, unregister: func() {}}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 512 {
				h.offer(sample{Snapshot: timing.Snapshot{APIKeyID: 1}})
			}
		})
	}
	wg.Go(h.Stop)
	wg.Go(h.Stop)
	wg.Wait()
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.Equal(t, 4096, len(h.queue)+int(h.metrics.queueDropped.Load()))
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

func TestPageNamesOneBatch(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectBegin()
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	r := reader{tx: tx}
	items := []item{
		{Account: new(int64(1)), GroupID: new(int64(1))},
		{Account: new(int64(1)), GroupID: new(int64(2))},
		{Account: new(int64(3)), GroupID: new(int64(1))},
		{},
	}
	mock.ExpectQuery("SELECT true, id, name FROM accounts").
		WithArgs("{1,3}", "{1,2}").
		WillReturnRows(sqlmock.NewRows([]string{"account", "id", "name"}).
			AddRow(true, 1, "Fixture Account").AddRow(false, 1, "Fixture Group"))
	require.NoError(t, r.loadPageNames(ctx, items))
	require.Equal(t, new("Fixture Account"), items[0].AccountName)
	require.Equal(t, new("Fixture Account"), items[1].AccountName)
	require.Nil(t, items[2].AccountName)
	require.Equal(t, new("Fixture Group"), items[0].GroupName)
	require.Equal(t, new("Fixture Group"), items[2].GroupName)
	require.Nil(t, items[1].GroupName)
	require.Equal(t, item{}, items[3])
	mock.ExpectRollback()
	require.NoError(t, tx.Rollback())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestQueryTimeout(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	// Context expiry can let the driver roll the transaction back on a separate goroutine.
	defer func() { _ = db.Close() }()
	mock.ExpectQuery("SELECT version").WillReturnError(sql.ErrNoRows)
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
