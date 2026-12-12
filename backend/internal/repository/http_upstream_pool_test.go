package repository

import (
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type idleCloseTransport struct {
	onClose func()
}

func (*idleCloseTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("unexpected request in client-cache test")
}

func (t *idleCloseTransport) CloseIdleConnections() {
	t.onClose()
}

func TestHTTPUpstreamClientCacheClosesIdleConnectionsOutsideLock(t *testing.T) {
	for _, fingerprint := range []bool{false, true} {
		t.Run(fmt.Sprintf("fingerprint=%t", fingerprint), func(t *testing.T) {
			svc, ok := NewHTTPUpstream(&config.Config{Gateway: config.GatewayConfig{
				ConnectionPoolIsolation: config.ConnectionPoolIsolationAccount,
				MaxUpstreamClients:      3,
			}}).(*httpUpstreamService)
			require.True(t, ok)
			acquire := func(id int64) (*upstreamClientEntry, error) {
				if fingerprint {
					return svc.acquireClientWithTLS("", id, 1, &tlsfingerprint.Profile{Name: "test"}, service.HTTPUpstreamProfileDefault)
				}
				return svc.acquireClient("", id, 1)
			}
			oldestIdle, err := acquire(1)
			require.NoError(t, err)
			olderBusy, err := acquire(2)
			require.NoError(t, err)
			newerIdle, err := acquire(3)
			require.NoError(t, err)
			atomic.StoreInt64(&oldestIdle.inFlight, 0)
			atomic.StoreInt64(&newerIdle.inFlight, 0)
			lastUsed := time.Now().Add(-time.Minute).UnixNano()
			atomic.StoreInt64(&olderBusy.lastUsed, lastUsed)
			atomic.StoreInt64(&oldestIdle.lastUsed, lastUsed+1)
			atomic.StoreInt64(&newerIdle.lastUsed, lastUsed+2)
			closeCalls := 0
			oldestIdle.client = &http.Client{Transport: &idleCloseTransport{onClose: func() {
				closeCalls++
				require.True(t, svc.mu.TryRLock(), "retired transport holds the cache write lock during cleanup")
				defer svc.mu.RUnlock()
				require.Len(t, svc.clients, 3)
				for _, current := range svc.clients {
					require.NotSame(t, oldestIdle, current)
				}
			}}}
			_, err = acquire(4)
			require.NoError(t, err)
			require.Equal(t, 1, closeCalls)
			for _, remaining := range []*upstreamClientEntry{olderBusy, newerIdle} {
				found := false
				for _, current := range svc.clients {
					found = found || current == remaining
				}
				require.True(t, found, "entry was evicted out of LRU order or while carrying a request")
			}
		})
	}
}

func BenchmarkHTTPUpstreamClientCacheHit(b *testing.B) {
	svc, ok := NewHTTPUpstream(nil).(*httpUpstreamService)
	require.True(b, ok)
	entry, err := svc.acquireClient("", 1, 3)
	if err != nil {
		b.Fatal(err)
	}
	atomic.AddInt64(&entry.inFlight, -1)
	b.ReportAllocs()
	for b.Loop() {
		entry, err := svc.acquireClient("", 1, 3)
		if err != nil {
			b.Fatal(err)
		}
		atomic.AddInt64(&entry.inFlight, -1)
	}
}

func BenchmarkHTTPUpstreamClientCacheMiss(b *testing.B) {
	for _, size := range []int{32, 5000} {
		for _, load := range []string{"idle", "half-busy", "busy"} {
			b.Run(fmt.Sprintf("%d/%s", size, load), func(b *testing.B) {
				svc, ok := NewHTTPUpstream(&config.Config{Gateway: config.GatewayConfig{
					ConnectionPoolIsolation: config.ConnectionPoolIsolationAccount,
					MaxUpstreamClients:      size,
				}}).(*httpUpstreamService)
				require.True(b, ok)
				lastUsed := time.Now().Add(-time.Minute).UnixNano()
				for i := 0; i < size; i++ {
					entry := &upstreamClientEntry{lastUsed: lastUsed + int64(i)}
					if load == "busy" || load == "half-busy" && i%2 == 0 {
						entry.inFlight = 1
					}
					svc.clients[buildCacheKey(config.ConnectionPoolIsolationAccount, directProxyKey, int64(i), upstreamProtocolModeDefault)] = entry
				}
				id := int64(size)
				b.ReportAllocs()
				for b.Loop() {
					entry, err := svc.acquireClient("", id, 3)
					if load == "busy" {
						if !errors.Is(err, errUpstreamClientLimitReached) {
							b.Fatalf("busy client cache returned %v", err)
						}
					} else {
						if err != nil {
							b.Fatal(err)
						}
						atomic.AddInt64(&entry.inFlight, -1)
					}
					id++
				}
			})
		}
	}
}
