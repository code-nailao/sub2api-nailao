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

func TestAuthCacheRevisionSeparatesInFlightReads(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		oldMissing, newMissing bool
	}{
		{name: "new group price"},
		{name: "revoked key", newMissing: true},
		{name: "old negative after creation", oldMissing: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			started, release := make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			var reads atomic.Int32
			repo := &authRepoStub{getByKeyForAuth: func(context.Context, string) (*APIKey, error) {
				if reads.Add(1) == 1 {
					close(started)
					<-release
					if tc.oldMissing {
						return nil, ErrAPIKeyNotFound
					}
					key := ratedToolsKey(2)
					key.Group.UpdatedAt = time.Now()
					return key, nil
				}
				if tc.newMissing {
					return nil, ErrAPIKeyNotFound
				}
				key := ratedToolsKey(.5)
				key.Group.UpdatedAt = time.Now()
				return key, nil
			}}
			cfg := &config.Config{APIKeyAuth: config.APIKeyAuthCacheConfig{
				L1Size: 128, L1TTLSeconds: 60, NegativeTTLSeconds: 60, Singleflight: true,
			}}
			groups := &authQuoteFixture{quote: &AuthToolQuote{RowVersion: "fixture", Current: true}}
			svc := NewAPIKeyService(repo, nil, groups, nil, nil, nil, cfg)
			t.Cleanup(svc.authCacheL1.Close)
			t.Cleanup(svc.authNegativeCacheL1.Close)
			defer unblock()
			type result struct {
				key *APIKey
				err error
			}
			get := func() <-chan result {
				ch := make(chan result, 1)
				go func() { key, err := svc.GetByKey(ctx, "local-fixture"); ch <- result{key, err} }()
				return ch
			}
			check := func(ch <-chan result, missing bool, rate float64) {
				t.Helper()
				select {
				case got := <-ch:
					if missing {
						require.ErrorIs(t, got.err, ErrAPIKeyNotFound)
						require.Nil(t, got.key)
						return
					}
					require.NoError(t, got.err)
					require.Equal(t, rate, got.key.Group.RateMultiplier)
				case <-time.After(3 * time.Second):
					t.Fatal("new request joined an older flight")
				}
			}
			old := get()
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("no initial lookup")
			}
			svc.InvalidateAuthCacheByKey(ctx, "local-fixture")
			check(get(), tc.newMissing, .5)
			unblock()
			check(old, tc.oldMissing, 2)
			svc.authCacheL1.Wait()
			svc.authNegativeCacheL1.Wait()
			check(get(), tc.newMissing, .5)
			require.EqualValues(t, 2, reads.Load(), "late result must not replace the fresh entry")
		})
	}
}

type failingAuthDelete struct{ authCacheStub }

func (*failingAuthDelete) DeleteAuthCache(context.Context, string) error {
	return errors.New("unavailable")
}

func TestAuthCacheRevisionFailedDeleteDoesNotReadOldPrice(t *testing.T) {
	ctx := t.Context()
	cache := &failingAuthDelete{}
	var reads int
	repo := &authRepoStub{getByKeyForAuth: func(context.Context, string) (*APIKey, error) {
		reads++
		k := ratedToolsKey(.5)
		k.Group.UpdatedAt = time.Now()
		return k, nil
	}}
	groups := &authQuoteFixture{quote: &AuthToolQuote{RowVersion: "fixture", Current: true}}
	svc := NewAPIKeyService(repo, nil, groups, nil, nil, cache, &config.Config{APIKeyAuth: config.APIKeyAuthCacheConfig{L2TTLSeconds: 60, Singleflight: true}})
	cache.getAuthCache = func(context.Context, string) (*APIKeyAuthCacheEntry, error) {
		return &APIKeyAuthCacheEntry{Snapshot: svc.snapshotFromAPIKey(ctx, ratedToolsKey(2))}, nil
	}
	svc.InvalidateAuthCacheByKey(ctx, "local-fixture")
	got, err := svc.GetByKey(ctx, "local-fixture")
	require.NoError(t, err)
	require.Equal(t, .5, got.Group.RateMultiplier)
	require.Equal(t, 1, reads)
}

type authQuoteFixture struct {
	GroupRepository
	quote *AuthToolQuote
	err   error
	reads int
}

func (f *authQuoteFixture) AuthToolQuote(context.Context, string, *APIKeyAuthSnapshot) (*AuthToolQuote, error) {
	f.reads++
	return f.quote, f.err
}

func TestAuthCacheRevisionPrivateRateAndAuthority(t *testing.T) {
	ctx := t.Context()
	groups := &authQuoteFixture{quote: &AuthToolQuote{RowVersion: "fixture", Current: true}}
	repo := &authRepoStub{getByKeyForAuth: func(context.Context, string) (*APIKey, error) {
		key := ratedToolsKey(.5)
		key.Group.UpdatedAt = time.Now()
		return key, nil
	}}
	svc := NewAPIKeyService(repo, nil, groups, nil, nil, nil, &config.Config{APIKeyAuth: config.APIKeyAuthCacheConfig{L1Size: 128, L1TTLSeconds: 60}})
	t.Cleanup(svc.authCacheL1.Close)
	get := func() *APIKey {
		t.Helper()
		k, err := svc.GetByKey(ctx, "auth-price-fixture")
		require.NoError(t, err)
		svc.authCacheL1.Wait()
		return k
	}
	rate := func(k *APIKey) float64 {
		return groupRateForRequest(ctx, k.UserID, k.Group.ID, k.Group, nil)
	}
	old := get()
	groups.quote.Override = deepSeekPrice(0)
	free := get()
	groups.quote.Override = deepSeekPrice(.375)
	custom := get()
	groups.quote.Override = nil
	require.Equal(t, .5, rate(get()))
	require.Equal(t, .5, rate(old))
	require.Equal(t, 0., rate(free))
	require.Equal(t, .375, rate(custom))
	require.Equal(t, .5, custom.Group.RateMultiplier)
	fallback := func(context.Context, int64, int64, float64) float64 { return 7 }
	require.Equal(t, 7., groupRateForRequest(ctx, custom.UserID+1, custom.Group.ID, custom.Group, fallback))
	require.Equal(t, 7., groupRateForRequest(ctx, custom.UserID, custom.Group.ID+1, custom.Group, fallback))
	require.EqualValues(t, 1, svc.AuthLookupMetrics().Total)
	require.Equal(t, 4, groups.reads)
	groups.err = errors.New("version not available")
	bad, err := svc.GetByKey(ctx, "auth-price-fixture")
	require.ErrorIs(t, err, groups.err)
	require.Nil(t, bad)
	groups.err = nil
	groups.quote = nil
	bad, err = svc.GetByKey(ctx, "auth-price-fixture")
	require.ErrorIs(t, err, ErrAPIKeyNotFound)
	require.Nil(t, bad)
}

type offlineAuthCache struct{ authCacheStub }

func (*offlineAuthCache) ReadAuthCache(context.Context, string, bool) (*APIKeyAuthCacheEntry, string, error) {
	return nil, "", errors.New("revision unavailable")
}

func (*offlineAuthCache) StoreAuthCacheIfCurrent(context.Context, string, string, *APIKeyAuthCacheEntry, time.Duration) (bool, error) {
	panic("no fill without an observed revision")
}

func TestAuthCacheRevisionUnavailableReadsPrimary(t *testing.T) {
	ctx := t.Context()
	calls := 0
	repo := &authRepoStub{getByKeyForAuth: func(context.Context, string) (*APIKey, error) {
		calls++
		if calls > 1 {
			return nil, ErrAPIKeyNotFound
		}
		k := ratedToolsKey(.5)
		k.Group.UpdatedAt = time.Now()
		return k, nil
	}}
	groups := &authQuoteFixture{quote: &AuthToolQuote{RowVersion: "fixture", Current: true}}
	svc := NewAPIKeyService(repo, nil, groups, nil, nil, &offlineAuthCache{}, &config.Config{APIKeyAuth: config.APIKeyAuthCacheConfig{L1Size: 64, L1TTLSeconds: 60, L2TTLSeconds: 60, Singleflight: true}})
	t.Cleanup(svc.authCacheL1.Close)
	k, err := svc.GetByKey(ctx, "fixture")
	require.NoError(t, err)
	require.Equal(t, .5, k.Group.RateMultiplier)
	svc.authCacheL1.Wait()
	_, err = svc.GetByKey(ctx, "fixture")
	require.ErrorIs(t, err, ErrAPIKeyNotFound)
	require.Equal(t, 2, calls)
}

func TestAuthCacheRevisionDoesNotFreezeSmartPrimary(t *testing.T) {
	ctx := t.Context()
	groupRepo := &authQuoteFixture{err: errors.New("must use the selected route")}
	primary := ratedToolsKey(2)
	primary.RouteGroupIDs = []int64{primary.Group.ID, primary.Group.ID + 1}
	primary.User.Status = StatusActive
	svc := NewAPIKeyService(&authRepoStub{getByKeyForAuth: func(context.Context, string) (*APIKey, error) {
		return primary, nil
	}}, nil, groupRepo, nil, nil, nil, &config.Config{})
	k, err := svc.GetByKey(ctx, "fixture")
	require.NoError(t, err)
	require.True(t, k.IsSmartRouting())
	require.Nil(t, k.Group.smartRoutePrice)
	require.Zero(t, groupRepo.reads)
	candidate := ratedToolsKey(.5).Group
	candidate.ID = primary.RouteGroupIDs[1]
	candidate.Status, candidate.Hydrated = StatusActive, true
	require.NoError(t, candidate.FreezeSmartRouteRate(k.UserID, .375))
	route, err := k.ForSmartRoute(candidate)
	require.NoError(t, err)
	require.Equal(t, .375, groupRateForRequest(ctx, k.UserID, candidate.ID, route.Group, nil))
}

func TestAuthCacheRevisionLateL2Promotion(t *testing.T) {
	ctx := t.Context()
	entered, resume := make(chan struct{}), make(chan struct{})
	cache := &authCacheStub{}
	svc := NewAPIKeyService(nil, nil, nil, nil, nil, cache, &config.Config{APIKeyAuth: config.APIKeyAuthCacheConfig{L1Size: 128, L1TTLSeconds: 60, L2TTLSeconds: 60}})
	t.Cleanup(svc.authCacheL1.Close)
	entry := func(id int64) *APIKeyAuthCacheEntry {
		return &APIKeyAuthCacheEntry{Snapshot: &APIKeyAuthSnapshot{Version: apiKeyAuthSnapshotVersion, APIKeyID: id, UserID: id, User: APIKeyAuthUserSnapshot{ID: id}}}
	}
	var reads atomic.Int32
	cache.getAuthCache = func(context.Context, string) (*APIKeyAuthCacheEntry, error) {
		if reads.Add(1) == 1 {
			close(entered)
			<-resume
			return entry(1), nil
		}
		return entry(2), nil
	}
	old := make(chan *APIKey, 1)
	go func() { k, _ := svc.GetByKey(ctx, "fixture"); old <- k }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("no cache lookup")
	}
	svc.invalidateLocalAuthCache(svc.authCacheKey("fixture"))
	fresh, err := svc.GetByKey(ctx, "fixture")
	close(resume)
	require.NoError(t, err)
	require.EqualValues(t, 2, fresh.UserID)
	require.EqualValues(t, 1, (<-old).UserID)
	svc.authCacheL1.Wait()
	got, err := svc.GetByKey(ctx, "fixture")
	require.NoError(t, err)
	require.EqualValues(t, 2, got.UserID)
	require.EqualValues(t, 2, reads.Load())
}

type authQuoteSequence struct {
	GroupRepository
	check func(*APIKeyAuthSnapshot) (*AuthToolQuote, error)
}

func (s authQuoteSequence) AuthToolQuote(_ context.Context, _ string, snap *APIKeyAuthSnapshot) (*AuthToolQuote, error) {
	return s.check(snap)
}

func TestAuthCacheRevisionColdFlightRetriesWholeQuote(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		release := make(chan struct{})
		var reads, checks atomic.Int32
		repo := &authRepoStub{getByKeyForAuth: func(context.Context, string) (*APIKey, error) {
			k := ratedToolsKey(2)
			k.Group.UpdatedAt = time.Now()
			k.Group.ModelPricing[1] = ratedTool("search", 8)
			if reads.Add(1) == 1 {
				<-release
			} else {
				k.Group.ModelPricing[1] = ratedTool("search", 0)
				k.UserID++
				k.User.ID = k.UserID
				k.Group.ID++
				k.GroupID = &k.Group.ID
			}
			return k, nil
		}}
		groups := authQuoteSequence{check: func(snap *APIKeyAuthSnapshot) (*AuthToolQuote, error) {
			n := checks.Add(1)
			if *snap.Group.ModelPricing[1].ToolPrice != 0 {
				return &AuthToolQuote{RowVersion: "new", Current: false}, nil
			}
			q := &AuthToolQuote{RowVersion: "new", Current: true}
			if n == 3 {
				q.Override = deepSeekPrice(.375)
			}
			return q, nil
		}}
		svc := NewAPIKeyService(repo, nil, groups, nil, nil, nil, &config.Config{APIKeyAuth: config.APIKeyAuthCacheConfig{Singleflight: true}})
		type result struct {
			k   *APIKey
			err error
		}
		run := func() <-chan result {
			out := make(chan result, 1)
			go func() { k, err := svc.GetByKey(ctx, "fixture"); out <- result{k, err} }()
			synctest.Wait()
			return out
		}
		first, second := run(), run()
		close(release)
		for i, out := range []<-chan result{first, second} {
			got := <-out
			require.NoError(t, got.err)
			k := got.k
			require.Equal(t, ratedToolsKey(2).UserID+1, k.UserID)
			require.Equal(t, ratedToolsKey(2).Group.ID+1, k.Group.ID)
			require.Zero(t, *DeepSeekToolGroupPrice(k.Group, "search"))
			require.Equal(t, []float64{2, .375}[i], groupRateForRequest(ctx, k.UserID, k.Group.ID, k.Group, nil))
		}
		require.EqualValues(t, 2, reads.Load(), "both callers shared the bounded full reload")
		require.EqualValues(t, 3, checks.Load(), "the follower must freeze a private quote")
	})
}

func TestAuthCacheRevisionNeverChargesUnconfirmedQuote(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cache APIKeyCache
		fault bool
	}{
		{name: "continuous edits"},
		{name: "redis offline", cache: &offlineAuthCache{}},
		{name: "authority fails during retry", fault: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			var checks, reads int
			repo := &authRepoStub{getByKeyForAuth: func(context.Context, string) (*APIKey, error) {
				reads++
				k := ratedToolsKey(2)
				k.Group.UpdatedAt = time.Now()
				return k, nil
			}}
			fault := errors.New("primary unavailable")
			groups := authQuoteSequence{check: func(*APIKeyAuthSnapshot) (*AuthToolQuote, error) {
				checks++
				if tc.fault && checks == 2 {
					return nil, fault
				}
				return &AuthToolQuote{RowVersion: "changed", Current: false, Override: deepSeekPrice(.375)}, nil
			}}
			svc := NewAPIKeyService(repo, nil, groups, nil, nil, tc.cache, &config.Config{APIKeyAuth: config.APIKeyAuthCacheConfig{L1Size: 128, L1TTLSeconds: 60, L2TTLSeconds: 60, Singleflight: true}})
			t.Cleanup(svc.authCacheL1.Close)
			got, err := svc.GetByKey(ctx, "fixture")
			require.Nil(t, got)
			if tc.fault {
				require.ErrorIs(t, err, fault)
			} else {
				require.ErrorIs(t, err, ErrAPIKeyAuthOverloaded)
			}
			require.Equal(t, 2, reads)
			require.Equal(t, 2, checks)
			svc.authCacheL1.Wait()
			_, hit := svc.authCacheL1.Get(svc.authCacheKey("fixture"))
			require.False(t, hit)
		})
	}
}
