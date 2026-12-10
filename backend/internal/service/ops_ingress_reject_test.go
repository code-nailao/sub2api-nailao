package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type ingressRejectRepoStub struct {
	mu        sync.Mutex
	failCount int
	calls     int
	requests  int64
}

func (r *ingressRejectRepoStub) BatchUpsertIngressRejects(_ context.Context, items []*OpsIngressRejectAggregate) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if r.failCount > 0 {
		r.failCount--
		return errors.New("temporary database failure")
	}
	for _, item := range items {
		if item != nil {
			r.requests += item.RequestCount
		}
	}
	return nil
}

func (r *ingressRejectRepoStub) ListIngressRejects(context.Context, *OpsIngressRejectFilter) (*OpsIngressRejectList, error) {
	return &OpsIngressRejectList{}, nil
}

func TestOpsIngressRejectAggregatorUsesGlobalBucketCapacity(t *testing.T) {
	repo := &ingressRejectRepoStub{}
	a := NewOpsIngressRejectAggregator(repo)
	a.Start()

	// Concentrating all dimensions in one shard must not waste capacity in the others.
	inserted := 0
	for i := 0; inserted < 600; i++ {
		ip := fmt.Sprintf("target-%d", i)
		key := ingressRejectKey{reason: "invalid_api_key", routeFamily: "messages", protocol: "anthropic", clientIP: ip}
		if ingressRejectHash(key)%ingressRejectShardCount == 0 {
			a.RecordIngressReject(key.reason, key.routeFamily, key.protocol, ip, 0, 0, nil)
			inserted++
		}
	}
	require.Equal(t, int64(600), a.Health().Cardinality)

	for i := 0; i < ingressRejectMaxEntries; i++ {
		a.RecordIngressReject("invalid_api_key", "messages", "anthropic", fmt.Sprintf("rotating-%d", i), 0, 0, nil)
	}
	health := a.Health()
	require.Equal(t, int64(ingressRejectMaxEntries-2), health.Cardinality)
	require.Greater(t, health.Overflowed, uint64(0))

	a.snapshotAndEnqueue(false)
	require.Equal(t, int64(ingressRejectMaxEntries-2), a.Health().Cardinality, "periodic flush must retain the minute budget")
	a.Stop()
}

func TestOpsIngressRejectAggregatorConcurrentCountAndStopFlush(t *testing.T) {
	repo := &ingressRejectRepoStub{}
	a := NewOpsIngressRejectAggregator(repo)
	a.Start()

	const goroutines = 32
	const perGoroutine = 200
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perGoroutine; j++ {
				a.RecordIngressReject("invalid_api_key", "responses", "openai", "192.0.2.10", 0, 0, nil)
			}
		}()
	}
	wg.Wait()
	a.Stop()

	repo.mu.Lock()
	require.Equal(t, int64(goroutines*perGoroutine), repo.requests)
	repo.mu.Unlock()
	require.False(t, a.Health().Accepting)
	a.RecordIngressReject("invalid_api_key", "responses", "openai", "192.0.2.10", 0, 0, nil)
}

func TestOpsIngressRejectAggregatorRetriesBoundedPendingBatch(t *testing.T) {
	repo := &ingressRejectRepoStub{failCount: 1}
	a := NewOpsIngressRejectAggregator(repo)
	a.accepting.Store(true)
	a.RecordIngressReject("group_deleted", "messages", "anthropic", "192.0.2.20", 1, 2, nil)
	a.snapshotAndEnqueue(false)
	a.flushPending()
	health := a.Health()
	require.Equal(t, 1, health.PendingBatches)
	require.Equal(t, uint64(1), health.FlushFailures)
	require.Equal(t, uint64(0), health.Dropped)

	a.flushPending()
	require.Equal(t, 0, a.Health().PendingBatches)
	a.Stop()
	repo.mu.Lock()
	require.Equal(t, int64(1), repo.requests)
	require.GreaterOrEqual(t, repo.calls, 2)
	repo.mu.Unlock()
}

func TestIngressRejectSampleExtremaSurviveOutOfOrderRecording(t *testing.T) {
	bucket := time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)
	item := aggregateFromKey(ingressRejectKey{}, bucket, bucket.Add(5*time.Second), &OpsIngressRejectSample{Scope: "user", WireStatus: 429})
	item.addSample(bucket.Add(7*time.Second), &OpsIngressRejectSample{Scope: "image", WireStatus: 200})
	item.addSample(bucket.Add(2*time.Second), &OpsIngressRejectSample{Scope: "account", WireStatus: 429})
	item.addSample(bucket.Add(6*time.Second), &OpsIngressRejectSample{Scope: "user", WireStatus: 200})
	require.EqualValues(t, 4, item.RequestCount)
	require.Equal(t, &OpsIngressRejectSample{Scope: "account", WireStatus: 429}, item.FirstSample)
	require.Equal(t, bucket.Add(2*time.Second), item.FirstSeen)
	require.Equal(t, &OpsIngressRejectSample{Scope: "image", WireStatus: 200}, item.LastSample)
	require.Equal(t, bucket.Add(7*time.Second), item.LastSeen)
}

func TestIngressRejectCapacityReasonsSurviveCardinalityOverflow(t *testing.T) {
	a := NewOpsIngressRejectAggregator(&ingressRejectRepoStub{})
	a.accepting.Store(true)
	bucket := time.Now().UTC().Truncate(ingressRejectBucketSize)
	a.ensureBucket(bucket)
	a.cardinality.Store(ingressRejectMaxEntries - int64(len(ingressRejectOverflowReasons)))
	for _, reason := range []string{IngressRejectGatewayQueueFull, IngressRejectGatewayConcurrencyLimit, "invalid_api_key"} {
		a.recordOverflow(reason, bucket, bucket.Add(time.Second), nil)
	}
	rows := a.snapshotLocked(false)
	require.Len(t, rows, 3)
	for _, row := range rows {
		require.Contains(t, ingressRejectOverflowReasons, row.RejectReason)
		require.Equal(t, "other", row.RouteFamily)
		require.Equal(t, "0.0.0.0", row.ClientIP)
		require.Nil(t, row.UserID)
		require.Nil(t, row.APIKeyID)
	}
	require.EqualValues(t, 1, a.Health().GatewayQueueFullOverflowed)
	require.EqualValues(t, 1, a.Health().GatewayConcurrencyLimitOverflowed)
	require.Equal(t, "process", a.Health().Scope)
}

func TestIngressRejectReportsCapacityDropsOnlyWhenPendingLimitExceeded(t *testing.T) {
	repo := &ingressRejectRepoStub{failCount: ingressRejectMaxPendingBatches}
	a := NewOpsIngressRejectAggregator(repo)
	rows := []*OpsIngressRejectAggregate{
		{RejectReason: IngressRejectGatewayQueueFull, RequestCount: 7},
		{RejectReason: IngressRejectGatewayConcurrencyLimit, RequestCount: 3},
	}
	for i := 0; i < ingressRejectMaxPendingBatches; i++ {
		a.enqueue(rows)
		a.flushPending()
		require.Zero(t, a.Health().Dropped, "flush failure leaves pending counts to retry")
	}
	a.enqueue(rows)
	require.EqualValues(t, ingressRejectMaxPendingBatches, a.Health().PendingBatches)
	require.EqualValues(t, 10, a.Health().Dropped)
	require.EqualValues(t, 7, a.Health().GatewayQueueFullDropped)
	require.EqualValues(t, 3, a.Health().GatewayConcurrencyLimitDropped)
	a.flushPending()
	require.Zero(t, a.Health().PendingBatches)
	require.EqualValues(t, 10*ingressRejectMaxPendingBatches, a.Health().Flushed)
}
