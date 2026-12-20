//go:build unit

package handler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Drop each successful acknowledgement and fail the first terminal write
// before it reaches Redis. Only persistence may be retried.
type imageTaskLostReplyStore struct {
	service.ImageTaskStore
	finalWrites atomic.Int32
}

func (s *imageTaskLostReplyStore) CompareAndSwap(ctx context.Context, before, after *service.ImageTaskRecord, ttl time.Duration) (bool, error) {
	if after.Status != service.ImageTaskStatusProcessing && s.finalWrites.Add(1) == 1 {
		return false, errors.New("temporary write failure")
	}
	applied, err := s.ImageTaskStore.CompareAndSwap(ctx, before, after, ttl)
	if applied && err == nil {
		return false, errors.New("response lost")
	}
	return applied, err
}

type imageTaskCountingStorage struct {
	writes atomic.Int32
}

func (s *imageTaskCountingStorage) Save(context.Context, string, string, []byte) (string, error) {
	s.writes.Add(1)
	return "https://cdn.example.test/result.png", nil
}

func TestAsyncImageNativeBilling(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	testImageTaskNativeBilling(t, client)
}

func testImageTaskNativeBilling(t *testing.T, client *redis.Client) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name                   string
		status                 int
		disableStorage         bool
		wantTask               string
		wantUsage, wantUploads int
	}{
		{"confirmed", http.StatusOK, false, service.ImageTaskStatusCompleted, 1, 1},
		{"unknown", http.StatusRequestTimeout, false, service.ImageTaskStatusFailed, 0, 0},
		{"disabled_after_submission", http.StatusOK, true, service.ImageTaskStatusFailed, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			var calls atomic.Int32
			var disabled atomic.Bool
			const success = `{"created":1710000000,"size":"3840x2160","data":[{"b64_json":"aW1hZ2U="}]}`
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				calls.Add(1)
				if req.Method != http.MethodPost || req.URL.Path != "/v1/images/generations" {
					t.Error("unexpected upstream request")
				}
				disabled.Store(tc.disableStorage)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				if tc.status == http.StatusOK {
					_, _ = io.WriteString(w, success)
				} else {
					_, _ = io.WriteString(w, `{"error":{"message":"submission outcome unknown"}}`)
				}
			}))
			t.Cleanup(upstream.Close)
			target, err := url.Parse(upstream.URL)
			require.NoError(t, err)
			transport := &nativeImageRouteUpstream{target: target, client: upstream.Client()}
			cfg := &config.Config{}
			cfg.Default.RateMultiplier = 1
			repo := openAIImagesSizeRoutingAccountRepo{openAIImagesFailoverAccountRepo{accounts: []service.Account{
				{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, Credentials: map[string]any{"api_key": "fixture"}},
				{ID: 2, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, Credentials: map[string]any{"api_key": "fixture"}},
			}}}
			billing := &compatStreamUsageBillingRepo{}
			usage := &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 4)}
			cache := &imageResultBillingCache{handlerInflightCache: newHandlerInflightCache(100)}
			billingCache := service.NewBillingCacheService(cache, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billingCache.Stop)
			gateway := service.NewOpenAIGatewayService(repo, usage, billing, nil, nil, nil, nil, cfg, nil, nil,
				service.NewBillingService(cfg, nil), nil, billingCache, transport, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
			openAI := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(nil), billingCache,
				service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg), nil, nil, nil, nil, cfg)
			openAI.maxAccountSwitches = 2
			store := &imageTaskLostReplyStore{ImageTaskStore: repository.NewImageTaskStore(client)}
			storage := &imageTaskCountingStorage{}
			uploader := service.NewImageResultUploader(storage, "", 0, nil)
			tasks := service.NewImageTaskServiceWithResolver(store, func() (*service.ImageResultUploader, bool) {
				if disabled.Load() {
					return nil, false
				}
				return uploader, true
			}, time.Hour, time.Minute)
			h := NewAsyncImageHandler(tasks, openAI)
			owner := service.ImageTaskOwner{UserID: 7, APIKeyID: 9}
			price := 1.0
			group := &service.Group{ID: 3, Platform: service.PlatformOpenAI, Status: service.StatusActive, Hydrated: true,
				AllowImageGeneration: true, ImageCountBilling: true, RateMultiplier: 1, ImagePrice4K: &price}
			key := &service.APIKey{ID: owner.APIKeyID, UserID: owner.UserID, GroupID: &group.ID, Group: group,
				User: &service.User{ID: owner.UserID, Balance: 100}}
			router := gin.New()
			router.Use(middleware.ClientRequestID(), func(c *gin.Context) {
				c.Set(string(middleware.ContextKeyAPIKey), key)
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: owner.UserID})
			})
			const path = "/v1/images/generations/async"
			router.POST(path, h.Submit)
			router.GET("/v1/images/tasks/:task_id", h.Get)
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"gpt-image-2","prompt":"fixture","size":"3840x2160"}`))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
			id := gjson.GetBytes(rec.Body.Bytes(), "task_id").String()
			require.NotEmpty(t, id)
			require.Eventually(t, func() bool {
				task, err := tasks.Get(ctx, owner, id)
				return err == nil && task.Status != service.ImageTaskStatusProcessing
			}, 5*time.Second, 10*time.Millisecond)
			task, err := tasks.Get(ctx, owner, id)
			require.NoError(t, err)
			require.Equal(t, tc.wantTask, task.Status, string(task.Error))
			if tc.disableStorage {
				require.Equal(t, http.StatusServiceUnavailable, task.HTTPStatus)
			}
			// Replaying either the callback or the worker must not enter the
			// gateway or acquire a second upload, even after a lost response.
			if task.Status == service.ImageTaskStatusCompleted {
				require.NoError(t, tasks.Complete(ctx, id, task.HTTPStatus, task.Result))
			} else {
				require.NoError(t, tasks.Fail(ctx, id, task.HTTPStatus, task.Error))
			}
			run, err := tasks.BeginExecution(ctx, owner, id)
			require.NoError(t, err)
			require.Nil(t, run)
			poll := httptest.NewRecorder()
			router.ServeHTTP(poll, httptest.NewRequest(http.MethodGet, rec.Header().Get("Location"), nil))
			require.Equal(t, http.StatusOK, poll.Code)
			require.NotContains(t, poll.Body.String(), "b64_json")
			require.NotContains(t, poll.Body.String(), "callback_hash")
			require.NotContains(t, poll.Body.String(), "claim")
			billingCache.Stop()
			require.EqualValues(t, 1, calls.Load())
			require.EqualValues(t, 2, store.finalWrites.Load())
			require.EqualValues(t, tc.wantUploads, storage.writes.Load())
			billing.mu.Lock()
			defer billing.mu.Unlock()
			require.Len(t, billing.commands, tc.wantUsage)
			require.Len(t, usage.created, tc.wantUsage)
			if tc.wantUsage > 0 {
				require.Positive(t, billing.commands[0].BalanceCost)
				require.Equal(t, 1, billing.commands[0].ImageCount)
			}
		})
	}
}

type imageTaskUnavailableFinalStore struct{ service.ImageTaskStore }

func (s imageTaskUnavailableFinalStore) CompareAndSwap(ctx context.Context, before, after *service.ImageTaskRecord, ttl time.Duration) (bool, error) {
	if after.Status != service.ImageTaskStatusProcessing {
		return false, errors.New("terminal write unavailable")
	}
	return s.ImageTaskStore.CompareAndSwap(ctx, before, after, ttl)
}

func TestAsyncImageUnresolvedResultNeverReentersGateway(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := imageTaskUnavailableFinalStore{&asyncImageMemoryStore{tasks: map[string]*service.ImageTaskRecord{}}}
	storage := &imageTaskCountingStorage{}
	tasks := service.NewImageTaskServiceWithUploader(store, service.NewImageResultUploader(storage, "", 0, nil), time.Hour, time.Minute)
	owner := service.ImageTaskOwner{UserID: 1, APIKeyID: 2}
	task, err := tasks.Create(t.Context(), owner)
	require.NoError(t, err)
	executions := 0
	h := &AsyncImageHandler{tasks: tasks, execute: func(_ string, c *gin.Context) {
		executions++
		c.JSON(http.StatusOK, gin.H{"data": []gin.H{{"b64_json": "aW1hZ2U="}}})
	}}
	for range 2 {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
		c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: owner.APIKeyID, UserID: owner.UserID})
		persisted := h.run(task.ID, service.PlatformOpenAI, c, rec, func() {})
		require.False(t, persisted, "unresolved writes must block drain")
	}
	require.Equal(t, 1, executions)
	require.EqualValues(t, 1, storage.writes.Load())
	stored, err := store.Get(t.Context(), task.ID)
	require.NoError(t, err)
	require.Equal(t, service.ImageTaskStatusProcessing, stored.Status)
	require.NotEmpty(t, stored.Claim)
	require.Empty(t, stored.Result)
	require.Empty(t, stored.Error)
}
