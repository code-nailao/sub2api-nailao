package service

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// AccountOperationsService shares the existing admin account dependencies and
// the background process lifecycle. Reading the console never starts a worker.
type AccountOperationsService struct {
	noticeUsers           UserRepository
	noticeWalletRegistry  WalletRegistryRepository
	noticeWalletSnapshots AccountWalletSnapshotRepository
	db                    *sql.DB
	accounts              AccountRepository
	settings              *SettingService
	email                 *EmailService
	encryptor             SecretEncryptor
	quality               *AccountQualityService
	running               atomic.Bool
	automationRuntime     atomic.Pointer[automationRuntimeSnapshot]
}

func (s *AccountTestService) AccountOperations() *AccountOperationsService {
	if s == nil {
		return nil
	}
	return s.operations
}

func (s *AccountOperationsService) tickOperations(parent context.Context) {
	if s == nil || s.db == nil || parent.Err() != nil || !s.running.CompareAndSwap(false, true) {
		return
	}
	defer s.running.Store(false)
	ctx, cancel := context.WithTimeout(parent, 55*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, job := range []struct {
		name string
		run  func(context.Context) error
	}{
		{"notices", s.TickNotices},
		{"automation", s.TickAutomation},
		{"health", s.TickHealth},
	} {
		wg.Go(func() {
			defer func() {
				if recover() != nil {
					slog.ErrorContext(ctx, "account operation stopped unexpectedly", "module", job.name)
				}
			}()
			if err := job.run(ctx); err != nil && parent.Err() == nil {
				// Never log delivery endpoints, account content or responses.
				slog.WarnContext(ctx, "account operation failed", "module", job.name)
			}
		})
	}
	wg.Wait()
}
