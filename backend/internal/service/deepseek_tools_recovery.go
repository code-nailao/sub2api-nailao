package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/processrole"
	"go.uber.org/zap"
)

const (
	deepSeekRecoveryInterval    = 30 * time.Second
	deepSeekRecoveryItemTimeout = 2 * time.Second
	deepSeekPostCommitTimeout   = time.Second
	deepSeekCheckpointPageSize  = 32
	deepSeekPlaceholderPageSize = 256
)

// Through is the database time at the start of a sweep. Keep it until wrap
// so continuous arrivals cannot postpone a retry of an earlier failed row.
type DeepSeekUsageCursor struct {
	DeepSeekUsageIdentity
	Revision int
	DueAt    time.Time
	Through  time.Time
}

type DeepSeekUsageRecoveryQuery struct {
	Placeholders bool
	After        *DeepSeekUsageCursor
	Limit        int
}

type DeepSeekUsageDeferral string

const (
	DeepSeekUsageReview DeepSeekUsageDeferral = "review"
	DeepSeekUsageRetry  DeepSeekUsageDeferral = "retry"
)

// Failure tracking is separate from the atomic settlement and cannot change
// a bill, an outbound observation or a personal spend.
type DeepSeekUsageRecoverySource interface {
	ListDeepSeekUsageRecoveryPage(context.Context, DeepSeekUsageRecoveryQuery) ([]DeepSeekUsageCursor, error)
	SettleDeepSeekUsage(context.Context, string, int64) (*DeepSeekUsageSettlement, error)
	RecordDeepSeekUsageFailure(context.Context, DeepSeekUsageCursor, error) (DeepSeekUsageDeferral, error)
}

// Runs only on the existing single background owner. Pending live requests are
// protected by their bounded deadline. No model/provider credentials are needed.
type DeepSeekUsageRecovery struct {
	gateway *OpenAIGatewayService
	repo    DeepSeekUsageRecoverySource
	updater *APIKeyService
	// A compatibility release enforces existing holds but must not create
	// decisions an automatic rollback target would silently ignore.
	deferRegistration bool
	// Only the single scan goroutine owns these positions.
	checkpoints, placeholders *DeepSeekUsageCursor
	mu                        sync.Mutex
	cancel                    context.CancelFunc
	done                      chan struct{}
	stopped                   bool
}

func ProvideDeepSeekUsageRecovery(gateway *OpenAIGatewayService, billing UsageBillingRepository, updater *APIKeyService) *DeepSeekUsageRecovery {
	repo, _ := billing.(DeepSeekUsageRecoverySource)
	w := &DeepSeekUsageRecovery{gateway: gateway, repo: repo, updater: updater, deferRegistration: true}
	processrole.StartBackground("DeepSeekUsageRecovery", w.Start)
	return w
}

func (w *DeepSeekUsageRecovery) Start() {
	if w == nil || !processrole.BackgroundEnabled() || w.repo == nil || w.gateway == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cancel != nil || w.stopped {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel, w.done = cancel, make(chan struct{})
	go func() {
		defer close(w.done)
		ticker := time.NewTicker(deepSeekRecoveryInterval)
		defer ticker.Stop()
		for {
			w.runOnce(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (w *DeepSeekUsageRecovery) Stop() {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.stopped = true
	cancel, done := w.cancel, w.done
	w.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

func (w *DeepSeekUsageRecovery) runOnce(ctx context.Context) {
	// Keep the original total budget. Neither a flooded placeholder queue nor
	// repeated lock waits on damaged checkpoints can spend the other's share.
	w.checkpoints = w.recoverPage(ctx, DeepSeekUsageRecoveryQuery{
		Limit: deepSeekCheckpointPageSize, After: w.checkpoints,
	}, 10*time.Second)
	w.placeholders = w.recoverPage(ctx, DeepSeekUsageRecoveryQuery{
		Placeholders: true, Limit: deepSeekPlaceholderPageSize, After: w.placeholders,
	}, 5*time.Second)
}

func (w *DeepSeekUsageRecovery) recoverPage(ctx context.Context, q DeepSeekUsageRecoveryQuery, budget time.Duration) *DeepSeekUsageCursor {
	if ctx.Err() != nil {
		return q.After
	}
	scanCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	// Child and page timers can fire at the same instant. Do not start
	// another transaction while the page cancellation is still propagating.
	deadline, _ := scanCtx.Deadline()
	canContinue := func() bool { return scanCtx.Err() == nil && time.Now().Before(deadline) }
	rows, err := w.repo.ListDeepSeekUsageRecoveryPage(scanCtx, q)
	// An exact page boundary or a concurrent settlement can empty the tail.
	// Wrap at most once, only when no work has been attempted this tick.
	if err == nil && len(rows) == 0 && q.After != nil && canContinue() {
		q.After = nil
		rows, err = w.repo.ListDeepSeekUsageRecoveryPage(scanCtx, q)
	}
	if err != nil {
		if ctx.Err() == nil {
			logger.LegacyPrintf("service.deepseek_recovery", "usage scan failed: placeholders=%t", q.Placeholders)
		}
		return q.After
	}
	var progress deepSeekRecoveryProgress
	defer progress.log(q.Placeholders, len(rows))
	for i := range rows {
		if !canContinue() {
			return q.After
		}
		w.recoverOne(ctx, scanCtx, rows[i], &progress)
		// Pass failures, but never skip an unattempted suffix on timeout.
		q.After = &rows[i]
	}
	if len(rows) < q.Limit {
		return nil
	}
	return q.After
}

type deepSeekRecoveryProgress struct {
	attempted, settled, review, retry, trackingFailed int
	compatibilityPending                              int
}

// One summary per nonempty page. No raw errors, journal identities or payloads.
func (p *deepSeekRecoveryProgress) log(placeholders bool, listed int) {
	if listed == 0 {
		return
	}
	log := logger.L().With(zap.String("component", "service.deepseek_recovery"),
		zap.Bool("placeholders", placeholders), zap.Int("listed", listed), zap.Int("attempted", p.attempted),
		zap.Int("settled", p.settled), zap.Int("review", p.review), zap.Int("retry", p.retry),
		zap.Int("tracking_failed", p.trackingFailed), zap.Int("compatibility_pending", p.compatibilityPending))
	switch {
	case p.trackingFailed > 0:
		log.Error("usage recovery tracking unavailable")
	case p.review > 0 || p.retry > 0 || p.compatibilityPending > 0:
		log.Warn("usage recovery deferred")
	default:
		log.Info("usage recovery progress")
	}
}

func (w *DeepSeekUsageRecovery) recoverOne(ownerCtx, pageCtx context.Context, id DeepSeekUsageCursor, progress *deepSeekRecoveryProgress) {
	progress.attempted++
	settleCtx, cancel := context.WithTimeout(pageCtx, deepSeekRecoveryItemTimeout)
	settlement, err := w.repo.SettleDeepSeekUsage(settleCtx, id.RequestID, id.APIKeyID)
	settleErr := settleCtx.Err()
	cancel()
	if err != nil {
		// A lock timeout consumes the item's context. Keep the metadata
		// write bounded by the page and cancel it on owner handoff.
		if pageCtx.Err() != nil || errors.Is(err, context.Canceled) {
			return
		}
		if w.deferRegistration {
			progress.compatibilityPending++
			return
		}
		writeCtx, stop := context.WithTimeout(pageCtx, 250*time.Millisecond)
		defer stop()
		action, recordErr := w.repo.RecordDeepSeekUsageFailure(writeCtx, id, errors.Join(err, settleErr))
		switch {
		case recordErr != nil && errors.Is(pageCtx.Err(), context.Canceled):
			return
		case recordErr != nil:
			progress.trackingFailed++
		case action == DeepSeekUsageReview:
			progress.review++
		case action == DeepSeekUsageRetry:
			progress.retry++
		}
		return
	}
	if settlement == nil {
		return
	}
	progress.settled++
	if settlement.Command == nil {
		return
	}
	// COMMIT can succeed at either deadline. Give only the post-commit hooks
	// a fresh short budget, still cancelled by Stop. Never resubmit the bill.
	ctx, stop := context.WithTimeout(ownerCtx, deepSeekPostCommitTimeout)
	defer stop()
	cmd, usage := settlement.Command, settlement.Usage
	invalidateDeepSeekAuthCache(ctx, &APIKey{ID: cmd.APIKeyID, UserID: cmd.UserID}, settlement.Result, w.updater)
	if settlement.Result != nil && settlement.Result.Applied && usage != nil {
		key := &APIKey{ID: cmd.APIKeyID, UserID: cmd.UserID, GroupID: usage.GroupID}
		p := &postUsageBillingParams{
			DeductionKey: balanceNotifyDeductionKey(cmd.APIKeyID, cmd.RequestID),
			User:         &User{ID: cmd.UserID}, APIKey: key,
			Account: &Account{ID: cmd.AccountID, Platform: PlatformDeepseek, Type: cmd.AccountType},
			Cost:    &CostBreakdown{TotalCost: usage.TotalCost, ActualCost: usage.ActualCost}, Platform: PlatformDeepseek,
		}
		finalizePostUsageBilling(ctx, p, w.gateway.billingDeps(), settlement.Result)
	}
	w.gateway.invalidateDeepSeekBillingCaches(ctx, cmd)
}
