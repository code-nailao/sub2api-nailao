//go:build unit

package admin

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSnapshotCache_SetAndGet(t *testing.T) {
	c := newSnapshotCache(5 * time.Second)

	entry := c.Set("key1", map[string]string{"hello": "world"})
	require.NotEmpty(t, entry.ETag)
	require.NotNil(t, entry.Payload)

	got, ok := c.Get("key1")
	require.True(t, ok)
	require.Equal(t, entry.ETag, got.ETag)
}

func TestSnapshotCache_Expiration(t *testing.T) {
	c := newSnapshotCache(1 * time.Millisecond)

	c.Set("key1", "value")
	time.Sleep(5 * time.Millisecond)

	_, ok := c.Get("key1")
	require.False(t, ok, "expired entry should not be returned")
}

func TestSnapshotCache_GetEmptyKey(t *testing.T) {
	c := newSnapshotCache(5 * time.Second)
	_, ok := c.Get("")
	require.False(t, ok)
}

func TestSnapshotCache_GetMiss(t *testing.T) {
	c := newSnapshotCache(5 * time.Second)
	_, ok := c.Get("nonexistent")
	require.False(t, ok)
}

func TestSnapshotCache_NilReceiver(t *testing.T) {
	var c *snapshotCache
	_, ok := c.Get("key")
	require.False(t, ok)

	entry := c.Set("key", "value")
	require.Empty(t, entry.ETag)
}

func TestSnapshotCache_SetEmptyKey(t *testing.T) {
	c := newSnapshotCache(5 * time.Second)

	// Set with empty key should return entry but not store it
	entry := c.Set("", "value")
	require.NotEmpty(t, entry.ETag)

	_, ok := c.Get("")
	require.False(t, ok)
}

func TestSnapshotCache_DefaultTTL(t *testing.T) {
	c := newSnapshotCache(0)
	require.Equal(t, 30*time.Second, c.ttl)

	c2 := newSnapshotCache(-1 * time.Second)
	require.Equal(t, 30*time.Second, c2.ttl)
}

func TestSnapshotCache_ETagDeterministic(t *testing.T) {
	c := newSnapshotCache(5 * time.Second)
	payload := map[string]int{"a": 1, "b": 2}

	entry1 := c.Set("k1", payload)
	entry2 := c.Set("k2", payload)
	require.Equal(t, entry1.ETag, entry2.ETag, "same payload should produce same ETag")
}

func TestSnapshotCache_ETagFormat(t *testing.T) {
	c := newSnapshotCache(5 * time.Second)
	entry := c.Set("k", "test")
	// ETag should be quoted hex string: "abcdef..."
	require.True(t, len(entry.ETag) > 2)
	require.Equal(t, byte('"'), entry.ETag[0])
	require.Equal(t, byte('"'), entry.ETag[len(entry.ETag)-1])
}

func TestBuildETagFromAny_UnmarshalablePayload(t *testing.T) {
	// channels are not JSON-serializable
	etag := buildETagFromAny(make(chan int))
	require.Empty(t, etag)
}

func TestSnapshotCache_GetOrLoad_MissThenHit(t *testing.T) {
	c := newSnapshotCache(5 * time.Second)
	var loads atomic.Int32

	entry, hit, err := c.GetOrLoad("key1", func() (any, error) {
		loads.Add(1)
		return map[string]string{"hello": "world"}, nil
	})
	require.NoError(t, err)
	require.False(t, hit)
	require.NotEmpty(t, entry.ETag)
	require.Equal(t, int32(1), loads.Load())

	entry2, hit, err := c.GetOrLoad("key1", func() (any, error) {
		loads.Add(1)
		return map[string]string{"unexpected": "value"}, nil
	})
	require.NoError(t, err)
	require.True(t, hit)
	require.Equal(t, entry.ETag, entry2.ETag)
	require.Equal(t, int32(1), loads.Load())
}

func TestSnapshotCache_GetOrLoad_ConcurrentSingleflight(t *testing.T) {
	c := newSnapshotCache(5 * time.Second)
	var loads atomic.Int32
	start := make(chan struct{})
	const callers = 8
	errCh := make(chan error, callers)

	var wg sync.WaitGroup
	wg.Add(callers)
	for range callers {
		go func() {
			defer wg.Done()
			<-start
			_, _, err := c.GetOrLoad("shared", func() (any, error) {
				loads.Add(1)
				time.Sleep(20 * time.Millisecond)
				return "value", nil
			})
			errCh <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		require.NoError(t, err)
	}

	require.Equal(t, int32(1), loads.Load())
}

func TestSnapshotCache_GetOrLoadContext_SharesWorkAcrossCancellation(t *testing.T) {
	c := newSnapshotCache(5 * time.Minute)
	const key = "shared"
	owner, cancelOwner := context.WithCancel(context.Background())
	defer cancelOwner()
	waiter, cancelWaiter := context.WithCancel(context.Background())
	defer cancelWaiter()
	live, cancelLive := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancelLive()
	started := make(chan struct{}, 3)
	release := make(chan struct{}, 1)
	defer close(release)
	var calls atomic.Int32
	load := func(ctx context.Context) (any, error) {
		calls.Add(1)
		started <- struct{}{}
		select {
		case <-release:
			return "result", nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	call := func(ctx context.Context) <-chan error {
		done := make(chan error, 1)
		go func() {
			_, _, err := c.GetOrLoadContext(ctx, key, 4*time.Second, load)
			done <- err
		}()
		return done
	}
	ownerDone := call(owner)
	select {
	case <-started:
	case <-live.Done():
		t.Fatal("shared query did not start")
	}
	waiterDone := call(waiter)
	liveDone := call(live)
	require.Eventually(t, func() bool {
		c.loadsMu.Lock()
		defer c.loadsMu.Unlock()
		return c.loads[key] != nil && c.loads[key].waiters == 3
	}, time.Second, time.Millisecond)

	cancelWaiter()
	select {
	case err := <-waiterDone:
		require.ErrorIs(t, err, context.Canceled)
	case <-live.Done():
		t.Fatal("canceled waiter was still blocked")
	}
	cancelOwner()
	select {
	case err := <-ownerDone:
		require.ErrorIs(t, err, context.Canceled)
	case <-live.Done():
		t.Fatal("canceled owner was still blocked")
	}
	release <- struct{}{}
	require.NoError(t, <-liveDone)
	require.Equal(t, int32(1), calls.Load())
	entry, ok := c.Get(key)
	require.True(t, ok)
	require.Equal(t, "result", entry.Payload)
	require.False(t, entry.GeneratedAt.IsZero())
}

func TestSnapshotCache_GetOrLoadContext_CancelsAbandonedWorkAndRetries(t *testing.T) {
	c := newSnapshotCache(time.Minute)
	owner, cancelOwner := context.WithCancel(context.Background())
	defer cancelOwner()
	live, cancelLive := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancelLive()
	started, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{}, 1)
	defer close(release)
	ownerDone := make(chan error, 1)
	go func() {
		_, _, err := c.GetOrLoadContext(owner, "key", 4*time.Second, func(ctx context.Context) (any, error) {
			close(started)
			<-ctx.Done()
			close(canceled)
			<-release
			return "abandoned", nil
		})
		ownerDone <- err
	}()
	select {
	case <-started:
	case <-live.Done():
		t.Fatal("query did not start")
	}
	cancelOwner()
	select {
	case <-canceled:
	case <-live.Done():
		t.Fatal("abandoned query was not canceled")
	}
	select {
	case err := <-ownerDone:
		require.ErrorIs(t, err, context.Canceled)
	case <-live.Done():
		t.Fatal("owner cancellation waited for the query to stop")
	}

	failure := errors.New("synthetic repository failure")
	second := make(chan struct{})
	retryDone := make(chan error, 1)
	go func() {
		_, _, err := c.GetOrLoadContext(live, "key", time.Second, func(context.Context) (any, error) {
			close(second)
			return nil, failure
		})
		retryDone <- err
	}()
	require.Never(t, func() bool {
		select {
		case <-second:
			return true
		default:
			return false
		}
	}, 20*time.Millisecond, time.Millisecond)
	release <- struct{}{}
	require.ErrorIs(t, <-retryDone, failure)
	_, hit, err := c.GetOrLoadContext(live, "key", time.Second, func(context.Context) (any, error) {
		return "new", nil
	})
	require.NoError(t, err)
	require.False(t, hit, "canceled and failed loads must not enter the cache")
}

func TestParseBoolQueryWithDefault(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		def  bool
		want bool
	}{
		{"empty returns default true", "", true, true},
		{"empty returns default false", "", false, false},
		{"1", "1", false, true},
		{"true", "true", false, true},
		{"TRUE", "TRUE", false, true},
		{"yes", "yes", false, true},
		{"on", "on", false, true},
		{"0", "0", true, false},
		{"false", "false", true, false},
		{"FALSE", "FALSE", true, false},
		{"no", "no", true, false},
		{"off", "off", true, false},
		{"whitespace trimmed", "  true  ", false, true},
		{"unknown returns default true", "maybe", true, true},
		{"unknown returns default false", "maybe", false, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseBoolQueryWithDefault(tc.raw, tc.def)
			require.Equal(t, tc.want, got)
		})
	}
}
