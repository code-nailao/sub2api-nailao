//go:build unit

package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const sourcesSyncSafeguardError = `{"type":"error","error":{"type":"permission_error","message":"This request triggered cyber-related safeguards."}}`

func TestSourcesSyncClaudeSafeguardSkipsHTTPRetries(t *testing.T) {
	const messages = `{"model":"claude-sonnet-4-5","max_tokens":16,"messages":[{"role":"user","content":"hello"}]}`
	bedrock := newBedrockErrorTestAccount()
	bedrock.Credentials["custom_error_codes_enabled"] = true
	bedrock.Credentials["custom_error_codes"] = []any{float64(http.StatusForbidden)}
	for _, tc := range []struct {
		name      string
		path      string
		body      string
		account   *Account
		status    int
		errorBody string
		want      int
	}{
		{"messages", "/v1/messages", messages,
			&Account{Platform: PlatformAnthropic, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "fixture-only"}},
			http.StatusForbidden, sourcesSyncSafeguardError, http.StatusForbidden},
		{"passthrough", "/v1/messages", messages,
			newAnthropicAPIKeyAccountForTest(), http.StatusForbidden, sourcesSyncSafeguardError, http.StatusForbidden},
		{"bedrock", "/v1/messages", messages,
			bedrock, http.StatusInternalServerError, `{"message":"Output blocked by content filtering policy"}`, http.StatusBadRequest},
		{"chat", "/v1/chat/completions", `{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hello"}]}`,
			newAnthropicAPIKeyAccountForTest(), http.StatusForbidden, sourcesSyncSafeguardError, http.StatusForbidden},
		{"responses", "/v1/responses", `{"model":"claude-sonnet-4-5","input":"hello"}`,
			newAnthropicAPIKeyAccountForTest(), http.StatusForbidden, sourcesSyncSafeguardError, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &bedrockErrorRepoStub{}
			upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{newJSONResponse(tc.status, tc.errorBody)}}
			svc := &GatewayService{
				cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream,
				rateLimitService: NewRateLimitService(repo, nil, nil, nil, nil),
			}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, nil)
			ctx := c.Request.Context()
			body := []byte(tc.body)
			var result *ForwardResult
			var err error
			switch tc.path {
			case "/v1/messages":
				parsed, parseErr := ParseGatewayRequest(NewRequestBodyRef(body), "")
				require.NoError(t, parseErr)
				result, err = svc.Forward(ctx, c, tc.account, parsed)
			case "/v1/chat/completions":
				result, err = svc.ForwardAsChatCompletions(ctx, c, tc.account, body, nil)
			case "/v1/responses":
				result, err = svc.ForwardAsResponses(ctx, c, tc.account, body, nil)
			}

			require.Error(t, err)
			var failover *UpstreamFailoverError
			require.False(t, errors.As(err, &failover))
			require.Nil(t, result)
			require.Equal(t, 1, upstream.callCount)
			require.Equal(t, tc.want, rec.Code)
			require.Contains(t, rec.Body.String(), "invalid_request_error")
			require.Zero(t, repo.errorCalls)
			require.Zero(t, repo.tempCalls)
			mark := GetOpsCyberPolicy(c)
			require.NotNil(t, mark)
			require.Equal(t, ContentModerationActionClaudeSafeguard, mark.EffectiveAction())
		})
	}
}

func TestSourcesSyncClaudeSafeguardKeepsObservedStreamUsage(t *testing.T) {
	const model = "claude-sonnet-4-5"
	const start = `{"type":"message_start","message":{"id":"msg_fixture","model":"claude-sonnet-4-5","role":"assistant","type":"message","content":[],"usage":{"input_tokens":5,"cache_creation_input_tokens":3,"cache_read_input_tokens":2}}}`
	for _, path := range []string{"/v1/messages", "/v1/chat/completions", "/v1/responses"} {
		t.Run(path, func(t *testing.T) {
			const end = "event: error\ndata: " + sourcesSyncSafeguardError + "\n\n"
			upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{
				newJSONResponse(http.StatusOK, "event: message_start\ndata: "+start+"\n\n"+end),
			}}
			group := &Group{ID: 1, Platform: PlatformAnthropic}
			cfg := rawChatCompletionsTestConfig()
			cfg.Gateway.ClaudeOpenAICacheGroupIDs = []int64{group.ID}
			svc := &GatewayService{cfg: cfg, httpUpstream: upstream, rateLimitService: &RateLimitService{}}
			account := &Account{
				Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture-only"},
			}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, path, nil)
			c.Set("api_key", &APIKey{GroupID: &group.ID, AnthropicCacheTTLMode: "1h"})
			ctx := context.WithValue(c.Request.Context(), ctxkey.Group, group)
			var result *ForwardResult
			var err error
			switch path {
			case "/v1/messages":
				parsed, parseErr := ParseGatewayRequest(NewRequestBodyRef([]byte(
					`{"model":"claude-sonnet-4-5","stream":true,"max_tokens":16,"cache_control":{"type":"ephemeral"},"messages":[{"role":"user","content":"hello"}]}`,
				)), "")
				require.NoError(t, parseErr)
				result, err = svc.Forward(ctx, c, account, parsed)
			case "/v1/chat/completions":
				result, err = svc.ForwardAsChatCompletions(ctx, c, account, []byte(
					`{"model":"claude-sonnet-4-5","stream":true,"messages":[{"role":"user","content":"hello"}]}`,
				), nil)
			case "/v1/responses":
				result, err = svc.ForwardAsResponses(ctx, c, account, []byte(
					`{"model":"claude-sonnet-4-5","stream":true,"input":"hello","cache_control":{"type":"ephemeral"}}`,
				), nil)
			}
			require.ErrorContains(t, err, "claude safeguard")
			var failover *UpstreamFailoverError
			require.False(t, errors.As(err, &failover))
			require.NotNil(t, result)
			require.Equal(t, model, result.UpstreamModel)
			require.Equal(t, "1h", result.anthropicCacheTTLTarget)
			require.Equal(t, 5, result.Usage.InputTokens)
			require.Equal(t, 3, result.Usage.CacheCreationInputTokens)
			require.Equal(t, 2, result.Usage.CacheReadInputTokens)
			mark := GetOpsCyberPolicy(c)
			require.NotNil(t, mark)
			require.Equal(t, 10, mark.UpstreamInTok)
			require.True(t, IsResponseCommitted(c))
			require.Equal(t, 1, upstream.callCount)
			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, 1, strings.Count(rec.Body.String(), "invalid_request_error"))
			if path == "/v1/responses" {
				var createdID, failedID string
				for _, line := range strings.Split(rec.Body.String(), "\n") {
					payload, ok := extractOpenAISSEDataLine(line)
					if !ok {
						continue
					}
					switch gjson.Get(payload, "type").String() {
					case "response.created":
						createdID = gjson.Get(payload, "response.id").String()
					case "response.failed":
						failedID = gjson.Get(payload, "response.id").String()
					}
				}
				require.NotEmpty(t, createdID)
				require.Equal(t, createdID, failedID)
			}
		})
	}
}

func TestSourcesSyncPassthroughCombinesAliasAndCacheTTL(t *testing.T) {
	account := newAnthropicAPIKeyAccountForTest()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	ctx := WithCompositeRouteDecision(c.Request.Context(), CompositeRouteDecision{
		Matched: true, TargetPlatform: PlatformAnthropic, PublicModel: "public-alias", UpstreamModel: "claude-sonnet-4-5",
	})
	ctx = withAnthropicWireCacheTTL(ctx, "1h")
	start := `{"type":"message_start","message":{"model":"claude-sonnet-4-5","usage":{"cache_creation_input_tokens":9,"cache_creation":{"ephemeral_5m_input_tokens":9}}}}`
	resp := newJSONResponse(http.StatusOK, "event: message_start\ndata: "+start+"\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	svc := &GatewayService{}
	result, err := svc.handleStreamingResponseAnthropicAPIKeyPassthrough(ctx, resp, c, account, time.Now(), "claude-sonnet-4-5")
	require.NoError(t, err)
	require.Equal(t, 9, result.usage.CacheCreation5mTokens)

	for _, line := range strings.Split(rec.Body.String(), "\n") {
		payload, ok := extractAnthropicSSEDataLine(line)
		if !ok || gjson.Get(payload, "type").String() != "message_start" {
			continue
		}
		require.Equal(t, "public-alias", gjson.Get(payload, "message.model").String())
		require.EqualValues(t, 9, gjson.Get(payload, "message.usage.cache_creation.ephemeral_1h_input_tokens").Int())
		require.Zero(t, gjson.Get(payload, "message.usage.cache_creation.ephemeral_5m_input_tokens").Int())
		return
	}
	t.Fatal("message_start was not forwarded")
}

func TestSourcesSyncBedrockStreamSafeguardTerminatesOnce(t *testing.T) {
	var stream bytes.Buffer
	stream.Write(bedrockChunkFrame(`{"type":"message_start","message":{"usage":{"input_tokens":5,"cache_creation_input_tokens":3}}}`))
	stream.Write(buildBedrockEventStreamFrame(map[string]string{
		":exception-type": "internalServerException",
		":message-type":   "exception",
	}, []byte(`{"message":"Output blocked by content filtering policy"}`)))
	body := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(&stream)}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	svc := &GatewayService{}
	result, err := svc.handleBedrockStreamingResponse(c.Request.Context(), body, c, newBedrockErrorTestAccount(), time.Now(), "claude-sonnet-4-5", "1h")
	require.Error(t, err)
	require.Equal(t, 3, result.usage.CacheCreationInputTokens)
	require.True(t, IsResponseCommitted(c))
	errorFrames := 0
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		if event, ok := extractOpenAISSEEventLine(line); ok && event == "error" {
			errorFrames++
		}
	}
	require.Equal(t, 1, errorFrames)
	require.Contains(t, rec.Body.String(), "invalid_request_error")
	mark := GetOpsCyberPolicy(c)
	require.NotNil(t, mark)
	require.Equal(t, 8, mark.UpstreamInTok)
}

func TestSourcesSyncPaidSearchOnlyRetriesKnownUnsentOrRejected(t *testing.T) {
	for _, tc := range []struct {
		name      string
		response  *http.Response
		err       error
		connected bool
		failover  bool
	}{
		{name: "dial failure", err: &net.OpError{Op: "dial", Err: io.ErrUnexpectedEOF}, failover: true},
		{name: "reset after connection", err: io.ErrUnexpectedEOF, connected: true},
		{name: "failure without delivery evidence", err: io.ErrUnexpectedEOF},
		{name: "read failure", response: &http.Response{StatusCode: http.StatusOK, Body: &streamReadCloser{err: io.ErrUnexpectedEOF}}},
		{name: "gateway timeout", response: newJSONResponse(http.StatusGatewayTimeout, "")},
		{name: "gateway failure", response: newJSONResponse(http.StatusBadGateway, "")},
		{name: "unconfirmed success", response: newJSONResponse(http.StatusOK, `{"status":"in_progress","output":[]}`)},
		{name: "rejected quota", response: newJSONResponse(http.StatusTooManyRequests, "{}"), failover: true},
		{name: "confirmed success", response: newJSONResponse(http.StatusOK, `{"status":"completed","output":[]}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := &queuedHTTPUpstreamStub{
				responses: []*http.Response{tc.response},
				errors:    []error{tc.err},
				onCall: func(req *http.Request, _ *queuedHTTPUpstreamStub) {
					require.Nil(t, req.GetBody)
					require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
					if tc.connected {
						httptrace.ContextClientTrace(req.Context()).GotConn(httptrace.GotConnInfo{})
					}
				},
			}
			account := &Account{Platform: PlatformGrok, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "fixture-only"}}
			svc := &GatewayService{httpUpstream: stub}
			raw, err := svc.DoGrokNativeResponsesJSON(context.Background(), account, []byte(`{"input":"fixture"}`))
			require.Equal(t, 1, stub.callCount)
			switch {
			case tc.failover:
				var f *UpstreamFailoverError
				require.ErrorAs(t, err, &f)
				require.True(t, f.ShouldRetryNextAccount())
			case tc.name == "confirmed success":
				require.NoError(t, err)
				require.NotEmpty(t, raw)
			default:
				require.ErrorIs(t, err, ErrGrokNativeSearchOutcomeUnknown)
				require.Empty(t, raw)
			}
		})
	}
}

func TestSourcesSyncCatalogRetainsExplicitSystemOneModelForSmartKeys(t *testing.T) {
	group := &Group{ID: 1, Platform: PlatformTypeSafe}
	mapped := Account{
		Platform: group.Platform,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"model_mapping": map[string]any{"direct-model": "mapped-target", "implicit-*": "mapped-target"},
		},
	}
	allowlisted := Account{
		Platform: group.Platform,
		Type:     AccountTypeAPIKey,
		Extra:    map[string]any{OllamaCloudAllowedModelsExtraKey: []any{"direct-model", "native-model"}},
	}
	for name, accounts := range map[string][]Account{
		"mapping first":   {mapped, allowlisted},
		"allowlist first": {allowlisted, mapped},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &modelsListAccountRepoStub{byGroup: map[int64][]Account{group.ID: accounts}}
			svc := &GatewayService{accountRepo: repo}
			ctx := context.Background()
			require.Equal(t, []string{"direct-model", "implicit-*", "native-model"}, svc.GetAvailableModels(ctx, &group.ID, group.Platform))
			policy := ModelCatalogPolicy{}.ForSmartKey()
			require.Equal(t, []string{"direct-model", "native-model"}, policy.AccountModels(ctx, svc, group, group.Platform))
		})
	}
}

func TestSourcesSyncHostedToolTimeoutStopsAcrossGatewayEntrypoints(t *testing.T) {
	const messageBody = `{"model":"claude-sonnet-4-5","max_tokens":16,"messages":[{"role":"user","content":"hello"}],"tools":[{"type":"web_search_20250305","name":"web_search"}]}`
	for _, tc := range []struct {
		name, path, body string
		account          *Account
	}{
		{"messages", "/v1/messages", messageBody, &Account{
			Platform: PlatformAnthropic, Type: AccountTypeAPIKey,
			Credentials: map[string]any{"api_key": "fixture-only", "custom_error_codes_enabled": true, "custom_error_codes": []any{float64(http.StatusForbidden)}},
		}},
		{"passthrough", "/v1/messages", messageBody, newAnthropicAPIKeyAccountForTest()},
		{"bedrock", "/v1/messages", messageBody, newBedrockErrorTestAccount()},
		{"chat", "/v1/chat/completions", `{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hello"}],"tools":[{"type":"web_search"}]}`, newAnthropicAPIKeyAccountForTest()},
		{"responses", "/v1/responses", `{"model":"claude-sonnet-4-5","input":"hello","tools":[{"type":"web_search"}]}`, newAnthropicAPIKeyAccountForTest()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &queuedHTTPUpstreamStub{
				responses: []*http.Response{newJSONResponse(http.StatusRequestTimeout, `{"error":{"message":"timed out"}}`)},
			}
			svc := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			body := []byte(tc.body)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, nil)
			ctx := c.Request.Context()
			var result *ForwardResult
			var err error
			switch tc.path {
			case "/v1/messages":
				parsed, parseErr := ParseGatewayRequest(NewRequestBodyRef(body), "")
				require.NoError(t, parseErr)
				result, err = svc.Forward(ctx, c, tc.account, parsed)
			case "/v1/chat/completions":
				result, err = svc.ForwardAsChatCompletions(ctx, c, tc.account, body, nil)
			case "/v1/responses":
				result, err = svc.ForwardAsResponses(ctx, c, tc.account, body, nil)
			}

			require.ErrorContains(t, err, "outcome unknown")
			require.Nil(t, result)
			require.Equal(t, 1, upstream.callCount)
			require.Equal(t, http.StatusRequestTimeout, rec.Code)
			require.Equal(t, "false", rec.Result().Header.Get("X-Should-Retry"))
			require.True(t, IsResponseCommitted(c))
		})
	}
}
