//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	hub "sources.local/modelhub"
)

type hubTransportAccounts struct {
	AccountRepository
	account *Account
}

func (r hubTransportAccounts) GetByID(_ context.Context, id int64) (*Account, error) {
	if id != r.account.ID {
		return nil, ErrAccountNotFound
	}
	return r.account, nil
}

type hubTransportFake struct {
	HTTPUpstream
	calls       int
	request     *http.Request
	proxy       string
	id          int64
	concurrency int
	response    *http.Response
	err         error
}

func (s *hubTransportFake) Do(req *http.Request, proxy string, id int64, concurrency int) (*http.Response, error) {
	s.calls++
	s.request, s.proxy, s.id, s.concurrency = req, proxy, id, concurrency
	return s.response, s.err
}

func newHubTransportFixture() (*ModelHub, *Account, *HubTask, *hubTransportFake) {
	a := &Account{
		ID: 11, GroupIDs: []int64{12}, Status: StatusActive, Schedulable: true,
		Type: AccountTypeAPIKey, Platform: PlatformOpenAI, Concurrency: 2,
		Credentials: map[string]any{"base_url": "https://hub.invalid/api/v1/", "api_key": "SYNTHETIC"},
	}
	binding := HubBinding{GroupID: 12, AccountIDs: []int64{a.ID}, PollOrigins: []string{"https://region.invalid"}}
	task := &HubTask{
		ID: "local-task", State: "sending", Model: "test/model", Capability: hub.Video,
		Path: "/videos", GroupID: binding.GroupID, AccountID: a.ID, AccountRef: HubAccountRef(a),
	}
	upstream := &hubTransportFake{response: &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}}
	m := &ModelHub{
		bindings: map[int64]HubBinding{binding.GroupID: binding},
		gateway:  &OpenAIGatewayService{accountRepo: hubTransportAccounts{account: a}, httpUpstream: upstream},
	}
	return m, a, task, upstream
}

func TestModelHubTransportSubmitOnce(t *testing.T) {
	m, a, task, upstream := newHubTransportFixture()
	a.Proxy = &Proxy{ID: 13, Protocol: "https", Host: "proxy.invalid", Port: 443, Status: StatusActive}
	a.ProxyID = &a.Proxy.ID
	upstream.err = errors.New("private transport information")
	upstream.response = nil
	payload := []byte(`{"model":"test/model"}`)
	_, err := m.hubSend(t.Context(), task, http.MethodPost, task.Path, payload)
	require.ErrorIs(t, err, errHubUpstream)
	require.NotContains(t, err.Error(), upstream.err.Error())
	require.Equal(t, 1, upstream.calls)
	require.Equal(t, a.ID, upstream.id)
	require.Equal(t, a.Concurrency, upstream.concurrency)
	require.Equal(t, a.Proxy.URL(), upstream.proxy)
	req := upstream.request
	require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
	require.True(t, HTTPUpstreamPublicHostsOnly(req.Context()))
	require.Equal(t, "https://hub.invalid/api/v1/videos", req.URL.String())
	require.Equal(t, http.MethodPost, req.Method)
	require.Equal(t, "Bearer SYNTHETIC", req.Header.Get("Authorization"))
	require.Equal(t, "application/json", req.Header.Get("Content-Type"))
	require.Equal(t, task.ID, req.Header.Get("Idempotency-Key"))
	require.Nil(t, req.GetBody)
	require.Equal(t, int64(len(payload)), req.ContentLength)
	got, err := io.ReadAll(req.Body)
	require.NoError(t, err)
	require.Equal(t, payload, got)
	for _, state := range []string{"reserved", "running", "review", "settled", "released"} {
		task.State = state
		_, err = m.hubSend(t.Context(), task, http.MethodPost, task.Path, payload)
		require.Error(t, err)
	}
	require.Equal(t, 1, upstream.calls)
}

func TestModelHubTransportEligibility(t *testing.T) {
	m, a, task, _ := newHubTransportFixture()
	a.Credentials["model_mapping"] = map[string]any{task.Model: task.Model}
	require.True(t, m.hubEligibleAccount(a, task.GroupID, ""))
	require.True(t, m.hubEligibleAccount(a, task.GroupID, task.Model))
	require.False(t, m.hubEligibleAccount(a, task.GroupID, "test/other"))
	require.False(t, m.hubEligibleAccount(a, task.GroupID+1, task.Model))
	cooldown := time.Now().Add(time.Minute)
	for name, change := range map[string]func(*Account){
		"paused":       func(a *Account) { a.Schedulable = false },
		"cooldown":     func(a *Account) { a.RateLimitResetAt = &cooldown },
		"shadow":       func(a *Account) { a.ParentAccountID = &a.ID },
		"synthetic":    func(a *Account) { a.Extra = map[string]any{"synthetic_ui_test": true} },
		"no_key":       func(a *Account) { delete(a.Credentials, "api_key") },
		"bad_key":      func(a *Account) { a.Credentials["api_key"] = "test\r\nheader" },
		"wrong_type":   func(a *Account) { a.Type = AccountTypeOAuth },
		"no_proxy":     func(a *Account) { a.ProxyID = &a.ID },
		"shared":       func(a *Account) { a.GroupIDs = append(a.GroupIDs, 14) },
		"privacy":      func(a *Account) { a.Groups = []*Group{{ID: a.GroupIDs[0], RequirePrivacySet: true}} },
		"no_group":     func(a *Account) { a.GroupIDs = nil },
		"missing_base": func(a *Account) { delete(a.Credentials, "base_url") },
		"wrong_base":   func(a *Account) { a.Credentials["base_url"] = "https://hub.invalid/other/api/v1" },
		"unsafe_base":  func(a *Account) { a.Credentials["base_url"] = "https://localhost/api/v1" },
	} {
		t.Run(name, func(t *testing.T) {
			m, a, task, _ := newHubTransportFixture()
			change(a)
			_, err := m.EligibleAccount(t.Context(), task.GroupID, a.ID, task.Model)
			require.ErrorIs(t, err, ErrNoAvailableAccounts)
		})
	}
}

func TestModelHubTransportRecoveryBoundToAccount(t *testing.T) {
	m, a, task, upstream := newHubTransportFixture()
	task.State, task.UpstreamID = "running", "job"
	a.Schedulable = false
	for _, origin := range []string{"", "https://hub.invalid", "https://region.invalid"} {
		task.PollOrigin = origin
		if origin == "" {
			origin = "https://hub.invalid"
		}
		for _, path := range []string{"/videos/job", "/videos/job/content?index=0", "/generation?id=job"} {
			resp, err := m.hubSend(t.Context(), task, http.MethodGet, path, nil)
			require.NoError(t, err)
			require.NoError(t, resp.Body.Close())
			req := upstream.request
			require.Equal(t, origin+"/api/v1"+path, req.URL.String())
			require.Equal(t, "Bearer SYNTHETIC", req.Header.Get("Authorization"))
			require.Empty(t, req.Header.Get("Idempotency-Key"))
			require.Nil(t, req.Body)
			require.True(t, HTTPUpstreamPublicHostsOnly(req.Context()))
			require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
		}
	}
	for _, base := range []string{"/images/jobs", "/audio/speech/jobs"} {
		job := *task
		job.Path, job.Capability = base, hub.Capability(base)
		require.True(t, hubReadPath(&job, base+"/job"))
		require.False(t, hubReadPath(&job, "/videos/job"))
	}
	calls := upstream.calls
	for _, path := range []string{"/images/jobs/job", "/audio/speech/jobs/job", "//other.invalid", "/videos/wrong", "/videos/job/content?index=-1", "/videos/job/content?index=0&x=1", "/generation?id=job&x=1", "/videos/%2e%2e", "/videos/job#frag"} {
		_, err := m.hubSend(t.Context(), task, http.MethodGet, path, nil)
		require.Error(t, err)
	}
	task.PollOrigin = "https://region.invalid.other.invalid"
	_, err := m.hubSend(t.Context(), task, http.MethodGet, "/videos/job", nil)
	require.Error(t, err)
	m.gateway.cfg = &config.Config{}
	policy := &m.gateway.cfg.Security.URLAllowlist
	policy.Enabled = true
	policy.UpstreamHosts = []string{"hub.invalid"}
	task.PollOrigin = "https://region.invalid"
	_, err = m.hubSend(t.Context(), task, http.MethodGet, "/videos/job", nil)
	require.Error(t, err)
	task.PollOrigin = ""
	for _, change := range []func(){
		func() { a.Credentials["api_key"] = "ROTATED" },
		func() {
			a.Credentials["api_key"] = "SYNTHETIC"
			a.Credentials["base_url"] = "https://other.invalid/api/v1"
			policy.Enabled = false
		},
		func() { a.Credentials["base_url"] = "https://hub.invalid/api/v1"; a.GroupIDs = nil },
		func() { a.GroupIDs = []int64{task.GroupID}; delete(m.bindings, task.GroupID) },
	} {
		change()
		_, err = m.hubSend(t.Context(), task, http.MethodGet, "/videos/job", nil)
		require.ErrorIs(t, err, ErrNoAvailableAccounts)
	}
	require.Equal(t, calls, upstream.calls)
}

func TestModelHubTransportOrigins(t *testing.T) {
	require.True(t, validHubOrigin("https://hub.invalid:443"))
	for _, raw := range []string{
		"", "https://", "http://hub.invalid", "https://*.invalid", "https://localhost",
		"https://[::1]", "https://user@hub.invalid", "https://hub.invalid/", "https://hub.invalid?x",
		"https://hub.invalid#", "https://hub.invalid:0", "https://hub.invalid:65536", "https://hub.invalid:", "https://hub.invalid.",
	} {
		require.False(t, validHubOrigin(raw), raw)
	}
}

func TestModelHubTransportCatalog(t *testing.T) {
	m, a, _, upstream := newHubTransportFixture()
	const contents = `{"data":[]}`
	for _, path := range hub.CatalogPaths() {
		upstream.response.Body = io.NopCloser(strings.NewReader(contents))
		b, err := m.FetchCatalog(t.Context(), a.ID, path)
		require.NoError(t, err)
		require.Equal(t, contents, string(b))
		require.Equal(t, http.MethodGet, upstream.request.Method)
		require.Equal(t, "https://hub.invalid/api/v1"+path, upstream.request.URL.String())
		require.True(t, HTTPUpstreamPublicHostsOnly(upstream.request.Context()))
		require.True(t, HTTPUpstreamRedirectsDisabled(upstream.request.Context()))
	}
	calls := upstream.calls
	for _, path := range []string{"/models?redirect=true", "/videos", "//other.invalid"} {
		_, err := m.FetchCatalog(t.Context(), a.ID, path)
		require.Error(t, err)
	}
	require.Equal(t, calls, upstream.calls)
	path := hub.CatalogPaths()[0]
	_, err := m.fetchCatalogPage(t.Context(), a.ID, path, "stale")
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
	require.Equal(t, calls, upstream.calls)
	upstream.response.StatusCode = http.StatusTemporaryRedirect
	upstream.response.Header = http.Header{"Location": []string{"https://other.invalid"}}
	_, err = m.FetchCatalog(t.Context(), a.ID, path)
	require.ErrorIs(t, err, errHubUpstream)
	require.Equal(t, calls+1, upstream.calls)
	upstream.response.StatusCode = http.StatusOK
	upstream.response.ContentLength = (16 << 20) + 1
	_, err = m.FetchCatalog(t.Context(), a.ID, path)
	require.ErrorIs(t, err, errHubUpstream)
}
