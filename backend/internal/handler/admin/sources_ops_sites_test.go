package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSourcesOpsSitesRoutesRequireFullAdminAndStepUpForWrites(t *testing.T) {
	const base = "/api/v1/admin/upstream-monitor"
	h := &AccountHandler{}
	router := gin.New()
	group := router.Group(base)
	group.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{}))
	})
	h.RegisterSourcesSites(group, func(c *gin.Context) {
		c.Header("X-Test-Step-Up", "required")
		c.AbortWithStatus(http.StatusPreconditionRequired)
	})
	for _, test := range []struct {
		method string
		path   string
		write  bool
	}{
		{http.MethodGet, "", false},
		{http.MethodGet, "/site", false},
		{http.MethodGet, "/history", false},
		{http.MethodGet, "/assets", false},
		{http.MethodGet, "/sites/1/activity", false},
		{http.MethodGet, "/sites/1/notices", false},
		{http.MethodPost, "/import/preview", false},
		{http.MethodPost, "/import/apply", true},
		{http.MethodPost, "/sites", true},
		{http.MethodPut, "/sites/1", true},
		{http.MethodPut, "/sites/1/links", true},
		{http.MethodPost, "/sites/1/notices", true},
		{http.MethodPut, "/sites/1/notices/2", true},
		{http.MethodDelete, "/sites/1/notices/2", true},
	} {
		t.Run(test.method+test.path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(test.method, base+test.path, nil))
			if test.write {
				require.Equal(t, http.StatusPreconditionRequired, recorder.Code)
				require.Equal(t, "required", recorder.Header().Get("X-Test-Step-Up"))
			} else {
				require.Equal(t, http.StatusForbidden, recorder.Code)
				require.Equal(t, "no-store", recorder.Header().Get("Cache-Control"))
				require.Empty(t, recorder.Header().Get("X-Test-Step-Up"))
			}
		})
	}
}

func TestSourcesOpsSitesDecodeRejectsExtraFieldsAndNonJSON(t *testing.T) {
	for _, test := range []struct {
		contentType, body string
		expected          error
	}{
		{"application/json; charset=utf-8", `{"sites":[{"name":"Fixture","origin":"https://site.example","wallet_ids":["sub:wallet"]}]}`, nil},
		{"text/plain", `{"sites":[]}`, errSourcesOpsSiteJSONType},
		{"application/json", `{"sites":[{"name":"Fixture","token":"canary"}]}`, service.ErrSourcesOpsSiteInvalid},
		{"application/json", `{"sites":[{"name":"Fixture"}]} {}`, service.ErrSourcesOpsSiteInvalid},
		{"application/json", `{"sites":[{"notes":"` + strings.Repeat("x", 1024) + `"}]}`, service.ErrSourcesOpsSiteInvalid},
	} {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodPost, "/import/preview", strings.NewReader(test.body))
		ctx.Request.Header.Set("Content-Type", test.contentType)
		var input service.SourcesOpsSiteImport
		err := readSourcesOpsSiteJSON(ctx, &input, 1024)
		require.ErrorIs(t, err, test.expected)
	}
}
