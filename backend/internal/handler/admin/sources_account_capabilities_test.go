//go:build unit

package admin

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAccountCapabilityAdminEntry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	account := &service.Account{ID: 1, Type: service.AccountTypeAPIKey, Platform: service.PlatformOpenAI,
		Credentials: map[string]any{"api_key": "fixture-only", "base_url": "https://fixture.invalid"}}
	repo := &grokDiagCatalogRepo{account: account}
	up := &grokDiagHandlerUpstream{responses: []*http.Response{
		{StatusCode: 200, Body: io.NopCloser(strings.NewReader("data: " + `{"type":"response.completed","response":{"status":"completed","output":[{"type":"clock_call","call_id":"call_fixture"}]}}` + "\n\n"))},
	}}
	h := &AccountHandler{
		accountTestService: service.NewAccountTestService(repo, nil, nil, nil, nil, up, &config.Config{}, nil),
		// A normal successful connectivity test enters rate-limit recovery.
		// This isolated mode must never touch the unconfigured service.
		rateLimitService: &service.RateLimitService{},
	}
	r := gin.New()
	role, auth, interactive := service.RoleAdmin, service.AuditAuthMethodJWT, true
	r.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUserRole), role)
		c.Set("auth_method", auth)
	})
	r.GET("/accounts/:id/test", h.Test)
	r.POST("/accounts/:id/test", h.Test)
	send := func(method, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/accounts/1/test?model_id=fixture", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if interactive {
			req.Header.Set("X-Admin-UI-Request", "1")
		}
		r.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "fixture-only")
		require.NotContains(t, rec.Body.String(), "call_fixture")
		return rec
	}
	preview := send("GET", "", 200)
	require.Equal(t, "no-store", preview.Header().Get("Cache-Control"))
	route := gjson.Get(preview.Body.String(), "data.route_id").Str
	require.NotEmpty(t, route)
	require.Equal(t, "2", gjson.Get(preview.Body.String(), `data.results.#(capability=="clock").max_turns`).Raw)
	require.Equal(t, "3", gjson.Get(preview.Body.String(), `data.results.#(capability=="video").max_turns`).Raw)
	body := `{"mode":"capability","model_id":"fixture","protocol":"responses","capability":"clock_call","route_id":"` + route + `","confirm_cost":true}`
	for _, change := range []func(){
		func() { role = service.RoleUser },
		func() { role = service.RoleAdmin; auth = service.AuditAuthMethodAdminAPIKey },
		func() { auth = service.AuditAuthMethodJWT; interactive = false },
	} {
		change()
		send("GET", "", 403)
		send("POST", body, 403)
		send("POST", `{"mode":"capability","capability":"health","ticket":"fixture"}`, 403)
	}
	interactive = true
	clock := strings.Replace(body, "clock_call", "clock", 1)
	for _, invalid := range []string{
		`{"mode":"health"}`, `{"ticket":"fixture"}`, `{"reviewed_previous":true}`,
		strings.Replace(body, "{", `{"ticket":"fixture",`, 1),
		`{"confirm_max_turns":2}`, clock, strings.Replace(clock, "{", `{"confirm_max_turns":1,`, 1),
		strings.Replace(clock, "{", `{"confirm_max_turns":3,`, 1),
		strings.Replace(clock, "{", `{"confirm_max_turns":1,"confirm_max_turns":2,`, 1),
		`{"confirm_cost":true}`, `{"mode":" CAPABILITY "}`, `{"route_id":"stale"}`, `{"capability":null}`,
		body + "{}", body[:len(body)-1], strings.Replace(body, "true", "false", 1),
		strings.Replace(body, `"mode":"capability",`, "", 1),
		strings.Replace(body, `"clock_call"`, `["clock_call","image"]`, 1),
		strings.Replace(body, "clock_call", "arbitrary", 1),
		strings.Replace(body, `"mode":`, `"mode":"default","mode":`, 1),
		strings.Replace(body, `"confirm_cost"`, `"confirm_cost":false,"CONFIRM_COST"`, 1),
	} {
		send("POST", invalid, 400)
	}
	for _, field := range []string{"prompt", "image_data_url", "audio_data_url", "base_url", "tools", "previous_response_id", "input", "api_key",
		"clock_call_output", "video_id", "file_id", "output", "frames", "reasoning", "url", "command"} {
		send("POST", strings.Replace(body, "{", `{"`+field+`":"fixture",`, 1), 400)
	}
	send("POST", strings.Replace(body, route, "stale", 1), 409)
	require.Zero(t, up.calls)
	rec := send("POST", body, 200)
	require.Equal(t, "false", rec.Header().Get("X-Should-Retry"))
	require.Equal(t, "passed", gjson.Get(rec.Body.String(), `data.results.#(capability=="clock_call").status`).Str)
	send("POST", body, 429)
	rec = send("GET", "", 200)
	require.Equal(t, "passed", gjson.Get(rec.Body.String(), `data.results.#(capability=="clock_call").status`).Str)
	require.Equal(t, 1, up.calls)

	// A separate, explicitly budgeted check can send a receipt, not the legacy test.
	up.responses = []*http.Response{
		{StatusCode: 200, Body: io.NopCloser(strings.NewReader("data: " + `{"type":"response.completed","response":{"status":"completed","output":[{"type":"clock_call","call_id":"call_fixture"}]}}` + "\n\n"))},
		{StatusCode: 408, Body: io.NopCloser(strings.NewReader("private"))},
	}
	clock = strings.Replace(clock, "{", `{"confirm_max_turns":2,`, 1)
	rec = send("POST", clock, 200)
	require.Equal(t, "false", rec.Header().Get("X-Should-Retry"))
	require.Equal(t, "unknown", gjson.Get(rec.Body.String(), `data.results.#(capability=="clock").status`).Str)
	require.True(t, gjson.Get(rec.Body.String(), `data.results.#(capability=="clock").timed_out`).Bool())
	require.NotContains(t, rec.Body.String(), "private")
	send("POST", clock, 429)
	require.Equal(t, 3, up.calls)
}

func TestAccountCapabilityPreservesOrdinaryTestEntry(t *testing.T) {
	for _, body := range []string{"", "{}", `{"mode":"default","model_id":"model"}`, `{"mode":"compact"}`, `{"mode":"image","prompt":"fixture","image_data_url":"fixture"}`} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(body))
		var req TestAccountRequest
		require.True(t, (&AccountHandler{}).bindAccountTest(c, 1, &req))
		require.Equal(t, gjson.Get(body, "mode").Str, req.Mode)
		require.Equal(t, gjson.Get(body, "model_id").Str, req.ModelID)
		require.Equal(t, gjson.Get(body, "prompt").Str, req.Prompt)
	}
}
