//go:build unit || integration

package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type deliveryTestStore struct {
	mu                                              sync.Mutex
	id                                              string
	objects                                         map[string][]byte
	writes, conditional, checks                     int
	missingFirst, loseAck, unknown, dropRecoveryAck bool
	entered                                         chan struct{}
	release                                         chan struct{}
}

func (s *deliveryTestStore) ImageDeliveryID() string { return s.id }
func (s *deliveryTestStore) Save(_ context.Context, key, _ string, data []byte) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes++
	if s.missingFirst && s.writes == 1 {
		return "", context.DeadlineExceeded
	}
	s.objects[key] = bytes.Clone(data)
	if s.loseAck {
		return "", context.DeadlineExceeded
	}
	return "https://images.invalid/" + key, nil
}
func (s *deliveryTestStore) VerifyImageDelivery(ctx context.Context, key string, n int64, h string) (string, bool, error) {
	if s.entered != nil {
		select {
		case s.entered <- struct{}{}:
		default:
		}
		select {
		case <-s.release:
		case <-ctx.Done():
			return "", false, ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.checks++
	if s.unknown {
		return "", false, context.DeadlineExceeded
	}
	b, ok := s.objects[key]
	if !ok {
		return "", true, nil
	}
	if int64(len(b)) != n || sha256Hash(b) != h {
		return "", false, errors.New("wrong object")
	}
	return "https://images.invalid/" + key, false, nil
}
func (s *deliveryTestStore) SaveImageDeliveryIfMissing(_ context.Context, key, _ string, data []byte) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conditional++
	if _, ok := s.objects[key]; ok {
		return "", errors.New("exists")
	}
	s.objects[key] = bytes.Clone(data)
	if s.dropRecoveryAck {
		return "", context.DeadlineExceeded
	}
	return "https://images.invalid/" + key, nil
}

type deliveryTestCache struct {
	parts   map[imageDeliveryKey][]byte
	removed int
}

func (b *deliveryTestCache) Put(_ context.Context, k imageDeliveryKey, data []byte) error {
	b.parts[k] = bytes.Clone(data)
	return nil
}
func (b *deliveryTestCache) Get(_ context.Context, k imageDeliveryKey) ([]byte, error) {
	v, ok := b.parts[k]
	if !ok {
		return nil, sql.ErrNoRows
	}
	return bytes.Clone(v), nil
}
func (b *deliveryTestCache) Remove(_ context.Context, id string, uid, kid int64) error {
	for k := range b.parts {
		if k.TaskID == id && k.UserID == uid && k.APIKeyID == kid {
			delete(b.parts, k)
		}
	}
	b.removed++
	return nil
}
func (*deliveryTestCache) Prune(context.Context) error { return nil }

type testDeliverySetup struct {
	store    *imageTaskMemoryStore
	objects  *deliveryTestStore
	cache    *deliveryTestCache
	owner    ImageTaskOwner
	uploader *ImageResultUploader
	svc      *ImageTaskService
	id       string
	run      *ImageTaskRun
}

var multiDelivery = json.RawMessage(`{"created":123,"data":[{"b64_json":"YWJj","revised_prompt":"upstream detail"},{"b64_json":"eHl6"}]}`)

func newTestDelivery(t *testing.T) *testDeliverySetup {
	t.Helper()
	it := &testDeliverySetup{
		store: &imageTaskMemoryStore{}, objects: &deliveryTestStore{id: "a", objects: map[string][]byte{}},
		cache: &deliveryTestCache{parts: map[imageDeliveryKey][]byte{}},
		owner: ImageTaskOwner{UserID: 7, APIKeyID: 9},
	}
	it.uploader = NewImageResultUploader(it.objects, "images/", 0, nil)
	it.svc = it.restart()
	task, err := it.svc.Create(t.Context(), it.owner)
	require.NoError(t, err)
	it.id = task.ID
	it.run, err = it.svc.BeginExecution(t.Context(), it.owner, it.id)
	require.NoError(t, err)
	require.NotNil(t, it.run)
	return it
}
func (it *testDeliverySetup) restart() *ImageTaskService {
	s := NewImageTaskServiceWithResolver(it.store, func() (*ImageResultUploader, bool) { return it.uploader, it.uploader != nil }, time.Hour, time.Minute)
	s.buffer = it.cache
	return s
}
func (it *testDeliverySetup) public(t *testing.T) *ImageTask {
	t.Helper()
	task, err := it.svc.Get(t.Context(), it.owner, it.id)
	require.NoError(t, err)
	data, err := json.Marshal(task)
	require.NoError(t, err)
	for _, private := range []string{"sha256", "delivery_target", "mime", "callback_hash", "claim", "user_id", "api_key_id", "b64_json"} {
		require.NotContains(t, string(data), private)
	}
	if task.RequiresReview {
		require.Empty(t, task.ImageURL)
		require.Empty(t, task.Result)
		require.True(t, task.GenerationCompleted)
		require.Nil(t, task.CompletedAt)
	}
	return task
}

func TestImageDeliveryRestartAndRecovery(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		name                    string
		change                  func(*testDeliverySetup)
		state                   string
		writes, verify, recover int
	}{
		{"ordinary", func(*testDeliverySetup) {}, "delivered", 2, 0, 0},
		{"lost acknowledgement", func(it *testDeliverySetup) { it.objects.loseAck = true }, deliveryReview, 2, 2, 0},
		{"first object missing", func(it *testDeliverySetup) { it.objects.missingFirst = true }, deliveryReview, 2, 2, 1},
		{"disabled after generation", func(it *testDeliverySetup) { it.uploader = nil }, deliveryBlocked, 0, 2, 2},
		{"binding changed", func(it *testDeliverySetup) {
			it.uploader = NewImageResultUploader(&deliveryTestStore{id: "b", objects: map[string][]byte{}}, "images/", 0, nil)
		}, deliveryBlocked, 0, 2, 2},
		{"prefix changed", func(it *testDeliverySetup) { it.uploader = NewImageResultUploader(it.objects, "new/", 0, nil) }, deliveryBlocked, 0, 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			it := newTestDelivery(t)
			tc.change(it)
			require.NoError(t, it.run.Complete(ctx, http.StatusOK, multiDelivery))
			view := it.public(t)
			require.Equal(t, tc.state, view.DeliveryStatus)
			require.Equal(t, tc.writes, it.objects.writes)
			if tc.state != "delivered" {
				require.True(t, view.CanRecoverDelivery)
				require.Equal(t, ImageTaskStatusProcessing, view.Status)
				require.True(t, view.RequiresReview)
				private, err := json.Marshal(it.store.task)
				require.NoError(t, err)
				for _, fragment := range []string{"b64_json", "YWJj", "upstream detail", "https:"} {
					require.NotContains(t, string(private), fragment)
				}
				require.NoError(t, it.run.Complete(ctx, http.StatusOK, multiDelivery))
				require.ErrorIs(t, it.run.Fail(ctx, 502, []byte(`{}`)), ErrImageTaskConflict)
				require.ErrorIs(t, it.run.Complete(ctx, 200, []byte(`{"data":[]}`)), ErrImageTaskConflict)
			}
			if tc.writes == 0 {
				_, err := it.svc.RecoverDelivery(ctx, it.owner, it.id)
				require.ErrorIs(t, err, errDeliveryUnavailable)
				if it.uploader != nil {
					unusedStorage, ok := it.uploader.storage.(*deliveryTestStore)
					require.True(t, ok)
					require.Zero(t, unusedStorage.writes)
				}
				it.uploader = NewImageResultUploader(it.objects, "images/", 0, nil)
			}
			it.svc = it.restart()
			for _, foreign := range []ImageTaskOwner{{7, 8}, {6, 9}} {
				_, err := it.svc.RecoverDelivery(ctx, foreign, it.id)
				require.ErrorIs(t, err, ErrImageTaskNotFound)
			}
			again, err := it.svc.BeginExecution(ctx, it.owner, it.id)
			require.NoError(t, err)
			require.Nil(t, again)
			for range 3 {
				it.public(t)
			}
			require.Zero(t, it.objects.checks)
			require.Zero(t, it.objects.conditional)
			for range 2 {
				got, err := it.svc.RecoverDelivery(ctx, it.owner, it.id)
				require.NoError(t, err)
				require.Equal(t, ImageTaskStatusCompleted, got.Status)
				require.Equal(t, "delivered", got.DeliveryStatus)
				require.Equal(t, "https://images.invalid/images/"+it.id+"-0.png", got.ImageURL)
				require.Contains(t, string(got.Result), it.id+"-1.png")
				require.NotContains(t, string(got.Result), "b64_json")
				require.Contains(t, string(got.Result), `"created":123`)
			}
			require.Empty(t, it.cache.parts)
			require.Equal(t, tc.writes, it.objects.writes)
			require.Equal(t, tc.verify, it.objects.checks)
			require.Equal(t, tc.recover, it.objects.conditional)
			require.Equal(t, []byte("abc"), it.objects.objects["images/"+it.id+"-0.png"])
			require.Equal(t, []byte("xyz"), it.objects.objects["images/"+it.id+"-1.png"])
		})
	}
}

func TestImageDeliveryUnknownOrInvalidStorage(t *testing.T) {
	ctx := t.Context()
	for _, reason := range []string{"timeout", "mismatch", "invalid buffer", "lost recovery acknowledgement", "no buffer", "different target"} {
		t.Run(reason, func(t *testing.T) {
			it := newTestDelivery(t)
			it.objects.missingFirst = true
			require.NoError(t, it.run.Complete(ctx, 200, multiDelivery))
			key := "images/" + it.id + "-0.png"
			switch reason {
			case "timeout":
				it.objects.unknown = true
			case "mismatch":
				it.objects.objects[key] = []byte("bad")
			case "invalid buffer":
				for k := range it.cache.parts {
					it.cache.parts[k] = []byte("bad")
				}
			case "no buffer":
				clear(it.cache.parts)
			case "lost recovery acknowledgement":
				it.objects.dropRecoveryAck = true
			case "different target":
				it.uploader = NewImageResultUploader(it.objects, "elsewhere/", 0, nil)
				_, err := it.svc.RecoverDelivery(ctx, it.owner, it.id)
				require.ErrorIs(t, err, errDeliveryUnavailable)
				require.Zero(t, it.objects.checks)
				require.Zero(t, it.objects.conditional)
				return
			}
			got, err := it.svc.RecoverDelivery(ctx, it.owner, it.id)
			require.NoError(t, err)
			require.Equal(t, ImageTaskStatusProcessing, got.Status)
			require.True(t, got.RequiresReview)
			require.Empty(t, got.Result)
			require.Zero(t, it.cache.removed)
			_, err = it.svc.RecoverDelivery(ctx, it.owner, it.id)
			if reason == "invalid buffer" || reason == "no buffer" {
				require.False(t, got.CanRecoverDelivery)
				require.ErrorIs(t, err, ErrImageTaskConflict)
			} else {
				require.True(t, got.CanRecoverDelivery)
				require.ErrorIs(t, err, errDeliveryBusy)
			}
			if reason == "lost recovery acknowledgement" {
				require.Equal(t, 1, it.objects.conditional)
				it.store.task.Delivery.RetryAt = 0
				got, err = it.restart().RecoverDelivery(ctx, it.owner, it.id)
				require.NoError(t, err)
				require.Equal(t, ImageTaskStatusCompleted, got.Status)
				require.Equal(t, 1, it.objects.conditional)
			} else {
				require.Zero(t, it.objects.conditional)
			}
		})
	}
}

func TestImageDeliveryClaimAndDeadline(t *testing.T) {
	ctx := t.Context()
	it := newTestDelivery(t)
	it.objects.missingFirst = true
	it.objects.entered = make(chan struct{}, 1)
	it.objects.release = make(chan struct{})
	require.NoError(t, it.run.Complete(ctx, 200, multiDelivery))
	peer := it.restart()
	done := make(chan error, 1)
	go func() {
		_, err := peer.RecoverDelivery(ctx, it.owner, it.id)
		done <- err
	}()
	select {
	case <-it.objects.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("did not start verification")
	}
	_, err := it.svc.RecoverDelivery(ctx, it.owner, it.id)
	require.ErrorIs(t, err, ErrImageTaskConflict)
	require.Equal(t, deliveryVerifying, it.public(t).DeliveryStatus)
	close(it.objects.release)
	require.NoError(t, <-done)
	require.Equal(t, 1, it.objects.conditional)
	require.Equal(t, ImageTaskStatusCompleted, it.public(t).Status)
}

type deliveryLostTerminal struct {
	ImageTaskStore
	reject atomic.Bool
}

func (w *deliveryLostTerminal) CompareAndSwap(ctx context.Context, before, after *ImageTaskRecord, ttl time.Duration) (bool, error) {
	if w.reject.Load() && after.Status == ImageTaskStatusCompleted {
		return false, errors.New("unavailable")
	}
	return w.ImageTaskStore.CompareAndSwap(ctx, before, after, ttl)
}

func TestImageDeliveryInterruptedPublish(t *testing.T) {
	it := newTestDelivery(t)
	ctx := t.Context()
	failures := &deliveryLostTerminal{ImageTaskStore: it.store}
	failures.reject.Store(true)
	it.svc.store = failures
	require.NoError(t, it.run.Complete(ctx, 200, multiDelivery))
	require.Equal(t, deliveryReview, it.public(t).DeliveryStatus)
	require.Equal(t, 2, it.objects.writes)
	failures.reject.Store(false)
	it.svc = it.restart()
	view := it.public(t)
	require.Equal(t, deliveryReview, view.DeliveryStatus)
	require.True(t, view.CanRecoverDelivery)
	got, err := it.svc.RecoverDelivery(ctx, it.owner, it.id)
	require.NoError(t, err)
	require.Equal(t, ImageTaskStatusCompleted, got.Status)
	require.Equal(t, 2, it.objects.writes)
	require.Equal(t, 2, it.objects.checks)
	require.Zero(t, it.objects.conditional)
}

func TestImageDeliveryPollOnlyParksInterruptedTransfers(t *testing.T) {
	ctx := t.Context()
	for _, phase := range []string{deliveryStoring, deliveryPublishing, deliveryVerifying} {
		t.Run(phase, func(t *testing.T) {
			it := newTestDelivery(t)
			it.objects.loseAck = true
			require.NoError(t, it.run.Complete(ctx, 200, multiDelivery))
			// Model a process exiting with a receipt but no final acknowledgement.
			it.store.task.Delivery.State = phase
			it.store.task.DeadlineMS = time.Now().Add(-time.Second).UnixMilli()
			stalled := it.store.task.Claim
			it.svc = it.restart()
			_, err := it.svc.Get(ctx, ImageTaskOwner{UserID: it.owner.UserID + 1, APIKeyID: it.owner.APIKeyID}, it.id)
			require.ErrorIs(t, err, ErrImageTaskNotFound)
			require.Equal(t, stalled, it.store.task.Claim)
			got := it.public(t)
			require.Equal(t, deliveryReview, got.DeliveryStatus)
			require.True(t, got.CanRecoverDelivery)
			require.NotEqual(t, stalled, it.store.task.Claim)
			require.Zero(t, it.objects.checks)
			require.Zero(t, it.objects.conditional)
			require.NoError(t, it.run.Complete(ctx, 200, multiDelivery))
			got, err = it.svc.RecoverDelivery(ctx, it.owner, it.id)
			require.NoError(t, err)
			require.Equal(t, ImageTaskStatusCompleted, got.Status)
			require.Equal(t, 2, it.objects.writes)
			require.Equal(t, 2, it.objects.checks)
			require.Zero(t, it.objects.conditional)
		})
	}
}

func TestImageDeliveryRejectsUnrecoverableResponses(t *testing.T) {
	ctx := t.Context()
	for _, raw := range []string{`{"data":[]}`, `{"created":1}`, `{"data":null}`} {
		it := newTestDelivery(t)
		require.NoError(t, it.run.Complete(ctx, 200, []byte(raw)))
		got := it.public(t)
		require.Equal(t, ImageTaskStatusFailed, got.Status)
		require.False(t, got.GenerationCompleted)
		require.False(t, got.CanRecoverDelivery)
		_, err := it.svc.RecoverDelivery(ctx, it.owner, it.id)
		require.ErrorIs(t, err, ErrImageTaskConflict)
		require.Zero(t, it.objects.writes)
	}
	it := newTestDelivery(t)
	require.NoError(t, it.run.Complete(ctx, 200, []byte(`{"data":[{"b64_json":"YWJj"},{"b64_json":"???"}]}`)))
	got := it.public(t)
	require.Equal(t, ImageTaskStatusProcessing, got.Status)
	require.True(t, got.RequiresReview)
	require.False(t, got.CanRecoverDelivery)
	require.Empty(t, got.Result)
	_, err := it.svc.RecoverDelivery(ctx, it.owner, it.id)
	require.ErrorIs(t, err, ErrImageTaskConflict)
	require.Zero(t, it.objects.checks)
	it.store.task.ExpiresAt = time.Now().Unix() - 1
	_, err = it.svc.RecoverDelivery(ctx, it.owner, it.id)
	require.ErrorIs(t, err, ErrImageTaskNotFound)
}

func TestImageDeliveryCustomTerminalTTL(t *testing.T) {
	ctx := t.Context()
	it := newTestDelivery(t)
	processingExpiry := it.public(t).ExpiresAt
	it.objects.missingFirst = true
	require.NoError(t, it.run.Complete(ctx, http.StatusOK, multiDelivery))
	held := it.public(t)
	require.True(t, held.RequiresReview)
	require.Equal(t, processingExpiry, held.ExpiresAt)
	const ttl = 7 * time.Minute
	restarted := NewImageTaskServiceWithResolverAndResultTTL(it.store, func() (*ImageResultUploader, bool) {
		return it.uploader, true
	}, time.Hour, time.Minute, ttl)
	restarted.buffer = it.cache
	got, err := restarted.RecoverDelivery(ctx, it.owner, it.id)
	require.NoError(t, err)
	require.Equal(t, ImageTaskStatusCompleted, got.Status)
	require.InDelta(t, time.Now().Add(ttl).Unix(), got.ExpiresAt, 2)
	again, err := restarted.RecoverDelivery(ctx, it.owner, it.id)
	require.NoError(t, err)
	require.Equal(t, got.ExpiresAt, again.ExpiresAt)
	require.Equal(t, 1, it.objects.conditional)
}
