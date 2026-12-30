//go:build unit

package routes

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestInflightRegisteredRoutes(t *testing.T) {
	m := miniredis.RunT(t)
	base := redis.NewClient(&redis.Options{Addr: m.Addr()})
	defer base.Close()
	store := sourcesinflight.New(base)
	defer store.Close()
	h := &handler.Handlers{Admin: &handler.AdminHandlers{}, Inflight: store}
	const personal = "/api/v1/usage/inflight"
	const admin = "/api/v1/admin/usage/inflight"
	restricted := adminaccess.Policy{GlobalPermissions: []string{"usage.read"}}
	require.True(t, adminaccess.RouteAllowed(restricted, http.MethodGet, "/api/v1/admin/usage"))
	require.False(t, adminaccess.RouteAllowed(restricted, http.MethodGet, admin))
	auth := func(c *gin.Context) {
		mode := c.GetHeader("X-Fixture")
		if mode == "" {
			return
		}
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})
		if mode == "no-role" {
			return
		}
		role, method := service.RoleAdmin, "jwt"
		switch mode {
		case "personal":
			role, method = service.RoleUser, ""
		case "team":
			role = "team_wallet"
		case "machine":
			method = "mcp_oauth"
		case "no-method":
			method = ""
		case "restricted", "full-key":
			p := restricted
			p.FullAccess = mode == "full-key"
			// Bypass the middleware's route gate to exercise the handler's
			// independent denial too.
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{Policy: p}))
			method = service.AuditAuthMethodAdminAPIKey
		}
		c.Set(string(middleware.ContextKeyUserRole), role)
		c.Set("auth_method", method)
	}
	router := gin.New()
	v1 := router.Group("/api/v1")
	pass := func(c *gin.Context) { c.Next() }
	RegisterUserRoutes(v1, h, auth, pass, nil, nil)
	RegisterAdminRoutes(v1, h, auth, pass, pass, nil, nil)
	check := func(path, mode string, code int) gjson.Result {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Fixture", mode)
		router.ServeHTTP(rec, req)
		require.Equal(t, code, rec.Code, path+" "+mode)
		require.Contains(t, rec.Header().Get("Cache-Control"), "no-store")
		if code == 200 {
			require.Equal(t, int64(0), gjson.GetBytes(rec.Body.Bytes(), "code").Int())
		}
		return gjson.GetBytes(rec.Body.Bytes(), "data")
	}
	for _, path := range []string{personal, admin} {
		check(path, "", 401)
		for _, mode := range []string{"restricted", "team", "machine", "no-role"} {
			check(path, mode, 403)
		}
		for _, filter := range []string{"api_key_id=-1", "model=a&model=b", "request_id=a&request_prefix=abcdefgh", "request_prefix=short", "request_id=bad%zz", "request_type=stream", "stream=0", "page_size=2"} {
			check(path+"?"+filter, "admin", 400)
		}
	}
	check(admin, "no-method", 403)
	check(admin, "personal", 403)
	for _, filter := range []string{"user_id=7", "account_id=1", "group_id=21"} {
		check(personal+"?"+filter, "personal", 400)
	}
	for _, uid := range []int64{7, 8} {
		l := store.Begin(sourcesinflight.Start{UserID: uid, UserEmail: "fixture@example.invalid", APIKeyID: 10 + uid,
			GroupID: 21, GroupName: "fixture", RequestID: "client:same-identifier", Model: "model-a"})
		l.Attempt(30 + uid)
		defer l.End()
	}
	f, ok := sourcesinflight.Parse("", 7, true)
	require.True(t, ok)
	require.Eventually(t, func() bool { return len(store.List(t.Context(), f).Items) == 2 }, 2*time.Second, 10*time.Millisecond)
	for _, mode := range []string{"personal", "admin"} {
		data := check(personal+"?request_prefix=same-ide&model=model-a&api_key_id=17&timezone=UTC", mode, 200)
		require.True(t, data.Get("available").Bool())
		require.Equal(t, int64(1), data.Get("items.#").Int())
		require.False(t, data.Get("truncated").Bool())
		_, err := time.Parse(time.RFC3339Nano, data.Get("as_of").String())
		require.NoError(t, err)
		require.Equal(t, int64(17), data.Get("items.0.api_key_id").Int())
		for _, k := range []string{"user_id", "user_email", "account_id", "account_name", "attempt_count"} {
			require.False(t, data.Get("items.0."+k).Exists(), k)
		}
		require.Equal(t, "[]", check(personal+"?api_key_id=18", mode, 200).Get("items").Raw)
	}
	for _, mode := range []string{"admin", "full-key"} {
		require.Equal(t, int64(2), check(admin, mode, 200).Get("items.#").Int())
		data := check(admin+"?user_id=8&account_id=38&group_id=21&request_id=same-identifier", mode, 200)
		require.Equal(t, int64(1), data.Get("items.#").Int())
		require.Equal(t, int64(8), data.Get("items.0.user_id").Int())
		require.Equal(t, int64(38), data.Get("items.0.account_id").Int())
		require.Equal(t, int64(1), data.Get("items.0.attempt_count").Int())
		require.Equal(t, "fixture@example.invalid", data.Get("items.0.user_email").String())
	}
	m.SetError("ERR unavailable")
	for _, path := range []string{personal, admin} {
		data := check(path, "admin", 200)
		require.False(t, data.Get("available").Bool())
		require.Equal(t, "[]", data.Get("items").Raw)
	}
}

type inflightRouteUpstream struct {
	service.HTTPUpstream
	started chan struct{}
	release chan struct{}
}

func (u *inflightRouteUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	close(u.started)
	select {
	case <-u.release:
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(`{"id":"resp_fixture","object":"response","status":"completed","output":[],"usage":{"input_tokens":2,"output_tokens":1}}`))}, nil
}

func TestInflightRegisteredGatewayToPersonalList(t *testing.T) {
	base := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	defer base.Close()
	store := sourcesinflight.New(base)
	defer store.Close()
	cfg := &config.Config{RunMode: config.RunModeSimple}
	cfg.Gateway.MaxBodySize = 1 << 20
	cfg.Gateway.TextMaxBodySize = 1 << 20
	cfg.Default.RateMultiplier = 1
	repo := compatibleImagesAccounts{accounts: []service.Account{{ID: 31, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true, Credentials: map[string]any{"api_key": "fixture"}}}}
	up := &inflightRouteUpstream{started: make(chan struct{}), release: make(chan struct{})}
	usage := &compatibleImagesUsage{}
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	defer billing.Stop()
	serviceGateway := service.NewOpenAIGatewayService(repo, usage, nil, nil, nil, nil, nil, cfg, nil, nil, service.NewBillingService(cfg, nil), nil, billing, up, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
	h := &handler.Handlers{Inflight: store, Gateway: &handler.GatewayHandler{},
		OpenAIGateway: handler.NewOpenAIGatewayHandler(serviceGateway, service.NewConcurrencyService(nil), billing,
			service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg), nil, nil, nil, nil, cfg)}
	r := gin.New()
	auth := func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})
		c.Set(string(middleware.ContextKeyUserRole), service.RoleUser)
	}
	RegisterUserRoutes(r.Group("/api/v1"), h, auth, func(c *gin.Context) { c.Next() }, nil, nil)
	RegisterGatewayRoutes(r, h, func(c *gin.Context) {
		auth(c)
		group := &service.Group{ID: 21, Platform: service.PlatformOpenAI, Status: service.StatusActive}
		c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 11, UserID: 7, Group: group, GroupID: &group.ID,
			User: &service.User{ID: 7, Role: service.RoleUser, Status: service.StatusActive}})
	}, nil, nil, nil, nil, nil, cfg)
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-5.1","input":"fixture","stream":false}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { defer close(done); r.ServeHTTP(w, req) }()
	defer func() {
		select {
		case <-up.release:
		default:
			close(up.release)
		}
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("handler did not exit")
		}
	}()
	select {
	case <-up.started:
	case <-done:
		t.Fatalf("gateway returned before forwarding, status %d", w.Code)
	case <-time.After(3 * time.Second):
		t.Fatal("upstream not reached")
	}
	list := func() gjson.Result {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/usage/inflight?api_key_id=11", nil))
		return gjson.GetBytes(rec.Body.Bytes(), "data")
	}
	var row gjson.Result
	require.Eventually(t, func() bool {
		row = list().Get("items.0")
		return row.Get("stage").String() == "waiting"
	}, 3*time.Second, 10*time.Millisecond)
	require.Equal(t, "gpt-5.1", row.Get("model").String())
	require.False(t, row.Get("stream").Bool())
	require.False(t, row.Get("account_id").Exists())
	require.Empty(t, usage.logs)
	close(up.release)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("gateway did not settle")
	}
	require.Equal(t, http.StatusOK, w.Code)
	require.Len(t, usage.logs, 1)
	require.Equal(t, row.Get("request_id").String(), usage.logs[0].RequestID)
	require.Eventually(t, func() bool {
		out := list()
		return out.Get("available").Bool() && out.Get("items").Raw == "[]"
	}, 3*time.Second, 10*time.Millisecond)
}
