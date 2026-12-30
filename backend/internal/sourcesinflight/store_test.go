package sourcesinflight

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func fixture(t *testing.T, addr string) *Store {
	t.Helper()
	base := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() { require.NoError(t, base.Close()) })
	s := New(base)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	return s
}

func query(t *testing.T, raw string, admin bool) Filter {
	t.Helper()
	f, ok := Parse(raw, 7, admin)
	require.True(t, ok, raw)
	return f
}

func waitList(t *testing.T, s *Store, f Filter, n int, stage string) []Record {
	t.Helper()
	var out Snapshot
	require.Eventually(t, func() bool {
		out = s.List(t.Context(), f)
		return out.Available && len(out.Items) == n && (stage == "" || n > 0 && out.Items[0].Stage == stage)
	}, 3*time.Second, 10*time.Millisecond)
	return out.Items
}

func sample() Start {
	return Start{UserID: 7, APIKeyID: 11, GroupID: 21, GroupName: "fixture", UserEmail: "owner@example.invalid",
		RequestID: "client:same-identifier", Model: "model-a", Stream: true}
}

func TestInflightIsolationAndLifecycle(t *testing.T) {
	m := miniredis.RunT(t)
	writer, reader := fixture(t, m.Addr()), fixture(t, m.Addr())
	f := query(t, "", false)
	require.Equal(t, []Record{}, waitList(t, reader, f, 0, ""))
	in := sample()
	first := writer.Begin(in)
	first.Attempt(31)
	before := waitList(t, reader, query(t, "account_id=31", true), 1, "waiting")[0]
	require.Equal(t, 1, before.AttemptCount)
	first.Attempt(32)
	first.Streaming()
	after := waitList(t, reader, query(t, "account_id=32&group_id=21&user_id=7&model=model-a", true), 1, "streaming")[0]
	require.Equal(t, before.LiveID, after.LiveID)
	require.Equal(t, before.StartedAt, after.StartedAt)
	require.Equal(t, 2, after.AttemptCount)
	require.Equal(t, in.UserEmail, after.UserEmail)
	require.Nil(t, after.FirstTokenMS)
	waitList(t, reader, query(t, "account_id=31", true), 0, "")

	same := reader.Begin(in)
	in.APIKeyID++
	otherKey := writer.Begin(in)
	in.UserID++
	otherUser := writer.Begin(in)
	waitList(t, reader, query(t, "request_prefix=same-ide", true), 4, "")
	personal := waitList(t, reader, query(t, "request_id=same-identifier", false), 3, "")
	for i, r := range personal {
		require.Equal(t, Record{Item: r.Item}, r)
		for _, prev := range personal[:i] {
			require.NotEqual(t, prev.LiveID, r.LiveID)
		}
	}
	waitList(t, reader, query(t, "request_id=client:same-identifier&api_key_id=11", false), 2, "")
	waitList(t, reader, query(t, "request_id=local:same-identifier", false), 0, "")
	waitList(t, reader, query(t, "request_id=same-ide", false), 0, "")
	waitList(t, reader, query(t, "request_prefix=client:same-ide&model=absent", false), 0, "")
	otherUser.End()
	same.End()
	otherKey.End()
	first.Result(new(0), 19, 23, "")
	a, b := first.Settle(), first.Settle()
	first.End()
	a()
	a()
	final := waitList(t, reader, f, 1, "settling")[0]
	require.Equal(t, after.LiveID, final.LiveID)
	require.Equal(t, 0, *final.FirstTokenMS)
	require.Equal(t, 19, final.InputTokens)
	require.Equal(t, 23, final.OutputTokens)
	b()
	first.Streaming()
	first.Attempt(35)
	first.End()
	waitList(t, reader, query(t, "", true), 0, "")
	require.False(t, m.Exists(rowPrefix+member(after)))
	require.False(t, m.Exists(userIndex(7)))
	require.False(t, m.Exists(allIndex))
}

func TestInflightHeartbeatAndCrashExpiry(t *testing.T) {
	m := miniredis.RunT(t)
	reader := fixture(t, m.Addr())
	s := newStore(redis.NewClient(&redis.Options{Addr: m.Addr()}), 600*time.Millisecond)
	defer s.Close()
	l := s.Begin(sample())
	l.Streaming()
	f := query(t, "", true)
	first := waitList(t, s, f, 1, "streaming")[0]
	key := rowPrefix + member(first)
	m.FastForward(500 * time.Millisecond)
	require.Eventually(t, func() bool { return m.TTL(key) > 500*time.Millisecond }, time.Second, 10*time.Millisecond)
	next := waitList(t, s, f, 1, "streaming")[0]
	require.True(t, next.UpdatedAt.After(first.UpdatedAt))
	require.Equal(t, first.StartedAt, next.StartedAt)
	require.NoError(t, s.Close()) // simulate a dead writer with no final event
	m.FastForward(610 * time.Millisecond)
	waitList(t, reader, f, 0, "")
	require.False(t, m.Exists(key))
	m.FastForward(time.Second)
	require.False(t, m.Exists(allIndex))
	require.False(t, m.Exists(userIndex(7)))
}

func TestInflightRejectsAmbiguousFilters(t *testing.T) {
	for _, raw := range []string{"request_prefix=1234567", "request_prefix=client:1234567", "request_id=",
		"request_id=client:", "request_id=a&request_prefix=12345678", "request_id=a&request_id=b",
		"request_id=a%25", "request_id=%zz", "model=a;api_key_id=11", "model=", "model=a&model=b",
		"api_key_id=0", "api_key_id=-1", "api_key_id=+1", "account_id=01", "group_id=1.0", "user_id=0",
		"api_key_id=9223372036854775808", "timezone=invalid/zone", "request_lookup=a", "page=1", "start_date=bad", "stream=true"} {
		_, ok := Parse(raw, 7, true)
		require.False(t, ok, raw)
	}
	for _, raw := range []string{"user_id=7", "group_id=21", "account_id=1"} {
		_, ok := Parse(raw, 7, false)
		require.False(t, ok, raw)
	}
	_, ok := Parse("", 0, false)
	require.False(t, ok)
	query(t, "timezone=UTC&request_prefix=12345678&model=model-a&api_key_id=1", false)
}

func TestInflightRejectsInvalidScopeAndCachePoisoning(t *testing.T) {
	m := miniredis.RunT(t)
	s := fixture(t, m.Addr())
	require.Nil(t, s.Begin(Start{APIKeyID: 1, Model: "model-a"}))
	require.Nil(t, s.Begin(Start{UserID: 1, Model: "model-a"}))
	require.False(t, s.List(t.Context(), Filter{}).Available)
	in := sample()
	in.RequestID = "client:password-invalid"
	l := s.Begin(in)
	defer l.End()
	r := waitList(t, s, query(t, "", true), 1, "")[0]
	require.Empty(t, r.RequestID)
	key := rowPrefix + member(r)
	r.UserID++
	data, err := json.Marshal(r)
	require.NoError(t, err)
	require.NoError(t, m.Set(key, string(data)))
	out := s.List(t.Context(), query(t, "", false))
	require.False(t, out.Available)
	require.Empty(t, out.Items)
}

func TestInflightBlockedCacheNeverBlocksLease(t *testing.T) {
	entered := make(chan struct{})
	var once sync.Once
	base := redis.NewClient(&redis.Options{Addr: "unused.invalid", Dialer: func(ctx context.Context, _, _ string) (net.Conn, error) {
		once.Do(func() { close(entered) })
		left, right := net.Pipe()
		go func() { <-t.Context().Done(); right.Close() }()
		return left, nil
	}})
	defer base.Close()
	s := New(base)
	defer s.Close()
	l := s.Begin(sample())
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("writer did not start")
	}
	done := make(chan struct{})
	go func() {
		for range 1000 {
			l.Streaming()
		}
		finish := l.Settle()
		l.End()
		finish()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("observation waited for Redis")
	}
	start := time.Now()
	require.False(t, s.List(t.Context(), query(t, "", false)).Available)
	require.Less(t, time.Since(start), 500*time.Millisecond)
}

func TestInflightBoundedReads(t *testing.T) {
	m := miniredis.RunT(t)
	s := fixture(t, m.Addr())
	f := query(t, "", false)
	for i := range maxRows + 1 {
		s.Begin(sample())
		if i%20 == 0 && i < maxRows {
			waitList(t, s, f, i+1, "")
		}
	}
	require.Eventually(t, func() bool {
		out := s.List(t.Context(), f)
		return out.Available && len(out.Items) == maxRows && out.Truncated
	}, 3*time.Second, 20*time.Millisecond)
	for i := range maxCandidates + 1 {
		_, err := m.ZAdd(userIndex(7), float64(time.Now().UnixMilli()), fmt.Sprintf("7:00000000-0000-4000-8000-%012d", i))
		require.NoError(t, err)
	}
	out := s.List(t.Context(), query(t, "model=absent", false))
	require.True(t, out.Truncated)
	require.Empty(t, out.Items)
}

func TestInflightConcurrentFinishNeverResurrects(t *testing.T) {
	m := miniredis.RunT(t)
	s := fixture(t, m.Addr())
	f := query(t, "", false)
	l := s.Begin(sample())
	waitList(t, s, f, 1, "")
	var wg sync.WaitGroup
	for n := range 64 {
		wg.Go(func() {
			done := l.Settle()
			l.Attempt(int64(n + 1))
			l.Streaming()
			l.End()
			done()
		})
	}
	wg.Wait()
	waitList(t, s, f, 0, "")
	require.Never(t, func() bool { return m.Exists(allIndex) }, 100*time.Millisecond, 10*time.Millisecond)
}

func TestInflightLostTaskReleaseExpires(t *testing.T) {
	m := miniredis.RunT(t)
	s := newStore(redis.NewClient(&redis.Options{Addr: m.Addr()}), 150*time.Millisecond)
	defer s.Close()
	l := s.Begin(sample())
	release := l.Settle()
	l.End()
	f := query(t, "", true)
	waitList(t, s, f, 1, "settling")
	waitList(t, s, f, 0, "")
	release()
	require.False(t, m.Exists(allIndex))
}

func TestInflightWriterFailureIsNotAnEmptyList(t *testing.T) {
	m := miniredis.RunT(t)
	s := newStore(redis.NewClient(&redis.Options{Addr: m.Addr(), MaxRetries: -1}), 300*time.Millisecond)
	defer s.Close()
	f := query(t, "", false)
	m.SetError("ERR write unavailable")
	l := s.Begin(sample())
	defer l.End()
	require.Eventually(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return !s.unavailableUntil.IsZero()
	}, time.Second, 5*time.Millisecond)
	m.SetError("")
	require.False(t, s.List(t.Context(), f).Available)
	waitList(t, s, f, 1, "waiting")
}
