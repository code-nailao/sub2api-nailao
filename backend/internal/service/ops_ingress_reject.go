package service

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	ingressRejectShardCount        = 16
	ingressRejectMaxEntries        = 8192
	ingressRejectMaxPendingBatches = 4
	ingressRejectBucketSize        = time.Minute
	ingressRejectFlushInterval     = 5 * time.Second
	ingressRejectFlushTimeout      = 5 * time.Second
	capacityRejectSummaryWindow    = 5 * time.Minute
	capacityRejectSummaryTimeout   = 750 * time.Millisecond
	// Give normal delayed flushes time to settle before reading full minutes.
	capacityRejectSummaryDelay = 2 * ingressRejectFlushInterval

	IngressRejectGatewayQueueFull        = "gateway_queue_full"
	IngressRejectGatewayConcurrencyLimit = "gateway_concurrency_limit"
)

// OpsIngressRejectSample is a compact, structured capacity rejection sample.
// Scope comes from local admission code, never response text or request input.
type OpsIngressRejectSample struct {
	RequestID  string `json:"request_id,omitempty"`
	Scope      string `json:"scope"`
	WireStatus int    `json:"wire_status"`
}

func IsGatewayCapacityRejectReason(reason string) bool {
	return reason == IngressRejectGatewayQueueFull || reason == IngressRejectGatewayConcurrencyLimit
}

var ingressRejectOverflowReasons = [...]string{
	"other", IngressRejectGatewayQueueFull, IngressRejectGatewayConcurrencyLimit,
}

func ingressRejectOverflowIndex(reason string) int {
	switch reason {
	case IngressRejectGatewayQueueFull:
		return 1
	case IngressRejectGatewayConcurrencyLimit:
		return 2
	default:
		return 0
	}
}

type OpsCapacityRejectSummary struct {
	StartTime             time.Time `json:"start_time"`
	EndTime               time.Time `json:"end_time"`
	QueueFullCount        int64     `json:"queue_full_count"`
	ConcurrencyLimitCount int64     `json:"concurrency_limit_count"`
	LastMinuteCount       int64     `json:"last_minute_count"`
}

type opsCapacityRejectSummaryRepository interface {
	SummarizeGatewayCapacityRejects(ctx context.Context, start, end time.Time) (*OpsCapacityRejectSummary, error)
}

// GetCapacityRejectSummary reads short, full minute windows from persisted
// gateway rejection buckets. It has no platform/group scope or SLA attribution.
func (s *OpsService) GetCapacityRejectSummary(ctx context.Context) (*OpsCapacityRejectSummary, error) {
	if err := s.RequireMonitoringEnabled(ctx); err != nil {
		return nil, err
	}
	repo, ok := s.opsRepo.(opsCapacityRejectSummaryRepository)
	if !ok {
		return nil, ErrCapacityRejectSummaryUnavailable
	}
	end := time.Now().UTC().Add(-capacityRejectSummaryDelay).Truncate(ingressRejectBucketSize)
	ctx, cancel := context.WithTimeout(ctx, capacityRejectSummaryTimeout)
	defer cancel()
	summary, err := repo.SummarizeGatewayCapacityRejects(ctx, end.Add(-capacityRejectSummaryWindow), end)
	if err != nil || summary == nil {
		return nil, ErrCapacityRejectSummaryUnavailable
	}
	return summary, nil
}

var ErrCapacityRejectSummaryUnavailable = errors.New("capacity rejection summary unavailable")

type OpsIngressRejectAggregate struct {
	ID           int64                   `json:"id"`
	BucketStart  time.Time               `json:"bucket_start"`
	RejectReason string                  `json:"reject_reason"`
	RouteFamily  string                  `json:"route_family"`
	Protocol     string                  `json:"protocol"`
	ClientIP     string                  `json:"client_ip"`
	UserID       *int64                  `json:"user_id,omitempty"`
	APIKeyID     *int64                  `json:"api_key_id,omitempty"`
	RequestCount int64                   `json:"request_count"`
	FirstSeen    time.Time               `json:"first_seen"`
	LastSeen     time.Time               `json:"last_seen"`
	FirstSample  *OpsIngressRejectSample `json:"first_sample,omitempty"`
	LastSample   *OpsIngressRejectSample `json:"last_sample,omitempty"`
}

// Keep sample IDs paired with their timestamps even when goroutines reach the
// shard lock out of order. They do not participate in aggregation dimensions.
func (item *OpsIngressRejectAggregate) addSample(now time.Time, sample *OpsIngressRejectSample) {
	item.RequestCount++
	if now.Before(item.FirstSeen) || (now.Equal(item.FirstSeen) && item.FirstSample == nil) {
		item.FirstSeen, item.FirstSample = now, sample
	}
	if now.After(item.LastSeen) || (now.Equal(item.LastSeen) && item.LastSample == nil) {
		item.LastSeen, item.LastSample = now, sample
	}
}

type OpsIngressRejectFilter struct {
	StartTime    *time.Time
	EndTime      *time.Time
	RejectReason string
	RouteFamily  string
	Protocol     string
	ClientIP     string
	UserID       *int64
	APIKeyID     *int64
	Page         int
	PageSize     int
}

type OpsIngressRejectList struct {
	Items    []*OpsIngressRejectAggregate `json:"items"`
	Total    int                          `json:"total"`
	Page     int                          `json:"page"`
	PageSize int                          `json:"page_size"`
}

type OpsIngressRejectHealth struct {
	// Counters are process-local and are reset on restart; persisted counts are queried separately.
	Scope                             string `json:"scope"`
	GatewayQueueFullOverflowed        uint64 `json:"gateway_queue_full_overflowed_count"`
	GatewayConcurrencyLimitOverflowed uint64 `json:"gateway_concurrency_limit_overflowed_count"`
	GatewayQueueFullDropped           uint64 `json:"gateway_queue_full_dropped_count"`
	GatewayConcurrencyLimitDropped    uint64 `json:"gateway_concurrency_limit_dropped_count"`
	Cardinality                       int64  `json:"cardinality"`
	Capacity                          int    `json:"capacity"`
	PendingBatches                    int    `json:"pending_batches"`
	PendingRows                       int    `json:"pending_rows"`
	Overflowed                        uint64 `json:"overflowed_count"`
	Dropped                           uint64 `json:"dropped_count"`
	Flushed                           uint64 `json:"flushed_request_count"`
	FlushFailures                     uint64 `json:"flush_failure_count"`
	Accepting                         bool   `json:"accepting"`
	LastError                         string `json:"last_error,omitempty"`
}

type OpsIngressRejectRepository interface {
	BatchUpsertIngressRejects(ctx context.Context, items []*OpsIngressRejectAggregate) error
	ListIngressRejects(ctx context.Context, filter *OpsIngressRejectFilter) (*OpsIngressRejectList, error)
}

type ingressRejectKey struct {
	reason      string
	routeFamily string
	protocol    string
	clientIP    string
	userID      int64
	apiKeyID    int64
}

type ingressRejectShard struct {
	mu    sync.Mutex
	items map[ingressRejectKey]*OpsIngressRejectAggregate
}

type OpsIngressRejectAggregator struct {
	repo OpsIngressRejectRepository

	shards      [ingressRejectShardCount]ingressRejectShard
	recordMu    sync.RWMutex
	snapshotMu  sync.Mutex
	bucket      atomic.Int64
	cardinality atomic.Int64
	overflowMu  sync.Mutex
	overflow    [len(ingressRejectOverflowReasons)]*OpsIngressRejectAggregate

	pendingMu sync.Mutex
	pending   [][]*OpsIngressRejectAggregate

	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	flushCh   chan struct{}
	started   atomic.Bool
	accepting atomic.Bool
	stopOnce  sync.Once

	overflowed         atomic.Uint64
	dropped            atomic.Uint64
	overflowedByReason [len(ingressRejectOverflowReasons)]atomic.Uint64
	droppedByReason    [len(ingressRejectOverflowReasons)]atomic.Uint64
	flushed            atomic.Uint64
	flushFailures      atomic.Uint64
	lastError          atomic.Value
}

func NewOpsIngressRejectAggregator(repo OpsIngressRejectRepository) *OpsIngressRejectAggregator {
	ctx, cancel := context.WithCancel(context.Background())
	a := &OpsIngressRejectAggregator{
		repo: repo, ctx: ctx, cancel: cancel, flushCh: make(chan struct{}, 1),
	}
	for i := range a.shards {
		a.shards[i].items = make(map[ingressRejectKey]*OpsIngressRejectAggregate)
	}
	a.lastError.Store("")
	return a
}

func (a *OpsIngressRejectAggregator) Start() {
	if a == nil || a.repo == nil || !a.started.CompareAndSwap(false, true) {
		return
	}
	a.accepting.Store(true)
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		ticker := time.NewTicker(ingressRejectFlushInterval)
		defer ticker.Stop()
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-ticker.C:
				a.snapshotAndEnqueue(false)
				a.flushPending()
			case <-a.flushCh:
				a.flushPending()
			}
		}
	}()
}

func (a *OpsIngressRejectAggregator) Stop() {
	if a == nil {
		return
	}
	a.stopOnce.Do(func() {
		a.accepting.Store(false)
		a.recordMu.Lock()
		a.cancel()
		a.recordMu.Unlock()
		a.wg.Wait()
		a.snapshotAndEnqueue(false)
		a.flushPending()
	})
}

func (a *OpsIngressRejectAggregator) RecordIngressReject(reason, routeFamily, protocol, clientIP string, userID, apiKeyID int64, sample *OpsIngressRejectSample) {
	if a == nil || a.repo == nil || !a.accepting.Load() {
		return
	}
	now := time.Now().UTC()
	bucket := now.Truncate(ingressRejectBucketSize)
	key := ingressRejectKey{
		reason: boundedDimension(reason, "unknown"), routeFamily: boundedDimension(routeFamily, "other"),
		protocol: boundedDimension(protocol, "other"), clientIP: boundedDimension(clientIP, "0.0.0.0"),
		userID: userID, apiKeyID: apiKeyID,
	}
	for {
		a.ensureBucket(bucket)
		a.recordMu.RLock()
		if !a.accepting.Load() {
			a.recordMu.RUnlock()
			return
		}
		bucketUnix := a.bucket.Load()
		if bucketUnix != bucket.Unix() {
			a.recordMu.RUnlock()
			continue
		}
		shard := &a.shards[ingressRejectHash(key)%ingressRejectShardCount]
		shard.mu.Lock()
		if item := shard.items[key]; item != nil {
			item.addSample(now, sample)
			shard.mu.Unlock()
			a.recordMu.RUnlock()
			return
		}
		if a.reserveDimension() {
			shard.items[key] = aggregateFromKey(key, bucket, now, sample)
			shard.mu.Unlock()
			a.recordMu.RUnlock()
			return
		}
		shard.mu.Unlock()
		a.recordOverflow(key.reason, bucket, now, sample)
		a.recordMu.RUnlock()
		return
	}
}

func (a *OpsIngressRejectAggregator) ensureBucket(bucket time.Time) {
	if a.bucket.Load() == bucket.Unix() {
		return
	}
	a.snapshotMu.Lock()
	defer a.snapshotMu.Unlock()
	a.recordMu.Lock()
	defer a.recordMu.Unlock()
	if a.bucket.Load() == bucket.Unix() {
		return
	}
	items := a.snapshotLocked(true)
	a.enqueue(items)
	a.bucket.Store(bucket.Unix())
	a.cardinality.Store(0)
	select {
	case a.flushCh <- struct{}{}:
	default:
	}
}

func (a *OpsIngressRejectAggregator) reserveDimension() bool {
	for {
		current := a.cardinality.Load()
		if current >= ingressRejectMaxEntries-int64(len(ingressRejectOverflowReasons)) {
			return false
		}
		if a.cardinality.CompareAndSwap(current, current+1) {
			return true
		}
	}
}

func (a *OpsIngressRejectAggregator) recordOverflow(reason string, bucket, now time.Time, sample *OpsIngressRejectSample) {
	a.overflowed.Add(1)
	index := ingressRejectOverflowIndex(reason)
	a.overflowedByReason[index].Add(1)
	a.overflowMu.Lock()
	defer a.overflowMu.Unlock()
	if item := a.overflow[index]; item != nil && item.BucketStart.Equal(bucket) {
		item.addSample(now, sample)
		return
	}
	a.overflow[index] = aggregateFromKey(ingressRejectKey{
		reason: ingressRejectOverflowReasons[index], routeFamily: "other", protocol: "other", clientIP: "0.0.0.0",
	}, bucket, now, sample)
}

func (a *OpsIngressRejectAggregator) snapshotAndEnqueue(reset bool) {
	if a == nil || a.repo == nil {
		return
	}
	a.snapshotMu.Lock()
	items := a.snapshotLocked(reset)
	a.snapshotMu.Unlock()
	a.enqueue(items)
}

// snapshotLocked captures counter deltas. When reset is false the dimension keys
// remain resident for the whole minute, so periodic flushes cannot reset the budget.
func (a *OpsIngressRejectAggregator) snapshotLocked(reset bool) []*OpsIngressRejectAggregate {
	items := make([]*OpsIngressRejectAggregate, 0)
	for i := range a.shards {
		shard := &a.shards[i]
		shard.mu.Lock()
		for key, item := range shard.items {
			if item.RequestCount > 0 {
				copyItem := *item
				items = append(items, &copyItem)
				item.RequestCount = 0
			}
			if reset {
				delete(shard.items, key)
			}
		}
		shard.mu.Unlock()
	}
	a.overflowMu.Lock()
	for index, item := range a.overflow {
		if item != nil && item.RequestCount > 0 {
			copyItem := *item
			items = append(items, &copyItem)
			item.RequestCount = 0
		}
		if reset {
			a.overflow[index] = nil
		}
	}
	a.overflowMu.Unlock()
	return items
}

func (a *OpsIngressRejectAggregator) enqueue(items []*OpsIngressRejectAggregate) {
	if len(items) == 0 {
		return
	}
	a.pendingMu.Lock()
	defer a.pendingMu.Unlock()
	if len(a.pending) >= ingressRejectMaxPendingBatches {
		a.dropped.Add(batchRequestCount(items))
		for _, item := range items {
			if item != nil && item.RequestCount > 0 {
				a.droppedByReason[ingressRejectOverflowIndex(item.RejectReason)].Add(uint64(item.RequestCount))
			}
		}
		return
	}
	a.pending = append(a.pending, items)
}

func (a *OpsIngressRejectAggregator) flushPending() {
	for {
		a.pendingMu.Lock()
		if len(a.pending) == 0 {
			a.pendingMu.Unlock()
			return
		}
		batch := a.pending[0]
		a.pendingMu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), ingressRejectFlushTimeout)
		err := a.repo.BatchUpsertIngressRejects(ctx, batch)
		cancel()
		if err != nil {
			a.flushFailures.Add(1)
			a.lastError.Store(err.Error())
			log.Printf("[IngressRejectAggregator] flush failed: %v", err)
			return
		}
		a.pendingMu.Lock()
		if len(a.pending) > 0 {
			a.pending = a.pending[1:]
		}
		a.pendingMu.Unlock()
		a.flushed.Add(batchRequestCount(batch))
		a.lastError.Store("")
	}
}

func batchRequestCount(items []*OpsIngressRejectAggregate) uint64 {
	var count uint64
	for _, item := range items {
		if item != nil && item.RequestCount > 0 {
			count += uint64(item.RequestCount)
		}
	}
	return count
}

func (a *OpsIngressRejectAggregator) Health() OpsIngressRejectHealth {
	h := OpsIngressRejectHealth{Scope: "process", Capacity: ingressRejectMaxEntries}
	if a == nil {
		return h
	}
	h.Cardinality = a.cardinality.Load()
	a.overflowMu.Lock()
	for _, item := range a.overflow {
		if item != nil {
			h.Cardinality++
		}
	}
	a.overflowMu.Unlock()
	a.pendingMu.Lock()
	h.PendingBatches = len(a.pending)
	for _, batch := range a.pending {
		h.PendingRows += len(batch)
	}
	a.pendingMu.Unlock()
	h.Overflowed = a.overflowed.Load()
	h.Dropped = a.dropped.Load()
	h.GatewayQueueFullOverflowed = a.overflowedByReason[ingressRejectOverflowIndex(IngressRejectGatewayQueueFull)].Load()
	h.GatewayConcurrencyLimitOverflowed = a.overflowedByReason[ingressRejectOverflowIndex(IngressRejectGatewayConcurrencyLimit)].Load()
	h.GatewayQueueFullDropped = a.droppedByReason[ingressRejectOverflowIndex(IngressRejectGatewayQueueFull)].Load()
	h.GatewayConcurrencyLimitDropped = a.droppedByReason[ingressRejectOverflowIndex(IngressRejectGatewayConcurrencyLimit)].Load()
	h.Flushed = a.flushed.Load()
	h.FlushFailures = a.flushFailures.Load()
	h.Accepting = a.accepting.Load()
	if v := a.lastError.Load(); v != nil {
		h.LastError, _ = v.(string)
	}
	return h
}

func boundedDimension(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	if len(value) > 64 {
		return value[:64]
	}
	return value
}

func ingressRejectHash(k ingressRejectKey) int {
	h := uint64(1469598103934665603)
	for _, value := range []string{k.reason, k.routeFamily, k.protocol, k.clientIP} {
		for i := 0; i < len(value); i++ {
			h ^= uint64(value[i])
			h *= 1099511628211
		}
	}
	h ^= uint64(k.userID)
	h *= 1099511628211
	h ^= uint64(k.apiKeyID)
	return int(h & 0x7fffffff)
}

func aggregateFromKey(k ingressRejectKey, bucket, now time.Time, sample *OpsIngressRejectSample) *OpsIngressRejectAggregate {
	item := &OpsIngressRejectAggregate{
		BucketStart: bucket, RejectReason: k.reason, RouteFamily: k.routeFamily, Protocol: k.protocol,
		ClientIP: k.clientIP, RequestCount: 1, FirstSeen: now, LastSeen: now,
		FirstSample: sample, LastSample: sample,
	}
	if k.userID > 0 {
		value := k.userID
		item.UserID = &value
	}
	if k.apiKeyID > 0 {
		value := k.apiKeyID
		item.APIKeyID = &value
	}
	return item
}

func (s *OpsService) SetIngressRejectAggregator(a *OpsIngressRejectAggregator) {
	if s != nil {
		s.ingressRejectAggregator = a
	}
}

// AcceptsIngressRejects is a lightweight check for error routing. When the
// collector isn't active, gateway capacity errors retain their original log path.
func (s *OpsService) AcceptsIngressRejects() bool {
	return s != nil && s.ingressRejectAggregator != nil && s.ingressRejectAggregator.accepting.Load()
}

func (s *OpsService) RecordIngressReject(reason, routeFamily, protocol, clientIP string, userID, apiKeyID int64, sample *OpsIngressRejectSample) {
	if s != nil && s.ingressRejectAggregator != nil {
		s.ingressRejectAggregator.RecordIngressReject(reason, routeFamily, protocol, clientIP, userID, apiKeyID, sample)
	}
}

func (s *OpsService) GetIngressRejectHealth() OpsIngressRejectHealth {
	if s == nil || s.ingressRejectAggregator == nil {
		return OpsIngressRejectHealth{Scope: "process", Capacity: ingressRejectMaxEntries}
	}
	return s.ingressRejectAggregator.Health()
}

func (s *OpsService) ListIngressRejects(ctx context.Context, filter *OpsIngressRejectFilter) (*OpsIngressRejectList, error) {
	if err := s.RequireMonitoringEnabled(ctx); err != nil {
		return nil, err
	}
	repo, ok := s.opsRepo.(OpsIngressRejectRepository)
	if !ok {
		return &OpsIngressRejectList{Items: []*OpsIngressRejectAggregate{}, Page: 1, PageSize: 50}, nil
	}
	return repo.ListIngressRejects(ctx, filter)
}
