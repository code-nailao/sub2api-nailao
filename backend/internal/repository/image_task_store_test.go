package repository

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestImageTaskStoreRoundTripAndTTL(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	store := NewImageTaskStore(rdb)
	task := &service.ImageTaskRecord{
		ID:        "imgtask_123",
		UserID:    7,
		APIKeyID:  9,
		Status:    service.ImageTaskStatusProcessing,
		CreatedAt: 100,
		ExpiresAt: 200,
	}

	require.NoError(t, store.Save(context.Background(), task, 24*time.Hour))
	got, err := store.Get(context.Background(), task.ID)
	require.NoError(t, err)
	require.Equal(t, task, got)
	require.Equal(t, 24*time.Hour, mr.TTL(imageTaskKey(task.ID)))
}

func TestImageTaskStoreMissing(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	store := NewImageTaskStore(rdb)

	_, err := store.Get(context.Background(), "imgtask_missing")
	require.ErrorIs(t, err, service.ErrImageTaskNotFound)
}

func TestImageTaskStoreConditionalWrites(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	testImageTaskConditionalWrites(t, rdb)
}

func testImageTaskConditionalWrites(t *testing.T, rdb *redis.Client) {
	ctx := t.Context()
	store := NewImageTaskStore(rdb)
	svc := service.NewImageTaskServiceWithUploader(store, nil, time.Hour, time.Minute)
	owner := service.ImageTaskOwner{UserID: 1<<60 + 1, APIKeyID: 1<<60 + 3}
	created, err := svc.Create(ctx, owner)
	require.NoError(t, err)
	key := imageTaskKey(created.ID)
	task, err := store.Get(ctx, created.ID)
	require.NoError(t, err)
	require.ErrorIs(t, store.Save(ctx, task, time.Minute), service.ErrImageTaskConflict)

	claim := *task
	claim.Claim = uuid.NewString()
	wrong := claim
	wrong.APIKeyID++
	_, err = store.CompareAndSwap(ctx, task, &wrong, 0)
	require.ErrorIs(t, err, service.ErrImageTaskConflict)
	stale := *task
	stale.UserID++
	wrong = claim
	wrong.UserID++
	changed, err := store.CompareAndSwap(ctx, &stale, &wrong, 0)
	require.NoError(t, err)
	require.False(t, changed, "large IDs must be compared without precision loss")

	require.NoError(t, rdb.PExpire(ctx, key, time.Minute).Err())
	changed, err = store.CompareAndSwap(ctx, task, &claim, 0)
	require.NoError(t, err)
	require.True(t, changed)
	remaining, err := rdb.PTTL(ctx, key).Result()
	require.NoError(t, err)
	require.Positive(t, remaining)
	require.LessOrEqual(t, remaining, time.Minute)
	changed, err = store.CompareAndSwap(ctx, task, &claim, 0)
	require.NoError(t, err)
	require.False(t, changed)

	// A key expiring after GET must not be re-created by the final write.
	require.NoError(t, rdb.PExpire(ctx, key, -time.Second).Err())
	finished := claim
	finished.Status, finished.Claim = service.ImageTaskStatusCompleted, ""
	_, err = store.CompareAndSwap(ctx, &claim, &finished, time.Hour)
	require.ErrorIs(t, err, service.ErrImageTaskNotFound)
	require.Zero(t, rdb.Exists(ctx, key).Val())

	created, err = svc.Create(ctx, owner)
	require.NoError(t, err)
	key = imageTaskKey(created.ID)
	const writers = 16
	results := make(chan error, writers)
	start := make(chan struct{})
	for i := range writers {
		go func() {
			<-start
			if i%2 == 0 {
				results <- svc.Complete(ctx, created.ID, http.StatusOK, []byte(fmt.Sprintf(`{"data":[{"url":"image-%d"}]}`, i)))
			} else {
				results <- svc.Fail(ctx, created.ID, http.StatusBadGateway, []byte(fmt.Sprintf(`{"message":"failure-%d"}`, i)))
			}
		}()
	}
	close(start)
	winners := 0
	for range writers {
		if err := <-results; err == nil {
			winners++
		} else {
			require.ErrorIs(t, err, service.ErrImageTaskConflict)
		}
	}
	require.Equal(t, 1, winners)
	winner, err := store.Get(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, owner.APIKeyID, winner.APIKeyID)
	require.Equal(t, owner.UserID, winner.UserID)
	require.NotNil(t, winner.CompletedAt)
	replacement := *winner
	replacement.HTTPStatus++
	_, err = store.CompareAndSwap(ctx, winner, &replacement, time.Hour)
	require.ErrorIs(t, err, service.ErrImageTaskConflict)
	require.ErrorIs(t, store.Save(ctx, winner, time.Hour), service.ErrImageTaskConflict)
	require.NoError(t, rdb.PExpire(ctx, key, time.Minute).Err())
	if winner.Status == service.ImageTaskStatusCompleted {
		require.Empty(t, winner.Error)
		require.NoError(t, svc.Complete(ctx, created.ID, winner.HTTPStatus, winner.Result))
	} else {
		require.Equal(t, service.ImageTaskStatusFailed, winner.Status)
		require.Empty(t, winner.Result)
		require.NoError(t, svc.Fail(ctx, created.ID, winner.HTTPStatus, winner.Error))
	}
	remaining, err = rdb.PTTL(ctx, key).Result()
	require.NoError(t, err)
	require.Positive(t, remaining)
	require.LessOrEqual(t, remaining, time.Minute, "duplicate callbacks do not refresh TTL")
	got, err := store.Get(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, winner, got)

	// Test the atomic deadline check independently of the service precheck.
	expired := *task
	expired.ID = "imgtask_" + uuid.NewString()
	expired.DeadlineMS = time.Now().Add(-time.Second).UnixMilli()
	require.NoError(t, store.Save(ctx, &expired, time.Hour))
	late := expired
	late.Claim = uuid.NewString()
	late.DeadlineMS = time.Now().Add(time.Minute).UnixMilli()
	_, err = store.CompareAndSwap(ctx, &expired, &late, 0)
	require.ErrorIs(t, err, service.ErrImageTaskDeadline)
	late.Status, late.Claim = service.ImageTaskStatusCompleted, ""
	_, err = store.CompareAndSwap(ctx, &expired, &late, time.Hour)
	require.ErrorIs(t, err, service.ErrImageTaskDeadline)
	timeout, err := svc.Get(ctx, owner, expired.ID)
	require.NoError(t, err)
	require.Equal(t, http.StatusGatewayTimeout, timeout.HTTPStatus)

	// Multiple workers seeing the same accepted ID cannot enter the paid
	// gateway twice. A lost worker's claim is not an expiring lease.
	created, err = svc.Create(ctx, owner)
	require.NoError(t, err)
	start = make(chan struct{})
	runs := make(chan *service.ImageTaskRun, writers)
	for range writers {
		go func() {
			<-start
			run, err := svc.BeginExecution(ctx, owner, created.ID)
			runs <- run
			results <- err
		}()
	}
	close(start)
	var execution *service.ImageTaskRun
	winners = 0
	for range writers {
		if run := <-runs; run != nil {
			execution = run
		}
		if err := <-results; err != nil {
			require.ErrorIs(t, err, service.ErrImageTaskConflict)
		} else {
			winners++
		}
	}
	require.Equal(t, 1, winners)
	require.NotNil(t, execution)
	require.NoError(t, execution.Fail(ctx, http.StatusRequestTimeout, []byte(`{"message":"unknown"}`)))
	replay, err := svc.BeginExecution(ctx, owner, created.ID)
	require.NoError(t, err)
	require.Nil(t, replay)
}
