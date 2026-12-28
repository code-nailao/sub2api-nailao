//go:build unit

package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type billingCacheMissStub struct {
	setBalanceCalls atomic.Int64
}

func (s *billingCacheMissStub) GetUserBalance(ctx context.Context, userID int64) (float64, error) {
	return 0, errors.New("cache miss")
}

func (s *billingCacheMissStub) SetUserBalance(ctx context.Context, userID int64, balance float64) error {
	s.setBalanceCalls.Add(1)
	return nil
}

func (s *billingCacheMissStub) DeductUserBalance(ctx context.Context, userID int64, amount float64) error {
	return nil
}

func (s *billingCacheMissStub) InvalidateUserBalance(ctx context.Context, userID int64) error {
	return nil
}

func (s *billingCacheMissStub) GetSubscriptionCache(ctx context.Context, userID, groupID int64) (*SubscriptionCacheData, error) {
	return nil, errors.New("cache miss")
}

func (s *billingCacheMissStub) SetSubscriptionCache(ctx context.Context, userID, groupID int64, data *SubscriptionCacheData) error {
	return nil
}

func (s *billingCacheMissStub) UpdateSubscriptionUsage(ctx context.Context, userID, groupID int64, cost float64) error {
	return nil
}

func (s *billingCacheMissStub) InvalidateSubscriptionCache(ctx context.Context, userID, groupID int64) error {
	return nil
}

func (s *billingCacheMissStub) GetAPIKeyRateLimit(ctx context.Context, keyID int64) (*APIKeyRateLimitCacheData, error) {
	return nil, errors.New("cache miss")
}

func (s *billingCacheMissStub) SetAPIKeyRateLimit(ctx context.Context, keyID int64, data *APIKeyRateLimitCacheData) error {
	return nil
}

func (s *billingCacheMissStub) UpdateAPIKeyRateLimitUsage(ctx context.Context, keyID int64, cost float64) error {
	return nil
}

func (s *billingCacheMissStub) InvalidateAPIKeyRateLimit(ctx context.Context, keyID int64) error {
	return nil
}

func (s *billingCacheMissStub) GetUserPlatformQuotaCache(ctx context.Context, userID int64, platform string) (*UserPlatformQuotaCacheEntry, bool, error) {
	return nil, false, nil
}

func (s *billingCacheMissStub) SetUserPlatformQuotaCache(ctx context.Context, userID int64, platform string, entry *UserPlatformQuotaCacheEntry, ttl time.Duration) error {
	return nil
}

func (s *billingCacheMissStub) DeleteUserPlatformQuotaCache(ctx context.Context, userID int64, platform string) error {
	return nil
}

func (s *billingCacheMissStub) IncrUserPlatformQuotaUsageCache(ctx context.Context, userID int64, platform string, cost float64, ttl time.Duration, markDirty bool) error {
	return nil
}

func (s *billingCacheMissStub) PopDirtyUserPlatformQuotaKeys(ctx context.Context, n int) ([]UserPlatformQuotaKey, error) {
	return nil, nil
}

func (s *billingCacheMissStub) ReaddDirtyUserPlatformQuotaKeys(ctx context.Context, keys []UserPlatformQuotaKey) error {
	return nil
}

func (s *billingCacheMissStub) BatchGetUserPlatformQuotaCache(ctx context.Context, keys []UserPlatformQuotaKey) ([]*UserPlatformQuotaCacheEntry, error) {
	return nil, nil
}

type balanceLoadUserRepoStub struct {
	mockUserRepo
	calls   atomic.Int64
	delay   time.Duration
	err     error
	balance float64
}

func (s *balanceLoadUserRepoStub) GetByID(ctx context.Context, id int64) (*User, error) {
	s.calls.Add(1)
	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if s.err != nil {
		return nil, s.err
	}
	return &User{ID: id, Balance: s.balance}, nil
}

func (s *balanceLoadUserRepoStub) ListUserAuthIdentities(context.Context, int64) ([]UserAuthIdentityRecord, error) {
	return nil, nil
}

func (s *balanceLoadUserRepoStub) UnbindUserAuthProvider(context.Context, int64, string) error {
	return nil
}

func TestBillingCacheServiceGetUserBalance_Singleflight(t *testing.T) {
	cache := &billingCacheMissStub{}
	userRepo := &balanceLoadUserRepoStub{
		delay:   80 * time.Millisecond,
		balance: 12.34,
	}
	svc := NewBillingCacheService(cache, userRepo, nil, nil, nil, nil, &config.Config{}, nil)
	t.Cleanup(svc.Stop)

	const goroutines = 16
	start := make(chan struct{})
	var wg sync.WaitGroup
	errCh := make(chan error, goroutines)
	balCh := make(chan float64, goroutines)

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			bal, err := svc.GetUserBalance(context.Background(), 99)
			errCh <- err
			balCh <- bal
		}()
	}

	close(start)
	wg.Wait()
	close(errCh)
	close(balCh)

	for err := range errCh {
		require.NoError(t, err)
	}
	for bal := range balCh {
		require.Equal(t, 12.34, bal)
	}

	require.Equal(t, int64(1), userRepo.calls.Load(), "并发穿透应被 singleflight 合并")
	require.Eventually(t, func() bool {
		return cache.setBalanceCalls.Load() >= 1
	}, time.Second, 10*time.Millisecond)
}

func newBalanceBreakerTestService(t *testing.T, cache BillingCache, repo UserRepository) *BillingCacheService {
	t.Helper()
	cfg := &config.Config{}
	cfg.Billing.CircuitBreaker = config.CircuitBreakerConfig{Enabled: true, FailureThreshold: 2}
	svc := NewBillingCacheService(cache, repo, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(svc.Stop)
	return svc
}

func TestCheckBillingEligibility_SharedBalanceTimeoutCountsOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		repo := &balanceLoadUserRepoStub{delay: 2 * balanceLoadTimeout, balance: 1}
		svc := newBalanceBreakerTestService(t, &billingCacheMissStub{}, repo)
		user := &User{ID: 1}

		// 普通读取先发起回源，准入检查随后共享这次超时。
		var wg sync.WaitGroup
		var readErr error
		wg.Go(func() { _, readErr = svc.GetUserBalance(ctx, user.ID) })
		synctest.Wait()
		errs := make([]error, 8)
		for i := range errs {
			wg.Go(func() { errs[i] = svc.CheckBillingEligibility(ctx, user, nil, nil, nil, "") })
		}
		wg.Wait()

		require.Equal(t, int64(1), repo.calls.Load())
		require.ErrorIs(t, readErr, context.DeadlineExceeded)
		for _, err := range errs {
			require.ErrorIs(t, err, ErrBillingServiceUnavailable)
			require.Same(t, readErr, errors.Unwrap(err))
		}
		require.Equal(t, 1, svc.circuitBreaker.failures)
		require.Equal(t, billingCircuitClosed, svc.circuitBreaker.state)

		repo.delay = 0
		require.NoError(t, svc.CheckBillingEligibility(ctx, &User{ID: 2}, nil, nil, nil, ""))
		require.Zero(t, svc.circuitBreaker.failures)
	})
}

func TestCheckBillingEligibility_IndependentBalanceFailuresAndRecovery(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cache BillingCache
	}{
		{"cache miss", &billingCacheMissStub{}},
		{"no cache", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := context.Background()
				repo := &balanceLoadUserRepoStub{err: context.DeadlineExceeded, balance: 1}
				svc := newBalanceBreakerTestService(t, tc.cache, repo)
				user := &User{ID: 1}
				check := func() error { return svc.CheckBillingEligibility(ctx, user, nil, nil, nil, "") }

				// 普通读取的失败和成功都不改变准入熔断器。
				_, err := svc.GetUserBalance(ctx, user.ID)
				require.ErrorIs(t, err, context.DeadlineExceeded)
				require.Zero(t, svc.circuitBreaker.failures)
				require.ErrorIs(t, check(), context.DeadlineExceeded)
				require.Equal(t, 1, svc.circuitBreaker.failures)
				repo.err = nil
				_, err = svc.GetUserBalance(ctx, user.ID)
				require.NoError(t, err)
				require.Equal(t, 1, svc.circuitBreaker.failures)

				repo.err = context.DeadlineExceeded
				require.ErrorIs(t, check(), context.DeadlineExceeded)
				require.Equal(t, billingCircuitOpen, svc.circuitBreaker.state)
				before := repo.calls.Load()
				require.ErrorIs(t, check(), ErrBillingServiceUnavailable)
				require.Equal(t, before, repo.calls.Load())

				time.Sleep(svc.circuitBreaker.resetTimeout)
				require.ErrorIs(t, check(), context.DeadlineExceeded)
				require.Equal(t, billingCircuitOpen, svc.circuitBreaker.state)
				time.Sleep(svc.circuitBreaker.resetTimeout)
				repo.err = nil
				require.NoError(t, check())
				require.Equal(t, billingCircuitClosed, svc.circuitBreaker.state)
				require.Zero(t, svc.circuitBreaker.failures)
			})
		})
	}
}
