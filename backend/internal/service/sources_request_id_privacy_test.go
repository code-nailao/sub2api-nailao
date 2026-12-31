//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/stretchr/testify/require"
)

func TestRequestIDHeaderSuggestionsRejectOpaqueCredentials(t *testing.T) {
	const token = "fixture"
	for _, key := range []string{"api_key", "access_token", "refresh_token", "id_token", "client_secret", "session_key", "aws_session_token", "aws_secret_access_key"} {
		t.Run(key, func(t *testing.T) {
			a := &Account{ID: 51610, Credentials: map[string]any{key: " " + token + " "}, Extra: map[string]any{}}
			for _, name := range requestIDHeaderNames {
				a.Extra[AccountExtraUpstreamRequestIDHeader] = name
				h := make(http.Header)
				h.Set(name, "independent")
				require.Equal(t, "independent", *usageUpstreamRequestIDPtr(a, h, false))
				require.Equal(t, []string{name}, RequestIDHeaderSuggestion(a).Names)
				for _, value := range []string{token, "req-" + token + "-end", strings.Repeat("p", 124) + token} {
					h.Set(name, value)
					require.NoError(t, observeTestRequestIDHeaders(a, &http.Response{StatusCode: http.StatusOK, Header: h}, nil))
					require.Empty(t, RequestIDHeaderSuggestion(a).Names)
					require.Empty(t, UpstreamRequestIDFromHeaders(a, h))
					require.Nil(t, usageUpstreamRequestIDPtr(a, h, false))
					require.Empty(t, RequestIDHeaderSuggestion(a).Names)
					require.Equal(t, value, h.Get(name), "never mutate the original response")
				}
			}
			h := http.Header{"Request-Id": {"safe"}, "X-Request-Id": {token}}
			observeRequestIDHeaders(a, h, requestIDSourceGateway)
			got := RequestIDHeaderSuggestion(a)
			require.Equal(t, []string{"Request-ID"}, got.Names)
			require.False(t, got.Conflict, "a rejected value must not affect the verdict")
		})
	}
	require.True(t, IsSensitiveCredentialKey("client_secret"))
	merged := MergePreservingSensitiveCreds(map[string]any{"client_secret": token}, map[string]any{})
	require.Equal(t, token, merged["client_secret"])
}

func TestRequestIDHeaderSuggestionsSavedHeaderWriteBoundaries(t *testing.T) {
	a := &Account{ID: 51611, Credentials: map[string]any{"api_key": "opaque-fixture"},
		Extra: map[string]any{AccountExtraUpstreamRequestIDHeader: "X-Request-ID"}}
	h := http.Header{"X-Request-Id": {"req-opaque-fixture"}, "X-Client-Request-Id": {"opaque-fixture"}, "Cf-Ray": {"edge-id"}}
	logs := &openAIRecordUsageLogRepoStub{inserted: true}
	billing := &openAIRecordUsageBillingRepoStub{}
	svc := newGatewayRecordUsageServiceWithBillingRepoForTest(logs, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})
	require.NoError(t, svc.RecordUsage(context.Background(), &RecordUsageInput{
		Account: a, User: &User{ID: 1}, APIKey: &APIKey{ID: 1},
		Result: &ForwardResult{RequestID: "local-id", Model: "model-a", UpstreamHeaders: h, Usage: ClaudeUsage{InputTokens: 8}},
	}))
	require.Equal(t, 1, billing.calls)
	require.NotNil(t, logs.lastLog)
	require.Nil(t, logs.lastLog.UpstreamRequestID)
	require.Equal(t, "local-id", billing.lastCmd.RequestID)
	require.NotNil(t, billing.lastCmd.Evidence)
	require.NotContains(t, billing.lastCmd.Evidence.JSON(), "opaque-fixture")
	require.Empty(t, billing.lastCmd.Evidence.UpstreamRequestID)
	require.Equal(t, buildUsageBillingFingerprint(billing.lastCmd), billing.lastCmd.RequestFingerprint)

	// Keep the independent local identity when the upstream echoes a secret.
	other := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	ctx := context.WithValue(context.Background(), ctxkey.RequestID, "local-b")
	require.NoError(t, other.RecordUsage(ctx, &OpenAIRecordUsageInput{
		Account: a, User: &User{ID: 1}, APIKey: &APIKey{ID: 1},
		Result: &OpenAIForwardResult{RequestID: h.Get("X-Request-ID"), Model: "model-b", UpstreamHeaders: h, Usage: OpenAIUsage{InputTokens: 12}},
	}))
	require.Equal(t, 2, billing.calls)
	require.Nil(t, logs.lastLog.UpstreamRequestID)
	require.Equal(t, "local:local-b", logs.lastLog.RequestID)
	require.Equal(t, logs.lastLog.RequestID, billing.lastCmd.RequestID)
	require.Empty(t, billing.lastCmd.Evidence.UpstreamRequestID)

	trace := upstreamRejectionTraceFromHeaders(a, h)
	require.Equal(t, upstreamRejectionTrace{CFRay: "edge-id"}, trace)
	rejection := rejectionBillingEvidence(a, &OpenAIForwardResult{
		UpstreamHeaders: h, UpstreamRejection: &UpstreamRejectionEvidence{HTTPStatus: http.StatusForbidden},
	}, "fixture-model")
	require.Empty(t, rejection.UpstreamRequestID)
	require.Empty(t, rejection.XRequestID)
	require.Empty(t, rejection.XClientRequestID)
	require.Equal(t, "edge-id", rejection.CFRay)
}

func TestRequestIDHeaderSuggestionsRejectTemporaryAuthorization(t *testing.T) {
	a := &Account{ID: 51615}
	req := &http.Request{Header: make(http.Header)}
	req.Header.Set("Authorization", "Bearer temporary-fixture")
	resp := &http.Response{Request: req, StatusCode: http.StatusOK, Header: http.Header{
		"X-Request-Id": {"req-temporary-fixture"}, "x-request-id": {"alias"}, "Request-Id": {"independent-id"},
	}}
	filtered := accountSafeIDResponse(a, req, resp)
	require.Equal(t, http.Header{"Request-Id": {"independent-id"}, "X-Request-Id": nil}, filtered.Header)
	require.Empty(t, filtered.Header.Get("X-Request-ID"))
	require.True(t, requestIDWasRedacted(a, filtered.Header.Clone(), ""))
	require.Same(t, filtered, accountSafeIDResponse(a, req, filtered))
	require.NoError(t, observeTestRequestIDHeaders(a, resp, nil))
	require.Equal(t, []string{"Request-ID"}, RequestIDHeaderSuggestion(a).Names)
	require.False(t, RequestIDHeaderSuggestion(a).Conflict)
	require.Len(t, resp.Header, 3)
	require.Equal(t, "req-temporary-fixture", resp.Header.Get("X-Request-ID"))
}

func TestRequestIDHeaderSuggestionsTimingFallbackDropsEcho(t *testing.T) {
	var snap timing.Snapshot
	defer timing.Register(func(s timing.Snapshot) { snap = s })()
	ctx, r := timing.Start(context.Background())
	up := &openAIResetRetryUpstream{responses: []*http.Response{
		openAIResetRetryStreamResponse("req-opaque-fixture", io.NopCloser(strings.NewReader(openAIResetRetryCompletedStream))),
	}}
	c, rec, body, svc := newOpenAIResetRetryForward(t, up, ctx)
	a := newOpenAIResetRetryAccount()
	a.Credentials["access_token"] = "opaque-fixture"
	a.Extra = map[string]any{AccountExtraUpstreamRequestIDHeader: "X-Request-ID"}
	r.BeginForward(a.ID, time.Now(), nil)
	result, err := svc.Forward(ctx, c, a, body)
	require.NoError(t, err)
	ObserveResponsesForward(ctx, r, result, err)
	r.Finish(ctx, timing.Final{StatusCode: rec.Code})
	require.Len(t, up.requests, 1)
	require.Len(t, snap.Attempts, 1)
	require.Empty(t, snap.UpstreamRequestID)
	require.Empty(t, snap.Attempts[0].UpstreamRequestID)
	require.NotContains(t, snap.UsageRequestID, "opaque-fixture")
	require.True(t, requestIDWasRedacted(a, result.UpstreamHeaders, result.RequestID))
	_, err = openAIUsageBillingID(ctx, a, &APIKey{}, result)
	require.ErrorIs(t, err, ErrUsageBillingRequestIDRequired)
}

func TestRequestIDHeaderSuggestionsVertexExistingTestOnly(t *testing.T) {
	a := &Account{ID: 51614, Platform: PlatformGemini, Type: AccountTypeServiceAccount,
		Credentials: map[string]any{"auth_mode": "apikey", "api_key": "opaque-fixture", "project_id": "fixture-a", "location": "global"}}
	resp := newJSONResponse(http.StatusOK, "data: [DONE]\n\n")
	resp.Header.Set("X-Request-ID", "prefix-opaque-fixture")
	resp.Header.Set("X-Goog-Request-ID", "independent-id")
	upstream := &queuedHTTPUpstream{responses: []*http.Response{resp}}
	svc := &AccountTestService{httpUpstream: upstream}
	c, out := newTestContext()
	require.NoError(t, svc.testGeminiAccountConnection(c, a, "fixture-model", ""))
	require.NotContains(t, out.Body.String(), "opaque-fixture")
	require.NotContains(t, out.Body.String(), "independent-id")
	require.Equal(t, []string{"X-Goog-Request-ID"}, RequestIDHeaderSuggestion(a).Names)
	a.Credentials["project_id"] = "fixture-b"
	require.Empty(t, RequestIDHeaderSuggestion(a).Names)
	require.Len(t, upstream.requests, 1)
	require.Nil(t, a.Extra)
}

func TestRequestIDHeaderSuggestionsRouteIsolation(t *testing.T) {
	account := &Account{ID: 51613, Platform: PlatformGemini, Type: AccountTypeServiceAccount,
		Credentials: map[string]any{"project_id": "fixture-a", "location": "global", "auth_mode": "apikey", "api_key": "opaque-fixture"}, Extra: map[string]any{}}
	observeRequestIDHeaders(account, http.Header{"Request-Id": {"valid"}}, requestIDSourceTest)
	account.UpdatedAt = time.Now()
	account.Extra["last_observation"] = "updated"
	require.Equal(t, []string{"Request-ID"}, RequestIDHeaderSuggestion(account).Names)
	for key, changed := range map[string]any{
		"project_id": "fixture-b", "location": "region-b", "vertex_location": "legacy-region",
		"vertex_model_locations": map[string]any{"model": "region-b"},
		"auth_mode":              "service_account", "service_account_json": map[string]any{"project_id": "other"},
		"api_key": "different", "access_token": "different", "refresh_token": "different", "client_secret": "different",
		"aws_region": "region-b", "aws_force_global": "true", "aws_session_token": "different",
		"antigravity_project_id": "other", "zhipu_project": "other", "zhipu_organization": "other",
		"base_url": "changed", "api_base_urls": map[string]any{"responses": "changed"},
		"protocol_rules": []any{map[string]any{"protocol": "fixture"}}, "header_overrides": map[string]string{"X-Route": "other"},
	} {
		t.Run(key, func(t *testing.T) {
			old, exists := account.Credentials[key]
			account.Credentials[key] = changed
			require.Empty(t, RequestIDHeaderSuggestion(account).Names)
			if exists {
				account.Credentials[key] = old
			} else {
				delete(account.Credentials, key)
			}
		})
	}
	account.Extra["custom_base_url"] = "changed"
	require.Empty(t, RequestIDHeaderSuggestion(account).Names)
	delete(account.Extra, "custom_base_url")
	account.ProxyID = new(int64(7))
	account.Proxy = &Proxy{ID: 7, Host: "fixture-a.invalid"}
	require.Empty(t, RequestIDHeaderSuggestion(account).Names)
	observeRequestIDHeaders(account, http.Header{"Request-Id": {"new"}}, requestIDSourceTest)
	require.NotEmpty(t, RequestIDHeaderSuggestion(account).Names)
	account.Proxy.Host = "fixture-b.invalid"
	require.Empty(t, RequestIDHeaderSuggestion(account).Names)
}
