//go:build unit

package handler

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSmartKeyEndpointIdentity(t *testing.T) {
	for _, tc := range []struct{ route, actual, method, endpoint string }{
		{"/v1/responses", "", "POST", service.CompositeRouteEndpointResponses},
		{"/responses", "", "GET", service.CompositeRouteEndpointResponses},
		{"/backend-api/codex/responses", "", "POST", service.CompositeRouteEndpointResponses},
		{"/v1/responses/*subpath", "/v1/responses/compact", "POST", service.CompositeRouteEndpointResponses},
		{"/v1/responses/*subpath", "/v1/responses/unknown", "POST", ""},
		{"/v1/messages", "", "POST", service.CompositeRouteEndpointMessages},
		{"/messages/count_tokens", "", "POST", service.CompositeRouteEndpointCountTokens},
		{"/chat/completions", "", "POST", service.CompositeRouteEndpointChatCompletions},
		{"/v1/embeddings", "", "POST", service.CompositeRouteEndpointEmbeddings},
		{"/v1/images/edits", "", "POST", service.CompositeRouteEndpointImages},
		{"/v1/images/generations/async", "", "POST", ""},
		{"/v1/files", "", "POST", ""},
		{"/v1/usage", "", "GET", ""},
		{"/v1/models", "", "GET", "models"},
		{"/models/:model", "/models/demo", "GET", "models"},
		{"/v1/models", "/v1/models?format=codex", "GET", ""},
		{"/v1beta/models/*modelAction", "/v1beta/models/demo:generateContent", "POST", service.CompositeRouteEndpointGemini},
	} {
		t.Run(tc.method+tc.route, func(t *testing.T) {
			r := gin.New()
			called := false
			r.Handle(tc.method, tc.route, func(c *gin.Context) { called = true; require.Equal(t, tc.endpoint, smartKeyEndpoint(c)) })
			actual := tc.actual
			if actual == "" {
				actual = tc.route
			}
			r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(tc.method, actual, nil))
			require.True(t, called)
		})
	}
}

type smartPickerFixture struct {
	key        *service.APIKey
	primary    *service.APIKey
	primaryErr error
	seen       service.SmartRouteRequest
	count      int
	calls      int
}

func (f *smartPickerFixture) SmartToolPrimary(context.Context, *service.APIKey) (*service.APIKey, error) {
	return f.primary, f.primaryErr
}

func (f *smartPickerFixture) SmartRouteGroups(context.Context, *service.APIKey) ([]*service.Group, error) {
	return []*service.Group{f.key.Group}, nil
}
func (f *smartPickerFixture) Select(_ context.Context, _ *service.APIKey, _ []*service.Group, q service.SmartRouteRequest) (*service.APIKey, error) {
	f.calls++
	f.seen = q
	return f.key, nil
}
func (f *smartPickerFixture) Observe(_ context.Context, _ *service.APIKey, _ service.SmartRouteRequest, success bool) {
	if success {
		f.count++
	} else {
		f.count--
	}
}

func TestSmartKeyInspectAndPreserveBody(t *testing.T) {
	for _, tc := range []struct {
		path, body, model, session string
		pin                        bool
		calls                      int
	}{
		{"/v1/responses", `{"model":"gpt-5.4","input":"hello","stream":true,"prompt_cache_key":"seed"}`, "gpt-5.4", "seed", false, 1},
		{"/v1/responses", `{"model":"gpt-5.4","input":[{"type":"message","content":[{"type":"input_file","file_id":"file_local"}]}]}`, "gpt-5.4", "", true, 1},
		{"/v1/chat/completions", `{"model":"demo","messages":[]}`, "demo", "", false, 1},
		{"/v1/responses", `{"model":"demo","model":"other"}`, "", "", false, 0},
		{"/v1/responses", `{"input":[]}`, "", "", false, 0},
		{"/v1/messages", `{"model":"demo","metadata":{"user_id":"{\"device_id\":\"test\",\"session_id\":\"sample\"}"}}`, "demo", "sample", false, 1},
		{"/v1/images/generations", `{"prompt":"sample"}`, service.DefaultOpenAIImagesModel(), "", false, 1},
	} {
		t.Run(tc.path, func(t *testing.T) {
			f := &smartPickerFixture{key: &service.APIKey{Group: &service.Group{ID: 1}}}
			p := smartKeyPicker{keys: f, routes: f}
			router := gin.New()
			router.POST(tc.path, func(c *gin.Context) {
				_, done, err := p.pick(c, f.key, nil)
				require.NoError(t, err)
				body, err := io.ReadAll(c.Request.Body)
				require.NoError(t, err)
				require.Equal(t, tc.body, string(body))
				if done != nil {
					service.SetOpsLatencyMs(c, service.OpsUpstreamLatencyMsKey, 3)
					c.String(200, "ok")
					done()
				}
			})
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(httptest.NewRecorder(), req)
			require.Equal(t, tc.calls, f.calls)
			require.Equal(t, tc.calls, f.count)
			require.Equal(t, tc.model, f.seen.Model)
			require.Equal(t, tc.pin, f.seen.Pinned)
			require.Equal(t, tc.session, f.seen.Session)
		})
	}
}

func TestSmartKeyOtherProtocols(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-2.5-pro:streamGenerateContent", nil)
	c.Params = gin.Params{{Key: "modelAction", Value: "/gemini-2.5-pro:streamGenerateContent"}}
	q := smartKeyRequest(c, service.CompositeRouteEndpointGemini, "application/json", []byte(`{"cachedContent":"cachedContents/example"}`), false)
	require.Equal(t, "gemini-2.5-pro", q.Model)
	require.True(t, q.Stream)
	require.True(t, q.Pinned)
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	require.NoError(t, w.WriteField("model", "gpt-image-2"))
	require.NoError(t, w.Close())
	q = smartKeyRequest(c, service.CompositeRouteEndpointImages, w.FormDataContentType(), buf.Bytes(), false)
	require.Equal(t, "gpt-image-2", q.Model)
	require.True(t, q.Image)
}

func TestSmartKeyHealthUsesRealOutcome(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		status, upstream, intended int
		ignore, success, observed  bool
	}{
		{"ok", 200, 0, 0, false, true, true},
		{"upstream overload", 503, 503, 0, false, false, true},
		{"recovered in same group", 200, 503, 0, false, true, true},
		{"user quota", 429, 0, 0, true, false, false},
		{"late streaming error", 200, 502, 502, false, false, true},
		{"client bad model", 400, 400, 0, false, false, false},
		{"unauthorized", 403, 0, 0, false, false, false},
		{"client refused", 400, 429, 0, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			service.SetOpsLatencyMs(c, service.OpsUpstreamLatencyMsKey, 2)
			if tc.upstream > 0 {
				service.SetOpsUpstreamError(c, tc.upstream, "", "")
			}
			if tc.intended > 0 {
				service.MarkOpsStreamFailure(c, "upstream_error", "provider_error", "", tc.intended)
			}
			if tc.ignore {
				service.MarkOpsRequestScopedError(c, "client")
			}
			c.String(tc.status, "sample")
			success, observed := smartHTTPOutcome(c)
			require.Equal(t, tc.observed, observed)
			require.Equal(t, tc.success, success)
		})
	}
}

func TestSmartKeyStandaloneToolRefreshesOnlyPrimary(t *testing.T) {
	for _, operation := range []string{"search", "fetch", "ocr", "asr", "tts"} {
		t.Run(operation, func(t *testing.T) {
			id := int64(11)
			old := &service.Group{ID: id, Hydrated: true, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard, Platform: service.PlatformDeepseek, RateMultiplier: 2, DeepSeekTools: service.DeepSeekToolsConfig{Enabled: true}}
			key := &service.APIKey{UserID: 7, User: &service.User{ID: 7, Status: service.StatusActive}, GroupID: &id, Group: old, RouteGroupIDs: []int64{id, 12}}
			fresh := *old
			fresh.ID = 12
			fresh.RateMultiplier = .5
			fresh.DeepSeekTools.Enabled = false
			require.NoError(t, fresh.FreezeSmartRouteRate(7, .375))
			source := &smartPickerFixture{key: key, primary: &service.APIKey{GroupID: &fresh.ID, Group: &fresh}}
			p := smartKeyPicker{keys: source, routes: source}
			path := "/v1/tools/" + operation
			for _, available := range []bool{true, false} {
				if !available {
					source.primary, source.primaryErr = nil, service.ErrGroupNotAllowed
				}
				router := gin.New()
				router.POST(path, func(c *gin.Context) {
					routed, done, err := p.pick(c, key, nil)
					require.Nil(t, done)
					if available {
						require.NoError(t, err)
						require.Same(t, &fresh, routed.Group)
						require.Equal(t, fresh.ID, *routed.GroupID)
						require.False(t, routed.Group.DeepSeekTools.Enabled)
						require.Equal(t, 2., key.Group.RateMultiplier)
					} else {
						require.ErrorIs(t, err, service.ErrGroupNotAllowed)
						require.Nil(t, routed)
					}
					body, err := io.ReadAll(c.Request.Body)
					require.NoError(t, err)
					require.Equal(t, "untouched", string(body))
				})
				router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", path, strings.NewReader("untouched")))
				require.Zero(t, source.calls, "model-less tools cannot select a backup")
			}
		})
	}
}
