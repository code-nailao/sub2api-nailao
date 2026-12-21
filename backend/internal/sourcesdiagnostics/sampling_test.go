package sourcesdiagnostics

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/stretchr/testify/require"
)

func testPolicy() policy {
	return policy{Version: 1, NormalPercent: 100, SlowSeconds: 10, CriticalSeconds: 30, RetentionHours: 24, Capacity: 500000}
}

func TestSamplingBudgets(t *testing.T) {
	p := testPolicy()
	epoch := time.Unix(1000, 0).UnixNano()
	var b sampler
	total := 0
	for l := range laneCount {
		total += l.slots(&p)
		for range pools[l].burst {
			require.True(t, b.allow(l, &p, epoch), pools[l].name)
		}
		for range 1000 {
			require.False(t, b.allow(l, &p, epoch), pools[l].name)
		}
		require.False(t, b.allow(l, &p, epoch+l.interval(&p)-1))
		require.True(t, b.allow(l, &p, epoch+l.interval(&p)))
		require.False(t, b.allow(l, &p, epoch+l.interval(&p)))
	}
	require.Equal(t, p.Capacity, total)
	var low sampler
	for i := range 100 {
		require.True(t, low.allow(ordinary, &p, epoch+int64(i)*int64(10*time.Second)))
	}
}

func TestSlowStartsAndIndependentSignals(t *testing.T) {
	p := testPolicy()
	h := &Handler{queue: make(chan sample, queueSize)}
	h.publish(p)
	// Long, healthy streaming deliveries saturate only the ordinary budget.
	long := timing.Snapshot{APIKeyID: 1, StatusCode: 200, Outcome: timing.Completed, Stream: true, FirstTokenMs: new(int64(100)), FirstVisibleMs: new(int64(300)), ForwardMs: new(int64(180000)), TotalMs: new(int64(181000))}
	for range 10000 {
		h.enqueue(long)
	}
	require.Len(t, h.queue, pools[ordinary].burst)
	require.EqualValues(t, 10000-pools[ordinary].burst, h.metrics.limited.Load())
	for range pools[ordinary].burst {
		require.Equal(t, ordinary, (<-h.queue).lane)
	}

	criticalMs := int64(p.CriticalSeconds) * 1000
	for _, tt := range []struct {
		snap timing.Snapshot
		want lane
		slow bool
	}{
		{timing.Snapshot{FirstTokenMs: new(int64(10000))}, slowStart, true},
		{timing.Snapshot{SemanticMs: new(criticalMs - 1), FirstTokenMs: new(int64(200))}, slowStart, true},
		{timing.Snapshot{SemanticMs: new(criticalMs)}, critical, true},
		{timing.Snapshot{FirstTokenMs: new(int64(60000))}, critical, true},
		{timing.Snapshot{FirstTokenMs: new(int64(20)), FirstVisibleMs: new(int64(31000))}, critical, true},
		{timing.Snapshot{StatusCode: 499}, disconnect, false},
		{timing.Snapshot{Outcome: timing.Canceled}, disconnect, false},
		{timing.Snapshot{Outcome: timing.Failed}, failure, false},
		{timing.Snapshot{StatusCode: 503}, failure, false},
		{timing.Snapshot{Outcome: timing.Incomplete}, failure, false},
		{timing.Snapshot{AttemptCount: 2, Attempts: []timing.Attempt{{SemanticMs: new(int64(10500))}, {}}}, retry, true},
		{timing.Snapshot{AttemptCount: 2, Outcome: timing.Completed}, retry, false},
		{timing.Snapshot{ZeroOutput: new(true)}, zero, false},
	} {
		tt.snap.APIKeyID, tt.snap.Stream = 1, true
		h.enqueue(tt.snap)
		require.Len(t, h.queue, 1)
		got := <-h.queue
		require.Equal(t, tt.want, got.lane)
		require.Equal(t, tt.slow, got.Slow)
	}
	lane, slow := classify(&timing.Snapshot{FirstVisibleMs: new(int64(90000))}, &p)
	require.Equal(t, ordinary, lane)
	require.False(t, slow)
}

func TestSamplingUnderConcurrentLoad(t *testing.T) {
	var b sampler
	var wg sync.WaitGroup
	p := testPolicy()
	now := time.Now().UnixNano()
	var accepted atomic.Int64
	for range 16 {
		wg.Go(func() {
			for range 1024 {
				if b.allow(zero, &p, now) {
					accepted.Add(1)
				}
			}
		})
	}
	wg.Wait()
	require.EqualValues(t, pools[zero].burst, accepted.Load())
	require.True(t, b.allow(critical, &p, now))
}

func TestFocusExpiresWithoutRefreshAndDoesNotDrainOrdinary(t *testing.T) {
	p := testPolicy()
	p.NormalPercent = 0
	p.FocusAccount = new(int64(3))
	p.FocusUntil = new(time.Now().Add(time.Minute))
	h := &Handler{queue: make(chan sample, queueSize)}
	h.publish(p)
	s := timing.Snapshot{AccountID: 3, APIKeyID: 1}
	h.enqueue(s)
	require.Len(t, h.queue, 1)
	require.Equal(t, focus, (<-h.queue).lane)
	s.AccountID = 4
	h.enqueue(s)
	require.Empty(t, h.queue)
	s.Attempts = []timing.Attempt{{AccountID: 3}}
	h.enqueue(s)
	require.Len(t, h.queue, 1)
	require.Equal(t, focus, (<-h.queue).lane)
	require.False(t, p.focused(&s, *p.FocusUntil))
	expired := p
	expired.FocusUntil = new(time.Now().Add(-time.Minute))
	expired.Version++
	h.publish(expired)
	h.publish(p)
	h.enqueue(s)
	require.Empty(t, h.queue)
	require.EqualValues(t, 2, h.metrics.filtered.Load())
}

func TestSharedBudgetBoundsAcrossWriters(t *testing.T) {
	p := testPolicy()
	state := budgets{}
	start := time.Now()
	for l := range laneCount {
		batch := make([]sample, batchSize)
		for i := range batch {
			batch[i] = sample{lane: l, Reason: pools[l].name}
		}
		var n int
		for range 10 {
			n += len(state.reserve(batch, &p, start))
		}
		require.Equal(t, pools[l].burst+batchSize, n)
		got := state.reserve(batch, &p, start.Add(time.Duration(l.interval(&p))))
		require.Len(t, got, 1)
		require.Equal(t, n, got[0].Slot)
	}
	tiny := p
	tiny.Capacity = 50000
	for l := range laneCount {
		state[pools[l].name] = cursor{Slot: l.slots(&tiny) - 1}
		batch := []sample{{lane: l, Reason: pools[l].name}, {lane: l, Reason: pools[l].name}}
		got := state.reserve(batch, &tiny, start)
		require.Equal(t, l.slots(&tiny)-1, got[0].Slot)
		require.Zero(t, got[1].Slot)
	}
}

func TestQueueReserveAndWriteFailureAccounting(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	h := &Handler{db: db, queue: make(chan sample, 4)}
	for range 4 {
		h.offer(sample{lane: ordinary})
	}
	require.Len(t, h.queue, 3)
	h.offer(sample{lane: critical})
	require.Len(t, h.queue, 4)
	mock.ExpectBegin().WillReturnError(errors.New("private"))
	close(h.queue)
	h.writeLoop()
	require.EqualValues(t, 4, h.metrics.writeFailed.Load())
	require.EqualValues(t, 1, h.metrics.queueDropped.Load())
	mock.ExpectExec("WITH stale").WillReturnError(errors.New("unavailable"))
	h.flushHealth(context.Background())
	require.EqualValues(t, 4, h.metrics.writeFailed.Load())
	mock.ExpectExec("WITH stale").WithArgs(0, 0, 1, 4, 0, 0, 0).WillReturnResult(sqlmock.NewResult(0, 1))
	h.flushHealth(context.Background())
	require.Zero(t, h.metrics.writeFailed.Load())
	require.NoError(t, mock.ExpectationsWereMet())
}

func BenchmarkSaturatedSampling(b *testing.B) {
	for _, scenario := range []struct {
		name  string
		token int64
	}{{"ordinary", 100}, {"slow", 15000}, {"critical", 60000}} {
		b.Run(scenario.name, func(b *testing.B) {
			h := &Handler{queue: make(chan sample, queueSize)}
			h.publish(testPolicy())
			s := timing.Snapshot{APIKeyID: 1, Outcome: timing.Completed, Stream: true, FirstTokenMs: &scenario.token, StatusCode: 200}
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					h.enqueue(s)
				}
			})
		})
	}
}

func TestFocusedAccountStillUsesPriorityReserve(t *testing.T) {
	p := testPolicy()
	p.FocusAccount = new(int64(2))
	p.FocusUntil = new(time.Now().Add(time.Minute))
	h := &Handler{queue: make(chan sample, 4)}
	h.publish(p)
	for range 3 {
		h.offer(sample{lane: ordinary})
	}
	h.enqueue(timing.Snapshot{APIKeyID: 1, AccountID: 2, StatusCode: 502})
	require.Len(t, h.queue, 4)
	for range 3 {
		<-h.queue
	}
	require.Equal(t, failure, (<-h.queue).lane)
	h.enqueue(timing.Snapshot{APIKeyID: 1, AccountID: 2, Stream: true, FirstTokenMs: ms(60000)})
	require.Len(t, h.queue, 1)
	require.Equal(t, critical, (<-h.queue).lane)
	h.samples[failure].Store(time.Now().Add(time.Hour).UnixNano())
	h.enqueue(timing.Snapshot{APIKeyID: 1, AccountID: 2, StatusCode: 502})
	require.Len(t, h.queue, 1)
	require.Equal(t, focus, (<-h.queue).lane)
}
