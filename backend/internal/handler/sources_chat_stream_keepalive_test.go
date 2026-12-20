//go:build unit

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// A server error can arrive before the first visible output even though
// the upstream has already reported work for this attempt.
const chatMeteredFailure = `data: {"type":"response.failed","response":{"status":"failed","usage":{"input_tokens":8,"output_tokens":3},"error":{"code":"server_error","message":"metered attempt failed"}}}` + "\n\n"
const chatMeteredProgress = `data: {"type":"response.in_progress","response":{"usage":{"input_tokens":8,"output_tokens":3}}}` + "\n\n"
const chatFailureAfterProgress = chatMeteredProgress + `data: {"type":"error","error":{"status":529,"message":"metered attempt failed"}}` + "\n\n"

func requireChatMeteredFailure(t *testing.T, wire string, usage *compositePoolUsageLogRepo, account int64) {
	t.Helper()
	requireChatSSEError(t, wire)
	require.Contains(t, wire, "metered attempt failed")
	require.NotContains(t, wire, "[DONE]")
	logs := usage.snapshot()
	require.Len(t, logs, 1)
	require.Equal(t, account, logs[0].AccountID)
	require.Equal(t, 8, logs[0].InputTokens)
	require.Equal(t, 3, logs[0].OutputTokens)
}

// Exercise the standard billing worker as well as the in-memory HTTP checks.
// A second attempt would succeed, so verify the error, account and bill together.
func TestChatMeteredFailureBillingOnce(t *testing.T) {
	const search = `data: {"type":"response.output_item.done","item":{"type":"web_search_call","id":"search_one","status":"completed"}}` + "\n\n"
	const totalOnly = `data: {"type":"response.failed","response":{"status":"failed","usage":{"total_tokens":11},"error":{"code":"server_error","message":"metered attempt failed"}}}` + "\n\n"
	for _, tc := range []struct {
		name, frames       string
		stream, pool, tool bool
	}{
		{name: "ordinary", frames: chatMeteredFailure, stream: true},
		{name: "buffered", frames: chatMeteredFailure},
		{name: "mixed_pool", frames: chatFailureAfterProgress, stream: true, pool: true},
		{name: "mixed_pool_buffered", frames: chatMeteredFailure, pool: true},
		{name: "total_only", frames: totalOnly, stream: true},
		{name: "mixed_pool_buffered_total_only", frames: totalOnly, pool: true},
		{name: "search_only", frames: search + search + openAIPassthroughKeepaliveOverloadedSSE, stream: true, tool: true},
		{name: "mixed_pool_search", frames: search + search + openAIPassthroughKeepaliveOverloadedSSE, stream: true, pool: true, tool: true},
		{name: "buffered_search", frames: search + search + openAIPassthroughKeepaliveOverloadedSSE, tool: true},
		{name: "mixed_pool_buffered_search", frames: search + search + openAIPassthroughKeepaliveOverloadedSSE, pool: true, tool: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{RunMode: config.RunModeStandard}
			cfg.Default.RateMultiplier = 1
			cfg.Gateway.MaxAccountSwitches = 2
			group := &service.Group{ID: 41011, Platform: service.PlatformOpenAI, Status: service.StatusActive, Hydrated: true, RateMultiplier: 1, SubscriptionType: service.SubscriptionTypeStandard}
			model := "gpt-5.4"
			if tc.tool {
				group.Platform, model = service.PlatformGrok, "grok-4.6"
			}
			repo := &grokCredentialHandlerRepo{}
			for i := range 2 {
				repo.accounts = append(repo.accounts, service.Account{
					ID: int64(i + 1), Platform: group.Platform, Type: service.AccountTypeOAuth, Priority: i,
					Concurrency: 1, Schedulable: true, Status: service.StatusActive, GroupIDs: []int64{group.ID},
					Credentials: map[string]any{"access_token": "fixture", "refresh_token": "fixture", "expires_at": time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)},
				})
			}
			up := newAstraProCapturedUpstream(&http.Response{
				StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}, "X-Request-Id": {"first"}},
				Body: io.NopCloser(strings.NewReader(tc.frames)),
			}, openAIResponsesSSEOKResponse(model))
			usage := &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 4)}
			ledger := &compatStreamUsageBillingRepo{}
			cache := service.NewBillingCacheService(&imageResultBillingCache{handlerInflightCache: newHandlerInflightCache(100)}, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(cache.Stop)
			billing := service.NewBillingService(cfg, nil)
			slots := service.NewConcurrencyService(&fakeConcurrencyCache{})
			workers := newUsageRecordTestPool(t)
			gateway := service.NewOpenAIGatewayService(repo, usage, ledger, nil, nil, nil, nil, cfg, nil, slots,
				billing, nil, cache, up, &service.DeferredService{}, nil, service.NewGrokTokenProvider(repo, nil), nil, nil, nil, nil, nil)
			h := NewOpenAIGatewayHandler(gateway, slots, cache, &service.APIKeyService{}, workers, nil, nil, nil, cfg)
			body := `{"model":"` + model + `","messages":[{"role":"user","content":"fixture"}],"prompt_cache_key":"fixture","stream":true}`
			if !tc.stream {
				body = strings.Replace(body, `"stream":true`, `"stream":false`, 1)
			}
			var rec *httptest.ResponseRecorder
			if tc.pool {
				first := &repo.accounts[0]
				first.Credentials["model_mapping"] = map[string]any{"my-model": model}
				mixed := newCompositePoolMessagesHarness(t, []*service.Account{first, poolAnthropicAccount(2, group.ID, 1)})
				mixed.group.RateMultiplier = 1
				mixed.group.SubscriptionType = service.SubscriptionTypeStandard
				mixed.handler.openAIGatewayService, mixed.handler.openAIHandler = gateway, h
				mixed.handler.billingCacheService, mixed.handler.usageRecordWorkerPool = cache, workers
				c, recorder := mixed.newRequest(t, EndpointChatCompletions, strings.Replace(body, model, "my-model", 1), service.PlatformAnthropic, group.Platform)
				mixed.handler.ChatCompletions(c)
				rec = recorder
				require.Empty(t, mixed.gwUpstream.snapshot())
			} else {
				key := &service.APIKey{ID: 1, UserID: 1, User: &service.User{ID: 1, Status: service.StatusActive}, Group: group, GroupID: &group.ID}
				rec = serveRejectionHTTPBody(t, h, key, "chat/completions", body)
			}
			workers.Stop()
			urls, accounts, _ := up.snapshot()
			require.Len(t, accounts, 1)
			require.True(t, strings.HasSuffix(urls[0], "/responses"))
			require.Equal(t, http.StatusBadGateway, rec.Code)
			require.Equal(t, "false", rec.Result().Header.Get("X-Should-Retry"))
			require.True(t, gjson.Valid(rec.Body.String()))
			require.NotEmpty(t, gjson.Get(rec.Body.String(), "error.message").String())
			require.Len(t, usage.created, 1)
			require.Len(t, ledger.commands, 1)
			log, cmd := <-usage.created, ledger.commands[0]
			require.Equal(t, accounts[0], cmd.AccountID)
			require.Equal(t, log.RequestID, cmd.RequestID)
			require.Equal(t, service.BillingTypeBalance, cmd.BillingType)
			if tc.frames == totalOnly {
				require.Zero(t, log.TotalTokens())
				require.Zero(t, cmd.InputTokens)
				require.Zero(t, cmd.OutputTokens)
				require.Zero(t, cmd.BalanceCost)
				require.Zero(t, log.ActualCost)
				return
			}
			require.Positive(t, cmd.BalanceCost)
			require.InDelta(t, log.ActualCost, cmd.BalanceCost, 1e-12)
			if tc.tool {
				require.Zero(t, cmd.InputTokens)
				require.Zero(t, cmd.OutputTokens)
				require.InDelta(t, billing.CalculateSearchCost(1, nil, 1).ActualCost, cmd.BalanceCost, 1e-12)
			} else {
				require.Equal(t, 8, cmd.InputTokens)
				require.Equal(t, 3, cmd.OutputTokens)
			}
		})
	}
}

// A rejection with no reported work can still reach another account.
// End the first frame at EOF to exercise the buffered parser's Finish path.
func TestChatBufferedUnmeteredFailover(t *testing.T) {
	const failed = `data: {"type":"response.failed","response":{"status":"failed","usage":{"input_tokens":0,"output_tokens":0},"error":{"code":"server_error","message":"busy"}}}`
	first := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(failed))}
	up := newAstraProCapturedUpstream(first, openAIResponsesSSEOKResponse("gpt-5.4"))
	h, usage := newOpenAIKeepaliveTestHandler(t, up, false)
	c, rec := newOpenAIResponsesFailoverTestContext(t, nil)
	c.Request = httptest.NewRequest(http.MethodPost, EndpointChatCompletions, strings.NewReader(`{"model":"gpt-5.4","messages":[{"role":"user","content":"fixture"}],"stream":false}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h.ChatCompletions(c)
	_, accounts, _ := up.snapshot()
	require.Len(t, accounts, 2)
	require.NotEqual(t, accounts[0], accounts[1])
	require.Equal(t, http.StatusOK, rec.Code)
	require.False(t, gjson.Get(rec.Body.String(), "error").Exists())
	require.Empty(t, rec.Result().Header.Get("X-Should-Retry"))
	logs := usage.snapshot()
	require.Len(t, logs, 1)
	require.Equal(t, accounts[1], logs[0].AccountID)
}

// Read from a real HTTP client before unblocking the synthetic upstream. A
// buffered comment that only leaves with the response would time out here.
func TestChatStreamKeepaliveHTTP(t *testing.T) {
	const created = `data: {"type":"response.created","response":{"id":"resp_hidden","status":"in_progress"}}` + "\n\n"
	const silent = `data: {"type":"response.completed","response":{"status":"completed","output":[]}}` + "\n\n"
	const delta = `data: {"type":"response.output_text.delta","delta":"visible"}` + "\n\n"
	const completed = `data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":5,"output_tokens":1}}}` + "\n\n"
	for _, tc := range []struct {
		name, first string
		attempts    int
	}{
		{"slow_first_token", delta + completed, 1},
		{"silent_then_success", silent, 2},
		{"unmetered_overload_then_success", openAIPassthroughKeepaliveOverloadedSSE, 2},
		{"overload_then_rejection", openAIPassthroughKeepaliveOverloadedSSE, 2},
		{"metered_failure", chatMeteredFailure, 1},
		{"metered_progress", chatFailureAfterProgress, 1},
		{"exhausted", silent, 1},
		{"missing_terminal", "", 1},
		{"error_after_content", delta + openAIPassthroughKeepaliveOverloadedSSE, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, w := io.Pipe()
			first := &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"text/event-stream"}, "X-Request-Id": {"pending-attempt"}},
				Body: struct {
					io.Reader
					io.Closer
				}{io.MultiReader(strings.NewReader(created), r), r},
			}
			next := &http.Response{
				StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
				Body: io.NopCloser(strings.NewReader(delta + completed)),
			}
			if tc.name == "overload_then_rejection" {
				next = &http.Response{
					StatusCode: http.StatusBadRequest, Header: http.Header{"Content-Type": {"application/json"}},
					Body: io.NopCloser(strings.NewReader(`{"error":{"type":"invalid_request_error","message":"invalid fixture"}}`)),
				}
			}
			up := newAstraProCapturedUpstream(first, next)
			h, usage := newOpenAIKeepaliveTestHandler(t, up, false)
			if tc.name == "exhausted" {
				h.maxAccountSwitches = 0
			}
			auth, _ := newOpenAIResponsesFailoverTestContext(t, nil)
			router := gin.New()
			router.POST(EndpointChatCompletions, func(c *gin.Context) {
				c.Keys = auth.Keys
				h.ChatCompletions(c)
			})
			srv := httptest.NewServer(router)
			defer srv.Close()
			defer r.Close()
			defer w.Close()
			client := srv.Client()
			client.Timeout = 8 * time.Second
			body := `{"model":"gpt-5.1","stream":true,"messages":[{"role":"user","content":"` + strings.Repeat("x", 64<<10) + `"}]}`
			start := time.Now()
			resp, err := client.Post(srv.URL+EndpointChatCompletions, "application/json", strings.NewReader(body))
			require.NoError(t, err)
			defer resp.Body.Close()
			require.Equal(t, http.StatusOK, resp.StatusCode)
			require.Equal(t, "text/event-stream", resp.Header.Get("Content-Type"))
			require.Equal(t, "no", resp.Header.Get("X-Accel-Buffering"))
			require.Empty(t, resp.Header.Get("X-Request-Id"))
			beats := 1
			if tc.name == "slow_first_token" {
				beats = 2
			}
			for range beats {
				var comment [3]byte
				_, err := io.ReadFull(resp.Body, comment[:])
				require.NoError(t, err)
				require.Equal(t, ":\n\n", string(comment[:]))
			}
			require.GreaterOrEqual(t, time.Since(start), time.Duration(beats)*time.Second)
			_, err = io.WriteString(w, tc.first)
			require.NoError(t, err)
			require.NoError(t, w.Close())
			tail, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			urls, ids, bodies := up.snapshot()
			require.Len(t, ids, tc.attempts)
			require.True(t, strings.HasSuffix(urls[0], "/responses"))
			require.True(t, gjson.GetBytes(bodies[0], "stream").Bool())
			if tc.attempts == 2 {
				require.NotEqual(t, ids[0], ids[1])
			}
			wire := string(tail)
			require.NotContains(t, wire, "\n{")
			require.False(t, strings.HasPrefix(wire, "{"))
			if tc.name != "error_after_content" && tc.name != "slow_first_token" {
				require.NotContains(t, wire, "resp_hidden")
				require.NotContains(t, wire, "Overloaded")
			}
			if strings.HasPrefix(tc.name, "metered_") {
				requireChatMeteredFailure(t, wire, usage, ids[0])
			} else if tc.name == "silent_then_success" || tc.name == "unmetered_overload_then_success" || tc.name == "slow_first_token" {
				logs := usage.snapshot()
				require.Len(t, logs, 1)
				require.Equal(t, ids[len(ids)-1], logs[0].AccountID)
				require.Equal(t, 5, logs[0].InputTokens)
				require.Equal(t, 1, logs[0].OutputTokens)
				require.Equal(t, 1, strings.Count(wire, `"content":"visible"`))
				require.Equal(t, 1, strings.Count(wire, "data: [DONE]"))
				require.NotContains(t, wire, `"error"`)
			} else {
				require.Equal(t, 1, strings.Count(wire, `data: {"error":`), wire)
				require.NotContains(t, wire, "[DONE]")
				require.Equal(t, tc.name == "error_after_content", strings.Contains(wire, `"content":"visible"`))
			}
		})
	}
}

// The generic handler selects both OpenAI and native accounts in this pool.
// The first upstream cannot finish until a real downstream flush releases it.
type chatHeartbeatSignal struct {
	gin.ResponseWriter
	flushed chan struct{}
}

func (w *chatHeartbeatSignal) Flush() {
	w.ResponseWriter.Flush()
	select {
	case w.flushed <- struct{}{}:
	default:
	}
}

func TestChatStreamKeepaliveMixedPoolPreservesFailover(t *testing.T) {
	const created = `data: {"type":"response.created","response":{"id":"resp_held","status":"in_progress"}}` + "\n\n"
	const silent = `data: {"type":"response.completed","response":{"status":"completed","output":[]}}` + "\n\n"
	const text = `data: {"type":"response.output_text.delta","delta":"visible"}` + "\n\n"
	const overload = openAIPassthroughKeepaliveOverloadedSSE
	const denied = `data: {"type":"response.failed","response":{"error":{"code":"invalid_request_error","message":"input exceeds the context window"}}}` + "\n\n"
	for _, tc := range []struct {
		name, first    string
		managed        bool
		openAI, native int
		success        bool
	}{
		{"overloaded", overload, false, 2, 0, true},
		{"metered_failure", chatMeteredFailure, true, 1, 0, false},
		{"metered_progress", chatFailureAfterProgress, true, 1, 0, false},
		{"silent", silent, true, 2, 0, true},
		{"switch_to_native", overload, true, 1, 1, true},
		{"native_rejection", overload, true, 1, 1, false},
		{"manager_between_attempts", overload, true, 1, 1, false},
		{"native_manager_failover", overload, true, 1, 1, false},
		{"exhausted", silent, false, 1, 0, false},
		{"selection_exhausted", silent, true, 1, 0, false},
		{"queued_and_managed", silent, true, 1, 0, false},
		{"late_rejection", overload, true, 2, 0, false},
		{"after_content", text + overload, true, 1, 0, false},
		{"denied", denied, true, 1, 0, false},
		{"read_error", "", true, 1, 0, false},
		{"missing_terminal", "", true, 1, 0, false},
		{"cancel", overload, true, 1, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			accounts := []*service.Account{poolOpenAIAccount(1, 41011, 0)}
			if tc.native > 0 || strings.HasPrefix(tc.name, "metered_") {
				accounts = append(accounts, poolAnthropicAccount(2, 41011, 1))
			} else if tc.name != "selection_exhausted" {
				accounts = append(accounts, poolOpenAIAccount(2, 41011, 1))
			}
			if tc.name == "native_manager_failover" {
				accounts = append(accounts, poolOpenAIAccount(3, 41011, 2))
			}
			managerBetween := tc.name == "manager_between_attempts" || tc.name == "native_manager_failover"
			h := newCompositePoolMessagesHarness(t, accounts)
			h.handler.cfg.Gateway.StreamKeepaliveInterval = 1
			if tc.name == "exhausted" || tc.name == "queued_and_managed" {
				h.handler.maxAccountSwitches = 0
			}
			body := `{"model":"my-model","stream":true,"messages":[{"role":"user","content":"` + strings.Repeat("x", 64<<10) + `"}]}`
			c, rec := h.newRequest(t, EndpointChatCompletions, body, service.PlatformAnthropic, service.PlatformOpenAI)
			ctx, cancel := context.WithCancel(c.Request.Context())
			defer cancel()
			c.Request = c.Request.WithContext(ctx)
			if tc.name == "queued_and_managed" {
				c.Header("Content-Type", "text/event-stream")
				n, err := c.Writer.Write([]byte(": queued\n\n"))
				require.NoError(t, err)
				recordGatewayStreamHeartbeat(c, n)
				c.Writer.Flush()
			}
			flushed := make(chan struct{}, 1)
			signal := &chatHeartbeatSignal{ResponseWriter: c.Writer, flushed: flushed}
			c.Writer = signal
			stop := func() {}
			if tc.managed {
				service.MarkOpenAICompactClientStream(c)
				interval := 30 * time.Millisecond
				if managerBetween {
					interval = 300 * time.Millisecond
				}
				stop = service.StartOpenAICompactSSEKeepalive(c, interval)
			}
			defer stop()
			reject := func() *http.Response {
				return &http.Response{StatusCode: http.StatusBadRequest, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"type":"invalid_request_error","message":"invalid fixture"}}`))}
			}
			h.gwUpstream.respond = func(compositePoolUpstreamCall, int) *http.Response {
				if managerBetween {
					select {
					case <-flushed:
					case <-time.After(5 * time.Second):
						t.Error("manager did not retain ownership across retries")
					}
					if tc.name == "native_manager_failover" {
						failure := reject()
						failure.StatusCode = http.StatusBadGateway
						return failure
					}
					return reject()
				}
				if tc.name == "native_rejection" {
					return reject()
				}
				return anthropicMessagesSSEStreamResponse()
			}
			h.openAIUpstream.respond = func(_ compositePoolUpstreamCall, index int) *http.Response {
				if index > 0 {
					if tc.name == "late_rejection" {
						return reject()
					}
					return openAIResponsesSSEOKResponse("gpt-5.4")
				}
				if managerBetween {
					return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(overload))}
				}
				r, w := io.Pipe()
				go func() {
					defer w.Close()
					_, _ = io.WriteString(w, created)
					select {
					case <-flushed:
					case <-time.After(5 * time.Second):
						_ = w.CloseWithError(context.DeadlineExceeded)
						return
					}
					switch tc.name {
					case "cancel":
						cancel()
					case "read_error":
						_ = w.CloseWithError(io.ErrUnexpectedEOF)
						return
					}
					_, _ = io.WriteString(w, tc.first)
				}()
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: r}
			}
			h.handler.ChatCompletions(c)
			stop()
			require.Same(t, signal, c.Writer, "handler must return the writer to its owner")
			wire := rec.Body.String()
			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, "text/event-stream", rec.Result().Header.Get("Content-Type"))
			if tc.managed {
				require.Contains(t, wire, ": keepalive\n\n")
				require.NotContains(t, wire, ":\n\n")
			} else {
				require.True(t, strings.HasPrefix(wire, ":\n\n"), wire)
			}
			calls := h.openAIUpstream.snapshot()
			require.Equal(t, tc.openAI, len(calls), wire)
			require.Equal(t, tc.native, len(h.gwUpstream.snapshot()), wire)
			if len(calls) > 1 {
				require.NotEqual(t, calls[0].AccountID, calls[1].AccountID)
			}
			if tc.name != "after_content" {
				require.NotContains(t, wire, "resp_held")
			}
			if strings.HasPrefix(tc.name, "metered_") {
				requireChatMeteredFailure(t, wire, h.usageRepo, calls[0].AccountID)
				return
			}
			if tc.success {
				require.Equal(t, 1, strings.Count(wire, "data: [DONE]"))
				require.NotContains(t, wire, `"error"`)
				logs := h.usageRepo.snapshot()
				require.Len(t, logs, 1)
				require.EqualValues(t, 2, logs[0].AccountID)
				return
			}
			require.NotContains(t, wire, "[DONE]")
			if tc.name == "cancel" {
				require.NotContains(t, wire, "data:")
				return
			}
			require.Equal(t, tc.name == "after_content", strings.Contains(wire, `"content":"visible"`))
			requireChatSSEError(t, wire)
		})
	}
}

func requireChatSSEError(t *testing.T, wire string) {
	t.Helper()
	count := 0
	for _, frame := range strings.Split(strings.TrimSpace(wire), "\n\n") {
		if strings.HasPrefix(frame, ":") {
			continue
		}
		payload, ok := strings.CutPrefix(strings.TrimPrefix(frame, "event: error\n"), "data: ")
		require.True(t, ok, "unexpected Chat stream frame %q", frame)
		require.True(t, gjson.Valid(payload), payload)
		if gjson.Get(payload, "error").Exists() {
			require.False(t, gjson.Get(payload, "type").Exists(), "expected Chat error envelope")
			require.NotEmpty(t, gjson.Get(payload, "error.message").String())
			count++
		}
	}
	require.Equal(t, 1, count, wire)
}

func TestChatStreamKeepaliveOutputGuard(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, EndpointChatCompletions, nil)
	before := chatForwardWrittenSize(c, true)
	raw := chatForwardWrittenSize(c, false)
	flushed := make(chan struct{}, 1)
	c.Writer = &chatHeartbeatSignal{ResponseWriter: c.Writer, flushed: flushed}
	service.MarkOpenAICompactClientStream(c)
	stop := service.StartOpenAICompactSSEKeepalive(c, 10*time.Millisecond)
	defer stop()
	select {
	case <-flushed:
	case <-time.After(3 * time.Second):
		t.Fatal("missing heartbeat")
	}
	require.True(t, chatForwardMayFailover(c, before, true))
	require.False(t, chatForwardMayFailover(c, raw, false), "native attempts retain their original guard")
	_, err := c.Writer.WriteString("data: {}\n\n")
	require.NoError(t, err)
	require.False(t, chatForwardMayFailover(c, before, true))
	require.False(t, chatForwardMayFailover(c, chatForwardWrittenSize(c, true), true), "prior semantic bytes cannot be retried either")
}

func TestChatStreamKeepaliveQueueAndCommitGuard(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	n, err := c.Writer.WriteString(": queued\n\n")
	require.NoError(t, err)
	recordGatewayStreamHeartbeat(c, n)
	before := chatForwardWrittenSize(c, true)
	require.True(t, chatForwardMayFailover(c, before, true))
	service.MarkResponseCommitted(c)
	require.False(t, chatForwardMayFailover(c, before, true))
	require.True(t, chatForwardMayFailover(c, before, false), "native and non-streaming use raw byte changes")
}

func TestChatStreamKeepaliveNoCommittedStream(t *testing.T) {
	for _, tc := range []struct {
		name             string
		delegate, stream bool
	}{
		{"native", false, true},
		{"native_json", false, false},
		{"delegated_then_native", true, true},
		{"delegated_then_native_json", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			accounts := []*service.Account{poolAnthropicAccount(2, 41011, 1)}
			if tc.delegate {
				accounts = append(accounts, poolOpenAIAccount(1, 41011, 0))
			}
			h := newCompositePoolMessagesHarness(t, accounts)
			h.handler.cfg.Gateway.StreamKeepaliveInterval = 1
			h.openAIUpstream.respond = func(compositePoolUpstreamCall, int) *http.Response {
				return &http.Response{StatusCode: http.StatusBadGateway, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"type":"server_error","message":"failed"}}`))}
			}
			h.gwUpstream.respond = func(compositePoolUpstreamCall, int) *http.Response {
				return &http.Response{StatusCode: http.StatusBadRequest, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"type":"invalid_request_error","message":"invalid fixture"}}`))}
			}
			body := poolChatCompletionsBody()
			if tc.stream {
				body = strings.Replace(body, `"stream":false`, `"stream":true`, 1)
			}
			c, rec := h.newRequest(t, EndpointChatCompletions, body, service.PlatformAnthropic, service.PlatformOpenAI)
			original := c.Writer
			h.handler.ChatCompletions(c)
			require.Same(t, original, c.Writer)
			require.Equal(t, tc.delegate, len(h.openAIUpstream.snapshot()) == 1)
			require.Equal(t, 1, len(h.gwUpstream.snapshot()))
			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.Contains(t, rec.Result().Header.Get("Content-Type"), "application/json")
			require.JSONEq(t, `{"error":{"type":"server_error","message":"invalid fixture"}}`, rec.Body.String())
			require.Empty(t, h.usageRepo.snapshot())
		})
	}
}
