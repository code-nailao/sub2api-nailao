//go:build unit

package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSmartCodexModelAllowed(t *testing.T) {
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	for _, model := range []string{
		"gpt-5.4", "OpenAI/GPT_5.4", "gpt5.4mini-high", "gpt-5.4-nano", "gpt-5.4-openai-compact",
		"gpt-5.3codexspark-xhigh", "GPT 5.3 Codex high", "gpt-5.5-pro-max", "gpt-5.6-sol-2026-07-09",
		"gpt-6.2-sol-high", "gpt-6.3-astra-max", "openai/gpt-6.3-astra-2026-10-01", "codex-auto-review", "custom",
	} {
		require.True(t, smartCodexModelAllowed(a, model), model)
	}
	for _, model := range []string{
		"gpt-5", "gpt-5-mini", "gpt-5-nano", "OPENAI/GPT_5_MINI_HIGH", "gpt-5.1", "gpt-5.1-codex",
		"gpt-5.1-codex-max", "gpt-5.1-codex-mini", "gpt-5.2-codex", "gpt-5-codex", "codex-mini-latest",
		"gpt-5.4-other", "custom-codex", "gpt-5.40", "gpt-5.7",
	} {
		require.False(t, smartCodexModelAllowed(a, model), model)
		require.True(t, smartCodexModelAllowed(&Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey}, model), model)
		require.True(t, smartCodexModelAllowed(&Account{Platform: PlatformGrok, Type: AccountTypeOAuth}, model), model)
	}
	require.Nil(t, a.modelMappingCache, "preflight must not populate the mapping cache")
	require.Nil(t, a.preparedMapping, "preflight must not modify the prepared snapshot")
}

func smartCodexResponse(status int, kind, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {kind}}, Body: io.NopCloser(strings.NewReader(body))}
}

func smartCodexForward(t *testing.T, ctx context.Context, a *Account, path string, body []byte, u *httpUpstreamRecorder) error {
	t.Helper()
	c := newOpenAICompactFallbackTestContext(t, path)
	c.Request.Header.Set("Content-Type", "application/json")
	if HasCompactionTriggerInInput(body) {
		MarkOpenAINativeCompactionV2(c)
	}
	s := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{OpenAICompactModel: "global-compact"}}, httpUpstream: u}
	_, err := s.Forward(ctx, c, a, body)
	return err
}

func TestSmartCodexForwardModel(t *testing.T) {
	const regular, compact = "/v1/responses", "/v1/responses/compact"
	for _, tc := range []struct {
		name, path, model, want     string
		ordinary, compression       map[string]any
		passthrough, legacy, apiKey bool
	}{
		{name: "no implicit global", path: compact, model: "gpt-5.4", want: "gpt-5.4"},
		{name: "passthrough no implicit global", path: compact, model: "gpt-5.4", want: "gpt-5.4", passthrough: true},
		{name: "ordinary key global", path: compact, model: "gpt-5.4", want: "global-compact", legacy: true},
		{name: "ordinary passthrough global", path: compact, model: "gpt-5.4", want: "global-compact", legacy: true, passthrough: true},
		{name: "exact compact wins", path: compact, model: "team", ordinary: map[string]any{"team": "gpt-5.4"}, compression: map[string]any{"team": "custom-compact"}, want: "custom-compact"},
		{name: "verbatim compact target", path: compact, model: "team", compression: map[string]any{"team": "codex-custom-compact"}, want: "codex-custom-compact"},
		{name: "verbatim second compact target", path: compact, model: "team", ordinary: map[string]any{"team": "gpt-5-mini"}, compression: map[string]any{"gpt-5-mini": "codex-custom-compact"}, want: "codex-custom-compact"},
		{name: "passthrough verbatim compact target", path: compact, model: "team", compression: map[string]any{"team": "gpt-5-mini"}, want: "gpt-5-mini", passthrough: true},
		{name: "passthrough preserves original", path: regular, model: "gpt-5-mini", want: "gpt-5-mini", passthrough: true},
		{name: "retired compact target", path: compact, model: "team", compression: map[string]any{"team": "gpt-5.5"}},
		{name: "compact after exact ordinary", path: compact, model: "team", ordinary: map[string]any{"team": "gpt-5.4"}, compression: map[string]any{"gpt-5.4": "custom-compact"}, want: "custom-compact"},
		{name: "passthrough exact compact", path: compact, model: "team", compression: map[string]any{"team": "custom-compact"}, want: "custom-compact", passthrough: true},
		{name: "wildcard compact denied", path: compact, model: "team", compression: map[string]any{"*": "other"}},
		{name: "passthrough rejects wildcard compact", path: compact, model: "team", compression: map[string]any{"*": "other"}, passthrough: true},
		{name: "wildcard before exact compact", path: compact, model: "team", ordinary: map[string]any{"*": "gpt-5.4"}, compression: map[string]any{"gpt-5.4": "custom-compact"}},
		{name: "wildcard after exact ordinary", path: compact, model: "team", ordinary: map[string]any{"team": "gpt-5.4"}, compression: map[string]any{"gpt-*": "custom-compact"}},
		{name: "exact compact overrides wildcard ordinary", path: compact, model: "team", ordinary: map[string]any{"*": "gpt-5.4"}, compression: map[string]any{"team": "custom-compact"}, want: "custom-compact"},
		{name: "ordinary wildcard", path: regular, model: "team", ordinary: map[string]any{"*": "gpt-5.4"}},
		{name: "normal spelling", path: regular, model: "openai/gpt5.4mini-high", want: "gpt-5.4-mini"},
		{name: "reject implicit substitution", path: regular, model: "gpt-5-mini"},
		{name: "reject implicit change after exact alias", path: regular, model: "team", ordinary: map[string]any{"team": "gpt-5-nano"}},
		{name: "exact ordinary alias", path: regular, model: "gpt-5-mini", ordinary: map[string]any{"gpt-5-mini": "gpt-5.4"}, want: "gpt-5.4"},
		{name: "ordinary key legacy substitution", path: regular, model: "gpt-5-mini", want: "gpt-5.4", legacy: true},
		{name: "compatible API key", path: regular, model: "gpt-5-mini", want: "gpt-5-mini", apiKey: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			if !tc.legacy {
				ctx = WithSmartModelSelection(ctx, &APIKey{SmartRoutePrimaryID: 1})
			}
			account := newCodexModelsTestAccount()
			if tc.apiKey {
				account = newCodexModelsAPIKeyTestAccount("")
			}
			account.Credentials["model_mapping"] = tc.ordinary
			account.Credentials["compact_model_mapping"] = tc.compression
			account.Extra = map[string]any{"openai_passthrough": tc.passthrough}
			body := []byte(fmt.Sprintf(`{"model":%q,"instructions":"test","input":[],"stream":false}`, tc.model))
			u := &httpUpstreamRecorder{resp: smartCodexResponse(http.StatusOK, "application/json", `{"id":"resp_sample","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":1}}`)}
			err := smartCodexForward(t, ctx, account, tc.path, body, u)
			if tc.want == "" {
				require.Error(t, err)
				require.Empty(t, u.requests)
				return
			}
			require.NoError(t, err)
			require.Len(t, u.bodies, 1)
			require.Equal(t, tc.want, gjson.GetBytes(u.lastBody, "model").String())
		})
	}
}

func TestSmartCodexNoCompactReplay(t *testing.T) {
	for _, pass := range []bool{false, true} {
		for _, tc := range []struct {
			name    string
			status  int
			stream  bool
			payload string
		}{
			{"HTTP", 400, false, `{"error":{"code":"context_length_exceeded","message":"context window exceeded"}}`},
			{"SSE", 200, false, `data: {"type":"response.failed","response":{"status":"failed","error":{"code":"context_length_exceeded","message":"context window exceeded"}}}`},
			{"SSE stream", 200, true, `data: {"type":"response.failed","response":{"status":"failed","error":{"code":"context_length_exceeded","message":"context window exceeded"}}}`},
			{"transport unknown", 0, false, ""},
		} {
			t.Run(fmt.Sprintf("%s/passthrough=%t", tc.name, pass), func(t *testing.T) {
				ctx := WithSmartModelSelection(t.Context(), &APIKey{SmartRoutePrimaryID: 1})
				a := newCodexModelsTestAccount()
				a.Extra = map[string]any{"openai_passthrough": pass}
				body := []byte(fmt.Sprintf(`{"model":"gpt-5.4","stream":%t,"instructions":"test","input":[{"type":"compaction_trigger"}]}`, tc.stream))
				u := &httpUpstreamRecorder{}
				switch tc.status {
				case 0:
					u.err = io.ErrUnexpectedEOF
				case 200:
					u.resp = smartCodexResponse(tc.status, "text/event-stream", tc.payload+"\n\n")
				default:
					u.resp = smartCodexResponse(tc.status, "application/json", tc.payload)
				}
				require.Error(t, smartCodexForward(t, ctx, a, "/v1/responses", body, u))
				require.Len(t, u.requests, 1)
				require.Equal(t, "gpt-5.4", gjson.GetBytes(u.lastBody, "model").String())
			})
		}
	}
}

func TestSmartCodexCompactRetryGuard(t *testing.T) {
	ctx := WithSmartModelSelection(t.Context(), &APIKey{SmartRoutePrimaryID: 1})
	c := newOpenAICompactFallbackTestContext(t, "/v1/responses/compact")
	s := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{OpenAICompactModel: "global-compact"}}}
	a := newCodexModelsTestAccount()
	a.Credentials["compact_model_mapping"] = map[string]string{"team": "exact-compact"}
	body := []byte(`{"model":"team","input":[]}`)
	failure := []byte(`{"error":{"code":"model_not_found"}}`)
	signal := newOpenAICompactFallbackSignal(c, failure, "model not found")
	require.Error(t, signal)
	got, model, retry, err := s.applyOpenAIPassthroughCompactFallbackFromSignal(ctx, c, a, "team", body, signal, false, nil)
	require.NoError(t, err)
	require.False(t, retry)
	require.Empty(t, model)
	require.Equal(t, body, got)
	c.Request = c.Request.WithContext(ctx)
	got, model, retry = s.prepareOpenAICompactFallbackRetry(c, a, "team", body, http.StatusNotFound, "model not found", failure, false)
	require.False(t, retry)
	require.Empty(t, model)
	require.Equal(t, body, got)
}

func TestSmartCodexRoutePrefersUnchangedModel(t *testing.T) {
	for _, model := range []string{"gpt-5-mini", "gpt-5-nano"} {
		t.Run(model, func(t *testing.T) {
			r, key, groups, pool := keyRouteFixture()
			req := routeQuestion()
			req.Model, req.Session = model, ""
			codex := &pool.accounts[groups[0].ID][0]
			codex.Type, codex.Credentials = AccountTypeOAuth, nil
			direct := &pool.accounts[groups[1].ID][0]
			direct.Credentials = nil

			selectGroup := func(want *Group) {
				t.Helper()
				got, err := r.Select(t.Context(), key, groups, req)
				if want == nil {
					require.ErrorIs(t, err, ErrSmartRouteModel)
					require.Nil(t, got)
					return
				}
				require.NoError(t, err)
				require.Equal(t, want.ID, got.Group.ID)
			}
			selectGroup(groups[1])
			direct.Credentials = map[string]any{"model_mapping": map[string]any{"unrelated": "unrelated"}}
			selectGroup(nil)
			codex.Credentials = map[string]any{"model_mapping": map[string]any{model: "gpt-5.4"}}
			selectGroup(groups[0])
			direct.Credentials = nil
			selectGroup(groups[1])
		})
	}
}
