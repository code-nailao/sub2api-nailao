package sourcesbilling

import (
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func call(db *sql.DB, uid int64, method, query string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	group := r.Group("/api/v1", func(c *gin.Context) {
		if uid != 0 {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: uid})
		}
	})
	New(db).Register(group)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/billing?"+query, nil))
	return w
}

func TestOnlyAuthenticatedReads(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	New(nil).Register(r.Group("", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
		c.Set("auth_method", "api_key")
	}))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/billing", nil))
	require.Equal(t, http.StatusForbidden, w.Code)

	for _, uid := range []int64{-1, 0} {
		res := call(nil, uid, "GET", "user_id=1")
		require.Equal(t, http.StatusUnauthorized, res.Code)
		require.Equal(t, "private, no-store", res.Header().Get("Cache-Control"))
	}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		require.Equal(t, http.StatusNotFound, call(nil, 1, method, "").Code)
	}
	for _, q := range []string{"user_id=2", "page=0", "page=-1", "page=2147483648", "page_size=0", "page_size=101",
		"page_size=2.5", "type=usage&type=refund", "type=unknown", "direction=debit", "timezone=Local", "timezone=Invalid/Zone",
		"start_date=2024-01-01", "end_date=2024-01-01", "start_date=2023-02-29&end_date=2023-03-01",
		"start_date=2024-01-01&end_date=2025-01-01", "start_date=2024-01-02&end_date=2024-01-01"} {
		res := call(nil, 1, "GET", q)
		require.Equal(t, http.StatusBadRequest, res.Code, q)
		require.Contains(t, res.Body.String(), "BILLING_INVALID_FILTER")
	}
}

func TestCalendarRange(t *testing.T) {
	now := time.Date(2024, 3, 31, 17, 0, 0, 0, time.UTC)
	q, ok := parseQuery("timezone=Asia/Shanghai&type=all&direction=all", now)
	require.True(t, ok)
	require.Equal(t, "2024-03-03", q.start.Format(time.DateOnly))
	require.Equal(t, "2024-04-02", q.end.Format(time.DateOnly))
	require.Equal(t, 1, q.page)
	require.Equal(t, 20, q.size)
	for _, test := range []struct {
		day   string
		hours time.Duration
	}{{"2024-03-10", 23}, {"2024-11-03", 25}} {
		q, ok := parseQuery("timezone=America/New_York&start_date="+test.day+"&end_date="+test.day, now)
		require.True(t, ok)
		require.Equal(t, test.hours*time.Hour, q.end.Sub(q.start))
	}
	_, ok = parseQuery("start_date=2024-01-01&end_date=2024-12-31&page_size=100", now)
	require.True(t, ok)
}

func TestReadFailureDoesNotExposeDiagnostics(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectBegin()
	mock.ExpectQuery("WITH redemptions").WillReturnError(errors.New("hidden diagnostics"))
	mock.ExpectRollback()
	res := call(db, 1, "GET", "direction=income")
	require.Equal(t, http.StatusInternalServerError, res.Code)
	require.NotContains(t, res.Body.String(), "hidden")
	require.Contains(t, res.Body.String(), "BILLING_UNAVAILABLE")
	require.NoError(t, mock.ExpectationsWereMet())
}
