//go:build unit

package handler

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Only the HTTP transport and persistence are replaced. Images, ForwardImages
// and RecordUsage run normally, including standard-mode monetary commands.
type imageResultBillingUpstream struct {
	service.HTTPUpstream
	status          int
	body            string
	accountIDs      []int64
	paths           []string
	releaseResponse chan struct{}
	released        chan struct{}
	releaseOnce     sync.Once
}

func (u *imageResultBillingUpstream) Do(req *http.Request, _ string, accountID int64, _ int) (*http.Response, error) {
	u.accountIDs = append(u.accountIDs, accountID)
	u.paths = append(u.paths, req.URL.Path)
	if u.releaseResponse != nil {
		select {
		case <-u.releaseResponse:
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	}
	if u.released != nil {
		u.releaseOnce.Do(func() { close(u.released) })
	}
	return &http.Response{
		StatusCode: u.status,
		Header:     http.Header{"Content-Type": {"application/json"}, "X-Request-Id": {"image-result-billing"}},
		Body:       io.NopCloser(strings.NewReader(u.body)),
	}, nil
}

type imageResultBillingCache struct {
	*handlerInflightCache
	charged     float64
	quotaCharge float64
}

func (c *imageResultBillingCache) DeductUserBalance(_ context.Context, _ int64, amount float64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.charged += amount
	c.balance -= amount
	return nil
}

func (c *imageResultBillingCache) GetAPIKeyRateLimit(context.Context, int64) (*service.APIKeyRateLimitCacheData, error) {
	now := time.Now().Unix()
	return &service.APIKeyRateLimitCacheData{Window5h: now, Window1d: now, Window7d: now}, nil
}

func (c *imageResultBillingCache) UpdateAPIKeyRateLimitUsage(_ context.Context, _ int64, amount float64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.quotaCharge += amount
	return nil
}

type imageResultBillingRun struct {
	recorder *httptest.ResponseRecorder
	upstream *imageResultBillingUpstream
	billing  *compatStreamUsageBillingRepo
	usage    *openAIWSUsageHandlerUsageLogRepoStub
	cache    *imageResultBillingCache
}

func runImageResultBillingHandler(t *testing.T, endpoint string, status int, response string, countBilling bool, keepalive ...bool) imageResultBillingRun {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{}
	cfg.Default.RateMultiplier = 1
	groupID := int64(9500)
	price := 0.25
	group := &service.Group{
		ID: groupID, Hydrated: true, Platform: service.PlatformOpenAI, Status: service.StatusActive,
		AllowImageGeneration: true, ImageCountBilling: countBilling, RateMultiplier: 1, ImagePrice4K: &price,
	}
	accounts := []service.Account{}
	for i := int64(1); i <= 2; i++ {
		accounts = append(accounts, service.Account{
			ID: i, Name: fmt.Sprintf("image-result-%d", i), Platform: service.PlatformOpenAI,
			Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, Priority: int(i),
			Credentials: map[string]any{"api_key": "fixture-key", "base_url": "https://image-result.example/v1"},
			Extra:       map[string]any{"quota_limit": float64(100)},
		})
	}
	repo := openAIImagesSizeRoutingAccountRepo{openAIImagesFailoverAccountRepo{accounts: accounts}}
	run := imageResultBillingRun{
		recorder: httptest.NewRecorder(),
		upstream: &imageResultBillingUpstream{status: status, body: response},
		billing:  &compatStreamUsageBillingRepo{},
		usage:    &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 4)},
		cache:    &imageResultBillingCache{handlerInflightCache: newHandlerInflightCache(100)},
	}
	if len(keepalive) > 0 && keepalive[0] {
		cfg.Gateway.ImageNonstreamKeepaliveInterval = 1
		run.upstream.releaseResponse = make(chan struct{})
		run.upstream.released = make(chan struct{})
	}
	billingCache := service.NewBillingCacheService(run.cache, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billingCache.Stop)
	gateway := service.NewOpenAIGatewayService(
		repo, run.usage, run.billing, nil, nil, nil, nil, cfg, nil, nil,
		service.NewBillingService(cfg, nil), nil, billingCache, run.upstream, &service.DeferredService{},
		nil, nil, nil, nil, nil, nil, nil,
	)
	apiKeyService := service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg)
	handler := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(nil), billingCache, apiKeyService, nil, nil, nil, nil, cfg)
	handler.maxAccountSwitches = 2
	key := &service.APIKey{
		ID: 9501, UserID: 9502, GroupID: &groupID, Group: group, Quota: 100, RateLimit1d: 100,
		User: &service.User{ID: 9502, Balance: 100},
	}

	var body bytes.Buffer
	contentType := "application/json"
	if strings.HasSuffix(endpoint, "/edits") {
		writer := multipart.NewWriter(&body)
		for name, value := range map[string]string{
			"model": "gpt-image-2", "prompt": "edit fixture", "n": "3", "size": "3840x2160", "response_format": "url",
		} {
			require.NoError(t, writer.WriteField(name, value))
		}
		part, err := writer.CreateFormFile("image", "fixture.png")
		require.NoError(t, err)
		_, err = part.Write([]byte("fixture image"))
		require.NoError(t, err)
		require.NoError(t, writer.Close())
		contentType = writer.FormDataContentType()
	} else {
		body.WriteString(`{"model":"gpt-image-2","prompt":"draw fixture","n":3,"size":"3840x2160","response_format":"url"}`)
	}
	router := gin.New()
	router.Use(middleware.ClientRequestID())
	completed := make(chan struct{})
	router.POST(endpoint, func(c *gin.Context) {
		defer close(completed)
		c.Set(string(middleware.ContextKeyAPIKey), key)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: key.UserID})
		handler.Images(c)
	})
	if run.upstream.releaseResponse != nil {
		server := httptest.NewServer(router)
		defer server.Close()
		var release sync.Once
		allowResponse := func() { release.Do(func() { close(run.upstream.releaseResponse) }) }
		defer allowResponse()
		request, err := http.NewRequest(http.MethodPost, server.URL+endpoint, &body)
		require.NoError(t, err)
		request.Header.Set("Content-Type", contentType)
		client := server.Client()
		client.Timeout = 5 * time.Second
		response, err := client.Do(request)
		require.NoError(t, err)
		defer func() { _ = response.Body.Close() }()
		select {
		case <-run.upstream.released:
			t.Fatal("expected heartbeat to commit headers before the delayed upstream response")
		default:
		}
		allowResponse()
		responseBody, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		for key, values := range response.Header {
			run.recorder.Header()[key] = append([]string(nil), values...)
		}
		run.recorder.WriteHeader(response.StatusCode)
		_, _ = run.recorder.Write(responseBody)
		<-completed
	} else {
		request := httptest.NewRequest(http.MethodPost, endpoint, &body)
		request.Header.Set("Content-Type", contentType)
		router.ServeHTTP(run.recorder, request)
	}
	// No usage worker is configured: mandatory billing is synchronous. Stop the
	// cache's own workers to inspect their completed effects without sleeps.
	billingCache.Stop()
	return run
}

func TestOpenAIImagesResultBilling_ErrorResponsesDoNotBillOrRetry(t *testing.T) {
	for _, endpoint := range []string{"/v1/images/generations", "/v1/images/edits"} {
		for _, countBilling := range []bool{false, true} {
			for _, status := range []int{http.StatusOK, http.StatusAccepted} {
				t.Run(fmt.Sprintf("%s/count=%t/status=%d", endpoint, countBilling, status), func(t *testing.T) {
					run := runImageResultBillingHandler(t, endpoint, status,
						`{"error":{"type":"server_error","code":"image_generation_failed","message":"fixture generation failed"}}`, countBilling)
					require.Len(t, run.upstream.accountIDs, 1, "an unconfirmed paid operation must not be replayed on either account")
					require.Equal(t, []string{endpoint}, run.upstream.paths)
					require.Empty(t, run.billing.commands, "an error response must not reach monetary settlement")
					require.Empty(t, run.usage.created, "an error must not create a successful image usage row")
					require.Zero(t, run.cache.charged)
					require.Zero(t, run.cache.quotaCharge)
					require.GreaterOrEqual(t, run.recorder.Code, 400, run.recorder.Body.String())
					require.Equal(t, "image_generation_failed", gjson.GetBytes(run.recorder.Body.Bytes(), "error.code").String(), "a recovered panic is not the expected upstream error")
					require.Equal(t, "false", run.recorder.Header().Get("X-Should-Retry"))
				})
			}
		}
	}
}

func TestOpenAIImagesResultBilling_ErrorAfterHeartbeatDoesNotBillOrRetry(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusAccepted} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			run := runImageResultBillingHandler(t, "/v1/images/edits", status,
				`{"error":{"type":"server_error","code":"image_generation_failed","message":"delayed fixture failure"}}`, true,
				true)
			require.Equal(t, http.StatusOK, run.recorder.Code, "heartbeat already committed the transport status")
			require.Equal(t, "false", run.recorder.Header().Get("X-Should-Retry"), "must be present in the committed response headers")
			require.True(t, gjson.ValidBytes(run.recorder.Body.Bytes()), run.recorder.Body.String())
			require.Equal(t, "image_generation_failed", gjson.GetBytes(run.recorder.Body.Bytes(), "error.code").String())
			require.Len(t, run.upstream.accountIDs, 1)
			require.Empty(t, run.billing.commands)
			require.Empty(t, run.usage.created)
			require.Zero(t, run.cache.charged)
			require.Zero(t, run.cache.quotaCharge)
		})
	}
}

func TestOpenAIImagesResultBilling_ImagesWithoutTokensSettleActualOutputOnce(t *testing.T) {
	for _, endpoint := range []string{"/v1/images/generations", "/v1/images/edits"} {
		for _, countBilling := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/count=%t", endpoint, countBilling), func(t *testing.T) {
				run := runImageResultBillingHandler(t, endpoint, http.StatusOK,
					`{"created":1710000000,"size":"3840x2160","data":[{"url":"https://images.example/one.png"},{"url":"https://images.example/two.png"}]}`, countBilling)
				require.Equal(t, http.StatusOK, run.recorder.Code, run.recorder.Body.String())
				require.Len(t, run.upstream.accountIDs, 1)
				require.Len(t, run.billing.commands, 1)
				command := run.billing.commands[0]
				require.Equal(t, 2, command.ImageCount, "use confirmed outputs, not requested n=3")
				require.Zero(t, command.InputTokens)
				require.Zero(t, command.OutputTokens)
				require.InDelta(t, 0.5, command.BalanceCost, 1e-12)
				require.InDelta(t, 0.5, command.APIKeyQuotaCost, 1e-12)
				require.InDelta(t, 0.5, command.APIKeyRateLimitCost, 1e-12)
				require.InDelta(t, 0.5, command.AccountQuotaCost, 1e-12)
				require.Len(t, run.usage.created, 1)
				usage := <-run.usage.created
				require.Equal(t, 2, usage.ImageCount)
				require.Equal(t, "4K", *usage.ImageSize)
				require.InDelta(t, 0.5, usage.ActualCost, 1e-12)
				require.InDelta(t, 0.5, run.cache.charged, 1e-12)
				require.InDelta(t, 0.5, run.cache.quotaCharge, 1e-12)
			})
		}
	}
}
