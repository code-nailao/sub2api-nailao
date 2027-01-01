//go:build unit

package handler

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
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

type imageTaskLostObjectReceipt struct {
	*imageTaskCountingStorage
	verified atomic.Int32
}

func (s *imageTaskLostObjectReceipt) ImageDeliveryID() string { return "test-bucket" }
func (s *imageTaskLostObjectReceipt) Save(context.Context, string, string, []byte) (string, error) {
	s.writes.Add(1)
	return "", context.DeadlineExceeded
}
func (s *imageTaskLostObjectReceipt) VerifyImageDelivery(_ context.Context, key string, size int64, digest string) (string, bool, error) {
	if size != 5 || digest != fmt.Sprintf("%x", sha256.Sum256([]byte("image"))) || !strings.HasSuffix(key, "-0.png") {
		return "", false, errors.New("receipt differs")
	}
	s.verified.Add(1)
	return "https://cdn.example.test/" + key, false, nil
}
func (*imageTaskLostObjectReceipt) SaveImageDeliveryIfMissing(context.Context, string, string, []byte) (string, error) {
	return "", errors.New("unexpected conditional write")
}

// Use the same registration and reservation lifecycle as personal API key auth.
type imageTaskPersonalUsers struct {
	service.UserRepository
	started, estimated, finished atomic.Int32
}

func (u *imageTaskPersonalUsers) RegisterPersonalSpend(context.Context, int64, string, int64, string) (bool, int, func(bool), error) {
	u.started.Add(1)
	return true, 1, func(bool) {}, nil
}
func (u *imageTaskPersonalUsers) CheckPersonalEstimate(context.Context, int64, string, float64) error {
	u.estimated.Add(1)
	return nil
}
func (u *imageTaskPersonalUsers) FinishPersonalSpend(context.Context, int64, string, bool) error {
	u.finished.Add(1)
	return nil
}
func (*imageTaskPersonalUsers) DispatchPersonalSpend(context.Context, int64, string, int64, int) error {
	return nil
}
func (*imageTaskPersonalUsers) ObservePersonalSpend(context.Context, int64, string, int64, string, int) error {
	return nil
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
		{"pool_rejection", http.StatusOK, false, service.ImageTaskStatusCompleted, 1, 1},
		{"lost_upload_receipt", http.StatusOK, false, service.ImageTaskStatusProcessing, 1, 1},
		{"unknown", http.StatusRequestTimeout, false, service.ImageTaskStatusFailed, 0, 0},
		{"disabled_after_submission", http.StatusOK, true, service.ImageTaskStatusFailed, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			var calls atomic.Int32
			var disabled atomic.Bool
			const success = `{"created":1710000000,"size":"3840x2160","data":[{"b64_json":"aW1hZ2U="}]}`
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				attempt := calls.Add(1)
				if req.Method != http.MethodPost || req.URL.Path != "/v1/images/generations" {
					t.Error("unexpected upstream request")
				}
				disabled.Store(tc.disableStorage)
				w.Header().Set("Content-Type", "application/json")
				if tc.name == "pool_rejection" && attempt == 1 {
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = io.WriteString(w, `{"error":{"code":"rate_limit_exceeded","message":"rate limited"}}`)
					return
				}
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
			wantCalls := 1
			if tc.name == "pool_rejection" {
				repo.accounts = repo.accounts[:1]
				repo.accounts[0].Credentials["pool_mode"] = true
				repo.accounts[0].Credentials["pool_mode_retry_count"] = 1
				wantCalls++
			}
			billing := &compatStreamUsageBillingRepo{}
			usage := &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 4)}
			cache := &imageResultBillingCache{handlerInflightCache: newHandlerInflightCache(100)}
			users := &imageTaskPersonalUsers{}
			keys := service.NewAPIKeyService(nil, users, nil, nil, nil, nil, cfg)
			billingCache := service.NewBillingCacheService(cache, users, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billingCache.Stop)
			gateway := service.NewOpenAIGatewayService(repo, usage, billing, nil, nil, nil, nil, cfg, nil, nil,
				service.NewBillingService(cfg, nil), nil, billingCache, transport, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
			openAI := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(nil), billingCache,
				keys, nil, nil, nil, nil, cfg)
			openAI.maxAccountSwitches = 2
			store := &imageTaskLostReplyStore{ImageTaskStore: repository.NewImageTaskStore(client)}
			storage := &imageTaskCountingStorage{}
			uploader := service.NewImageResultUploader(storage, "", 0, nil)
			receipt := &imageTaskLostObjectReceipt{imageTaskCountingStorage: storage}
			if tc.wantTask == service.ImageTaskStatusProcessing {
				uploader = service.NewImageResultUploader(receipt, "", 0, nil)
			}
			tasks := service.NewImageTaskServiceWithResolver(store, func() (*service.ImageResultUploader, bool) {
				if disabled.Load() {
					return nil, false
				}
				return uploader, true
			}, time.Hour, time.Minute)
			h := NewAsyncImageHandler(tasks, openAI)
			// Force the worker to start after the original request has returned.
			submitted := make(chan struct{})
			h.execute = func(platform string, c *gin.Context) {
				<-submitted
				h.executeWithGateway(platform, c)
			}
			owner := service.ImageTaskOwner{UserID: 7, APIKeyID: 9}
			price := 1.0
			group := &service.Group{ID: 3, Platform: service.PlatformOpenAI, Status: service.StatusActive, Hydrated: true,
				AllowImageGeneration: true, ImageCountBilling: true, RateMultiplier: 1, ImagePrice4K: &price}
			key := &service.APIKey{ID: owner.APIKeyID, UserID: owner.UserID, GroupID: &group.ID, Group: group,
				User: &service.User{ID: owner.UserID, Balance: 100}}
			router := gin.New()
			router.Use(middleware.ClientRequestID(), func(c *gin.Context) {
				if c.Request.URL.Path == "/v1/images/generations/async" {
					ctx, done, err := keys.BeginPersonalSpend(c.Request.Context(), key.UserID, key.ID)
					require.NoError(t, err)
					defer done()
					c.Request = c.Request.WithContext(ctx)
				}
				c.Set(string(middleware.ContextKeyAPIKey), key)
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: owner.UserID})
				c.Next()
			})
			const path = "/v1/images/generations/async"
			router.POST(path, h.Submit)
			router.GET("/v1/images/tasks/:task_id", h.Get)
			router.POST("/v1/images/tasks/:task_id/recover", h.RecoverDelivery)
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"gpt-image-2","prompt":"fixture","size":"3840x2160"}`))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			submitCtx, cancel := context.WithCancel(req.Context())
			router.ServeHTTP(rec, req.WithContext(submitCtx))
			cancel()
			close(submitted)
			require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
			id := gjson.GetBytes(rec.Body.Bytes(), "task_id").String()
			require.NotEmpty(t, id)
			require.Eventually(t, func() bool {
				task, err := tasks.Get(ctx, owner, id)
				return err == nil && (task.Status != service.ImageTaskStatusProcessing || task.RequiresReview)
			}, 5*time.Second, 10*time.Millisecond)
			task, err := tasks.Get(ctx, owner, id)
			require.NoError(t, err)
			require.Equal(t, tc.wantTask, task.Status, string(task.Error))
			if tc.disableStorage {
				require.Equal(t, http.StatusServiceUnavailable, task.HTTPStatus)
			}
			if task.RequiresReview {
				parked := httptest.NewRecorder()
				router.ServeHTTP(parked, httptest.NewRequest(http.MethodGet, rec.Header().Get("Location"), nil))
				require.Equal(t, http.StatusOK, parked.Code)
				require.Empty(t, parked.Header().Get("Retry-After"))
				require.True(t, gjson.GetBytes(parked.Body.Bytes(), "requires_review").Bool())
				require.Equal(t, "processing", gjson.GetBytes(parked.Body.Bytes(), "status").String())
				require.Equal(t, "image_delivery_requires_review", gjson.GetBytes(parked.Body.Bytes(), "review_reason").String())
				require.True(t, task.GenerationCompleted)
				require.True(t, task.CanRecoverDelivery)
				require.Empty(t, task.ImageURL)
				require.Empty(t, task.Result)
				require.Zero(t, receipt.verified.Load())
				require.Zero(t, store.finalWrites.Load())
				// A new handler sharing only Redis and the original storage can
				// finish delivery. It has no gateway or billing dependencies.
				peer := NewAsyncImageHandler(service.NewImageTaskServiceWithUploader(repository.NewImageTaskStore(client), uploader, time.Hour, time.Minute), nil)
				recoverURL := rec.Header().Get("Location") + "/recover"
				try := func(keyID int64, body string) *httptest.ResponseRecorder {
					rr := httptest.NewRecorder()
					ctx, _ := gin.CreateTestContext(rr)
					ctx.Request = httptest.NewRequest(http.MethodPost, recoverURL, strings.NewReader(body))
					ctx.Params = gin.Params{{Key: "task_id", Value: id}}
					ctx.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{UserID: owner.UserID, ID: keyID})
					peer.RecoverDelivery(ctx)
					return rr
				}
				require.Equal(t, http.StatusNotFound, try(owner.APIKeyID+1, "").Code)
				require.Equal(t, http.StatusBadRequest, try(owner.APIKeyID, "{}").Code)
				require.Zero(t, receipt.verified.Load())
				restored := httptest.NewRecorder()
				router.ServeHTTP(restored, httptest.NewRequest(http.MethodPost, recoverURL, nil))
				require.Equal(t, http.StatusOK, restored.Code, restored.Body.String())
				require.Equal(t, "no-store", restored.Header().Get("Cache-Control"))
				require.Equal(t, "delivered", gjson.GetBytes(restored.Body.Bytes(), "delivery_status").String())
				require.NotContains(t, restored.Body.String(), "sha256")
				require.Equal(t, http.StatusOK, try(owner.APIKeyID, "").Code)
				require.EqualValues(t, 1, receipt.verified.Load())
				task, err = tasks.Get(ctx, owner, id)
				require.NoError(t, err)
				require.Equal(t, service.ImageTaskStatusCompleted, task.Status)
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
			require.NotContains(t, poll.Body.String(), "requires_review")
			billingCache.Stop()
			require.Eventually(t, func() bool { return users.finished.Load() == 1 }, time.Second, time.Millisecond)
			require.EqualValues(t, 1, users.started.Load())
			require.EqualValues(t, 1, users.estimated.Load())
			require.EqualValues(t, wantCalls, calls.Load())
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
