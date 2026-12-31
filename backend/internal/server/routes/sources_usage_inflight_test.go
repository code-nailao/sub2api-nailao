//go:build unit

package routes

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight/inflighttest"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestInflightRegisteredRoutes(t *testing.T) {
	store, m := inflighttest.New(t)
	router := inflightListRouter(t, store)
	const personal = "/api/v1/usage/inflight"
	const admin = "/api/v1/admin/usage/inflight"
	checkInflightPermissions(t, m, store, router, personal, admin)
}

func inflightListRouter(t *testing.T, store *sourcesinflight.Store) *gin.Engine {
	t.Helper()
	h := &handler.Handlers{Admin: &handler.AdminHandlers{}, Inflight: store}
	const admin = "/api/v1/admin/usage/inflight"
	restricted := adminaccess.Policy{GlobalPermissions: []string{"usage.read"}}
	require.True(t, adminaccess.RouteAllowed(restricted, http.MethodGet, "/api/v1/admin/usage"))
	require.False(t, adminaccess.RouteAllowed(restricted, http.MethodGet, admin))
	auth := func(c *gin.Context) {
		mode := c.GetHeader("X-Fixture")
		if mode == "anonymous" {
			middleware.NewJWTAuthMiddleware(nil, nil, nil, nil)(c)
			return
		}
		if mode == "restricted-scope" && !adminaccess.RouteAllowed(restricted, c.Request.Method, c.FullPath()) {
			middleware.AbortWithError(c, http.StatusForbidden, "FORBIDDEN", "管理密钥未获此操作权限")
			return
		}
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
	return router
}

func checkInflightPermissions(t *testing.T, m *miniredis.Miniredis, store *sourcesinflight.Store, router *gin.Engine, personal, admin string) {
	t.Helper()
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
		l.Attempt(30+uid, "fixture-slot")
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
		require.Equal(t, "fixture-slot", data.Get("items.0.account_name").String())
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
	t.Run("healthy", func(t *testing.T) { inflightGatewayRoundTrip(t, false) })
	t.Run("lost-cache", func(t *testing.T) { inflightGatewayRoundTrip(t, true) })
}

func inflightGatewayRoundTrip(t *testing.T, disconnect bool) {
	t.Helper()
	store, m := inflighttest.New(t)
	cfg := &config.Config{RunMode: config.RunModeSimple}
	cfg.Gateway.MaxBodySize = 1 << 20
	cfg.Gateway.TextMaxBodySize = 1 << 20
	cfg.Default.RateMultiplier = 1
	repo := compatibleImagesAccounts{accounts: []service.Account{{ID: 31, Name: "selected-display-name", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true, Credentials: map[string]any{"api_key": "only-auth-route-opaque"}}}}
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
	management := inflightListRouter(t, store)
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
	require.False(t, row.Get("account_name").Exists())
	adminReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/usage/inflight?account_id=31", nil)
	adminReq.Header.Set("X-Fixture", "admin")
	require.Eventually(t, func() bool {
		rec := httptest.NewRecorder()
		management.ServeHTTP(rec, adminReq.Clone(t.Context()))
		return gjson.GetBytes(rec.Body.Bytes(), "data.items.0.account_name").String() == "selected-display-name"
	}, 2*time.Second, 10*time.Millisecond)
	if disconnect {
		m.Close()
	}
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
		return out.Get("available").Bool() != disconnect && out.Get("items").Raw == "[]"
	}, 3*time.Second, 10*time.Millisecond)
}

func inflightContractValue[T any](t *testing.T, v any) T {
	t.Helper()
	val, ok := v.(T)
	require.Truef(t, ok, "want %T in live usage contract, got %T", val, v)
	return val
}

// The same standalone contract is consumable by a frontend mock adapter.
// Compare the full envelope including absence of private and unknown fields.
// Normalize only clocks and generated UUIDs after checking their invariants.
func TestInflightJSONContract(t *testing.T) {
	store, m := inflighttest.New(t)
	router := inflightListRouter(t, store)
	for _, uid := range []int64{7, 8} {
		l := store.Begin(sourcesinflight.Start{UserID: uid, UserEmail: "fixture@example.invalid", APIKeyID: 10 + uid,
			GroupID: 21, GroupName: "fixture", RequestID: "client:same-identifier", Model: "model-a", Stream: uid == 7,
			StartedAt: time.Date(2024, 1, 1, 0, 0, int(uid-6), 0, time.UTC)})
		if uid == 7 {
			l.Attempt(35, "old-slot")
			l.Attempt(37, "合成账号甲")
			l.FirstToken(120)
		} else {
			l.Attempt(38, "合成账号乙")
		}
		defer l.End()
	}
	f, ok := sourcesinflight.Parse("", 7, true)
	require.True(t, ok)
	require.Eventually(t, func() bool {
		rows := store.List(t.Context(), f).Items
		return len(rows) == 2 && rows[0].AccountID == 38 && rows[1].FirstTokenMS != nil
	}, 3*time.Second, 10*time.Millisecond)
	data, err := os.ReadFile("testdata/sources_usage_inflight_contract.json")
	require.NoError(t, err)
	var cases []struct {
		Name, Identity, Path, Redis string
		Status                      int
		Response                    json.RawMessage
	}
	require.NoError(t, json.Unmarshal(data, &cases))
	require.NotEmpty(t, cases)
	live := map[int]string{}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			if tc.Redis == "stale-writer" {
				_, err := m.ZAdd("sources:usage:live:v2:writers", float64(time.Now().Add(-8*time.Second).UnixMilli()), "fixture-peer")
				require.NoError(t, err)
			}
			if tc.Redis == "disconnected" {
				m.Close()
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, tc.Path, nil)
			req.Header.Set("X-Fixture", tc.Identity)
			start := time.Now()
			router.ServeHTTP(rec, req)
			if tc.Redis == "disconnected" {
				require.Less(t, time.Since(start), 500*time.Millisecond)
			}
			require.Equal(t, tc.Status, rec.Code)
			var got map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
			if tc.Status == 200 {
				body := inflightContractValue[map[string]any](t, got["data"])
				asOf, err := time.Parse(time.RFC3339Nano, inflightContractValue[string](t, body["as_of"]))
				require.NoError(t, err)
				require.False(t, asOf.Before(start))
				body["as_of"] = "2024-01-01T00:00:05Z"
				for _, v := range inflightContractValue[[]any](t, body["items"]) {
					item := inflightContractValue[map[string]any](t, v)
					key := int(inflightContractValue[float64](t, item["api_key_id"]))
					id := inflightContractValue[string](t, item["live_id"])
					require.NoError(t, uuid.Validate(id))
					if prior, found := live[key]; found {
						require.Equal(t, prior, id)
					}
					live[key] = id
					updated, err := time.Parse(time.RFC3339Nano, inflightContractValue[string](t, item["updated_at"]))
					require.NoError(t, err)
					require.False(t, updated.After(asOf))
					item["live_id"] = fmt.Sprintf("00000000-0000-4000-8000-%012d", key)
					item["updated_at"] = "2024-01-01T00:00:04Z"
				}
			}
			normalized, err := json.Marshal(got)
			require.NoError(t, err)
			require.JSONEq(t, string(tc.Response), string(normalized))
		})
	}
	require.Len(t, live, 2)
	require.NotEqual(t, live[17], live[18])
}
