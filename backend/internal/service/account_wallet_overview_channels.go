package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

const (
	walletOverviewChannelBatchLimit = 100
	walletOverviewUsageTimeout      = 30 * time.Second
)

// Implemented by the native account repository to avoid loading proxy, group
// and routing metadata on each poll. Other implementations can still use GetByIDs.
type walletOverviewAccountReader interface {
	GetWalletOverviewAccounts(context.Context, []int64) ([]*Account, error)
}

// WalletOverviewChannel is a read-only projection; it does not expose account
// names, settings, credentials, upstream quotas, or supplier balance values.
type WalletOverviewChannel struct {
	AccountID          int64                    `json:"account_id"`
	Concurrency        int                      `json:"concurrency"`
	CurrentConcurrency *int                     `json:"current_concurrency"`
	Usage              *usagestats.AccountStats `json:"usage"`
	UsageError         bool                     `json:"usage_error,omitempty"`
	UsageErrorReason   string                   `json:"usage_error_reason,omitempty"` // timeout | unavailable
}

type WalletOverviewChannels struct {
	GeneratedAt      time.Time               `json:"generated_at"`
	WindowStart      time.Time               `json:"window_start"`
	NextWindowStart  time.Time               `json:"next_window_start"`
	WindowEnd        time.Time               `json:"window_end"` // Observation time, not a second SQL filter bound.
	Timezone         string                  `json:"timezone"`
	Channels         []WalletOverviewChannel `json:"channels"`
	ConcurrencyError bool                    `json:"concurrency_error,omitempty"`
}

// GetChannels reads bounded local data for the displayed channels independently
// of the wallet forecast. Missing accounts may have been removed since the
// overview was read; omit them without running either metrics query for them.
func (s *WalletOverviewService) GetChannels(ctx context.Context, now time.Time, accountIDs []int64, includeUsage bool, concurrency *ConcurrencyService) (WalletOverviewChannels, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return WalletOverviewChannels{}, infraerrors.Forbidden("wallet_channels_full_admin_required", "Full administrator access required")
	}
	if len(accountIDs) == 0 || len(accountIDs) > walletOverviewChannelBatchLimit {
		return WalletOverviewChannels{}, infraerrors.BadRequest("wallet_channel_ids_invalid", "Provide between 1 and 100 account IDs")
	}
	ids := make([]int64, 0, len(accountIDs))
	requested := make(map[int64]struct{}, len(accountIDs))
	for _, id := range accountIDs {
		if id <= 0 {
			return WalletOverviewChannels{}, infraerrors.BadRequest("wallet_channel_ids_invalid", "Account IDs must be positive integers")
		}
		if _, exists := requested[id]; !exists {
			requested[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	if s == nil || s.accounts == nil {
		return WalletOverviewChannels{}, infraerrors.ServiceUnavailable("wallet_channels_unavailable", "Wallet channel data unavailable")
	}

	readAccounts := s.accounts.GetByIDs
	if reader, ok := s.accounts.(walletOverviewAccountReader); ok {
		readAccounts = reader.GetWalletOverviewAccounts
	}
	accounts, err := readAccounts(ctx, ids)
	if err != nil {
		return WalletOverviewChannels{}, err
	}
	byID := make(map[int64]*Account, len(accounts))
	for _, account := range accounts {
		if walletAccountSupported(account) {
			byID[account.ID] = account
		}
	}

	// Compute the day boundary in the site's timezone, including DST changes.
	start := timezone.StartOfDay(now)
	result := WalletOverviewChannels{
		GeneratedAt: now.UTC(), WindowStart: start, NextWindowStart: start.AddDate(0, 0, 1), WindowEnd: now.UTC(),
		Timezone: timezone.Name(), Channels: make([]WalletOverviewChannel, 0, len(ids)),
	}
	eligible := make([]int64, 0, len(ids))
	for _, id := range ids {
		if account, exists := byID[id]; exists {
			eligible = append(eligible, id)
			result.Channels = append(result.Channels, WalletOverviewChannel{AccountID: id, Concurrency: account.Concurrency})
		}
	}
	if len(eligible) == 0 {
		return result, nil
	}

	var usage map[int64]*usagestats.AccountStats
	usageFailure := "unavailable"
	var pendingUsage sync.WaitGroup
	if reader, ok := s.usage.(accountWindowStatsBatchReader); includeUsage && ok {
		pendingUsage.Go(func() {
			usageCtx, cancel := context.WithTimeout(ctx, walletOverviewUsageTimeout)
			defer cancel()
			if stats, err := reader.GetAccountWindowStatsBatch(usageCtx, eligible, result.WindowStart); err == nil {
				usage = stats
			} else if errors.Is(err, context.DeadlineExceeded) || errors.Is(usageCtx.Err(), context.DeadlineExceeded) {
				// A driver can return its own cancellation error when the deadline fires.
				usageFailure = "timeout"
			}
		})
	}
	counts := walletOverviewChannelConcurrency(ctx, concurrency, eligible)
	pendingUsage.Wait()
	result.ConcurrencyError = counts == nil

	for i := range result.Channels {
		channel := &result.Channels[i]
		if count, exists := counts[channel.AccountID]; exists && count >= 0 {
			channel.CurrentConcurrency = &count
		}
		if includeUsage {
			channel.Usage = usage[channel.AccountID]
			if channel.Usage == nil {
				channel.UsageError = true
				channel.UsageErrorReason = usageFailure
			}
		}
	}
	return result, nil
}

func walletOverviewChannelConcurrency(ctx context.Context, concurrency *ConcurrencyService, ids []int64) map[int64]int {
	if concurrency == nil || concurrency.cache == nil {
		return nil
	}
	// Use the same batched Redis count as account management, with this
	// read's deadline and without the no-cache compatibility zeroes.
	countCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	counts, err := concurrency.cache.GetAccountConcurrencyBatch(countCtx, ids)
	if err != nil {
		return nil
	}
	return counts
}
