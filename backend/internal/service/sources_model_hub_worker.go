package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/processrole"
)

// Run is started by the background owner, which holds the process file lock.
// Join both loops before handing off ownership. Discovery can take much longer
// than a status lookup and must not block recovery of outstanding reservations.
func (m *ModelHub) Run(ctx context.Context) {
	if m == nil || m.ledger == nil || !processrole.BackgroundEnabled() {
		return
	}
	var loops sync.WaitGroup
	loops.Go(func() { hubPeriodic(ctx, time.Hour, m.SyncAll) })
	hubPeriodic(ctx, 2*time.Second, m.scanHub)
	loops.Wait()
}

func hubPeriodic(ctx context.Context, interval time.Duration, run func(context.Context)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		run(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m *ModelHub) scanHub(ctx context.Context) {
	tasks, err := m.ledger.HubDue(ctx, 24)
	if err != nil {
		if ctx.Err() == nil {
			logger.L().Warn("model hub task scan unavailable")
		}
		return
	}
	// Bound both the batch and the number of simultaneous upstream GETs.
	// A later scan cannot overtake in-flight writes from this batch.
	var batch sync.WaitGroup
	slots := make(chan struct{}, 4)
	defer batch.Wait()
	for i := range tasks {
		select {
		case <-ctx.Done():
			return
		case slots <- struct{}{}:
		}
		batch.Go(func() {
			defer func() { <-slots }()
			err := m.recoverHub(ctx, &tasks[i])
			if err != nil && ctx.Err() == nil && !errors.Is(err, ErrHubConflict) {
				logger.L().Warn("model hub recovery pending")
			}
		})
	}
}

// Only a reservation that never crossed the send barrier can be released on
// timeout. HubFinish and HubUpdate compare the exact state and row version.
func (m *ModelHub) recoverHub(ctx context.Context, t *HubTask) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	switch t.State {
	case "reserved":
		t.Reason = "unsent"
		return m.finish(ctx, t, HubReceipt{}, true)
	case "sending":
		return m.hubPending(ctx, t, "send_unknown", false)
	case "running":
		return m.pollHub(ctx, t)
	default:
		return ErrHubConflict
	}
}

func (m *ModelHub) hubPending(ctx context.Context, t *HubTask, reason string, retry bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	from := t.State
	t.State = "review"
	if t.Reason != "cost_conflict" {
		t.Reason = reason
	}
	// Long-running videos may take many successful polls. Bound automatic
	// recovery by task age, never by releasing funds at the deadline.
	if retry && t.Reason != "cost_conflict" && time.Since(t.CreatedAt) < 24*time.Hour {
		t.State = "running"
		delay := min(5*time.Second<<max(0, min(t.Attempts-1, 4)), time.Minute)
		t.NextAt = time.Now().Add(delay)
	}
	return m.ledger.HubUpdate(ctx, t, from)
}
