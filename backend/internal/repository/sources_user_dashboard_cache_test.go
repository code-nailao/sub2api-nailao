//go:build unit

package repository

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func sourcesDashboardTestRedis(t *testing.T) (*redis.Client, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	return client, mr
}

func TestSourcesDashboardCacheClosedAndCurrent(t *testing.T) {
	client, mr := sourcesDashboardTestRedis(t)
	cut := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	var loads, checks int
	valid := true
	var validationErr error
	c := newSourcesDashboardCache(client, func(_ context.Context, user int64, from, to time.Time, rows []sourcesUserDay) (bool, error) {
		checks++
		if user != 1 || from != (time.Time{}) || !to.Equal(cut) || len(rows) != 1 || rows[0].SourceSignature != "sig" {
			return false, errors.New("incorrect scope or snapshot")
		}
		return valid, validationErr
	})
	fetch := func(context.Context) ([]sourcesUserDay, error) {
		loads++
		return []sourcesUserDay{{TrendDataPoint: TrendDataPoint{Requests: int64(loads)}, SourceSignature: "sig"}}, nil
	}
	load := func(start, end time.Time) int64 {
		t.Helper()
		rows, err := c.load(t.Context(), 1, "UTC", start, end, fetch)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		return rows[0].Requests
	}
	zero := time.Time{}
	require.EqualValues(t, 1, load(zero, cut))
	require.EqualValues(t, 2, load(cut, zero))
	history := c.key(1, "UTC", zero, cut)
	require.Equal(t, 26*time.Hour, mr.TTL(history))
	require.Equal(t, time.Minute, mr.TTL(c.key(1, "UTC", cut, zero)))
	mr.FastForward(59 * time.Second)
	require.EqualValues(t, 1, load(zero, cut))
	require.EqualValues(t, 2, load(cut, zero))
	require.Zero(t, checks)
	mr.FastForward(time.Second)
	require.EqualValues(t, 1, load(zero, cut))
	require.Equal(t, 26*time.Hour-time.Minute, mr.TTL(history))
	require.EqualValues(t, 1, load(zero, cut))
	require.Equal(t, 1, checks)
	require.EqualValues(t, 3, load(cut, zero))
	mr.FastForward(time.Minute)
	validationErr = errors.New("validation failed")
	rows, err := c.load(t.Context(), 1, "UTC", zero, cut, fetch)
	require.ErrorIs(t, err, validationErr)
	require.Nil(t, rows)
	validationErr = nil
	valid = false
	require.EqualValues(t, 4, load(zero, cut))
	require.Equal(t, 3, checks)
	require.EqualValues(t, 4, load(zero, cut))
	require.Equal(t, 3, checks)
	mr.FastForward(26 * time.Hour)
	require.EqualValues(t, 5, load(zero, cut))
	require.Equal(t, 3, checks)
}

func TestSourcesDashboardCacheIsolatedAndBounded(t *testing.T) {
	client, mr := sourcesDashboardTestRedis(t)
	c := newSourcesDashboardCache(client)
	cut := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	zero := time.Time{}
	var count int64
	fetch := func(context.Context) ([]sourcesUserDay, error) {
		count++
		return []sourcesUserDay{{TrendDataPoint: TrendDataPoint{Requests: count}}}, nil
	}
	get := func(user int64, zone string, from time.Time) int64 {
		t.Helper()
		days, err := c.load(t.Context(), user, zone, from, zero, fetch)
		require.NoError(t, err)
		require.Len(t, days, 1)
		return days[0].Requests
	}
	c.keyPrefix = "scope"
	require.EqualValues(t, 1, get(1, "UTC", cut))
	c.keyPrefix = "scope:"
	require.EqualValues(t, 1, get(1, "UTC", cut))
	first, err := mr.Get(c.key(1, "UTC", cut, zero))
	require.NoError(t, err)
	require.EqualValues(t, 2, get(2, "UTC", cut))
	require.EqualValues(t, 3, get(1, "Etc/UTC", cut))
	require.EqualValues(t, 4, get(1, "UTC", cut.AddDate(0, 0, 1)))
	c.keyPrefix = "other"
	require.EqualValues(t, 5, get(1, "UTC", cut))
	key := c.key(1, "UTC", cut, zero)
	for _, bad := range []string{first, "invalid", `{"data":[{}]}`, strings.Repeat("x", sourcesDashboardMaxEntryBytes+1)} {
		require.NoError(t, mr.Set(key, bad))
		want := count + 1
		require.Equal(t, want, get(1, "UTC", cut))
	}
	mr.Del(key)
	rows, err := c.load(t.Context(), 1, "UTC", cut, zero, func(context.Context) ([]sourcesUserDay, error) {
		return []sourcesUserDay{{SourceSignature: strings.Repeat("x", sourcesDashboardMaxEntryBytes)}}, nil
	})
	require.NoError(t, err)
	require.Len(t, rows[0].SourceSignature, sourcesDashboardMaxEntryBytes)
	require.False(t, mr.Exists(key))
	require.NoError(t, client.Close())
	want := count + 1
	require.Equal(t, want, get(1, "UTC", cut))
}

func TestSourcesDashboardCacheSharesWorkAndReleasesLastWaiter(t *testing.T) {
	c := newSourcesDashboardCache(nil)
	cut := time.Now()
	key := c.key(1, "UTC", cut, time.Time{})
	start := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int64
	load := func(ctx context.Context) ([]sourcesUserDay, error) {
		return c.load(ctx, 1, "UTC", cut, time.Time{}, func(shared context.Context) ([]sourcesUserDay, error) {
			if calls.Add(1) == 1 {
				close(start)
			}
			select {
			case <-shared.Done():
				return nil, shared.Err()
			case <-release:
				return []sourcesUserDay{{ByPlatform: []PlatformDashboardStats{{Platform: "original"}}, PlatformSources: []sourcesDashboardPlatformSource{{GroupID: 7}}}}, nil
			}
		})
	}
	first, cancel := context.WithCancel(t.Context())
	canceled := make(chan error, 1)
	go func() { _, err := load(first); canceled <- err }()
	select {
	case <-start:
	case <-time.After(2 * time.Second):
		t.Fatal("load did not start")
	}
	answers := make(chan []sourcesUserDay, 2)
	for range 2 {
		go func() { rows, _ := load(t.Context()); answers <- rows }()
	}
	require.Eventually(t, func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.flights[key] != nil && c.flights[key].waiters == 3
	}, time.Second, time.Millisecond)
	cancel()
	require.ErrorIs(t, <-canceled, context.Canceled)
	close(release)
	a, b := <-answers, <-answers
	require.Len(t, a, 1)
	require.Len(t, b, 1)
	a[0].Requests++
	a[0].PlatformSources[0].GroupID++
	require.EqualValues(t, 7, b[0].PlatformSources[0].GroupID)
	a[0].ByPlatform[0].Platform = "modified"
	require.Zero(t, b[0].Requests)
	require.Equal(t, "original", b[0].ByPlatform[0].Platform)
	require.EqualValues(t, 1, calls.Load())

	last, stop := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	_, err := c.load(last, 1, "UTC", cut, time.Time{}, func(shared context.Context) ([]sourcesUserDay, error) {
		stop()
		<-shared.Done()
		close(stopped)
		return nil, shared.Err()
	})
	require.ErrorIs(t, err, context.Canceled)
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("abandoned query kept running")
	}
}

func TestSourcesDashboardCacheLoadProtection(t *testing.T) {
	client, mr := sourcesDashboardTestRedis(t)
	c := newSourcesDashboardCache(client)
	c.queueTimeout = 10 * time.Millisecond
	c.loadTimeout = 25 * time.Millisecond
	require.Equal(t, 8, cap(c.slots))
	for range cap(c.slots) {
		c.slots <- struct{}{}
	}
	cut := time.Now()
	load := func(f func(context.Context) ([]sourcesUserDay, error)) error {
		_, err := c.load(t.Context(), 1, "UTC", cut, time.Time{}, f)
		return err
	}
	var calls int
	fetch := func(context.Context) ([]sourcesUserDay, error) { calls++; return []sourcesUserDay{}, nil }
	require.True(t, infraerrors.IsTooManyRequests(load(fetch)))
	require.Zero(t, calls)
	<-c.slots
	require.True(t, infraerrors.IsTooManyRequests(load(func(ctx context.Context) ([]sourcesUserDay, error) { <-ctx.Done(); return nil, ctx.Err() })))
	failure := errors.New("query failed")
	require.ErrorIs(t, load(func(context.Context) ([]sourcesUserDay, error) { return nil, failure }), failure)
	require.Empty(t, mr.Keys())
	require.NoError(t, load(fetch))
	c.slots <- struct{}{}
	require.NoError(t, load(fetch), "hits do not compete for database slots")
	require.Equal(t, 1, calls)
}
