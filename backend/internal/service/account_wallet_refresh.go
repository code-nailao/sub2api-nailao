package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/google/uuid"
)

type AccountWalletSnapshot struct {
	AccountID int64
	InFlight  bool
	Identity  string
	Value     AccountWallet
}

// Snapshots contain only display data and an opaque identity digest. The lease
// prevents manual requests and the sole background owner from querying twice.
type AccountWalletSnapshotRepository interface {
	Get(context.Context, int64) (*AccountWalletSnapshot, error)
	Claim(ctx context.Context, id int64, identity, token string, scheduled bool) (bool, error)
	Complete(ctx context.Context, id int64, identity, token string, value AccountWallet) (bool, error)
	Release(ctx context.Context, id int64, token string) error
	Due(context.Context, int) ([]AccountWalletSnapshot, error)
	// List returns every live account's latest snapshot for read-only overview
	// aggregation. It is never used by the refresh loop.
	List(context.Context) ([]AccountWalletSnapshot, error)
	Discard(ctx context.Context, id int64, identity string) error
}

func (s *AccountWalletReader) cachedWallet(a *Account, snapshot *AccountWalletSnapshot) AccountWallet {
	if !walletAccountSupported(a) {
		return AccountWallet{Status: "unsupported"}
	}
	if snapshot == nil || snapshot.Identity != AccountWalletIdentity(a) {
		return AccountWallet{Status: "pending", QueryURL: accountWalletCustomURL(a)}
	}
	value := snapshot.Value
	value.Querying = snapshot.InFlight
	if value.CheckedAt != nil && time.Since(*value.CheckedAt) > AccountWalletRefreshInterval+time.Minute {
		value.Stale = true
	}
	return value
}

func retainWalletHistory(value, previous AccountWallet) AccountWallet {
	if value.Status != "ready" && previous.Remaining != "" && previous.CheckedAt != nil {
		value.Remaining, value.Unit, value.CheckedAt = previous.Remaining, previous.Unit, previous.CheckedAt
		value.AutoRefresh, value.NextCheckAt, value.LastAttemptAt = previous.AutoRefresh, previous.NextCheckAt, previous.LastAttemptAt
		if value.QueryURL == "" {
			value.QueryURL = previous.QueryURL
		}
		value.Stale = true
		value.Status = "error"
		if value.Error == "" {
			value.Error = "upstream_unavailable"
		}
	}
	return value
}

func (s *AccountWalletReader) readPersisted(ctx context.Context, a *Account, refresh, scheduled bool) AccountWallet {
	if !walletAccountSupported(a) {
		return AccountWallet{Status: "unsupported"}
	}
	snapshot, err := s.store.Get(ctx, a.ID)
	if err != nil {
		return walletFailure("wallet_snapshot_unavailable")
	}
	previous := s.cachedWallet(a, snapshot)
	if !refresh {
		return previous // Opening the page never waits for an upstream call.
	}
	if ctx.Err() != nil {
		return retainWalletHistory(walletRequestFailure(ctx, nil, "upstream_unavailable"), previous)
	}
	// Never spend the upstream query budget waiting in a local queue.
	release, ok := s.acquireWalletSlot(a)
	if !ok {
		return retainWalletHistory(walletFailure("refresh_in_progress_or_rate_limited"), previous)
	}
	defer release()
	identity, token := AccountWalletIdentity(a), uuid.NewString()
	claimed, err := s.store.Claim(ctx, a.ID, identity, token, scheduled)
	if err != nil {
		return retainWalletHistory(walletFailure("wallet_snapshot_unavailable"), previous)
	}
	if !claimed {
		latest, err := s.store.Get(ctx, a.ID)
		if err != nil {
			return retainWalletHistory(walletFailure("wallet_snapshot_unavailable"), previous)
		}
		value := s.cachedWallet(a, latest)
		if value.Status == "pending" {
			value.Error = "refresh_in_progress_or_rate_limited"
		}
		return value
	}
	defer func() {
		// A cancelled HTTP request or shutdown must release its lease without
		// turning a client cancellation into a persisted upstream failure.
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.store.Release(cleanup, a.ID, token)
	}()
	// Another process may have completed between the first read and this lease.
	// Retain its latest successful value if the new attempt fails.
	snapshot, err = s.store.Get(ctx, a.ID)
	if err != nil {
		return retainWalletHistory(walletFailure("wallet_snapshot_unavailable"), previous)
	}
	previous = s.cachedWallet(a, snapshot)
	call, cancel := context.WithTimeout(ctx, AccountWalletQueryTimeout)
	value := s.fetch(call, a)
	cancel()
	value.QueryURL = accountWalletCustomURL(a)
	if ctx.Err() != nil {
		return retainWalletHistory(walletRequestFailure(ctx, nil, "upstream_unavailable"), previous)
	}
	// Recheck identity before publishing any amount; configuration edits are
	// allowed while the network call is running. No old credential is persisted.
	current, err := s.accounts.GetByIDs(ctx, []int64{a.ID})
	if err != nil {
		return walletFailure("wallet_snapshot_unavailable")
	}
	if len(current) != 1 || current[0] == nil || AccountWalletIdentity(current[0]) != identity {
		return walletFailure("wallet_config_changed")
	}
	value = retainWalletHistory(value, previous)
	now := time.Now().UTC()
	value.LastAttemptAt = &now
	eligible, bindingErr := s.walletQueryEligibility(ctx, a)
	value.AutoRefresh, value.NextCheckAt = false, nil
	switch {
	case bindingErr != nil:
		// A transient lookup failure cannot create a plan or erase a known one.
		value.AutoRefresh, value.NextCheckAt = previous.AutoRefresh, previous.NextCheckAt
	case eligible && value.CheckedAt != nil && value.Remaining != "":
		next := now.Add(AccountWalletRefreshInterval)
		value.AutoRefresh, value.NextCheckAt = true, &next
	}
	saved, err := s.store.Complete(ctx, a.ID, identity, token, value)
	if err != nil {
		// Display the successful query honestly, but never claim it was scheduled.
		value.AutoRefresh, value.NextCheckAt = false, nil
		value.Error = "wallet_snapshot_unavailable"
		return value
	}
	if !saved {
		return walletFailure("wallet_config_changed")
	}
	s.recordSample(a.ID, identity, value)
	return value
}

// recordSample stores a successful balance reading for rate estimation. It is
// best effort and time-boxed so a full or slow sample table can never delay or
// fail the wallet query itself.
func (s *AccountWalletReader) recordSample(accountID int64, identity string, value AccountWallet) {
	if s.samples == nil || value.Status != "ready" || value.Remaining == "" || value.CheckedAt == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.samples.Record(ctx, WalletBalanceSample{
		AccountID: accountID, CheckedAt: value.CheckedAt.UTC(), Identity: identity,
		Remaining: value.Remaining, Unit: value.Unit,
	})
}

func (s *AccountWalletReader) Start() {
	if s.store == nil || s.accounts == nil || s.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	if s.Manager != nil {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			for {
				if ctx.Err() != nil {
					return
				}
				s.Manager.Tick(ctx)
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		lastPrune := time.Now()
		for {
			s.refreshDue(ctx)
			if s.samples != nil && time.Since(lastPrune) >= time.Hour {
				s.pruneSamples(ctx)
				lastPrune = time.Now()
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// Samples older than a week cannot influence a 72-hour window and would only
// grow the table; pruning is bounded and best effort.
func (s *AccountWalletReader) pruneSamples(ctx context.Context) {
	pruneCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, _ = s.samples.Prune(pruneCtx, time.Now().Add(-7*24*time.Hour))
}

func (s *AccountWalletReader) Stop() {
	s.mu.Lock()
	s.closing = true
	s.asyncCancel()
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

// A stale binding is a confirmed loss of eligibility, but a storage error is
// indeterminate and must never disable a known plan.
func (s *AccountWalletReader) walletQueryEligibility(ctx context.Context, account *Account) (bool, error) {
	if s.Manager == nil {
		return true, nil
	}
	target, wallet, err := s.Manager.Resolve(ctx, account)
	if errors.Is(err, ErrWalletRebind) {
		return false, nil
	}
	return err == nil && (wallet == nil || wallet.Provider == "sub" && target != nil && target.ID == account.ID), err
}

func (s *AccountWalletReader) refreshDue(ctx context.Context) {
	read, cancel := context.WithTimeout(ctx, 5*time.Second)
	rows, err := s.store.Due(read, 100)
	cancel()
	if err != nil {
		if ctx.Err() == nil {
			logger.L().Warn("[AccountWalletRefresh] cannot read due snapshots")
		}
		return
	}
	// Use twenty workers, never one goroutine per account. Per-site gates keep
	// each upstream below four concurrent requests. Due times are
	// persisted individually, so refreshes stay staggered across restarts.
	jobs := make(chan AccountWalletSnapshot)
	var workers sync.WaitGroup
	for i := 0; i < accountWalletConcurrency; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for row := range jobs {
				call, cancel := context.WithTimeout(ctx, AccountWalletOperationTimeout)
				accounts, err := s.accounts.GetByIDs(call, []int64{row.AccountID})
				if err == nil {
					if len(accounts) != 1 || !walletAccountSupported(accounts[0]) || AccountWalletIdentity(accounts[0]) != row.Identity {
						_ = s.store.Discard(call, row.AccountID, row.Identity)
					} else if eligible, err := s.walletQueryEligibility(call, accounts[0]); err == nil && eligible {
						s.readPersisted(call, accounts[0], true, true)
					}
				}
				cancel()
			}
		}()
	}
send:
	for _, row := range rows {
		select {
		case jobs <- row:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	workers.Wait()
}
