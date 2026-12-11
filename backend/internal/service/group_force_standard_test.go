//go:build unit

package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func forcedStandardTestGroup(platform string) *Group {
	return &Group{ID: 9, Platform: platform, Status: StatusActive, Hydrated: true,
		OpenAIServiceTierPolicy: GroupTierForceStandard, ForceOpenAIFast: true, ForceOpenAIUltrafast: true}
}

func forcedStandardTestContext(platform string) context.Context {
	return context.WithValue(context.Background(), ctxkey.Group, forcedStandardTestGroup(platform))
}

type unavailableOpenAIFastSettings struct{ openAIFastPolicyRepoStub }

func (*unavailableOpenAIFastSettings) GetValue(context.Context, string) (string, error) {
	return "", errors.New("settings unavailable")
}

func TestForceStandardTierPolicy(t *testing.T) {
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	for _, enabled := range []bool{false, true} {
		for _, platform := range []string{PlatformOpenAI, PlatformComposite} {
			for _, action := range []string{BetaPolicyActionPass, BetaPolicyActionFilter, OpenAIFastPolicyActionForcePriority, BetaPolicyActionBlock} {
				ctx := forcedStandardTestContext(platform)
				svc := newOpenAIGatewayServiceWithSettings(t, &OpenAIFastPolicySettings{GroupTierPoliciesEnabled: enabled, Rules: []OpenAIFastPolicyRule{{
					ServiceTier: OpenAIFastTierAny, Action: action, Scope: BetaPolicyScopeAll,
					ErrorMessage: "default blocked",
				}}})
				for _, raw := range []string{"", "auto", "default", "priority", "FAST", "ultrafast", "flex", "scale"} {
					msg := fmt.Sprintf("enabled=%t group=%s action=%s input=%q", enabled, platform, action, raw)
					body := `{"type":"response.create","model":"gpt-4o"}`
					if raw != "" {
						body = fmt.Sprintf(`{"type":"response.create","model":"gpt-4o","service_tier":%q}`, raw)
					}
					httpBody, httpErr := svc.applyOpenAIFastPolicyToBody(ctx, account, "gpt-4o", []byte(body))
					wsBody, blocked, err := svc.applyOpenAIFastPolicyToWSResponseCreate(ctx, account, "gpt-4o", []byte(body))
					require.NoError(t, err, msg)
					if action == BetaPolicyActionBlock {
						require.ErrorContains(t, httpErr, "default blocked", msg)
						require.Equal(t, &OpenAIFastBlockedError{Message: "default blocked"}, blocked, msg)
						continue
					}
					require.NoError(t, httpErr, msg)
					require.Nil(t, blocked, msg)
					require.Equal(t, "default", gjson.GetBytes(httpBody, "service_tier").String(), msg)
					require.Equal(t, "default", gjson.GetBytes(wsBody, "service_tier").String(), msg)
				}
			}
		}
	}

	ctx := forcedStandardTestContext(PlatformComposite)
	svc := newOpenAIGatewayServiceWithSettings(t, &OpenAIFastPolicySettings{Rules: []OpenAIFastPolicyRule{{
		ServiceTier: OpenAIFastTierPriority, Action: BetaPolicyActionBlock, Scope: BetaPolicyScopeAll,
	}}})
	got, removed, blocked := svc.resolveOpenAIRequestServiceTier(ctx, account, "gpt-4o", "fast")
	require.Equal(t, "default", got, "a block on the discarded priority tier cannot block default")
	require.False(t, removed)
	require.Nil(t, blocked)
	got, _, blocked = svc.resolveOpenAIRequestServiceTier(ctx, &Account{Platform: PlatformAnthropic}, "claude-sonnet", "flex")
	require.Equal(t, "flex", got)
	require.Nil(t, blocked)

	svc.settingService = NewSettingService(&unavailableOpenAIFastSettings{}, &config.Config{})
	got, removed, blocked = svc.resolveOpenAIRequestServiceTier(ctx, account, "gpt-4o", "ultrafast")
	require.Equal(t, "default", got)
	require.False(t, removed)
	require.Nil(t, blocked)
}

func TestForceStandardForwardingAndBilling(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const model = "gpt-6.1-sol"
	const responsesJSON = `{"id":"resp_standard","object":"response","status":"completed","model":"gpt-6.1-sol","service_tier":"ultrafast","output":[],"usage":{"input_tokens":5,"output_tokens":2}}`
	const chatJSON = `{"id":"chatcmpl_standard","object":"chat.completion","model":"gpt-6.1-sol","service_tier":"ultrafast","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`
	for _, tc := range []struct {
		name, path, request, requested string
		chatOnly, eventStream, beta    bool
	}{
		{"responses HTTP", "/v1/responses", `{"model":"gpt-6.1-sol","service_tier":"priority","input":"hi"}`, "priority", false, false, false},
		{"responses SSE", "/v1/responses", `{"model":"gpt-6.1-sol","service_tier":"ultrafast","input":"hi","stream":true}`, "ultrafast", false, true, false},
		{"chat to responses", "/v1/chat/completions", `{"model":"gpt-6.1-sol","service_tier":"fast","messages":[{"role":"user","content":"hi"}]}`, "fast", false, true, false},
		{"messages to responses beta", "/v1/messages", `{"model":"gpt-6.1-sol","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`, "priority", false, true, true},
		{"messages to chat with speed", "/v1/messages", `{"model":"gpt-6.1-sol","max_tokens":16,"speed":"fast","messages":[{"role":"user","content":"hi"}]}`, "fast", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group := forcedStandardTestGroup(PlatformOpenAI)
			ctx := context.WithValue(context.Background(), ctxkey.Group, group)
			body := []byte(tc.request)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, bytes.NewReader(body)).WithContext(ctx)
			if tc.beta {
				c.Request.Header.Set("anthropic-beta", claude.BetaFastMode)
			}
			resp, content := responsesJSON, "application/json"
			account := &Account{ID: 7, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
				Credentials: map[string]any{"api_key": "test-only"}, Extra: map[string]any{"openai_responses_supported": true}}
			if tc.chatOnly {
				resp, account = chatJSON, forceChatMessagesFallbackAccount()
			}
			if tc.eventStream {
				resp = "data: {\"type\":\"response.completed\",\"response\":" + resp + "}\n\ndata: [DONE]\n\n"
				content = "text/event-stream"
			}
			upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200,
				Header: http.Header{"Content-Type": {content}}, Body: io.NopCloser(strings.NewReader(resp))}}
			svc := newOpenAIGatewayServiceWithSettings(t, &OpenAIFastPolicySettings{Rules: []OpenAIFastPolicyRule{{
				ServiceTier: OpenAIFastTierAny, Action: OpenAIFastPolicyActionForcePriority, Scope: BetaPolicyScopeAll,
			}}})
			svc.cfg = rawChatCompletionsTestConfig()
			svc.httpUpstream = upstream
			var result *OpenAIForwardResult
			var err error
			switch tc.path {
			case "/v1/messages":
				result, err = svc.ForwardAsAnthropic(ctx, c, account, body, "", "")
			case "/v1/chat/completions":
				result, err = svc.ForwardAsChatCompletions(ctx, c, account, body, "", "")
			default:
				result, err = svc.Forward(ctx, c, account, body)
			}
			require.NoError(t, err)
			require.Equal(t, "default", gjson.GetBytes(upstream.lastBody, "service_tier").String())
			require.False(t, gjson.GetBytes(upstream.lastBody, "speed").Exists())
			require.NotNil(t, result)
			require.Equal(t, tc.requested, *result.RequestedServiceTier)
			require.Equal(t, "default", *result.ServiceTier)
			require.Empty(t, result.FixedUpstreamRequestTier)
			require.Equal(t, "ultrafast", result.UpstreamResponseServiceTier)
			tier := ApplyOpenAIServiceTierBillingResolution(account, result)
			require.Equal(t, "default", tier.Billing)
			fast, ultra := 2.5, 8.0
			group.RateMultiplier = .12
			group.ModelPricing = []ChannelModelPricing{{Models: []string{model}, BillingMode: BillingModeToken, FastMultiplier: &fast, UltrafastMultiplier: &ultra}}
			billing := newTestBillingService()
			tokens := UsageTokens{InputTokens: 5, OutputTokens: 2}
			input := CostInput{Ctx: ctx, Model: model, Group: group, GroupID: &group.ID, Tokens: tokens, RateMultiplier: group.RateMultiplier,
				ServiceTier: tier.Billing, Resolver: NewModelPricingResolver(nil, billing)}
			cost, err := billing.CalculateCostUnified(input)
			require.NoError(t, err)
			input.ServiceTier = ""
			base, err := billing.CalculateCostUnified(input)
			require.NoError(t, err)
			require.Equal(t, base.ActualCost, cost.ActualCost)
			snapshot := newUsageBillingSnapshot(result.RequestedServiceTier, tier, cost, tokens, group.RateMultiplier, group.RateMultiplier, false)
			require.Equal(t, tc.requested, *snapshot.RequestedTier)
			require.Equal(t, "default", snapshot.ForwardedTier)
			require.Equal(t, "default", snapshot.BilledTier)
			require.Equal(t, "ultrafast", snapshot.ObservedTier)
			require.Equal(t, float64(1), snapshot.ChargedTierMultiplier)
			require.Empty(t, snapshot.FixedUpstreamTier)
		})
	}
}

func TestForceStandardRejectsFixedMappingsBeforeForward(t *testing.T) {
	gin.SetMode(gin.TestMode)
	group := forcedStandardTestGroup(PlatformOpenAI)
	ctx := context.WithValue(context.Background(), ctxkey.Group, group)
	account := &Account{ID: 31, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true}
	upstream := &httpUpstreamRecorder{}
	latest := &requestSpeedWSAccountRepo{account: *account}
	latest.account.RequestSpeedTiersByGroup = map[string][]string{"70": {RequestSpeedUltrafast}}
	svc := &OpenAIGatewayService{accountRepo: latest, httpUpstream: upstream}
	require.True(t, AccountSupportsRequestSpeed(ctx, account, nil), "stale projection does not know the new mapping")
	require.False(t, AccountSupportsRequestSpeed(ctx, &latest.account, nil), "known fixed mapping from another group")
	edgeOnly := *account
	edgeOnly.AccountGroups = []AccountGroup{{GroupID: 70, RequestSpeedTiers: []string{RequestSpeedFast}}}
	require.False(t, AccountSupportsRequestSpeed(ctx, &edgeOnly, nil))
	_, vetoed, reason := svc.ProfitControlVetoLatest(ctx, account)
	require.True(t, vetoed)
	require.Equal(t, "request_speed_mismatch", reason)

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)
	result, err := svc.Forward(ctx, c, account, []byte(`{"model":"gpt-6.1-sol","input":"hi"}`))
	require.ErrorContains(t, err, "requires a standard-tier upstream account")
	require.Nil(t, result)
	require.Empty(t, upstream.lastBody)
	stale := WithRequestSpeed(ctx, group.ID, RequestSpeedFast)
	_, _, blocked := svc.resolveOpenAIRequestServiceTier(stale, account, "gpt-6.1-sol", "default")
	require.NotNil(t, blocked, "a stale fixed-tier context is rejected before resolution")
}

func TestForceStandardContinuationCannotLeaveFixedAccount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	group := forcedStandardTestGroup(PlatformOpenAI)
	ctx := context.WithValue(context.Background(), ctxkey.Group, group)
	oldFixed := fixedSpeedWSAccount(RequestSpeedFast)
	oldFixed.GroupIDs = []int64{group.ID}
	oldFixed.RequestSpeedTiersByGroup = map[string][]string{fmt.Sprint(group.ID): {RequestSpeedFast}}
	standard := passthroughLifecycleAccount()
	standard.GroupIDs = []int64{group.ID}
	store := NewOpenAIWSStateStore(nil)
	upstream := &httpUpstreamRecorder{}
	svc := &OpenAIGatewayService{
		accountRepo:  stubOpenAIAccountRepo{accounts: []Account{*oldFixed, *standard}},
		httpUpstream: upstream, openaiWSStateStore: store,
	}
	require.NoError(t, store.BindResponseAccount(ctx, group.ID, "resp_old_fixed", oldFixed.ID, time.Hour))
	require.NoError(t, store.BindResponseAccount(ctx, group.ID, "resp_current_standard", standard.ID, time.Hour))

	selection, _, err := svc.SelectAccountWithScheduler(ctx, &group.ID, "resp_old_fixed", "", "gpt-6.1-sol",
		map[int64]struct{}{oldFixed.ID: {}}, OpenAIUpstreamTransportAny, false)
	require.ErrorIs(t, err, ErrRequestSpeedContinuationMismatch)
	require.Nil(t, selection, "do not replace the previous owner with the otherwise eligible standard account")
	require.ErrorIs(t, svc.ValidatePreviousResponseRequestSpeed(ctx, nil, "resp_old_fixed"), ErrRequestSpeedContinuationMismatch)
	require.NoError(t, svc.ValidatePreviousResponseRequestSpeed(ctx, &group.ID, "resp_current_standard"))
	require.NoError(t, svc.ValidatePreviousResponseRequestSpeed(ctx, &group.ID, "resp_externally_owned"))

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	body := []byte(`{"model":"gpt-6.1-sol","previous_response_id":"resp_old_fixed","input":"continue"}`)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body)).WithContext(ctx)
	result, err := svc.Forward(ctx, c, standard, body)
	require.ErrorIs(t, err, ErrRequestSpeedContinuationMismatch)
	require.Nil(t, result)
	require.Equal(t, http.StatusConflict, recorder.Code)
	require.Empty(t, upstream.bodies)
	owner, err := store.GetResponseAccount(ctx, group.ID, "resp_old_fixed")
	require.NoError(t, err)
	require.Equal(t, oldFixed.ID, owner)
}

func TestForceStandardKeepsOutboundTierOnInterruptedStream(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := forcedStandardTestContext(PlatformOpenAI)
	account := &Account{ID: 7, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "test-only"}, Extra: map[string]any{"openai_responses_supported": true}}
	const usageFrame = `data: {"type":"response.completed","response":{"id":"resp_partial_tier","object":"response","status":"completed","model":"gpt-6.1-sol","service_tier":"ultrafast","output":[],"usage":{"input_tokens":5,"output_tokens":2}}}`
	const failedRead = `data: {"type":"response.output_text.delta","delta":"hi"}`
	for _, complete := range []bool{false, true} {
		body := []byte(`{"model":"gpt-6.1-sol","stream":true,"service_tier":"priority","messages":[{"role":"user","content":"hi"}]}`)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body)).WithContext(ctx)
		var upstreamBody io.ReadCloser = &errTailReader{data: []byte(failedRead + "\n\n"), err: io.ErrUnexpectedEOF}
		if complete {
			upstreamBody = io.NopCloser(strings.NewReader(usageFrame + "\n\ndata: [DONE]\n\n"))
		}
		upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200,
			Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: upstreamBody}}
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
		result, err := svc.ForwardAsChatCompletions(ctx, c, account, body, "", "")
		if complete {
			require.NoError(t, err)
			require.Equal(t, 5, result.Usage.InputTokens)
		} else {
			require.Error(t, err)
		}
		require.NotNil(t, result)
		require.Equal(t, "default", gjson.GetBytes(upstream.lastBody, "service_tier").String())
		require.Equal(t, "default", *result.ServiceTier)
		require.Equal(t, "priority", *result.RequestedServiceTier)
	}
}

func TestForceStandardWebSocketPassthrough(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, cancel := context.WithCancel(forcedStandardTestContext(PlatformOpenAI))
	defer cancel()
	account := passthroughLifecycleAccount()
	upstream := newStagedPassthroughConn()
	svc := newPassthroughLifecycleService(passthroughLifecycleConfig(), upstream)
	results := make(chan *OpenAIForwardResult, 2)
	server, serverErr := startPassthroughLifecycleServerWithHooks(t, ctx, svc, account, func(*gin.Context) *OpenAIWSIngressHooks {
		return &OpenAIWSIngressHooks{AfterTurn: func(_ int, result *OpenAIForwardResult, err error) {
			if result != nil && err == nil {
				results <- result
			}
		}}
	})
	defer server.Close()
	dialCtx, stopDial := context.WithTimeout(ctx, 3*time.Second)
	client, _, err := coderws.Dial(dialCtx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
	stopDial()
	require.NoError(t, err)
	defer func() {
		_ = client.CloseNow()
		upstream.Fail(io.EOF)
	}()
	write := func(payload string) {
		writeCtx, stop := context.WithTimeout(ctx, time.Second)
		defer stop()
		require.NoError(t, client.Write(writeCtx, coderws.MessageText, []byte(payload)))
	}
	for i, tier := range []string{"priority", "ultrafast"} {
		if i == 1 {
			write(`{"type":"session.update","session":{"model":"gpt-6.1-sol","service_tier":"priority"},"service_tier":"priority"}`)
			session := requirePassthroughUpstreamWrite(t, upstream, time.Second)
			require.False(t, gjson.GetBytes(session, "session.service_tier").Exists())
			require.False(t, gjson.GetBytes(session, "service_tier").Exists())
		}
		write(fmt.Sprintf(`{"type":"response.create","model":"gpt-6.1-sol","service_tier":%q,"input":"hi"}`, tier))
		var frame []byte
		select {
		case frame = <-upstream.writes:
		case err = <-serverErr:
			t.Fatalf("websocket ended before request %d was forwarded: %v", i, err)
		case <-time.After(time.Second):
			t.Fatalf("websocket request %d was not forwarded", i)
		}
		require.Equal(t, "default", gjson.GetBytes(frame, "service_tier").String())
		upstream.Send(fmt.Sprintf(`{"type":"response.completed","response":{"id":"resp_standard_%d","model":"gpt-6.1-sol","status":"completed","service_tier":"ultrafast","usage":{"input_tokens":5,"output_tokens":2}}}`, i))
		_, err = readPassthroughLifecycleFrame(t, client, time.Second)
		require.NoError(t, err)
		select {
		case result := <-results:
			require.Equal(t, tier, *result.RequestedServiceTier)
			require.Equal(t, "default", *result.ServiceTier)
			require.Empty(t, result.FixedUpstreamRequestTier)
			require.Equal(t, "default", ApplyOpenAIServiceTierBillingResolution(account, result).Billing)
		case err := <-serverErr:
			t.Fatalf("websocket ended before turn result: %v", err)
		case <-time.After(time.Second):
			t.Fatal("missing turn result")
		}
	}
}

func TestForceStandardWebSocketHTTPBridge(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := forcedStandardTestContext(PlatformComposite)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", nil).WithContext(ctx)
	upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(
		"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_standard_bridge\",\"model\":\"gpt-6.1-sol\",\"status\":\"completed\",\"service_tier\":\"ultrafast\",\"usage\":{\"input_tokens\":5,\"output_tokens\":2}}}\n\n",
	))}}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
	account := passthroughLifecycleAccount()
	payload := []byte(`{"type":"response.create","model":"gpt-6.1-sol","service_tier":"flex","input":"hi"}`)
	result, err := svc.proxyOpenAIWSHTTPBridgeTurn(ctx, c, account, "sk-test", payload, len(payload), "gpt-6.1-sol", "", "", "", "", 1, nil, func([]byte) error { return nil })
	require.NoError(t, err)
	require.Equal(t, "default", gjson.GetBytes(upstream.lastBody, "service_tier").String())
	require.Equal(t, "default", *result.ServiceTier)
	require.Empty(t, result.FixedUpstreamRequestTier)
	require.Equal(t, "ultrafast", result.UpstreamResponseServiceTier)
}

func TestForceStandardAdminMutualExclusionAndDuplicate(t *testing.T) {
	ctx := context.Background()
	repo := &groupRepoStubForAdmin{createID: 8}
	svc := &adminServiceImpl{groupRepo: repo}
	create := &CreateGroupInput{Name: "standard group", Platform: PlatformOpenAI, RateMultiplier: 1, OpenAIServiceTierPolicy: GroupTierForceStandard, RequestSpeedSelectionEnabled: true, ForceOpenAIFast: true}
	_, err := svc.CreateGroup(ctx, create)
	require.ErrorIs(t, err, ErrRequestSpeedStandardGroup)
	require.Nil(t, repo.created)
	create.RequestSpeedSelectionEnabled = false
	group, err := svc.CreateGroup(ctx, create)
	require.NoError(t, err)
	require.Equal(t, GroupTierForceStandard, group.OpenAIServiceTierPolicy)
	repo.getByID = group
	enabled := true
	_, err = svc.UpdateGroup(ctx, group.ID, &UpdateGroupInput{RequestSpeedSelectionEnabled: &enabled})
	require.ErrorIs(t, err, ErrRequestSpeedStandardGroup)
	require.Nil(t, repo.updated)
	group.RequestSpeedSelectionEnabled = false
	copy := cloneGroupForDuplicate(group, "copy-standard")
	require.Equal(t, GroupTierForceStandard, copy.OpenAIServiceTierPolicy)
	group.RequestSpeedSelectionEnabled = true
	_, err = ResolveAPIKeyRequestSpeed(&APIKey{GroupID: &group.ID, Group: group})
	require.ErrorIs(t, err, ErrRequestSpeedStandardGroup)

	// Reverse direction: an existing selectable group cannot turn on Standard
	// unless it also turns off Key-tier selection in that update.
	group.OpenAIServiceTierPolicy = GroupTierForceFast
	standard := GroupTierForceStandard
	_, err = svc.UpdateGroup(ctx, group.ID, &UpdateGroupInput{OpenAIServiceTierPolicy: &standard})
	require.ErrorIs(t, err, ErrRequestSpeedStandardGroup)
	require.Nil(t, repo.updated)
	group.OpenAIServiceTierPolicy = GroupTierForceFast
	disabled := false
	updated, err := svc.UpdateGroup(ctx, group.ID, &UpdateGroupInput{OpenAIServiceTierPolicy: &standard, RequestSpeedSelectionEnabled: &disabled})
	require.NoError(t, err)
	require.False(t, updated.RequestSpeedSelectionEnabled)
	require.Equal(t, GroupTierForceStandard, updated.OpenAIServiceTierPolicy)
	repo.getByID = updated
	updated, err = svc.UpdateGroup(ctx, group.ID, &UpdateGroupInput{Name: "standard renamed"})
	require.NoError(t, err)
	require.Equal(t, GroupTierForceStandard, updated.OpenAIServiceTierPolicy)
	repo.getByID = updated
	legacy := ""
	updated, err = svc.UpdateGroup(ctx, group.ID, &UpdateGroupInput{OpenAIServiceTierPolicy: &legacy})
	require.NoError(t, err)
	require.Empty(t, updated.OpenAIServiceTierPolicy)
	require.True(t, updated.ForceOpenAIFast, "clearing the explicit policy restores the untouched legacy flag")
	updated.Hydrated = true
	legacyCtx := context.WithValue(ctx, ctxkey.Group, updated)
	tier, _, blocked := (&OpenAIGatewayService{}).resolveOpenAIRequestServiceTier(legacyCtx, &Account{Platform: PlatformOpenAI}, "gpt-4o", "default")
	require.Nil(t, blocked)
	require.Equal(t, "priority", tier)
}

func TestForceStandardRechecksCompactFallbackModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name                      string
		passthrough, streamingErr bool
	}{
		{"http rejection", false, false},
		{"stream termination", false, true},
		{"passthrough http rejection", true, false},
		{"passthrough stream termination", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := forcedStandardTestContext(PlatformOpenAI)
			body := []byte(`{"model":"gpt-5.5","stream":true,"service_tier":"priority","instructions":"compact-test","input":[{"type":"compaction_trigger"}]}`)
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body)).WithContext(ctx)
			c.Request.Header.Set("Content-Type", "application/json")
			MarkOpenAINativeCompactionV2(c)
			failure, status, contentType := `{"error":{"code":"context_length_exceeded","message":"context window exceeded"}}`, http.StatusBadRequest, "application/json"
			if tc.streamingErr {
				failure = "event: response.failed\n" + `data: {"type":"response.failed","response":{"status":"failed","error":{"code":"context_length_exceeded","message":"context window exceeded"}}}` + "\n\n"
				status, contentType = http.StatusOK, "text/event-stream"
			}
			upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: status,
				Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(failure))}}
			svc := newOpenAIGatewayServiceWithSettings(t, &OpenAIFastPolicySettings{Rules: []OpenAIFastPolicyRule{{
				ServiceTier: OpenAIFastTierAny, Scope: BetaPolicyScopeAll,
				Action: BetaPolicyActionPass, ModelWhitelist: []string{"gpt-5.5"},
				FallbackAction: BetaPolicyActionBlock, FallbackErrorMessage: "compact fallback model blocked",
			}}})
			svc.cfg = &config.Config{Gateway: config.GatewayConfig{OpenAICompactModel: "gpt-5.4"}}
			svc.httpUpstream = upstream
			account, _ := compactFallbackManagedProxyAccount()
			if tc.passthrough {
				account.Extra = map[string]any{"openai_passthrough": true}
			}
			result, err := svc.Forward(ctx, c, account, body)
			var blocked *OpenAIFastBlockedError
			require.ErrorAs(t, err, &blocked)
			require.Equal(t, "compact fallback model blocked", blocked.Message)
			require.Nil(t, result)
			require.Equal(t, http.StatusForbidden, recorder.Code)
			require.Len(t, upstream.bodies, 1, "blocked fallback must never reach upstream")
			require.Equal(t, "gpt-5.5", gjson.GetBytes(upstream.lastBody, "model").String())
			require.Equal(t, "default", gjson.GetBytes(upstream.lastBody, "service_tier").String())
		})
	}
}
