//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/securityaudit"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	hub "sources.local/modelhub"
)

// Auth starts the marker. Nothing in admission may reserve again or dispatch.
type hubAdmissionUsers struct{ service.UserRepository }

func (hubAdmissionUsers) RegisterPersonalSpend(context.Context, int64, string, int64, string) (bool, int, func(bool), error) {
	return true, 1, func(bool) {}, nil
}
func (hubAdmissionUsers) FinishPersonalSpend(context.Context, int64, string, bool) error { return nil }
func (hubAdmissionUsers) DispatchPersonalSpend(context.Context, int64, string, int64, int) error {
	panic("unexpected dispatch")
}
func (hubAdmissionUsers) ObservePersonalSpend(context.Context, int64, string, int64, string, int) error {
	panic("unexpected observation")
}
func (hubAdmissionUsers) CheckPersonalEstimate(context.Context, int64, string, float64) error {
	panic("duplicate reservation")
}

type hubAdmissionFixture struct {
	service.BillingCache
	service.UserRPMCache
	service.ConcurrencyCache
	service.APIKeyConcurrencyCache
	h *OpenAIGatewayHandler
	c *gin.Context
	w *httptest.ResponseRecorder
	k *service.APIKey

	checks []string
	deny   string
}

func (f *hubAdmissionFixture) Check(ctx context.Context, req securityaudit.Request) (*securityaudit.LegacyDecision, error) {
	if !service.IsMemoryOnlyModeration(ctx) || req.SkipLegacy || req.GroupID == nil || *req.GroupID != f.k.Group.ID ||
		req.APIKeyID != f.k.ID || req.UserID != f.k.UserID || req.Model != "fixture" {
		panic("incorrect audit scope")
	}
	f.checks = append(f.checks, "audit")
	return &securityaudit.LegacyDecision{Blocked: f.deny == "audit", StatusCode: http.StatusForbidden}, nil
}
func (f *hubAdmissionFixture) AcquireUserSlot(context.Context, int64, int, string) (bool, error) {
	f.checks = append(f.checks, "user")
	return f.deny != "user", nil
}
func (f *hubAdmissionFixture) IncrementWaitCount(context.Context, int64, int) (bool, error) {
	return false, nil
}
func (f *hubAdmissionFixture) ReleaseUserSlot(context.Context, int64, string) error {
	f.checks = append(f.checks, "release-user")
	return nil
}
func (f *hubAdmissionFixture) TrackAPIKeySlot(context.Context, int64, string) error {
	f.checks = append(f.checks, "key")
	return nil
}
func (f *hubAdmissionFixture) ReleaseAPIKeySlot(context.Context, int64, string) error {
	f.checks = append(f.checks, "release-key")
	return nil
}
func (f *hubAdmissionFixture) GetUserBalance(context.Context, int64) (float64, error) {
	f.checks = append(f.checks, "balance")
	if f.deny == "balance" {
		return 0, nil
	}
	return 1, nil
}
func (f *hubAdmissionFixture) IncrementUserGroupRPM(context.Context, int64, int64) (int, error) {
	f.checks = append(f.checks, "group-rpm")
	if f.deny == "group-rpm" {
		return 2, nil
	}
	return 1, nil
}
func (f *hubAdmissionFixture) IncrementUserRPM(context.Context, int64) (int, error) {
	f.checks = append(f.checks, "user-rpm")
	if f.deny == "user-rpm" {
		return 2, nil
	}
	return 1, nil
}

func newHubAdmissionFixture(t *testing.T) *hubAdmissionFixture {
	t.Helper()
	f := &hubAdmissionFixture{w: httptest.NewRecorder()}
	f.c, _ = gin.CreateTestContext(f.w)
	cfg := &config.Config{}
	cfg.Gateway.ImageConcurrency.Enabled = true
	cfg.Gateway.ImageConcurrency.MaxConcurrentRequests = 1
	user := &service.User{ID: 1, Role: service.RoleUser, Status: service.StatusActive, RPMLimit: 1, Concurrency: 1}
	g := &service.Group{ID: 2, Platform: service.PlatformOpenAI, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard, RPMLimit: 1, AllowImageGeneration: true}
	f.k = &service.APIKey{ID: 3, Status: service.StatusAPIKeyActive, UserID: user.ID, User: user, GroupID: &g.ID, Group: g}
	keys := service.NewAPIKeyService(nil, hubAdmissionUsers{}, nil, nil, nil, nil, cfg)
	ctx, done, err := keys.BeginPersonalSpend(t.Context(), user.ID, f.k.ID)
	require.NoError(t, err)
	t.Cleanup(done)
	f.c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/videos", nil)
	f.c.Set(string(middleware.ContextKeyAPIKey), f.k)
	f.c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: user.ID, Concurrency: 1})
	billing := service.NewBillingCacheService(f, nil, nil, nil, f, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	f.h = NewOpenAIGatewayHandler(nil, service.NewConcurrencyService(f), billing, keys, nil, nil, nil, nil, cfg)
	f.h.securityAuditCoordinator = securityaudit.NewCoordinator(f, nil)
	return f
}

func TestHubAdmissionChecksOnceAndReleasesEvenOnFailure(t *testing.T) {
	for _, tc := range []struct {
		deny   string
		status int
		checks []string
	}{
		{"audit", http.StatusForbidden, []string{"audit"}},
		{"user", http.StatusTooManyRequests, []string{"audit", "user"}},
		{"balance", http.StatusForbidden, []string{"audit", "user", "key", "balance", "release-user", "release-key"}},
		{"group-rpm", http.StatusTooManyRequests, []string{"audit", "user", "key", "balance", "group-rpm", "release-user", "release-key"}},
		{"user-rpm", http.StatusTooManyRequests, []string{"audit", "user", "key", "balance", "group-rpm", "user-rpm", "release-user", "release-key"}},
		{"allow", http.StatusOK, []string{"audit", "user", "key", "balance", "group-rpm", "user-rpm", "release-user", "release-key"}},
	} {
		t.Run(tc.deny, func(t *testing.T) {
			f := newHubAdmissionFixture(t)
			f.deny = tc.deny
			done, ok := f.h.admitHub(f.c, f.k, hub.Video, "fixture", []byte(`{"model":"fixture","prompt":"private-canary"}`))
			require.Equal(t, tc.status, f.w.Code, f.w.Body.String())
			require.NotContains(t, f.w.Body.String(), "private-canary")
			require.Equal(t, tc.deny == "allow", ok)
			if ok {
				require.False(t, f.c.Writer.Written())
				require.Equal(t, 1, f.h.imageLimiter.active)
				require.Equal(t, tc.checks[:len(tc.checks)-2], f.checks)
				done()
				done()
			} else {
				require.Nil(t, done)
			}
			require.Zero(t, f.h.imageLimiter.active)
			require.Equal(t, tc.checks, f.checks)
			if tc.deny == "group-rpm" || tc.deny == "user-rpm" {
				require.NotEmpty(t, f.w.Header().Get("Retry-After"))
			}
		})
	}
}

func TestHubAdmissionRequiresPersonalStandardScope(t *testing.T) {
	for name, edit := range map[string]func(*hubAdmissionFixture){
		"missing personal marker": func(f *hubAdmissionFixture) { f.c.Request = f.c.Request.WithContext(context.Background()) },
		"missing audit":           func(f *hubAdmissionFixture) { f.h.securityAuditCoordinator = nil },
		"wrong user":              func(f *hubAdmissionFixture) { f.k.UserID++ },
		"wrong key":               func(f *hubAdmissionFixture) { f.c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{}) },
		"subscription":            func(f *hubAdmissionFixture) { f.k.Group.SubscriptionType = service.SubscriptionTypeSubscription },
		"smart":                   func(f *hubAdmissionFixture) { f.k.RouteGroupIDs = []int64{f.k.Group.ID, f.k.Group.ID + 1} },
		"disabled":                func(f *hubAdmissionFixture) { f.k.Group.Status = service.StatusDisabled },
		"no image permission":     func(f *hubAdmissionFixture) { f.k.Group.AllowImageGeneration = false },
		"allowlist": func(f *hubAdmissionFixture) {
			f.k.Group.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{"other"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newHubAdmissionFixture(t)
			edit(f)
			done, ok := f.h.admitHub(f.c, f.k, hub.Image, "fixture", []byte(`{"model":"fixture","prompt":"fixture"}`))
			require.False(t, ok)
			require.Nil(t, done)
			require.GreaterOrEqual(t, f.w.Code, 400)
			require.Empty(t, f.checks)
		})
	}
}

func TestHubAdmissionAuditCoversAllCapabilities(t *testing.T) {
	for _, tc := range []struct {
		capability, body string
		text             []string
	}{
		{hub.Text, `{"messages":[{"role":"user","content":"alpha"}]}`, []string{"alpha"}},
		{hub.Decisions, `{"state":{"field":"alpha"},"questions":{"item":{"instructions":"beta"}}}`, []string{"alpha", "beta"}},
		{hub.Image, `{"prompt":"alpha","input_references":[{"image_url":{"url":"data:image/png;base64,AA=="}}]}`, []string{"alpha"}},
		{hub.Video, `{"prompt":"alpha","input_references":[{"video_url":{"url":"skip-me"}}]}`, []string{"alpha"}},
		{hub.Speech, `{"input":"alpha"}`, []string{"alpha"}},
		{hub.Transcription, `{"prompt":"alpha","input_audio":{"data":"skip-me"}}`, []string{"alpha"}},
		{hub.Embeddings, `{"input":"alpha"}`, []string{"alpha"}},
		{hub.Embeddings, `{"input":["alpha","beta"]}`, []string{"alpha", "beta"}},
		{hub.Embeddings, `{"input":[{"content":[{"type":"text","text":"alpha"}]},{"content":[{"type":"text","text":"beta"}]}]}`, []string{"alpha", "beta"}},
		{hub.Rerank, `{"query":"alpha","documents":["beta",{"text":"gamma"}]}`, []string{"alpha", "beta", "gamma"}},
	} {
		t.Run(tc.capability, func(t *testing.T) {
			protocol, body := hubAuditPayload(tc.capability, []byte(tc.body))
			require.NotContains(t, string(body), "skip-me")
			legacy := service.ExtractContentModerationInput(protocol, body)
			prompt, err := securityaudit.ExtractPromptSnapshot(securityaudit.Request{Protocol: protocol, Body: body})
			require.NoError(t, err)
			for _, part := range tc.text {
				require.Contains(t, legacy.Text, part)
				require.Contains(t, prompt.ScanText, part)
			}
			if tc.capability == hub.Image {
				require.Len(t, legacy.Images, 1)
				require.NotContains(t, prompt.ScanText, "base64")
			}
		})
	}
}

func TestHubAdmissionRespectsStreamPolicy(t *testing.T) {
	for _, capability := range []string{hub.Text, hub.Decisions} {
		f := newHubAdmissionFixture(t)
		f.k.Group.DisableNonStreaming = true
		done, ok := f.h.admitHub(f.c, f.k, capability, "fixture", []byte(`{"model":"fixture"}`))
		require.False(t, ok)
		require.Nil(t, done)
		require.Equal(t, http.StatusBadRequest, f.w.Code)
		require.Empty(t, f.checks)
	}
	f := newHubAdmissionFixture(t)
	f.k.Group.DisableNonStreaming = true
	done, ok := f.h.admitHub(f.c, f.k, hub.Text, "fixture", []byte(`{"model":"fixture","stream":true,"messages":[{"role":"user","content":"alpha"}]}`))
	require.True(t, ok)
	defer done()
	require.False(t, f.c.Writer.Written())
	require.Zero(t, f.h.imageLimiter.active)
}

func TestHubAdmissionRespectsVisualCapacity(t *testing.T) {
	f := newHubAdmissionFixture(t)
	release, ok := f.h.imageLimiter.TryAcquire(true, 1)
	require.True(t, ok)
	defer release()
	done, ok := f.h.admitHub(f.c, f.k, hub.Image, "fixture", []byte(`{"model":"fixture","prompt":"alpha"}`))
	require.False(t, ok)
	require.Nil(t, done)
	require.Equal(t, http.StatusTooManyRequests, f.w.Code)
	require.Equal(t, 1, f.h.imageLimiter.active)
	require.Equal(t, []string{"audit"}, f.checks)
}
