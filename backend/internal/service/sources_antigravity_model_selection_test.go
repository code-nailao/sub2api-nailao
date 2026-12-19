package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAntigravitySmartSelectionSearchOutbound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const (
		messages    = "/v1/messages"
		chat        = "/v1/chat/completions"
		responses   = "/v1/responses"
		gemini      = "/v1beta/models/gemini-3.8-flash:generateContent"
		claude      = "claude-sonnet-4-6"
		alias       = "search-alias"
		geminiModel = "gemini-3.8-flash"
	)
	for _, tc := range []struct {
		name, path, model, fields, want string
		ordinary, reject                bool
	}{
		{"messages", messages, claude, `"tools":[{"type":"web_search_20250305","name":"web_search"}]`, claude, false, false},
		{"messages_exact_alias", messages, alias, `"tools":[{"type":"google_search"}]`, claude, false, false},
		{"messages_single_group", messages, claude, `"tools":[{"type":"web_search"}]`, "gemini-2.5-flash", true, false},
		{"chat_options", chat, claude, `"web_search_options":{}`, claude, false, false},
		{"responses_alias", responses, alias, `"tools":[{"type":"web_search_preview"}]`, claude, false, false},
		{"responses_gemini", responses, geminiModel, `"tools":[{"type":"web_search"}]`, geminiModel, false, false},
		{"gemini", gemini, geminiModel, `"tools":[{"googleSearch":{}}]`, geminiModel, false, false},
		{"messages_mixed", messages, claude, `"tools":[{"type":"web_search"},{"name":"read_file","input_schema":{"type":"object"}}]`, "", false, true},
		{"chat_mixed", chat, claude, `"web_search_options":{},"tools":[{"type":"function","function":{"name":"read_file","parameters":{"type":"object"}}}]`, "", false, true},
		{"responses_mixed", responses, geminiModel, `"tools":[{"type":"web_search"},{"type":"function","name":"read_file","parameters":{"type":"object"}}]`, "", false, true},
		{"gemini_mixed", gemini, geminiModel, `"tools":[{"functionDeclarations":[{"name":"read_file"}]},{"googleSearch":{}}]`, "", false, true},
		{"gemini_snake_case_mixed", gemini, geminiModel, `"tools":[{"google_search":{}},{"function_declarations":[{"name":"read_file"}]}]`, "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{antigravityCompatSuccessResponse()}}
			svc := newAntigravityCompatService(config.GatewayConfig{MaxLineSize: defaultMaxLineSize}, upstream)
			account := newAntigravityCompatAccount(AccountTypeOAuth)
			account.Credentials["model_mapping"] = map[string]any{claude: claude, alias: claude, geminiModel: geminiModel, geminiModel + "-high": geminiModel + "-high"}
			key := &APIKey{}
			if !tc.ordinary {
				key.SmartRoutePrimaryID = 1
			}
			ctx := WithSmartModelSelection(t.Context(), key)
			input := `"messages":[{"role":"user","content":"fixture"}]`
			if tc.path == responses {
				input = `"input":"fixture"`
			}
			body := []byte(fmt.Sprintf(`{"model":%q,%s,%s}`, tc.model, input, tc.fields))
			if tc.path == gemini {
				body = []byte(`{"contents":[{"role":"user","parts":[{"text":"fixture"}]}],` + tc.fields + `}`)
			}
			c, rec := newAntigravityCompatContext(http.MethodPost, tc.path, body)
			c.Request = c.Request.WithContext(ctx)
			var result *ForwardResult
			var err error
			switch tc.path {
			case messages:
				result, err = svc.Forward(ctx, c, account, body, false)
			case responses:
				result, err = svc.ForwardAsResponses(ctx, c, account, body, nil)
			case chat:
				result, err = svc.ForwardAsChatCompletions(ctx, c, account, body, nil)
			case gemini:
				result, err = svc.ForwardGemini(ctx, c, account, tc.model, "generateContent", false, body, false)
			}
			if tc.reject {
				require.Error(t, err)
				require.Nil(t, result)
				require.Zero(t, upstream.callCount)
				require.Equal(t, http.StatusBadRequest, rec.Code)
				require.Contains(t, gjson.GetBytes(rec.Body.Bytes(), "error.message").String(), "web search")
				if tc.path == gemini {
					require.Equal(t, "INVALID_ARGUMENT", gjson.GetBytes(rec.Body.Bytes(), "error.status").String())
				} else {
					require.Equal(t, "invalid_request_error", gjson.GetBytes(rec.Body.Bytes(), "error.type").String())
				}
				return
			}
			require.NoError(t, err, rec.Body.String())
			require.NotNil(t, result)
			require.Len(t, upstream.requestBodies, 1)
			wire := gjson.ParseBytes(upstream.requestBodies[0])
			require.Equal(t, tc.want, wire.Get("model").String())
			require.True(t, wire.Get("request.tools.0.googleSearch").Exists())
			if tc.path == messages || tc.want == claude {
				require.Equal(t, "web_search", wire.Get("requestType").String())
			}
			if !tc.ordinary {
				require.Equal(t, tc.want, result.UpstreamModel)
				require.Equal(t, tc.model, result.Model)
			}
		})
	}
}

func TestAntigravitySmartSelectionGeminiRejectedModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const original, mapped, fallback = "gemini-alias", "gemini-selected", "gemini-backup"
	for _, smart := range []bool{true, false} {
		t.Run(fmt.Sprintf("smart=%t", smart), func(t *testing.T) {
			upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{
				{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error":{"code":404,"message":"model not found","details":["private-detail"]}}`))},
				antigravityCompatSuccessResponse(),
			}}
			svc := newAntigravityCompatService(config.GatewayConfig{}, upstream)
			svc.settingService = NewSettingService(&antigravitySettingRepoStub{values: map[string]string{
				SettingKeyEnableModelFallback: "true", SettingKeyFallbackModelAntigravity: fallback,
			}}, &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}})
			account := newAntigravityCompatAccount(AccountTypeOAuth)
			account.Credentials["model_mapping"] = map[string]any{original: mapped}
			body := []byte(`{"contents":[{"role":"user","parts":[{"text":"fixture"}]}],"tools":[{"googleSearch":{}}]}`)
			c, rec := newAntigravityCompatContext(http.MethodPost, "/v1beta/models/"+original+":streamGenerateContent", body)
			ctx := t.Context()
			if smart {
				ctx = WithSmartModelSelection(ctx, &APIKey{SmartRoutePrimaryID: 1})
			}
			c.Request = c.Request.WithContext(ctx)
			result, err := svc.ForwardGemini(ctx, c, account, original, "streamGenerateContent", true, body, false)
			if smart {
				require.Error(t, err)
				require.Nil(t, result)
				require.Equal(t, http.StatusNotFound, rec.Code)
				require.Equal(t, "NOT_FOUND", gjson.GetBytes(rec.Body.Bytes(), "error.status").String())
				require.NotContains(t, rec.Body.String(), "private-detail")
				require.Len(t, upstream.requestBodies, 1)
			} else {
				require.NoError(t, err)
				require.Equal(t, fallback, result.UpstreamModel)
				require.Len(t, upstream.requestBodies, 2)
				require.Equal(t, fallback, gjson.GetBytes(upstream.requestBodies[1], "model").String())
			}
			require.Equal(t, mapped, gjson.GetBytes(upstream.requestBodies[0], "model").String())
			require.True(t, gjson.GetBytes(upstream.requestBodies[0], "request.tools.0.googleSearch").Exists())
		})
	}
}

func TestAntigravitySmartSelectionOnlyExplicitMappings(t *testing.T) {
	s := &AntigravityGatewayService{}
	smart := WithSmartModelSelection(context.Background(), &APIKey{SmartRoutePrimaryID: 1})
	require.True(t, s.getClaudeTransformOptions(smart).PreserveMappedModel)
	require.False(t, s.getClaudeTransformOptions(context.Background()).PreserveMappedModel)
	for _, tc := range []struct {
		name, source            string
		rules                   map[string]any
		wantSmart, wantOrdinary string
	}{
		{"thinking_suffix", "claude-sonnet-4-5", map[string]any{"claude-sonnet-4-5": "claude-sonnet-4-5"}, "claude-sonnet-4-5", "claude-sonnet-4-5-thinking"},
		{"explicit_alias", "alias", map[string]any{"alias": "claude-sonnet-4-5"}, "claude-sonnet-4-5", "claude-sonnet-4-5-thinking"},
		{"default_migration", "claude-haiku-4-5", nil, "", "claude-sonnet-4-6"},
		{"wildcard", "claude-fixture", map[string]any{"claude-*": "claude-sonnet-4-6"}, "", "claude-sonnet-4-6"},
		{"bare_gemini", "models/gemini-3.8-flash", map[string]any{"gemini-3.8-flash": "gemini-3.8-flash"}, "gemini-3.8-flash", "gemini-3.8-flash-low"},
		{"only_variant", "gemini-fixture", map[string]any{"gemini-fixture-low": "gemini-fixture-low"}, "", "gemini-fixture-low"},
		{"exact_variant", "gemini-fixture", map[string]any{"gemini-fixture": "gemini-fixture-high", "gemini-fixture-low": "gemini-fixture-low"}, "gemini-fixture-high", "gemini-fixture-high"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := newAntigravityCompatAccount(AccountTypeOAuth)
			account.Credentials["model_mapping"] = tc.rules
			thinking := &antigravity.ThinkingConfig{Type: "enabled"}
			require.Equal(t, tc.wantSmart, s.resolveForwardModel(smart, account, tc.source, "low", thinking))
			require.Equal(t, tc.wantOrdinary, s.resolveForwardModel(context.Background(), account, tc.source, "low", thinking))
		})
	}
}

func TestAntigravitySmartSelectionWebSearchRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := WithSmartModelSelection(t.Context(), &APIKey{SmartRoutePrimaryID: 1})
	const model = "claude-sonnet-4-5"
	for _, tc := range []struct {
		name, msg  string
		allowRetry bool
	}{
		{"search_not_supported", "web search unavailable for this model", false},
		{"signature_correction", "Corrupted thought signature.", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{
				{StatusCode: http.StatusBadRequest, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"error":{"message":%q}}`, tc.msg)))},
				antigravityCompatSuccessResponse(),
			}}
			svc := newAntigravityCompatService(config.GatewayConfig{MaxLineSize: defaultMaxLineSize}, upstream)
			account := newAntigravityCompatAccount(AccountTypeOAuth)
			body := []byte(`{"model":"claude-sonnet-4-5","stream":true,"max_tokens":4096,
				"thinking":{"type":"enabled","budget_tokens":1024},
				"tools":[{"type":"web_search_20250305","name":"web_search"}],
				"messages":[{"role":"user","content":"fixture"}]}`)
			c, rec := newAntigravityCompatContext(http.MethodPost, "/v1/messages", body)
			c.Request = c.Request.WithContext(ctx)
			result, err := svc.Forward(ctx, c, account, body, false)
			if tc.allowRetry {
				require.NoError(t, err)
				require.NotNil(t, result)
				require.Equal(t, model, result.UpstreamModel)
				require.Len(t, upstream.requestBodies, 2)
			} else {
				require.Error(t, err)
				require.Nil(t, result)
				require.Equal(t, http.StatusBadRequest, rec.Code)
				require.Equal(t, "invalid_request_error", gjson.GetBytes(rec.Body.Bytes(), "error.type").String())
				require.Len(t, upstream.requestBodies, 1)
			}
			for _, sent := range upstream.requestBodies {
				require.Equal(t, model, gjson.GetBytes(sent, "model").String())
				require.Equal(t, "web_search", gjson.GetBytes(sent, "requestType").String())
				require.True(t, gjson.GetBytes(sent, "request.tools.0.googleSearch").Exists())
			}
		})
	}
}

func TestAntigravitySmartSelectionRateLimitMatchesForward(t *testing.T) {
	const name = "claude-sonnet-4-5"
	a := newAntigravityCompatAccount(AccountTypeOAuth)
	a.Credentials["model_mapping"] = map[string]any{name: name}
	legacy := WithThinkingEnabled(t.Context(), true, false)
	ctx := WithSmartModelSelection(legacy, &APIKey{SmartRoutePrimaryID: 1})
	require.Equal(t, name+"-thinking", resolveFinalAntigravityModelKey(legacy, a, name))
	require.Equal(t, name, resolveFinalAntigravityModelKey(ctx, a, name))
	gateway := &GatewayService{}
	require.True(t, gateway.gatewaySchedulingModelSupported(ctx, a, name))
	require.True(t, gateway.gatewaySchedulingModelSupported(ctx, a, "models/"+name))
}
