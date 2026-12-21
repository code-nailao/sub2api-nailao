//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Only reads are implemented. Any attempted write or alternate delivery fails the test.
type capabilityRepo struct {
	AccountRepository
	account Account
}

func (r *capabilityRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	a := r.account
	a.ID = id
	return &a, nil
}

type capabilityUpstream struct {
	HTTPUpstream
	calls  atomic.Int32
	handle func(*http.Request) (*http.Response, error)
}

func (u *capabilityUpstream) DoWithTLS(req *http.Request, _ string, _ int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	u.calls.Add(1)
	return u.handle(req)
}

func capabilityFixture() (*AccountTestService, *Account, *capabilityUpstream) {
	repo := &capabilityRepo{account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "fixture-key", "base_url": "https://fixture.invalid", "model_mapping": map[string]any{"alias": "actual", "alias2": "actual", "different": "other"}},
		Extra:       map[string]any{},
	}}
	up := &capabilityUpstream{handle: func(*http.Request) (*http.Response, error) { return newJSONResponse(200, capabilityText("wrong")), nil }}
	return &AccountTestService{accountRepo: repo, httpUpstream: up, cfg: &config.Config{}}, &repo.account, up
}

func capabilityPreview(t *testing.T, s *AccountTestService, id int64, model, kind string) AccountCapabilityRequest {
	t.Helper()
	report, err := s.AccountCapabilityStatus(t.Context(), id, model)
	require.NoError(t, err)
	return AccountCapabilityRequest{ModelID: model, Protocol: report.Protocol, RouteID: report.RouteID, Capability: kind,
		ConfirmCost: true, ConfirmMaxTurns: capabilityResult(t, report, kind).MaxTurns}
}

func capabilityResult(t *testing.T, report *AccountCapabilityReport, kind string) accountCapabilityResult {
	t.Helper()
	for _, row := range report.Results {
		if row.Capability == kind {
			return row
		}
	}
	t.Fatalf("missing capability %q", kind)
	return accountCapabilityResult{}
}

func TestAccountCapabilityScope(t *testing.T) {
	s, a, up := capabilityFixture()
	in := capabilityPreview(t, s, 1, "alias", "image")
	require.NotEmpty(t, in.RouteID)
	require.Equal(t, APIProtocolResponses, in.Protocol)
	require.Zero(t, up.calls.Load())
	report, err := s.CheckAccountCapability(t.Context(), 1, in)
	require.NoError(t, err)
	require.Equal(t, "actual", report.Model)
	require.Equal(t, "wrong_answer", report.Results[0].Status)
	require.NotNil(t, report.Results[0].CheckedAt)
	for _, result := range report.Results[1:] {
		require.Equal(t, "untested", result.Status)
		require.Nil(t, result.CheckedAt)
	}
	alias := capabilityPreview(t, s, 1, "alias2", "image")
	require.Equal(t, in.RouteID, alias.RouteID)
	_, err = s.CheckAccountCapability(t.Context(), 1, alias)
	require.Equal(t, "CAPABILITY_COOLDOWN", infraerrors.Reason(err))
	require.NotEqual(t, in.RouteID, capabilityPreview(t, s, 1, "different", "image").RouteID)
	require.NotEqual(t, in.RouteID, capabilityPreview(t, s, 2, "alias", "image").RouteID)
	a.UpdatedAt = time.Now()
	require.Equal(t, in.RouteID, capabilityPreview(t, s, 1, "alias", "image").RouteID)
	proxyID := int64(7)
	changes := []func(){
		func() { a.Credentials["api_key"] = "rotated-key" },
		func() { a.Credentials["base_url"] = "https://changed.invalid" },
		func() {
			a.ProxyID = &proxyID
			a.Proxy = &Proxy{ID: proxyID, Protocol: "http", Host: "proxy.invalid", Port: 80}
		},
		func() { a.Proxy.Password = "rotated"; a.Proxy.Username = "fixture" },
		func() {
			a.Credentials["header_override_enabled"] = true
			a.Credentials["header_overrides"] = map[string]any{"X-Test-Header": "fixture-value"}
		},
		func() { a.Credentials["model_mapping"].(map[string]any)["alias"] = "new-model" },
		func() { a.Extra["openai_passthrough"] = true },
		func() { a.Extra[openai_compat.ExtraKeyResponsesMode] = "force_responses" },
		func() { a.Extra[openai_compat.ExtraKeyResponsesMode] = "force_chat_completions" },
	}
	for _, change := range changes {
		change()
		next, err := s.AccountCapabilityStatus(t.Context(), 1, "alias")
		require.NoError(t, err)
		require.NotEmpty(t, next.RouteID)
		require.NotEqual(t, in.RouteID, next.RouteID)
		require.Equal(t, "untested", next.Results[0].Status)
		_, err = s.CheckAccountCapability(t.Context(), 1, in)
		require.Equal(t, "CAPABILITY_ROUTE", infraerrors.Reason(err))
		in = capabilityPreview(t, s, 1, "alias", "image")
	}
	require.Equal(t, APIProtocolChatCompletions, in.Protocol)
	require.EqualValues(t, 1, up.calls.Load())
	report, err = s.CheckAccountCapability(t.Context(), 1, in)
	require.NoError(t, err)
	require.Equal(t, "new-model", report.Model)
	require.Equal(t, "responses_only", report.Results[2].Limitation)
	require.Equal(t, "unknown", report.Results[0].Status) // Responses event on Chat
	encoded, err := json.Marshal(report)
	require.NoError(t, err)
	for _, private := range []string{"rotated", "invalid", "fixture", "wrong\"", "data:image", "Authorization"} {
		require.NotContains(t, string(encoded), private)
	}
}

func TestAccountCapabilityNoSendWithoutConsentOrSafeRoute(t *testing.T) {
	s, a, up := capabilityFixture()
	in := capabilityPreview(t, s, 1, "alias", "image")
	for _, mutate := range []func(*AccountCapabilityRequest){
		func(r *AccountCapabilityRequest) { r.ConfirmCost = false },
		func(r *AccountCapabilityRequest) { r.RouteID = "" },
		func(r *AccountCapabilityRequest) { r.ModelID = "*" },
		func(r *AccountCapabilityRequest) { r.ModelID = "different" },
		func(r *AccountCapabilityRequest) { r.Protocol = APIProtocolChatCompletions },
		func(r *AccountCapabilityRequest) { r.ModelID = "unmapped" },
	} {
		bad := in
		mutate(&bad)
		_, err := s.CheckAccountCapability(t.Context(), 1, bad)
		require.Error(t, err)
	}
	for _, kind := range []string{"", "all", "custom", "clock", "video", "video_audio", "persistent", "persistent_disabled"} {
		in.Capability = kind
		_, err := s.CheckAccountCapability(t.Context(), 1, in)
		require.Error(t, err)
	}
	a.Extra[openai_compat.ExtraKeyResponsesSupported] = false
	for _, kind := range []string{"audio_pcm", "clock_call", "video_read_call", "clock", "video", "video_audio", "persistent", "persistent_disabled"} {
		_, err := s.CheckAccountCapability(t.Context(), 1, capabilityPreview(t, s, 1, "alias", kind))
		require.Error(t, err)
	}
	wildcard, err := s.AccountCapabilityStatus(t.Context(), 1, "*")
	require.NoError(t, err)
	require.Empty(t, wildcard.RouteID)
	require.Equal(t, "model", wildcard.Results[0].Limitation)
	parent := int64(2)
	for _, change := range []func(){
		func() { a.Extra["synthetic_ui_test"] = true },
		func() { delete(a.Extra, "synthetic_ui_test"); a.Credentials["project_id"] = "bound" },
		func() { delete(a.Credentials, "project_id"); a.Type = AccountTypeOAuth },
		func() { a.Type = AccountTypeAPIKey; a.ParentAccountID = &parent },
		func() { a.ParentAccountID = nil; a.ProxyID = &parent },
		func() {
			a.ProxyID = nil
			a.Credentials["header_override_enabled"] = true
			a.Credentials["header_overrides"] = map[string]any{"OpenAI-Project": "fixture"}
		},
		func() { delete(a.Credentials, "header_overrides"); a.Credentials["base_url"] = "not-a-url" },
		func() {
			a.Credentials["base_url"] = "https://fixture.invalid"
			a.Credentials["model_mapping"] = map[string]any{"alias": "gpt-image-2"}
		},
	} {
		change()
		report, err := s.AccountCapabilityStatus(t.Context(), 1, "alias")
		require.NoError(t, err)
		require.Empty(t, report.RouteID)
		for _, row := range report.Results {
			require.Equal(t, "untested", row.Status)
			require.NotEmpty(t, row.Limitation)
		}
	}
	require.Zero(t, up.calls.Load())
}

func TestAccountCapabilityInFlightChange(t *testing.T) {
	s, a, up := capabilityFixture()
	in := capabilityPreview(t, s, 1, "alias", "image")
	up.handle = func(*http.Request) (*http.Response, error) {
		a.Credentials["api_key"] = "replacement"
		return newJSONResponse(200, capabilityText("wrong")), nil
	}
	_, err := s.CheckAccountCapability(t.Context(), 1, in)
	require.Equal(t, "CAPABILITY_RESULT_STALE", infraerrors.Reason(err))
	report, err := s.AccountCapabilityStatus(t.Context(), 1, "alias")
	require.NoError(t, err)
	require.Equal(t, "untested", report.Results[0].Status)
	require.EqualValues(t, 1, up.calls.Load())
}

func TestAccountCapabilityRejectsBoundHeadersAndURLLikeModels(t *testing.T) {
	s, a, up := capabilityFixture()
	in := capabilityPreview(t, s, 1, "alias", "clock")
	a.Credentials["header_override_enabled"] = true
	for _, name := range []string{openAIChatSessionIDHeader, openCodeSessionHeader, codexParentThreadIDHeader,
		"X-Codex-Window-ID", "OpenAI-Organization", "Idempotency-Key"} {
		a.Credentials["header_overrides"] = map[string]any{name: "bound"}
		report, err := s.AccountCapabilityStatus(t.Context(), 1, "alias")
		require.NoError(t, err)
		require.Empty(t, report.RouteID, name)
		require.Equal(t, "binding", capabilityResult(t, report, "clock").Limitation)
		_, err = s.CheckAccountCapability(t.Context(), 1, in)
		require.Equal(t, "CAPABILITY_ROUTE", infraerrors.Reason(err))
	}
	delete(a.Credentials, "header_overrides")
	a.Extra[openai_compat.ExtraKeyResponsesMode] = "force_chat_completions"
	a.Extra[OpenAIChatSessionIDExtraKey] = true
	require.Empty(t, capabilityPreview(t, s, 1, "alias", "audio_mp3").RouteID)
	delete(a.Extra, OpenAIChatSessionIDExtraKey)
	delete(a.Credentials, "model_mapping")
	for _, name := range []string{"https://fixture.invalid", "file:///clip", "test/../model"} {
		require.Empty(t, capabilityPreview(t, s, 1, name, "audio_mp3").RouteID)
	}
	a.Credentials["model_mapping"] = map[string]any{"alias": "https://fixture.invalid"}
	require.Empty(t, capabilityPreview(t, s, 1, "alias", "audio_mp3").RouteID)
	require.Zero(t, up.calls.Load())
}

func TestAccountCapabilitySingleDispatch(t *testing.T) {
	for _, tc := range []struct {
		name       string
		code       int
		body, want string
	}{
		{"unauthorized", 401, "private", "error"},
		{"rate limit", 429, "private", "error"},
		{"request timeout", 408, "private", "unknown"},
		{"redirect", 307, "private", "unknown"},
		{"too large", 200, capabilityText("wrong") + strings.Repeat(" ", capabilityMaxBody), "unknown"},
		{"transport error", 0, "", "unknown"},
		{"structured rejection", 400, `{"error":{"type":"invalid_request_error","message":"Unsupported input type: input_audio"}}`, "rejected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, up := capabilityFixture()
			s.openaiGatewayService = &OpenAIGatewayService{}
			up.handle = func(r *http.Request) (*http.Response, error) {
				require.Nil(t, r.GetBody)
				require.True(t, HTTPUpstreamRedirectsDisabled(r.Context()))
				deadline, ok := r.Context().Deadline()
				require.True(t, ok)
				require.LessOrEqual(t, time.Until(deadline), capabilityTimeout)
				require.Equal(t, "/v1/responses", r.URL.Path)
				require.Equal(t, "Bearer fixture-key", r.Header.Get("Authorization"))
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.Equal(t, "actual", gjson.GetBytes(body, "model").Str)
				require.NotContains(t, string(body), "fixture-key")
				if tc.code == 0 {
					return nil, errors.New("private transport error")
				}
				return newJSONResponse(tc.code, tc.body), nil
			}
			in := capabilityPreview(t, s, 1, "alias", "audio_wav")
			report, err := s.CheckAccountCapability(t.Context(), 1, in)
			require.NoError(t, err)
			require.Equal(t, tc.want, report.Results[1].Status)
			require.False(t, s.openaiGatewayService.responsesCapabilities.active())
			_, err = s.CheckAccountCapability(t.Context(), 1, in)
			require.Equal(t, "CAPABILITY_COOLDOWN", infraerrors.Reason(err))
			require.EqualValues(t, 1, up.calls.Load())
		})
	}
}

func TestAccountCapabilityChatTargetAndIndependentCooldown(t *testing.T) {
	s, a, up := capabilityFixture()
	a.Extra[openai_compat.ExtraKeyResponsesMode] = "force_chat_completions"
	a.Credentials["header_override_enabled"] = true
	a.Credentials["header_overrides"] = map[string]any{"x-fixture": "check"}
	up.handle = func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		require.Equal(t, "check", getHeaderRaw(r.Header, "x-fixture"))
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		root := gjson.ParseBytes(body)
		require.Equal(t, "actual", root.Get("model").Str)
		require.False(t, root.Get("input").Exists())
		require.Equal(t, "user", root.Get("messages.0.role").Str)
		require.False(t, root.Get("previous_response_id").Exists())
		require.False(t, root.Get("tools").Exists())
		return newJSONResponse(200, capabilityFrame(`{"choices":[{"index":0,"delta":{"content":"no answer"},"finish_reason":"stop"}]}`)+capabilityFrame("[DONE]")), nil
	}
	for _, kind := range []string{"image", "audio_wav", "image_wav", "audio_mp3"} {
		in := capabilityPreview(t, s, 1, "alias", kind)
		require.Equal(t, APIProtocolChatCompletions, in.Protocol)
		report, err := s.CheckAccountCapability(t.Context(), 1, in)
		require.NoError(t, err)
		for _, row := range report.Results {
			if row.Capability == kind {
				require.Equal(t, "wrong_answer", row.Status)
			}
		}
	}
	require.EqualValues(t, 4, up.calls.Load())
}

func TestAccountCapabilityHistoryBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var m accountCapabilityChecks
		key := capabilityKey{route: "fixed", kind: "image"}
		for i := range capabilityMaxRecords {
			next := capabilityKey{route: strconv.Itoa(i), kind: key.kind}
			require.NoError(t, m.begin(1, next, time.Now()))
			m.finish(1, next, accountCapabilityResult{Status: "unknown"}, time.Now())
		}
		require.Equal(t, "CAPABILITY_BUSY", infraerrors.Reason(m.begin(2, key, time.Now())))
		require.Equal(t, "CAPABILITY_COOLDOWN", infraerrors.Reason(m.begin(1, capabilityKey{route: "0", kind: key.kind}, time.Now())))
		require.Len(t, m.results, capabilityMaxRecords)
		time.Sleep(capabilityLifetime)
		require.NoError(t, m.begin(2, key, time.Now()))
		require.Empty(t, m.results)
	})
}

func TestAccountCapabilityLimitsAndExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, up := capabilityFixture()
		up.handle = func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		for _, id := range []int64{1, 2} {
			in := capabilityPreview(t, s, id, "alias", "image")
			go func() {
				if _, err := s.CheckAccountCapability(ctx, id, in); err != nil {
					t.Error(err)
				}
			}()
			synctest.Wait()
			if id == 1 {
				_, err := s.CheckAccountCapability(ctx, 1, capabilityPreview(t, s, 1, "different", "audio_wav"))
				require.Equal(t, "CAPABILITY_BUSY", infraerrors.Reason(err))
			}
		}
		_, err := s.CheckAccountCapability(ctx, 3, capabilityPreview(t, s, 3, "alias", "image"))
		require.Equal(t, "CAPABILITY_BUSY", infraerrors.Reason(err))
		require.EqualValues(t, 2, up.calls.Load())
		cancel()
		synctest.Wait()
		in := capabilityPreview(t, s, 3, "alias", "image")
		report, err := s.CheckAccountCapability(t.Context(), 3, in)
		require.NoError(t, err)
		require.False(t, report.Busy)
		require.Equal(t, "unknown", report.Results[0].Status)
		require.True(t, report.Results[0].TimedOut)
		require.Equal(t, capabilityTimeout.Milliseconds(), report.Results[0].DurationMS)
		require.EqualValues(t, 3, up.calls.Load())
		time.Sleep(capabilityCooldown - time.Second)
		_, err = s.CheckAccountCapability(t.Context(), 3, in)
		require.Equal(t, "CAPABILITY_COOLDOWN", infraerrors.Reason(err))
		time.Sleep(time.Second)
		_, err = s.CheckAccountCapability(t.Context(), 3, in)
		require.NoError(t, err)
		time.Sleep(capabilityLifetime)
		expired, err := s.AccountCapabilityStatus(t.Context(), 3, "alias")
		require.NoError(t, err)
		require.Equal(t, "untested", expired.Results[0].Status)
		require.Nil(t, expired.Results[0].CheckedAt)
		require.EqualValues(t, 4, up.calls.Load())
	})
}
