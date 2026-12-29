//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Only the single TLS-aware account test call and (for shadows) a parent
// lookup are implemented. Any alternate dispatch or state write fails the test.
type probeScript struct {
	HTTPUpstream
	AccountRepository
	parent *Account
	count  int
	handle func(*http.Request, string, int64, int) (*http.Response, error)
}

func (u *probeScript) GetByID(_ context.Context, id int64) (*Account, error) {
	if u.parent == nil || id != u.parent.ID {
		return nil, errors.New("missing fixture parent")
	}
	return u.parent, nil
}

func (u *probeScript) DoWithTLS(r *http.Request, proxy string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	u.count++
	return u.handle(r, proxy, id, concurrency)
}

func newProbeScript(format, wire string) (*AccountTestService, *Account, *probeScript) {
	up := &probeScript{handle: func(*http.Request, string, int64, int) (*http.Response, error) {
		return newJSONResponse(http.StatusOK, wire), nil
	}}
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Concurrency: 3,
		Credentials: map[string]any{"api_key": "fixture-key", "base_url": "https://fixture.invalid/v1"},
		Extra:       map[string]any{}}
	switch format {
	case "chat":
		a.Extra[openai_compat.ExtraKeyResponsesSupported] = false
	case "codex":
		a.Type = AccountTypeOAuth
		a.Credentials = map[string]any{"access_token": "fixture-access"}
	}
	return &AccountTestService{accountRepo: up, httpUpstream: up, cfg: &config.Config{}}, a, up
}

const (
	probeTextDelta   = "data: {\"type\":\"response.output_text.delta\",\"delta\":\"OK\"}\n\n"
	probeResponseEnd = "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n"
	probeChatDelta   = "data: {\"choices\":[{\"delta\":{\"content\":\"OK\"}}]}\n\n"
	probeChatStop    = "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"
	probeChatEnd     = "data: [DONE]\n\n"
)

func TestObserveOpenAIAccountTransport(t *testing.T) {
	const prompt = "题目：\"甲\" 和乙\n只返回代码 <&>"
	for _, format := range []string{"responses", "official", "codex", "shadow", "setup", "chat"} {
		t.Run(format, func(t *testing.T) {
			s, a, up := newProbeScript("responses", "")
			actual, expected, auth := "family/text:small", "responses", "fixture-key"
			proxy := &Proxy{ID: 5, Protocol: "https", Host: "relay.invalid", Port: 443}
			a.ProxyID, a.Proxy = &proxy.ID, proxy
			switch format {
			case "official":
				delete(a.Credentials, "base_url")
			case "codex", "shadow", "setup":
				expected, actual, auth = "codex", "gpt-5.6-sol", "fixture-access"
				a.Type = AccountTypeOAuth
				a.Credentials = map[string]any{"access_token": auth, "chatgpt_account_id": "fixture-org"}
				if format == "setup" {
					a.Type = AccountTypeSetupToken
				}
				if format == "shadow" {
					up.parent = &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Credentials: a.Credentials}
					a.ParentAccountID, a.Credentials = &up.parent.ID, map[string]any{}
				}
			case "chat":
				expected = "chat"
				a.Extra[openai_compat.ExtraKeyResponsesSupported] = true
				a.Extra[openai_compat.ExtraKeyResponsesMode] = string(openai_compat.ResponsesSupportModeForceChatCompletions)
			}
			mapped := actual
			if expected == "codex" {
				mapped = "gpt-5.6"
			}
			a.Credentials["model_mapping"] = map[string]any{"alias": mapped}
			a.Credentials[credKeyHeaderOverrideEnabled] = true
			a.Credentials[credKeyHeaderOverrides] = map[string]any{"x-fixture": "static", "x-caller": "{{user_id}}"}
			up.handle = func(req *http.Request, proxyURL string, id int64, concurrency int) (*http.Response, error) {
				require.Equal(t, a.ID, id)
				require.Equal(t, a.Concurrency, concurrency)
				require.Equal(t, proxy.URL(), proxyURL)
				require.Equal(t, http.MethodPost, req.Method)
				require.Nil(t, req.GetBody)
				require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
				require.Equal(t, HTTPUpstreamProfileOpenAI, HTTPUpstreamProfileFromContext(req.Context()))
				require.Equal(t, "Bearer "+auth, req.Header.Get("Authorization"))
				require.Equal(t, "text/event-stream", req.Header.Get("Accept"))
				require.Empty(t, getHeaderRaw(req.Header, "x-caller"))
				if expected != "codex" {
					require.Equal(t, "static", getHeaderRaw(req.Header, "x-fixture"))
				}
				body, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				payload := gjson.ParseBytes(body)
				require.Equal(t, actual, payload.Get("model").Str)
				require.True(t, payload.Get("stream").Bool())
				require.Equal(t, gjson.False, payload.Get("store").Type)
				for _, field := range []string{"tools", "tool_choice", "modalities", "audio", "previous_response_id"} {
					require.False(t, payload.Get(field).Exists(), field)
				}
				if expected == "chat" {
					require.Equal(t, int64(probeMaxTokens), payload.Get("max_completion_tokens").Int())
					require.Equal(t, "/v1/chat/completions", req.URL.Path)
					require.Equal(t, int64(1), payload.Get("messages.#").Int())
					require.Equal(t, "user", payload.Get("messages.0.role").Str)
					require.Equal(t, prompt, payload.Get("messages.0.content").Str)
					require.False(t, payload.Get("input").Exists())
					return newJSONResponse(200, probeChatDelta+probeChatStop+probeChatEnd), nil
				}
				require.Equal(t, int64(probeMaxTokens), payload.Get("max_output_tokens").Int())
				require.Equal(t, int64(1), payload.Get("input.#").Int())
				require.Equal(t, "user", payload.Get("input.0.role").Str)
				require.Equal(t, int64(1), payload.Get("input.0.content.#").Int())
				require.Equal(t, "input_text", payload.Get("input.0.content.0.type").Str)
				require.Equal(t, prompt, payload.Get("input.0.content.0.text").Str)
				require.False(t, payload.Get("messages").Exists())
				switch format {
				case "official":
					require.Equal(t, openaiPlatformAPIURL, req.URL.String())
					require.False(t, payload.Get("instructions").Exists())
					require.Empty(t, req.Header.Get("Originator"))
				case "responses":
					require.Equal(t, "/v1/responses", req.URL.Path)
					requireOpenAICodexProbeHeaders(t, req.Header)
				default:
					require.Equal(t, chatgptCodexAPIURL, req.URL.String())
					require.Equal(t, "fixture-org", req.Header.Get("ChatGPT-Account-Id"))
					require.Equal(t, gjson.False, payload.Get("store").Type)
					require.NotEmpty(t, req.Header.Get("Originator"))
				}
				resp := newJSONResponse(200, probeTextDelta+probeResponseEnd)
				resp.Header.Set("x-codex-primary-used-percent", "50")
				return resp, nil
			}
			ctx := WithHeaderOverrideRequestScope(t.Context(), 1, 2, nil)
			obs := s.ObserveOpenAIAccount(ctx, a, "alias", prompt)
			require.Equal(t, 1, up.count)
			require.Empty(t, obs.ErrorCode)
			require.Equal(t, expected, obs.Format)
			require.Equal(t, actual, obs.Model)
			require.Equal(t, "OK", obs.Output)
			require.NotNil(t, obs.FirstTokenMS)
			require.GreaterOrEqual(t, obs.DurationMS, *obs.FirstTokenMS)
			require.Empty(t, a.Extra["codex_5h_used_percent"])
			require.Nil(t, a.modelMappingCache)
			require.Nil(t, a.headerOverrideCache)
		})
	}
}

func TestObserveOpenAIAccountVisibleTiming(t *testing.T) {
	for _, format := range []string{"codex", "responses", "chat"} {
		t.Run(format, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, a, up := newProbeScript(format, "")
				up.handle = func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
					prelude := "data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"hidden\"}\n\n" +
						"data: {\"type\":\"response.output_text.delta\",\"delta\":\" \"}\n\n"
					content, end := probeTextDelta, probeResponseEnd
					if format == "chat" {
						prelude = probeSSE(`{"choices":[{"delta":{"role":"assistant","reasoning_content":"hidden","content":"<th"}}]}`) +
							probeSSE(`{"choices":[{"delta":{"content":"ink>internal</think> "}}]}`)
						content, end = probeChatDelta, probeChatStop+probeChatEnd
					}
					r, w := io.Pipe()
					t.Cleanup(func() { _ = w.Close() })
					go func() {
						_, _ = io.WriteString(w, ": ping\n\n"+prelude)
						time.Sleep(120 * time.Millisecond)
						_, _ = io.WriteString(w, content)
						time.Sleep(30 * time.Millisecond)
						_, _ = io.WriteString(w, end)
					}()
					return &http.Response{StatusCode: 200, Body: r}, nil
				}
				obs := s.ObserveOpenAIAccount(t.Context(), a, "text", "question")
				require.Empty(t, obs.ErrorCode)
				require.Equal(t, " OK", obs.Output)
				require.NotNil(t, obs.FirstTokenMS)
				require.Equal(t, int64(120), *obs.FirstTokenMS)
				require.Equal(t, int64(150), obs.DurationMS)
			})
		})
	}
}

func TestObserveOpenAIAccountRespectsRouting(t *testing.T) {
	for _, tc := range []struct{ format, want string }{
		{"responses", "public"},
		{"chat", "mapped"},
	} {
		t.Run(tc.format, func(t *testing.T) {
			s, a, up := newProbeScript(tc.format, "")
			a.Extra["openai_passthrough"] = true
			a.Credentials["model_mapping"] = map[string]any{"public": "mapped"}
			up.handle = func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
				data, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.Equal(t, tc.want, gjson.GetBytes(data, "model").Str)
				return newJSONResponse(http.StatusBadRequest, "not exposed"), nil
			}
			obs := s.ObserveOpenAIAccount(t.Context(), a, "public", "question")
			require.Equal(t, tc.want, obs.Model)
			require.Equal(t, "upstream_400", obs.ErrorCode)
			require.Equal(t, 1, up.count)
		})
	}
	s, a, up := newProbeScript("responses", "")
	s.cfg.Security.URLAllowlist.Enabled = true
	s.cfg.Security.URLAllowlist.UpstreamHosts = []string{"allowed.invalid"}
	require.Equal(t, "invalid_configuration", s.ObserveOpenAIAccount(t.Context(), a, "text", "q").ErrorCode)
	require.Zero(t, up.count)

	s, a, up = newProbeScript("codex", "")
	up.parent = &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusError, Credentials: a.Credentials}
	a.ParentAccountID, a.Credentials = &up.parent.ID, nil
	require.Equal(t, "unsupported_account", s.ObserveOpenAIAccount(t.Context(), a, "text", "q").ErrorCode)
	require.Zero(t, up.count)
}

func TestObserveOpenAIAccountLeavesNormalConnectionTestsUnchanged(t *testing.T) {
	for _, format := range []string{"responses", "codex", "chat"} {
		t.Run(format, func(t *testing.T) {
			s, a, up := newProbeScript(format, "")
			up.handle = func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
				data, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.NotNil(t, req.GetBody)
				require.False(t, HTTPUpstreamRedirectsDisabled(req.Context()))
				require.False(t, gjson.GetBytes(data, "max_output_tokens").Exists())
				require.False(t, gjson.GetBytes(data, "max_completion_tokens").Exists())
				if format == "chat" {
					require.Equal(t, "original", gjson.GetBytes(data, "messages.0.content").Str)
					return newJSONResponse(200, probeChatDelta+probeChatStop+probeChatEnd), nil
				}
				require.Equal(t, "hi", gjson.GetBytes(data, "input.0.content.0.text").Str)
				return newJSONResponse(200, probeTextDelta+probeResponseEnd), nil
			}
			c, recorder := newTestContext()
			require.NoError(t, s.testOpenAIAccountConnection(c, a, "text", "original", ""))
			require.Contains(t, recorder.Body.String(), `"success":true`)
			require.Equal(t, 1, up.count)
		})
	}
}

func TestObserveOpenAIAccountRejectsBeforeDispatch(t *testing.T) {
	for _, tc := range []struct {
		name, model, prompt, code string
		change                    func(*Account)
	}{
		{"foreign", "text", "q", "unsupported_account", func(a *Account) { a.Platform = PlatformGrok }},
		{"inactive", "text", "q", "unsupported_account", func(a *Account) { a.Status = StatusError }},
		{"synthetic", "text", "q", "unsupported_account", func(a *Account) { a.Extra["synthetic_ui_test"] = true }},
		{"no_model", "", "q", "unsupported_model", nil},
		{"invalid_model", "x@other", "q", "unsupported_model", nil},
		{"unmapped", "other", "q", "unsupported_model", func(a *Account) { a.Credentials["model_mapping"] = map[string]any{"alias": "text"} }},
		{"mapped_media", "alias", "q", "unsupported_model", func(a *Account) { a.Credentials["model_mapping"] = map[string]any{"alias": "vendor/gpt-image-2"} }},
		{"non_text_capability", "text", "q", "unsupported_model", func(a *Account) { a.Credentials["openai_capabilities"] = []any{"embeddings"} }},
		{"no_prompt", "text", "  ", "invalid_prompt", nil},
		{"long_prompt", "text", strings.Repeat("题", 4001), "invalid_prompt", nil},
		{"control_prompt", "text", "a\x00b", "invalid_prompt", nil},
		{"invalid_endpoint", "text", "q", "invalid_configuration", func(a *Account) { a.Credentials["base_url"] = "file:///fixture" }},
		{"unresolved_proxy", "text", "q", "invalid_configuration", func(a *Account) { a.ProxyID = &a.ID }},
		{"missing_credentials", "text", "q", "invalid_configuration", func(a *Account) { delete(a.Credentials, "api_key") }},
		{"missing_parent", "text", "q", "invalid_configuration", func(a *Account) { a.Type = AccountTypeOAuth; a.ParentAccountID = &a.ID }},
		{"no_agent_task", "text", "q", "invalid_configuration", func(a *Account) { a.Type = AccountTypeOAuth; a.Credentials["auth_mode"] = OpenAIAuthModeAgentIdentity }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, a, up := newProbeScript("responses", "")
			if tc.change != nil {
				tc.change(a)
			}
			obs := s.ObserveOpenAIAccount(t.Context(), a, tc.model, tc.prompt)
			require.Equal(t, tc.code, obs.ErrorCode)
			require.Empty(t, obs.Output)
			require.Nil(t, obs.FirstTokenMS)
			require.Zero(t, up.count)
		})
	}
	for _, model := range []string{"gpt-image-2", "dall-e-3", "gpt-audio", "sora-2", "tts-1", "gpt-4o-realtime-preview", "gpt-4o-mini-search-preview", "grok-imagine-video", "deepseek-tools-search", "text-embedding-3-small"} {
		require.False(t, probeTextModel(model), model)
	}
}

type probeErrorBody struct {
	closed bool
}

func (b *probeErrorBody) Read([]byte) (int, error) { panic("HTTP error body must not be read") }
func (b *probeErrorBody) Close() error             { b.closed = true; return nil }

func TestObserveOpenAIAccountDialFailure(t *testing.T) {
	s, a, up := newProbeScript("responses", "")
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			return nil, io.ErrUnexpectedEOF
		},
	}}
	defer client.CloseIdleConnections()
	up.handle = func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
		return client.Do(req)
	}
	var run ProbeRun
	gradeProbe(&run, s.ObserveOpenAIAccount(t.Context(), a, "text", "question"))
	require.Equal(t, "error", run.Status)
	require.Equal(t, "not_sent", run.ErrorCode)
	require.Equal(t, 1, up.count)
}

func TestObserveOpenAIAccountDelivery(t *testing.T) {
	failure := errors.New("private diagnostics")
	dial := fmt.Errorf("connect: %w", &net.OpError{Op: "dial", Err: failure})
	unsent := &PluginTransportError{Code: "TEST", RequestSent: false}
	for _, tc := range []struct {
		name, event  string
		err          error
		response     int
		status, code string
	}{
		{"preflight", "observable", failure, 0, "error", "not_sent"},
		{"connecting", "connecting", failure, 0, "error", "not_sent"},
		{"dial", "", dial, 0, "error", "not_sent"},
		{"dns", "", &net.DNSError{Err: "fixture"}, 0, "error", "not_sent"},
		{"plugin unsent", "", fmt.Errorf("plugin: %w", unsent), 0, "error", "not_sent"},
		{"plugin sent", "", &PluginTransportError{RequestSent: true}, 0, "unknown", "transport_error"},
		{"ambiguous", "", failure, 0, "unknown", "transport_error"},
		{"connected", "connected", dial, 0, "unknown", "transport_error"},
		{"headers", "headers", failure, 0, "unknown", "transport_error"},
		{"write failed", "write", failure, 0, "unknown", "transport_error"},
		{"conflicting evidence", "write", unsent, 0, "unknown", "transport_error"},
		{"response overrides", "observable", dial, 200, "unknown", "transport_error"},
		{"missing return", "observable", nil, 0, "unknown", "transport_error"},
		{"preflight canceled", "observable", context.Canceled, 0, "error", "not_sent"},
		{"preflight deadline", "connecting", context.DeadlineExceeded, 0, "error", "not_sent"},
		{"connected deadline", "connected", context.DeadlineExceeded, 0, "error", "timeout"},
		{"connected canceled", "connected", context.Canceled, 0, "unknown", "canceled"},
		{"http refusal", "observable", failure, 408, "error", "upstream_408"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, a, up := newProbeScript("responses", "")
			up.handle = func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
				require.Nil(t, req.GetBody)
				require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
				trace := httptrace.ContextClientTrace(req.Context())
				require.NotNil(t, trace)
				switch tc.event {
				case "observable":
					MarkHTTPUpstreamDeliveryObservable(req)
				case "connecting":
					trace.GetConn("fixture.invalid")
				case "connected":
					trace.GotConn(httptrace.GotConnInfo{})
				case "headers":
					trace.WroteHeaders()
				case "write":
					trace.WroteRequest(httptrace.WroteRequestInfo{Err: failure})
				}
				if tc.response != 0 {
					return &http.Response{StatusCode: tc.response, Body: http.NoBody}, tc.err
				}
				return nil, tc.err
			}
			var run ProbeRun
			gradeProbe(&run, s.ObserveOpenAIAccount(t.Context(), a, "text", "question"))
			require.Equal(t, tc.status, run.Status)
			require.Equal(t, tc.code, run.ErrorCode)
			require.Empty(t, run.Output)
			require.Nil(t, run.FirstTokenMS)
			require.Equal(t, 1, up.count)
		})
	}
}

func TestObserveOpenAIAccountFailureIsReadOnly(t *testing.T) {
	for _, format := range []string{"codex", "responses", "chat", "agent"} {
		for _, status := range []int{307, 400, 401, 408, 429, 503} {
			t.Run(fmt.Sprintf("%s/%d", format, status), func(t *testing.T) {
				s, a, up := newProbeScript(format, "")
				if format == "agent" {
					key, private := newTestAgentIdentityKey(t)
					a.Type = AccountTypeOAuth
					a.Credentials = map[string]any{"auth_mode": OpenAIAuthModeAgentIdentity, "agent_runtime_id": key.runtimeID, "agent_private_key": private, "task_id": key.taskID}
				}
				body := &probeErrorBody{}
				up.handle = func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
					if format == "agent" {
						require.True(t, strings.HasPrefix(req.Header.Get("Authorization"), "AgentAssertion "))
					}
					header := http.Header{}
					header.Set("x-codex-primary-used-percent", "100")
					header.Set("x-codex-primary-reset-after-seconds", "600")
					return &http.Response{StatusCode: status, Header: header, Body: body}, nil
				}
				obs := s.ObserveOpenAIAccount(t.Context(), a, "text", "question")
				require.Equal(t, fmt.Sprintf("upstream_%d", status), obs.ErrorCode)
				require.True(t, body.closed)
				require.Equal(t, 1, up.count)
				require.Empty(t, obs.Output)
				require.Nil(t, obs.FirstTokenMS)
				require.Equal(t, StatusActive, a.Status)
				require.Nil(t, a.RateLimitResetAt)
				require.Empty(t, a.Extra["codex_5h_used_percent"])
			})
		}
	}
	for _, tc := range []struct {
		err  error
		code string
	}{
		{errors.New("private upstream diagnostics"), "transport_error"},
		{context.DeadlineExceeded, "timeout"},
		{context.Canceled, "canceled"},
	} {
		s, a, up := newProbeScript("codex", "")
		up.handle = func(*http.Request, string, int64, int) (*http.Response, error) { return nil, tc.err }
		obs := s.ObserveOpenAIAccount(t.Context(), a, "text", "question")
		require.Equal(t, tc.code, obs.ErrorCode)
		require.Empty(t, obs.Output)
		require.Equal(t, 1, up.count)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s, a, up := newProbeScript("codex", "")
	require.Equal(t, "canceled", s.ObserveOpenAIAccount(ctx, a, "text", "question").ErrorCode)
	require.Zero(t, up.count)
}
