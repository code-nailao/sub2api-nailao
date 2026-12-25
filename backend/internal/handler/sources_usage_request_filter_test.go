package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestPersonalUsageRequestFilter(t *testing.T) {
	repo := &userUsageRepoCapture{listRows: []service.UsageLog{{
		RequestID: "client:msg_test", UpstreamRequestID: new("private-upstream"),
	}}}
	router := newUserUsageRequestTypeTestRouter(repo)
	for _, q := range []string{"request_id=msg_test", "request_prefix=msg_test"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/usage?"+q+"&user_id=777&model=fixture&group_id=8&page=2&start_date=2025-11-01&end_date=2025-11-07&timezone=America%2FNew_York", nil))
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, int64(42), repo.listFilters.UserID)
		require.Equal(t, int64(8), repo.listFilters.GroupID)
		require.Equal(t, "fixture", repo.listFilters.Model)
		require.Equal(t, 2, repo.listParams.Page)
		require.Empty(t, repo.listFilters.RequestLookup)
		require.Zero(t, repo.listFilters.UsageLogID)
		if strings.HasPrefix(q, "request_id=") {
			require.Equal(t, "msg_test", repo.listFilters.PersonalRequestID)
		} else {
			require.Equal(t, "msg_test", repo.listFilters.RequestPrefix)
		}
		require.Contains(t, rec.Body.String(), "client:msg_test")
		require.NotContains(t, rec.Body.String(), "upstream_request_id")
		require.NotContains(t, rec.Body.String(), "private-upstream")
	}
}

func TestPersonalUsageRequestFilterRejectsInvalid(t *testing.T) {
	const dates = "&start_date=2025-01-01&end_date=2025-01-02"
	for _, q := range []string{
		"request_lookup=fixture", "usage_log_id=1", "upstream_request_id=fixture",
		"request_id", "request_id=client:", "request_id=sk-fake", "request_id=%ZZ",
		"request_id=a&request_id=b", "request_id=" + strings.Repeat("x", 129),
		"request_prefix=msg_test", "request_prefix=client:short" + dates,
		"request_prefix=msg_test%25" + dates, "request_prefix=msg_test%5C" + dates,
		"request_prefix=msg_test&request_id=msg_test" + dates,
		"request_prefix=msg_test&request_prefix=msg_test" + dates,
		"request_prefix=msg_test&start_date=2025-01-02&end_date=2025-01-01",
		"request_prefix=msg_test&start_date=2025-01-01&end_date=2025-01-08",
	} {
		repo := &userUsageRepoCapture{}
		rec := httptest.NewRecorder()
		newUserUsageRequestTypeTestRouter(repo).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/usage?"+q, nil))
		require.Equal(t, http.StatusBadRequest, rec.Code, q)
		require.Zero(t, repo.listParams.Page)
	}
}
