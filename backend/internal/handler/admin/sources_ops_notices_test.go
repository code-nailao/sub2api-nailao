package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestNoticeWritesAllUseStepUpAndReadsDoNot(t *testing.T) {
	router := gin.New()
	group := router.Group("/api/v1/admin/account-ops")
	var called int
	(&AccountHandler{}).RegisterSourcesNotices(group, func(c *gin.Context) {
		called++
		c.Abort()
		response.Error(c, http.StatusForbidden, "step-up fixture")
	})
	for _, route := range router.Routes() {
		path := strings.ReplaceAll(route.Path, ":id", "1")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(route.Method, path, nil))
		if route.Method == http.MethodGet {
			require.Equal(t, http.StatusServiceUnavailable, rec.Code)
		} else {
			require.Equal(t, http.StatusForbidden, rec.Code)
		}
	}
	require.Equal(t, 8, called)
}

func TestNoticeBodiesRequireJSONAndNeverEchoBindErrors(t *testing.T) {
	router := gin.New()
	router.POST("/", func(c *gin.Context) {
		var args noticeRevision
		if noticeBody(c, &args) {
			response.Success(c, args.Revision)
		}
	})
	for _, tc := range []struct {
		body, mediaType string
		status          int
	}{
		{`{"revision":2}`, "application/json", http.StatusOK},
		{`{"revision":2}`, "text/plain", http.StatusBadRequest},
		{`{"revision":"fixture-secret"}`, "application/json", http.StatusBadRequest},
		{`{"revision":2,"unknown":"fixture-secret"}`, "application/json", http.StatusBadRequest},
		{`{"revision":2} {"revision":3}`, "application/json", http.StatusBadRequest},
		{`{"revision":2}` + strings.Repeat(" ", 8192), "application/json", http.StatusBadRequest},
	} {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", tc.mediaType)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, tc.status, rec.Code)
		require.NotContains(t, rec.Body.String(), "fixture-secret")
	}
}
