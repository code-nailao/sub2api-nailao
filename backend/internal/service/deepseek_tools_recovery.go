package service

import (
	"context"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/processrole"
)

const (
	deepSeekRecoveryInterval    = 30 * time.Second
	deepSeekRecoveryItemTimeout = 2 * time.Second
	deepSeekCheckpointPageSize  = 32
	deepSeekPlaceholderPageSize = 256
)

// Through is the database time at the start of a sweep. Keep it until wrap
// so continuous arrivals cannot postpone a retry of an earlier failed row.
type DeepSeekUsageCursor struct {
	DeepSeekUsageIdentity
	DueAt   time.Time
	Through time.Time
}

type DeepSeekUsageRecoveryQuery struct {
	Placeholders bool
	After        *DeepSeekUsageCursor
	Limit        int
}

// The scanner only needs stored identities and the normal atomic settlement.
type DeepSeekUsageRecoverySource interface {
	ListDeepSeekUsageRecoveryPage(context.Context, DeepSeekUsageRecoveryQuery) ([]DeepSeekUsageCursor, error)
	SettleDeepSeekUsage(context.Context, string, int64) (*DeepSeekUsageSettlement, error)
}

// Runs only on the existing single background owner. Pending live requests are
// protected by their bounded deadline. No model/provider credentials are needed.
type DeepSeekUsageRecovery struct {
	gateway *OpenAIGatewayService
	repo    DeepSeekUsageRecoverySource
	updater *APIKeyService
	// Only the single scan goroutine owns these positions.
	checkpoints, placeholders *DeepSeekUsageCursor
	mu                        sync.Mutex
	cancel                    context.CancelFunc
	done                      chan struct{}
	stopped                   bool
}

func ProvideDeepSeekUsageRecovery(gateway *OpenAIGatewayService, billing UsageBillingRepository, updater *APIKeyService) *DeepSeekUsageRecovery {
	repo, _ := billing.(DeepSeekUsageRecoverySource)
	w := &DeepSeekUsageRecovery{gateway: gateway, repo: repo, updater: updater}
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
		logger.LegacyPrintf("service.deepseek_recovery", "usage scan failed: placeholders=%t", q.Placeholders)
		return q.After
	}
	for i := range rows {
		if !canContinue() {
			return q.After
		}
		w.recoverOne(scanCtx, rows[i].DeepSeekUsageIdentity)
		// Pass failures, but never skip an unattempted suffix on timeout.
		q.After = &rows[i]
	}
	if len(rows) < q.Limit {
		return nil
	}
	return q.After
}

func (w *DeepSeekUsageRecovery) recoverOne(ctx context.Context, id DeepSeekUsageIdentity) {
	ctx, cancel := context.WithTimeout(ctx, deepSeekRecoveryItemTimeout)
	defer cancel()
	settlement, err := w.repo.SettleDeepSeekUsage(ctx, id.RequestID, id.APIKeyID)
	if err != nil {
		logger.LegacyPrintf("service.deepseek_recovery", "usage remains pending: timeout=%t", ctx.Err() != nil)
		return
	}
	if settlement == nil || settlement.Command == nil {
		return
	}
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
