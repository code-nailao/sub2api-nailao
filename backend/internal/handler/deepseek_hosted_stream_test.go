//go:build unit

package handler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type hostedStreamJournal struct {
	service.UsageBillingRepository
	service.DeepSeekUsageJournal
	begun       []string
	checkpoints []*service.DeepSeekUsageCheckpoint
	settled     []string
}

func (j *hostedStreamJournal) BeginDeepSeekUsage(_ context.Context, requestID string, _, _, _ int64, _ time.Time) error {
	j.begun = append(j.begun, requestID)
	return nil
}

func (j *hostedStreamJournal) SaveDeepSeekUsage(_ context.Context, checkpoint *service.DeepSeekUsageCheckpoint) error {
	j.checkpoints = append(j.checkpoints, checkpoint)
	return nil
}

func (j *hostedStreamJournal) SettleDeepSeekUsage(_ context.Context, requestID string, _ int64) (*service.DeepSeekUsageSettlement, error) {
	j.settled = append(j.settled, requestID)
	last := j.checkpoints[len(j.checkpoints)-1]
	return &service.DeepSeekUsageSettlement{
		Command: last.Command,
		Usage:   last.Usage,
		Result:  &service.UsageBillingApplyResult{Applied: true},
	}, nil
}

type hostedStreamBalanceCache struct {
	*imageResultBillingCache
}

func (c *hostedStreamBalanceCache) InvalidateUserBalance(context.Context, int64) error {
	return nil
}

func (c *hostedStreamBalanceCache) InvalidateAPIKeyRateLimit(context.Context, int64) error {
	return nil
}

type hostedStreamRateLimitedUpstream struct {
	service.HTTPUpstream
	t           *testing.T
	paths       []string
	accountIDs  []int64
	modelCalls  int
	searchCalls int
}

func (u *hostedStreamRateLimitedUpstream) Do(req *http.Request, _ string, accountID int64, _ int) (*http.Response, error) {
	u.paths = append(u.paths, req.URL.Path)
	u.accountIDs = append(u.accountIDs, accountID)
	body, err := io.ReadAll(req.Body)
	require.NoError(u.t, err)
	response := func(status int, contentType, wire string) (*http.Response, error) {
		return &http.Response{
			StatusCode: status,
			Header:     http.Header{"Content-Type": {contentType}},
			Body:       io.NopCloser(strings.NewReader(wire)),
		}, nil
	}
	if strings.HasSuffix(req.URL.Path, "/tools/search") {
		u.searchCalls++
		require.Equal(u.t, 1, u.modelCalls)
		require.Equal(u.t, 1, u.searchCalls)
		require.Equal(u.t, "fixture search", gjson.GetBytes(body, "query").String())
		return response(http.StatusOK, "application/json", `{"results":[{"url":"https://example.test/reference","title":"Fixture search result"}]}`)
	}
	require.True(u.t, strings.HasSuffix(req.URL.Path, "/chat/completions"))
	require.True(u.t, gjson.GetBytes(body, "stream").Bool())
	u.modelCalls++
	if u.modelCalls == 1 {
		name := ""
		for _, tool := range gjson.GetBytes(body, "tools").Array() {
			if candidate := tool.Get("function.name").String(); strings.HasPrefix(candidate, "sources_web_search_") {
				name = candidate
			}
		}
		require.NotEmpty(u.t, name)
		wire := `data: {"id":"chatcmpl-fixture","object":"chat.completion.chunk","model":"deepseek-flash","choices":[{"index":0,"delta":{"reasoning_content":"fixture reasoning"},"finish_reason":null}]}` + "\n\n" +
			fmt.Sprintf(`data: {"id":"chatcmpl-fixture","object":"chat.completion.chunk","model":"deepseek-flash","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_fixture","type":"function","function":{"name":%q,"arguments":"{\"query\":\"fixture search\"}"}}]},"finish_reason":null}]}`, name) + "\n\n" +
			`data: {"id":"chatcmpl-fixture","object":"chat.completion.chunk","model":"deepseek-flash","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120}}` + "\n\ndata: [DONE]\n\n"
		return response(http.StatusOK, "text/event-stream", wire)
	}
	require.Equal(u.t, 2, u.modelCalls, "a paid continuation must not be replayed")
	require.Equal(u.t, 1, u.searchCalls)
	require.Contains(u.t, string(body), "Fixture search result")
	return response(http.StatusTooManyRequests, "application/json", `{"error":{"type":"rate_limit_error","message":"fixture private upstream diagnostic","private_route":"fixture-only"}}`)
}

func TestDeepSeekHostedStreamContinuationRateLimit(t *testing.T) {
	for _, tc := range []struct {
		path string
		body string
	}{
		{"/v1/responses", `{"model":"deepseek-flash","input":"fixture question","stream":true,"tools":[{"type":"web_search"}]}`},
		{"/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"fixture question"}],"stream":true,"tools":[{"type":"web_search"}]}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			cfg := &config.Config{RunMode: config.RunModeStandard}
			cfg.Default.RateMultiplier = 1
			cfg.Billing.InflightReservation.Enabled = true
			price := 6.0
			group := &service.Group{ID: 1, Platform: service.PlatformDeepseek, Status: service.StatusActive,
				Hydrated: true, SubscriptionType: service.SubscriptionTypeStandard, RateMultiplier: 1, SearchPricePer1k: &price,
				DeepSeekTools: service.DeepSeekToolsConfig{Enabled: true, FetchPricePer1K: &price}}
			user := &service.User{ID: 1, Status: service.StatusActive, Balance: 10}
			key := &service.APIKey{ID: 1, Key: "fixture-key", User: user, UserID: user.ID, Group: group, GroupID: &group.ID}
			repo := &openAIWSFailoverHandlerAccountRepoStub{}
			for _, id := range []int64{1, 2} {
				repo.accounts = append(repo.accounts, service.Account{
					ID: id, Platform: service.PlatformDeepseek, Type: service.AccountTypeAPIKey, Status: service.StatusActive,
					Schedulable: true, GroupIDs: []int64{group.ID}, Concurrency: 1, Priority: int(id),
					Credentials: map[string]any{"api_key": "fixture-only", "base_url": "https://upstream.example/v1", "api_protocol": "chat_completions"},
					Extra:       map[string]any{"deepseek_tools_enabled": true, "deepseek_search_cost_per_call": .005},
				})
			}
			upstream := &hostedStreamRateLimitedUpstream{t: t}
			cache := &hostedStreamBalanceCache{imageResultBillingCache: &imageResultBillingCache{handlerInflightCache: newHandlerInflightCache(user.Balance)}}
			billing := service.NewBillingCacheService(cache, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billing.Stop)
			slots := service.NewConcurrencyService(&fakeConcurrencyCache{})
			ledger := &hostedStreamJournal{}
			gateway := service.NewOpenAIGatewayService(repo, nil, ledger, nil, nil, nil, nil, cfg, nil, slots,
				service.NewBillingService(cfg, nil), nil, billing, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
			handler := NewOpenAIGatewayHandler(gateway, slots, billing, service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg), nil, nil, nil, nil, cfg)
			handler.maxAccountSwitches = 2
			router := gin.New()
			router.Use(middleware.ClientRequestID())
			forward := handler.Responses
			if tc.path == "/v1/chat/completions" {
				forward = handler.ChatCompletions
			}
			router.POST(tc.path, func(c *gin.Context) {
				c.Set(string(middleware.ContextKeyAPIKey), key)
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: user.ID, Concurrency: 1})
				c.Next()
			}, middleware.RejectConflictingRequestFields(), forward)
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			billing.Stop()

			require.Equal(t, http.StatusOK, rec.Code)
			require.Contains(t, rec.Header().Get("Content-Type"), "text/event-stream")
			require.Equal(t, 2, upstream.modelCalls)
			require.Equal(t, 1, upstream.searchCalls)
			require.Equal(t, []string{"/v1/chat/completions", "/v1/tools/search", "/v1/chat/completions"}, upstream.paths)
			require.Equal(t, []int64{1, 1, 1}, upstream.accountIDs)
			require.Zero(t, cache.count())
			requestID := rec.Header().Get("X-Sources-Request-Id")
			require.True(t, strings.HasPrefix(requestID, "deepseek-tools:"))
			require.Equal(t, []string{requestID}, ledger.begun)
			require.Equal(t, []string{requestID}, ledger.settled)
			require.Len(t, ledger.checkpoints, 3)
			require.False(t, ledger.checkpoints[0].Ready)
			require.False(t, ledger.checkpoints[1].Ready)
			last := ledger.checkpoints[2]
			require.True(t, last.Ready)
			require.Equal(t, requestID, last.Usage.RequestID)
			require.Equal(t, requestID, last.Command.RequestID)
			require.Equal(t, 100, last.Command.InputTokens)
			require.Equal(t, 20, last.Command.OutputTokens)
			require.Equal(t, 1, last.Usage.BillingSnapshot.DeepSeekTools.SearchCount)
			require.Zero(t, last.Usage.BillingSnapshot.DeepSeekTools.FetchCount)
			require.InDelta(t, last.Command.BalanceCost, cache.charged, 1e-8)
			require.Greater(t, last.Command.BalanceCost, 0.0)

			wire := rec.Body.String()
			require.Contains(t, wire, "fixture reasoning")
			require.NotContains(t, wire, "fixture private upstream diagnostic")
			require.NotContains(t, wire, "fixture-only")
			require.NotContains(t, wire, "sources_web_search_")
			require.NotContains(t, wire, "data: [DONE]")
			require.NotContains(t, wire, "response.completed")
			failed, created, publicSearch, sequence := 0, 0, 0, 0
			lastType := ""
			for _, line := range strings.Split(wire, "\n") {
				raw, data := strings.CutPrefix(line, "data: ")
				if !data {
					continue
				}
				require.True(t, gjson.Valid(raw))
				event := gjson.Parse(raw)
				lastType = event.Get("type").String()
				if tc.path == "/v1/responses" {
					require.Equal(t, int64(sequence), event.Get("sequence_number").Int())
					sequence++
					switch lastType {
					case "response.created":
						created++
						require.Equal(t, requestID, event.Get("response.id").String())
					case "response.output_item.done":
						if event.Get("item.type").String() == "web_search_call" {
							publicSearch++
							require.Equal(t, "completed", event.Get("item.status").String())
						}
					case "response.failed":
						failed++
						require.Equal(t, requestID, event.Get("response.id").String())
						require.Equal(t, "failed", event.Get("response.status").String())
						require.Equal(t, "rate_limit_exceeded", event.Get("response.error.code").String())
						require.Equal(t, "Upstream rate limit exceeded, please retry later", event.Get("response.error.message").String())
					case "error":
						t.Fatal("unexpected non-Responses error event")
					}
				} else if event.Get("error").Exists() {
					failed++
					require.Equal(t, "rate_limit_error", event.Get("error.type").String())
					require.Equal(t, "Upstream rate limit exceeded, please retry later", event.Get("error.message").String())
				}
			}
			require.Equal(t, 1, failed)
			if tc.path == "/v1/responses" {
				require.Equal(t, "response.failed", lastType)
				require.Equal(t, 1, created)
				require.Equal(t, 1, publicSearch)
			}
		})
	}
}
