package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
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
			require.Contains(t, rec.Body.String(), `"request_match_coverage":"usage"`)
		} else {
			require.Equal(t, "msg_test", repo.listFilters.RequestPrefix)
			require.NotContains(t, rec.Body.String(), "request_match_coverage")
		}
		require.Contains(t, rec.Body.String(), "client:msg_test")
		require.Contains(t, rec.Body.String(), `"request_match":"client"`)
		require.NotContains(t, rec.Body.String(), "upstream_request_id")
		require.NotContains(t, rec.Body.String(), "private-upstream")
	}
}

func TestPersonalUsageRequestFilterRejectsInvalid(t *testing.T) {
	const dates = "&start_date=2025-01-01&end_date=2025-01-02"
	for _, q := range []string{
		"request_lookup=fixture", "usage_log_id=1", "upstream_request_id=fixture",
		"message_id_digest=fixture", "request_match_coverage=usage", "message_id=fixture", "response_id=fixture", "client_request_id=fixture", "request_match=gateway",
		"request_id=fixture&account_id=2", "request_id=fixture&api_key_id=0",
		"request_id=fixture&api_key_id=1&api_key_id=2", "request_id=fixture&model=x&model=y",
		"request_id=fixture&group_id=-1", "request_id=fixture&start_date=&start_date=2025-01-01",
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

func TestPersonalUsageAliasesAreOwnerScopedAndRedacted(t *testing.T) {
	repo := &userUsageRepoCapture{listRows: []service.UsageLog{{
		ID: 4, UserID: 42, APIKeyID: 5, RequestID: "client:stored", UpstreamRequestID: new("private-upstream"),
		APIKey: &service.APIKey{ID: 5, Name: "visible-label", Key: "private-credential"},
	}}}
	h := NewUsageHandler(service.NewUsageService(repo, nil, nil, nil), nil, nil, nil, nil)
	calls := 0
	h.resolveRequestAliases = func(ctx context.Context, f usagestats.UsageLogFilters) (usagestats.RequestAliases, error) {
		calls++
		require.EqualValues(t, 42, f.UserID)
		require.Empty(t, f.RequestLookup)
		_, bounded := ctx.Deadline()
		require.True(t, bounded)
		switch f.PersonalRequestID {
		case "over-broad":
			return nil, usagestats.ErrRequestTooBroad
		case "unavailable":
			return nil, errors.New("private-error")
		}
		return usagestats.RequestAliases{4: "gateway"}, nil
	}
	router := gin.New()
	router.GET("/usage", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
		h.List(c)
	})
	for _, tt := range []struct {
		q      string
		status int
	}{
		{"request_id=over-broad", 400}, {"request_id=fixture&user_id=8&group_id=7&model=sample&page=2", 200},
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/usage?"+tt.q, nil))
		require.Equal(t, tt.status, rec.Code)
		require.NotContains(t, rec.Body.String(), "private-")
		require.NotContains(t, rec.Body.String(), "upstream_request_id")
		if tt.status != 200 {
			require.Zero(t, repo.listParams.Page)
			continue
		}
		require.EqualValues(t, 42, repo.listFilters.UserID)
		require.EqualValues(t, 7, repo.listFilters.GroupID)
		require.Equal(t, "sample", repo.listFilters.Model)
		require.Equal(t, 2, repo.listParams.Page)
		require.Equal(t, "gateway", repo.listFilters.RequestAliases[4])
		require.Contains(t, rec.Body.String(), `"request_match":"gateway"`)
		require.Contains(t, rec.Body.String(), "visible-label")
	}
	repo.listRows[0].RequestID = "client:unavailable"
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/usage?request_id=unavailable", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"request_match_incomplete":true`)
	require.Contains(t, rec.Body.String(), `"request_match":"client"`)
	require.NotContains(t, rec.Body.String(), "private-")
	require.NotContains(t, rec.Body.String(), "request_match_revision")
	repo.listRows = nil
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/usage?request_id=unavailable", nil))
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Equal(t, 4, calls)
}
