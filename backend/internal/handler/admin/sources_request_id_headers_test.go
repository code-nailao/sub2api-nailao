//go:build unit

package admin

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestRequestIDHeaderSuggestionsAdminDetail(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const field = "upstream_request_id_header_suggestion"
	const detail = "/accounts/51612"
	account := &service.Account{
		ID: 51612, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "synthetic-credential", "client_secret": "synthetic-secret", "base_url": "https://fixture.invalid"},
		Extra:       map[string]any{openai_compat.ExtraKeyResponsesSupported: true},
	}
	svc := newStubAdminService()
	svc.getAccountResult = account
	svc.accounts = []service.Account{*account}
	repo := &grokDiagCatalogRepo{account: account}
	up := &grokDiagHandlerUpstream{responses: []*http.Response{{
		StatusCode: http.StatusOK,
		Header: http.Header{
			"X-Request-Id": {"synthetic-first"}, "Request-Id": {"synthetic-second"},
			"Set-Cookie": {"synthetic-cookie"}, "Authorization": {"synthetic-authorization"},
			"X-Secret-Request-Id": {"synthetic-custom"}, "X-Client-Request-Id": {"a", "b"},
			"X-Oneapi-Request-Id": {"opaque-synthetic-credential-id"}, "X-Goog-Request-Id": {"synthetic-secret"},
		},
		Body: io.NopCloser(strings.NewReader(`data: {"type":"response.completed","response":{"output_text":"ok"}}` + "\n\n")),
	}}}
	h := &AccountHandler{
		adminService:       svc,
		accountTestService: service.NewAccountTestService(repo, nil, nil, nil, nil, up, &config.Config{}, nil),
	}
	role, auth, scoped := service.RoleAdmin, service.AuditAuthMethodJWT, false
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUserRole), role)
		c.Set("auth_method", auth)
		if scoped {
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{}))
		}
	})
	r.GET("/accounts", h.List)
	r.GET("/accounts/:id", h.GetByID)
	r.POST("/accounts/:id/test", h.Test)
	send := func(method, path string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		require.Equal(t, http.StatusOK, w.Code)
		for _, private := range []string{"synthetic-", "X-Secret-Request-Id", "Authorization", "Set-Cookie"} {
			require.NotContains(t, w.Body.String(), private)
		}
		return w
	}
	// Use a different connection to make the empty-state assertion independent
	// of any previous run of this test in the same process.
	account.Credentials["api_key"] = "synthetic-other"
	empty := send(http.MethodGet, detail)
	require.JSONEq(t, `{"names":[],"source":"","conflict":false}`, gjson.Get(empty.Body.String(), "data."+field).Raw)
	require.Zero(t, up.calls)
	account.Credentials["api_key"] = "synthetic-credential"

	stream := send(http.MethodPost, detail+"/test")
	require.Contains(t, stream.Body.String(), "test_complete")
	require.NotContains(t, stream.Body.String(), field)
	require.NotContains(t, stream.Body.String(), "X-Oneapi-Request-Id")
	require.Equal(t, 1, up.calls)
	for _, mode := range []string{config.RunModeSimple, config.RunModeStandard} {
		h.cfg = &config.Config{RunMode: mode}
		got := send(http.MethodGet, detail)
		require.Equal(t, "no-store", got.Header().Get("Cache-Control"))
		require.True(t, gjson.Get(got.Body.String(), "data.credentials_status.has_client_secret").Bool())
		require.JSONEq(t, `{"names":["X-Request-ID","Request-ID"],"source":"account_test","conflict":true}`,
			gjson.Get(got.Body.String(), "data."+field).Raw)
		require.NotContains(t, send(http.MethodGet, "/accounts").Body.String(), field)
	}
	account.Credentials["project_id"] = "project-other"
	stale := send(http.MethodGet, detail)
	require.JSONEq(t, `{"names":[],"source":"","conflict":false}`, gjson.Get(stale.Body.String(), "data."+field).Raw)
	delete(account.Credentials, "project_id")
	for _, change := range []func(){
		func() { role = service.RoleUser },
		func() { role, auth = service.RoleAdmin, service.AuditAuthMethodAdminAPIKey },
		func() { auth, scoped = service.AuditAuthMethodJWT, true },
		func() { auth, scoped = "", false },
	} {
		change()
		require.NotContains(t, send(http.MethodGet, detail).Body.String(), field)
	}
	require.Equal(t, 1, up.calls, "account reads must never send a test")
	require.NotContains(t, account.Extra, service.AccountExtraUpstreamRequestIDHeader)
}
