package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/processrole"
	"github.com/stretchr/testify/require"
)

type imageTaskMemoryStore struct {
	mu      sync.Mutex
	task    *ImageTaskRecord
	ttl     time.Duration
	saveErr error
	getErr  error
}

func (s *imageTaskMemoryStore) Save(_ context.Context, task *ImageTaskRecord, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.task != nil {
		return ErrImageTaskConflict
	}
	return s.write(task, ttl)
}

func (s *imageTaskMemoryStore) CompareAndSwap(_ context.Context, before, after *ImageTaskRecord, ttl time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.task == nil {
		return false, ErrImageTaskNotFound
	}
	if !reflect.DeepEqual(s.task, before) {
		return false, nil
	}
	err := s.write(after, ttl)
	return err == nil, err
}

func (s *imageTaskMemoryStore) write(task *ImageTaskRecord, ttl time.Duration) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	copy := *task
	s.task = &copy
	if ttl > 0 {
		s.ttl = ttl
	}
	return nil
}

func (s *imageTaskMemoryStore) Get(_ context.Context, _ string) (*ImageTaskRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.getErr != nil {
		return nil, s.getErr
	}
	if s.task == nil {
		return nil, ErrImageTaskNotFound
	}
	copy := *s.task
	return &copy, nil
}

func TestImageTaskServiceLifecycleAndOwnership(t *testing.T) {
	store := &imageTaskMemoryStore{}
	svc := NewImageTaskServiceWithOptions(store, time.Hour, 10*time.Minute)
	owner := ImageTaskOwner{UserID: 7, APIKeyID: 9}

	created, err := svc.Create(context.Background(), owner)
	require.NoError(t, err)
	require.Equal(t, ImageTaskStatusProcessing, created.Status)
	require.Equal(t, created.ID, created.TaskID)
	require.Equal(t, "image.generation.task", created.Object)
	require.Equal(t, time.Hour, store.ttl)
	require.Equal(t, owner.UserID, store.task.UserID)
	require.Equal(t, owner.APIKeyID, store.task.APIKeyID)
	instance := processrole.Default().Status().InstanceID
	require.NotEmpty(t, instance)
	require.Equal(t, instance, store.task.InstanceID)
	public, err := json.Marshal(created)
	require.NoError(t, err)
	require.NotContains(t, string(public), "instance_id")

	_, err = svc.Get(context.Background(), ImageTaskOwner{UserID: 7, APIKeyID: 10}, created.ID)
	require.ErrorIs(t, err, ErrImageTaskNotFound)

	result := json.RawMessage(`{"created":123,"data":[{"url":"https://example.test/image.png"}]}`)
	require.NoError(t, svc.Complete(context.Background(), created.ID, http.StatusOK, result))

	completed, err := svc.Get(context.Background(), owner, created.ID)
	require.NoError(t, err)
	require.Equal(t, ImageTaskStatusCompleted, completed.Status)
	require.Equal(t, http.StatusOK, completed.HTTPStatus)
	require.Equal(t, "https://example.test/image.png", completed.ImageURL)
	require.JSONEq(t, string(result), string(completed.Result))
	require.NotNil(t, completed.CompletedAt)
	require.Equal(t, time.Hour, store.ttl)
	require.Equal(t, instance, store.task.InstanceID, "completion must preserve execution ownership")
}

func TestImageTaskServiceConfiguredResultTTLIsUsedForTerminalRetention(t *testing.T) {
	store := &imageTaskMemoryStore{}
	processingTTL := 2 * time.Hour
	resultTTL := 7 * time.Minute
	svc := NewImageTaskServiceWithResultTTL(store, processingTTL, 10*time.Minute, resultTTL)
	created, err := svc.Create(context.Background(), ImageTaskOwner{UserID: 1, APIKeyID: 2})
	require.NoError(t, err)
	require.Equal(t, processingTTL, store.ttl)

	require.NoError(t, svc.Complete(context.Background(), created.ID, http.StatusOK, json.RawMessage(`{"data":[]}`)))
	require.Equal(t, resultTTL, store.ttl)
	require.InDelta(t, time.Now().Add(resultTTL).Unix(), store.task.ExpiresAt, 2)
}

func TestImageTaskServiceInvalidResultTTLFallsBackWithoutChangingExecutionTimeout(t *testing.T) {
	svc := NewImageTaskServiceWithResultTTL(&imageTaskMemoryStore{}, time.Hour, 10*time.Minute, 0)
	require.Equal(t, defaultImageTaskTTL, svc.resultTTL)
	require.Equal(t, 10*time.Minute, svc.ExecutionTimeout())

	svc = NewImageTaskServiceWithResultTTL(&imageTaskMemoryStore{}, time.Hour, 10*time.Minute, -time.Second)
	require.Equal(t, defaultImageTaskTTL, svc.resultTTL)
}

func TestImageTaskServiceInvalidResultBecomesFailed(t *testing.T) {
	store := &imageTaskMemoryStore{}
	svc := NewImageTaskServiceWithOptions(store, time.Hour, time.Minute)
	created, err := svc.Create(context.Background(), ImageTaskOwner{UserID: 1, APIKeyID: 2})
	require.NoError(t, err)

	require.NoError(t, svc.Complete(context.Background(), created.ID, http.StatusOK, json.RawMessage(`not-json`)))
	got, err := svc.Get(context.Background(), ImageTaskOwner{UserID: 1, APIKeyID: 2}, created.ID)
	require.NoError(t, err)
	require.Equal(t, ImageTaskStatusFailed, got.Status)
	require.Equal(t, http.StatusBadGateway, got.HTTPStatus)
	require.Contains(t, string(got.Error), "non-JSON")
}

func TestImageTaskServiceMapsStoreFailures(t *testing.T) {
	store := &imageTaskMemoryStore{saveErr: errors.New("redis down")}
	svc := NewImageTaskService(store)

	_, err := svc.Create(context.Background(), ImageTaskOwner{UserID: 1, APIKeyID: 2})
	require.ErrorIs(t, err, ErrImageTaskUnavailable)
}

type imageTaskBlockingStorage struct {
	started chan struct{}
	release chan struct{}
	uploads atomic.Int32
}

func (s *imageTaskBlockingStorage) Save(ctx context.Context, _, _ string, _ []byte) (string, error) {
	if s.uploads.Add(1) == 1 {
		close(s.started)
	}
	select {
	case <-s.release:
		return "https://cdn.example.test/result.png", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestImageTaskConcurrentCallbacksProtectObjectAndResult(t *testing.T) {
	ctx := t.Context()
	store := &imageTaskMemoryStore{}
	storage := &imageTaskBlockingStorage{started: make(chan struct{}), release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(storage.release) })
	defer release()
	uploader := NewImageResultUploader(storage, "", 0, nil)
	svc := NewImageTaskServiceWithUploader(store, uploader, time.Hour, time.Minute)
	peer := NewImageTaskServiceWithUploader(store, uploader, time.Hour, time.Minute)
	owner := ImageTaskOwner{UserID: 1, APIKeyID: 2}
	created, err := svc.Create(ctx, owner)
	require.NoError(t, err)
	result := json.RawMessage(`{"data":[{"b64_json":"aW1hZ2U="}],"created":9007199254740993}`)
	other := json.RawMessage(`{"data":[{"b64_json":"b3RoZXI="}],"created":9007199254740993}`)
	duplicate := json.RawMessage(`{ "created":9007199254740993, "data":[{"b64_json":"aW1hZ2U="}] }`)
	done := make(chan error, 2)
	go func() { done <- svc.Complete(ctx, created.ID, http.StatusOK, result) }()
	select {
	case <-storage.started:
	case <-time.After(time.Second):
		t.Fatal("upload did not start")
	}
	go func() { done <- peer.Complete(ctx, created.ID, http.StatusOK, duplicate) }()
	require.ErrorIs(t, peer.Fail(ctx, created.ID, http.StatusBadGateway, []byte(`{}`)), ErrImageTaskConflict)
	require.ErrorIs(t, peer.Complete(ctx, created.ID, http.StatusOK, other), ErrImageTaskConflict)
	poll, err := peer.Get(ctx, owner, created.ID)
	require.NoError(t, err)
	require.Equal(t, ImageTaskStatusProcessing, poll.Status)
	require.Empty(t, poll.Result)
	release()
	require.NoError(t, <-done)
	require.NoError(t, <-done)
	saved, err := store.Get(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, ImageTaskStatusCompleted, saved.Status)
	require.NotContains(t, string(saved.Result), "b64_json")
	require.Empty(t, saved.Claim)
	require.NoError(t, peer.Complete(ctx, created.ID, http.StatusOK, duplicate))
	require.NoError(t, peer.Complete(ctx, created.ID, http.StatusOK, saved.Result))
	require.ErrorIs(t, peer.Complete(ctx, created.ID, http.StatusAccepted, result), ErrImageTaskConflict)
	require.ErrorIs(t, peer.Complete(ctx, created.ID, http.StatusOK, other), ErrImageTaskConflict)
	require.ErrorIs(t, peer.Fail(ctx, created.ID, http.StatusBadGateway, []byte(`{}`)), ErrImageTaskConflict)
	require.EqualValues(t, 1, storage.uploads.Load())
	require.Equal(t, saved, store.task)
}

func TestImageTaskFailureAndLegacyCallbacks(t *testing.T) {
	ctx := t.Context()
	owner := ImageTaskOwner{UserID: 1, APIKeyID: 2}
	store := &imageTaskMemoryStore{task: &ImageTaskRecord{
		ID: "imgtask_legacy", UserID: owner.UserID, APIKeyID: owner.APIKeyID,
		Status: ImageTaskStatusProcessing, ExpiresAt: time.Now().Add(time.Hour).Unix(),
	}}
	storage := &fakeImageStorage{}
	svc := NewImageTaskServiceWithUploader(store, NewImageResultUploader(storage, "", 0, nil), time.Hour, time.Minute)
	id := store.task.ID
	_, err := svc.BeginExecution(ctx, owner, id)
	require.ErrorIs(t, err, ErrImageTaskConflict, "a legacy record cannot authorize replay")
	body := json.RawMessage(`{"message":"unknown","code":9007199254740993}`)
	require.NoError(t, svc.Fail(ctx, id, http.StatusRequestTimeout, body))
	saved, err := store.Get(ctx, id)
	require.NoError(t, err)
	require.NoError(t, svc.Fail(ctx, id, http.StatusRequestTimeout, []byte(`{"code":9007199254740993,"message":"unknown"}`)))
	require.ErrorIs(t, svc.Fail(ctx, id, http.StatusRequestTimeout, []byte(`{"code":9007199254740992,"message":"unknown"}`)), ErrImageTaskConflict)
	require.ErrorIs(t, svc.Fail(ctx, id, http.StatusBadGateway, body), ErrImageTaskConflict)
	require.ErrorIs(t, svc.Complete(ctx, id, http.StatusOK, []byte(`{"data":[{"b64_json":"aW1hZ2U="}]}`)), ErrImageTaskConflict)
	require.Equal(t, saved, store.task)
	require.Empty(t, storage.saved)
	store.task.CallbackHash = "" // previously persisted failures had no fingerprint
	require.NoError(t, svc.Fail(ctx, id, http.StatusRequestTimeout, body))
	require.Empty(t, store.task.CallbackHash)
}

func TestImageTaskExecutionOwnershipTimeoutAndStorage(t *testing.T) {
	ctx := t.Context()
	owner := ImageTaskOwner{UserID: 1, APIKeyID: 2}
	foreign := ImageTaskOwner{UserID: 1, APIKeyID: 3}
	t.Run("only owner can time out abandoned work", func(t *testing.T) {
		store := &imageTaskMemoryStore{}
		svc := NewImageTaskServiceWithUploader(store, nil, time.Hour, time.Minute)
		created, err := svc.Create(ctx, owner)
		require.NoError(t, err)
		run, err := svc.BeginExecution(ctx, owner, created.ID)
		require.NoError(t, err)
		require.NotNil(t, run)
		_, err = svc.BeginExecution(ctx, owner, created.ID)
		require.ErrorIs(t, err, ErrImageTaskConflict)
		require.ErrorIs(t, svc.Fail(ctx, created.ID, http.StatusBadGateway, []byte(`{}`)), ErrImageTaskConflict)
		store.task.DeadlineMS = time.Now().Add(-time.Second).UnixMilli()
		_, err = svc.Get(ctx, foreign, created.ID)
		require.ErrorIs(t, err, ErrImageTaskNotFound)
		require.Equal(t, ImageTaskStatusProcessing, store.task.Status)
		got, err := svc.Get(ctx, owner, created.ID)
		require.NoError(t, err)
		require.Equal(t, ImageTaskStatusFailed, got.Status)
		require.Equal(t, http.StatusGatewayTimeout, got.HTTPStatus)
		require.ErrorIs(t, run.Complete(ctx, http.StatusOK, []byte(`{}`)), ErrImageTaskConflict)
		again, err := svc.BeginExecution(ctx, owner, created.ID)
		require.NoError(t, err)
		require.Nil(t, again)
	})
	t.Run("disabled before gateway", func(t *testing.T) {
		store := &imageTaskMemoryStore{}
		svc := NewImageTaskServiceWithResolver(store, func() (*ImageResultUploader, bool) {
			return nil, false
		}, time.Hour, time.Minute)
		created, err := svc.Create(ctx, owner)
		require.NoError(t, err)
		run, err := svc.BeginExecution(ctx, owner, created.ID)
		require.NoError(t, err)
		require.Nil(t, run)
		got, err := svc.Get(ctx, owner, created.ID)
		require.NoError(t, err)
		require.Equal(t, http.StatusServiceUnavailable, got.HTTPStatus)
		require.Empty(t, got.Result)
	})
	t.Run("expired before upload", func(t *testing.T) {
		store := &imageTaskMemoryStore{}
		storage := &fakeImageStorage{}
		svc := NewImageTaskServiceWithUploader(store, NewImageResultUploader(storage, "", 0, nil), time.Hour, time.Minute)
		created, err := svc.Create(ctx, owner)
		require.NoError(t, err)
		store.task.DeadlineMS = time.Now().Add(-time.Second).UnixMilli()
		require.NoError(t, svc.Complete(ctx, created.ID, http.StatusOK, []byte(`{"data":[{"b64_json":"aW1hZ2U="}]}`)))
		require.Empty(t, storage.saved)
		require.Equal(t, http.StatusGatewayTimeout, store.task.HTTPStatus)
		store.task.ExpiresAt = time.Now().Add(-time.Second).Unix()
		require.ErrorIs(t, svc.Fail(ctx, created.ID, http.StatusBadGateway, []byte(`{}`)), ErrImageTaskNotFound)
	})
}
