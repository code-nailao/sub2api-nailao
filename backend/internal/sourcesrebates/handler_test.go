package sourcesrebates

import (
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

func request(h *Handler, id int64, method, query string) *httptest.ResponseRecorder {
	router := gin.New()
	user := router.Group("/user", func(c *gin.Context) {
		if id != 0 {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: id})
		}
		if method == "api_key" {
			c.Set(string(middleware.ContextKeyAPIKey), true)
		} else {
			c.Set("auth_method", method)
		}
	})
	h.Register(user)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/user/aff/records?"+query, nil))
	return w
}

func TestRecordsRequireConsoleUser(t *testing.T) {
	for _, id := range []int64{0, -1} {
		require.Equal(t, http.StatusUnauthorized, request(New(nil), id, "", "").Code)
	}
	require.Equal(t, http.StatusForbidden, request(New(nil), 1, "admin_api_key", "").Code)
	require.Equal(t, http.StatusForbidden, request(New(nil), 1, "api_key", "").Code)
}

func TestRejectInvalidFiltersBeforeReading(t *testing.T) {
	for _, q := range []string{
		"user_id=2", "inviter_id=2", "source_user_id=-1", "source_user_id=0", "source_user_id=",
		"source_user_id=3&source_user_id=4", "source_user_id=invalid", "source_type=redeem",
		"status=refunded", "start_at=invalid", "end_at=2026-02-29", "timezone=invalid",
		"start_at=2026-10-02&end_at=2026-10-01",
		"page=0", "page_size=1001", "page_size=-1", "page=x", "start_at=0000-01-01",
	} {
		require.Equal(t, http.StatusBadRequest, request(New(nil), 1, "", q).Code, q)
	}
}

func TestFiltersUseLocalCalendarDays(t *testing.T) {
	for day, hours := range map[string]int{"2026-03-08": 23, "2026-11-01": 25} {
		f, ok := parseFilter("timezone=America/New_York&start_at=" + day + "&end_at=" + day)
		require.True(t, ok)
		require.Equal(t, time.Duration(hours)*time.Hour, f.end.Sub(*f.start))
	}
}

func TestRecordsUseSubjectAndMaskPrivateFields(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	h := New(db)
	rows := sqlmock.NewRows([]string{"total", "created_at", "amount", "source_type", "status", "frozen_until", "email", "username"}).
		AddRow(2, time.Unix(0, 0).UTC(), "0.00000001", "unknown", "credited", nil, "aPRIVATE@bPRIVATE.invalid", "名PRIVATE")
	mock.ExpectQuery("WITH entries").WithArgs(1, 2, nil, nil, "credited", "unknown", 1, 1).WillReturnRows(rows)
	w := request(h, 1, "jwt", "source_user_id=2&status=credited&source_type=unknown&page=2&page_size=1")
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	require.JSONEq(t, `{"code":0,"message":"success","data":{"total":2,"page":2,"page_size":1,"pages":2,
		"items":[{"created_at":"1970-01-01T00:00:00Z","amount":"0.00000001","source_type":"unknown",
		"status":"credited","invitee_email":"a***@b***.invalid","invitee_username":"名***"}]}}`, w.Body.String())
	mock.ExpectQuery("WITH entries").WithArgs(1, nil, nil, nil, "", "", 20, 0).WillReturnError(errors.New("PRIVATE"))
	w = request(h, 1, "", "")
	require.Equal(t, http.StatusInternalServerError, w.Code)
	require.NotContains(t, w.Body.String(), "PRIVATE")
	require.NoError(t, mock.ExpectationsWereMet())
}
