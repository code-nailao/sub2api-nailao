//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

// Only the object-storage boundary is isolated. The task, uploader and both
// Redis clients are real. A second upload would overwrite the same public key.
type taskUploadBarrier struct {
	writes  atomic.Int64
	entered chan struct{}
	resume  chan struct{}
}

func (b *taskUploadBarrier) Save(ctx context.Context, key, contentType string, data []byte) (string, error) {
	if b.writes.Add(1) == 1 {
		close(b.entered)
		select {
		case <-b.resume:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return "https://storage.test/" + key, nil
}

func TestImageTerminalIsolation(t *testing.T) {
	a := integrationRedis
	opts := *a.Options()
	b := redis.NewClient(&opts)
	t.Cleanup(func() { _ = b.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	owner := service.ImageTaskOwner{UserID: 9007199254740993, APIKeyID: 9007199254740995}
	result := json.RawMessage(`{"data":[{"b64_json":"c3ludGhldGlj"}]}`)
	failure := json.RawMessage(`{"type":"api_error","message":"synthetic"}`)
	create := func(t *testing.T, svc *service.ImageTaskService) string {
		task, err := svc.Create(ctx, owner)
		require.NoError(t, err)
		t.Cleanup(func() {
			require.NoError(t, a.Del(context.Background(), imageTaskKey(task.ID)).Err())
		})
		return task.ID
	}
	t.Run("late failure cannot overwrite completion or extend retention", func(t *testing.T) {
		processingTTL, resultTTL := 2*time.Hour, 7*time.Minute
		first := service.NewImageTaskServiceWithResultTTL(NewImageTaskStore(a), processingTTL, time.Minute, resultTTL)
		second := service.NewImageTaskServiceWithResultTTL(NewImageTaskStore(b), processingTTL, time.Minute, time.Hour)
		id := create(t, first)
		key := imageTaskKey(id)
		retention, err := a.PTTL(ctx, key).Result()
		require.NoError(t, err)
		require.Greater(t, retention, resultTTL)
		require.LessOrEqual(t, retention, processingTTL)

		body := json.RawMessage(`{"data":[{"url":"https://storage.test/saved"}]}`)
		require.NoError(t, first.Complete(ctx, id, http.StatusOK, body))
		before, err := a.Get(ctx, key).Result()
		require.NoError(t, err)
		require.NoError(t, second.Complete(ctx, id, http.StatusOK, body))
		require.ErrorIs(t, second.Fail(ctx, id, http.StatusGatewayTimeout, failure), service.ErrImageTaskConflict)
		after, err := b.Get(ctx, key).Result()
		require.NoError(t, err)
		require.Equal(t, before, after)
		retention, err = b.PTTL(ctx, key).Result()
		require.NoError(t, err)
		require.Positive(t, retention)
		require.LessOrEqual(t, retention, resultTTL)
		for _, other := range []service.ImageTaskOwner{{UserID: owner.UserID, APIKeyID: owner.APIKeyID - 1}, {UserID: owner.UserID - 1, APIKeyID: owner.APIKeyID}} {
			_, err := second.Get(ctx, other, id)
			require.ErrorIs(t, err, service.ErrImageTaskNotFound)
		}
	})
	t.Run("two workers one upload", func(t *testing.T) {
		gate := &taskUploadBarrier{entered: make(chan struct{}), resume: make(chan struct{})}
		up := service.NewImageResultUploader(gate, "images/", 0, nil)
		first := service.NewImageTaskServiceWithUploader(NewImageTaskStore(a), up, time.Hour, time.Minute)
		second := service.NewImageTaskServiceWithUploader(NewImageTaskStore(b), up, time.Hour, time.Minute)
		id := create(t, first)
		done := make(chan error, 1)
		go func() { done <- first.Complete(ctx, id, 200, result) }()
		select {
		case <-gate.entered:
		case <-ctx.Done():
			t.Fatal("upload did not start")
		}
		// A matching callback can only confirm a visible terminal result.
		var wg sync.WaitGroup
		for range 12 {
			wg.Go(func() {
				if err := second.Complete(ctx, id, http.StatusOK, result); !errors.Is(err, service.ErrImageTaskUnavailable) {
					t.Errorf("duplicate callback during upload: got %v, want unavailable", err)
				}
			})
		}
		wg.Wait()
		pending, err := second.Get(ctx, owner, id)
		close(gate.resume)
		require.NoError(t, <-done)
		require.NoError(t, err)
		require.EqualValues(t, 1, gate.writes.Load())
		require.Equal(t, service.ImageTaskStatusProcessing, pending.Status)
		got, err := second.Get(ctx, owner, id)
		require.NoError(t, err)
		require.Equal(t, service.ImageTaskStatusCompleted, got.Status)
		require.NotContains(t, string(got.Result), "b64_json")
		require.NotEmpty(t, got.ImageURL)
		require.NoError(t, second.Complete(ctx, id, http.StatusOK, result))
		require.EqualValues(t, 1, gate.writes.Load())
	})
	t.Run("expired record cannot be recreated by a late upload", func(t *testing.T) {
		gate := &taskUploadBarrier{entered: make(chan struct{}), resume: make(chan struct{})}
		svc := service.NewImageTaskServiceWithUploader(NewImageTaskStore(a), service.NewImageResultUploader(gate, "", 0, nil), time.Minute, time.Second)
		id := create(t, svc)
		done := make(chan error, 1)
		go func() { done <- svc.Complete(ctx, id, 200, result) }()
		select {
		case <-gate.entered:
		case <-ctx.Done():
			t.Fatal("upload did not start")
		}
		require.True(t, b.PExpire(ctx, imageTaskKey(id), 0).Val())
		close(gate.resume)
		require.ErrorIs(t, <-done, service.ErrImageTaskNotFound)
		require.Zero(t, a.Exists(ctx, imageTaskKey(id)).Val())
	})
	t.Run("owner poll resolves expired claim without publishing stale bytes", func(t *testing.T) {
		store := NewImageTaskStore(a)
		svc := service.NewImageTaskService(store)
		id := create(t, svc)
		pending, err := store.Get(ctx, id)
		require.NoError(t, err)
		claim := *pending
		claim.Claim = "interrupted"
		claim.DeadlineMS = time.Now().Add(-time.Second).UnixMilli()
		won, err := store.CompareAndSwap(ctx, pending, &claim, 0)
		require.NoError(t, err)
		require.True(t, won)
		restarted := service.NewImageTaskService(NewImageTaskStore(b))
		_, err = restarted.Get(ctx, service.ImageTaskOwner{UserID: owner.UserID, APIKeyID: 9}, id)
		require.ErrorIs(t, err, service.ErrImageTaskNotFound)
		untouched, err := store.Get(ctx, id)
		require.NoError(t, err)
		require.Equal(t, claim, *untouched)

		late := claim
		late.Claim, late.DeadlineMS = "", 0
		late.Status = service.ImageTaskStatusCompleted
		late.Result = result
		_, err = store.CompareAndSwap(ctx, &claim, &late, time.Hour)
		require.ErrorIs(t, err, service.ErrImageTaskDeadline)

		got, err := restarted.Get(ctx, owner, id)
		require.NoError(t, err)
		require.Equal(t, service.ImageTaskStatusFailed, got.Status)
		require.Equal(t, 504, got.HTTPStatus)
		won, err = store.CompareAndSwap(ctx, &claim, &late, time.Hour)
		require.NoError(t, err)
		require.False(t, won)
		final, err := svc.Get(ctx, owner, id)
		require.NoError(t, err)
		require.Equal(t, got, final)
	})
	t.Run("abandoned before upload becomes a terminal timeout", func(t *testing.T) {
		first := service.NewImageTaskServiceWithOptions(NewImageTaskStore(a), time.Hour, 100*time.Millisecond)
		id := create(t, first)
		resultTTL := 3 * time.Minute
		restarted := service.NewImageTaskServiceWithResultTTL(NewImageTaskStore(b), time.Hour, time.Minute, resultTTL)
		require.Eventually(t, func() bool {
			got, err := restarted.Get(ctx, owner, id)
			return err == nil && got.Status == service.ImageTaskStatusFailed && got.HTTPStatus == 504 && len(got.Result) == 0
		}, 2*time.Second, 20*time.Millisecond)
		require.ErrorIs(t, first.Complete(ctx, id, http.StatusOK, result), service.ErrImageTaskConflict)
		got, err := restarted.Get(ctx, owner, id)
		require.NoError(t, err)
		require.Equal(t, http.StatusGatewayTimeout, got.HTTPStatus)
		retention, err := b.PTTL(ctx, imageTaskKey(id)).Result()
		require.NoError(t, err)
		require.Positive(t, retention)
		require.LessOrEqual(t, retention, resultTTL)
	})
	t.Run("missing image envelope cannot persist raw data", func(t *testing.T) {
		gate := &taskUploadBarrier{entered: make(chan struct{}), resume: make(chan struct{})}
		close(gate.resume)
		svc := service.NewImageTaskServiceWithUploader(NewImageTaskStore(a), service.NewImageResultUploader(gate, "", 0, nil), time.Minute, time.Second)
		for _, raw := range []string{`{"b64_json":"c3ludGhldGlj"}`, `{"data":[],"url":"https://provider.test/raw"}`} {
			id := create(t, svc)
			require.NoError(t, svc.Complete(ctx, id, 200, []byte(raw)))
			got, err := svc.Get(ctx, owner, id)
			require.NoError(t, err)
			require.Equal(t, service.ImageTaskStatusFailed, got.Status)
			require.Equal(t, 502, got.HTTPStatus)
			stored, err := b.Get(ctx, imageTaskKey(id)).Result()
			require.NoError(t, err)
			require.NotContains(t, stored, "c3ludGhldGlj")
			require.NotContains(t, stored, "provider.test")
		}
	})
	t.Run("failed task never uploads", func(t *testing.T) {
		gate := &taskUploadBarrier{entered: make(chan struct{}), resume: make(chan struct{})}
		close(gate.resume)
		svc := service.NewImageTaskServiceWithUploader(NewImageTaskStore(a), service.NewImageResultUploader(gate, "", 0, nil), time.Minute, time.Second)
		id := create(t, svc)
		require.NoError(t, svc.Fail(ctx, id, http.StatusGatewayTimeout, failure))
		require.ErrorIs(t, svc.Complete(ctx, id, http.StatusOK, result), service.ErrImageTaskConflict)
		require.NoError(t, svc.Fail(ctx, id, http.StatusGatewayTimeout, failure))
		got, err := svc.Get(ctx, owner, id)
		require.NoError(t, err)
		require.Equal(t, service.ImageTaskStatusFailed, got.Status)
		require.Zero(t, gate.writes.Load())
	})
}
