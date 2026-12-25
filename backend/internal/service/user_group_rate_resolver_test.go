package service

import (
	"context"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	gocache "github.com/patrickmn/go-cache"
	"github.com/stretchr/testify/require"
)

type userGroupRateResolverRepoStub struct {
	UserGroupRateRepository

	rate  *float64
	err   error
	calls int
}

func (s *userGroupRateResolverRepoStub) GetByUserAndGroup(ctx context.Context, userID, groupID int64) (*float64, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return s.rate, nil
}

func TestNewUserGroupRateResolver_Defaults(t *testing.T) {
	resolver := newUserGroupRateResolver(nil, nil, 0, nil, "")

	require.NotNil(t, resolver)
	require.NotNil(t, resolver.cache)
	require.Equal(t, defaultUserGroupRateCacheTTL, resolver.cacheTTL)
	require.NotNil(t, resolver.sf)
	require.Equal(t, "service.gateway", resolver.logComponent)
}

func TestUserGroupRateResolverResolve_FallbackForNilResolverAndInvalidIDs(t *testing.T) {
	var nilResolver *userGroupRateResolver
	require.Equal(t, 1.4, nilResolver.Resolve(context.Background(), 101, 202, 1.4))

	resolver := newUserGroupRateResolver(nil, nil, time.Second, nil, "service.test")
	require.Equal(t, 1.4, resolver.Resolve(context.Background(), 0, 202, 1.4))
	require.Equal(t, 1.4, resolver.Resolve(context.Background(), 101, 0, 1.4))
}

func TestUserGroupRateResolverResolve_InvalidCacheEntryLoadsRepoAndCaches(t *testing.T) {
	resetGatewayHotpathStatsForTest()

	rate := 1.7
	repo := &userGroupRateResolverRepoStub{rate: &rate}
	cache := gocache.New(time.Minute, time.Minute)
	cache.Set("101:202", "bad-cache", time.Minute)
	resolver := newUserGroupRateResolver(repo, cache, time.Minute, nil, "service.test")

	got := resolver.Resolve(context.Background(), 101, 202, 1.2)
	require.Equal(t, rate, got)
	require.Equal(t, 1, repo.calls)

	cached, ok := cache.Get("101:202")
	require.True(t, ok)
	require.Equal(t, rate, cached)

	hit, miss, load, _, fallback := GatewayUserGroupRateCacheStats()
	require.Equal(t, int64(0), hit)
	require.Equal(t, int64(1), miss)
	require.Equal(t, int64(1), load)
	require.Equal(t, int64(0), fallback)
}

func TestGatewayServiceGetUserGroupRateMultiplier_FallbacksAndUsesExistingResolver(t *testing.T) {
	var nilSvc *GatewayService
	require.Equal(t, 1.3, nilSvc.getUserGroupRateMultiplier(context.Background(), 101, 202, 1.3))

	rate := 1.9
	repo := &userGroupRateResolverRepoStub{rate: &rate}
	resolver := newUserGroupRateResolver(repo, nil, time.Minute, nil, "service.gateway")
	svc := &GatewayService{userGroupRateResolver: resolver}

	got := svc.getUserGroupRateMultiplier(context.Background(), 101, 202, 1.2)
	require.Equal(t, rate, got)
	require.Equal(t, 1, repo.calls)
}

func TestUserGroupRateConcurrentDefaults(t *testing.T) {
	resetGatewayHotpathStatsForTest()
	wait := make(chan struct{})
	repo := &userGroupRateRepoHotpathStub{wait: wait}
	resolver := newUserGroupRateResolver(repo, nil, time.Minute, nil, "test")
	first, second := make(chan float64, 1), make(chan float64, 1)
	go func() { first <- resolver.Resolve(t.Context(), 11, 9, 2) }()
	require.Eventually(t, func() bool { return repo.calls.Load() == 1 }, time.Second, time.Millisecond)
	go func() { second <- resolver.Resolve(t.Context(), 11, 9, .5) }()
	require.Eventually(t, func() bool { _, miss, _, _, _ := GatewayUserGroupRateCacheStats(); return miss >= 2 }, time.Second, time.Millisecond)
	close(wait)
	require.Equal(t, 2., <-first)
	require.Equal(t, .5, <-second)
	require.Equal(t, .75, resolver.Resolve(t.Context(), 11, 9, .75))
	require.Equal(t, int64(1), repo.calls.Load())
}

type rateEditRepo struct {
	UserGroupRateCacheVersions
	userGroupRateResolverRepoStub
}

func (r *rateEditRepo) SyncGroupRateMultipliers(_ context.Context, _ int64, entries []GroupRateMultiplierInput) error {
	r.rate = nil
	if len(entries) > 0 {
		r.rate = &entries[0].RateMultiplier
	}
	return nil
}
func (r *rateEditRepo) DeleteByGroupID(context.Context, int64) error { r.rate = nil; return nil }
func (r *rateEditRepo) SyncUserGroupRates(_ context.Context, _ int64, rates map[int64]*float64) error {
	r.rate = rates[9]
	return nil
}

type rateUserRepo struct{ UserRepository }

func (*rateUserRepo) GetByID(_ context.Context, id int64) (*User, error)    { return &User{ID: id}, nil }
func (*rateUserRepo) Update(context.Context, *User, UserUpdateFields) error { return nil }

type ratePublisher struct {
	APIKeyCache
	message string
}

func (p *ratePublisher) PublishAuthCacheInvalidation(_ context.Context, message string) error {
	p.message = message
	return nil
}

func TestUserGroupRateEditsInvalidateOverrides(t *testing.T) {
	ctx := t.Context()
	local, peer := &rateEditRepo{}, &rateEditRepo{}
	publish := &ratePublisher{}
	admin := &adminServiceImpl{userGroupRateRepo: local, userRepo: &rateUserRepo{}, authCacheInvalidator: &APIKeyService{cache: publish}}
	receiver := &APIKeyService{userGroupRateRepo: peer}
	a := newUserGroupRateResolver(local, nil, time.Minute, nil, "test")
	b := newUserGroupRateResolver(local, nil, time.Minute, nil, "test")
	c := newUserGroupRateResolver(peer, nil, time.Minute, nil, "test")
	check := func(want float64) {
		for _, r := range []*userGroupRateResolver{a, b, c} {
			require.Equal(t, want, r.Resolve(ctx, 11, 9, 2))
		}
	}
	broadcast := func() {
		peer.rate = local.rate
		require.True(t, receiver.receiveRateInvalidation(publish.message))
		publish.message = ""
	}
	existingZero := 0.0
	local.rate = &existingZero
	peer.rate = local.rate
	check(0)
	require.Equal(t, 400, infraerrors.Code(admin.BatchSetGroupRateMultipliers(ctx, 9, []GroupRateMultiplierInput{{UserID: 11, RateMultiplier: 0}})))
	requestedZero := 0.0
	_, err := admin.UpdateUser(ctx, 11, &UpdateUserInput{GroupRates: map[int64]*float64{9: &requestedZero}})
	require.Equal(t, 400, infraerrors.Code(err))
	require.Empty(t, publish.message)
	require.NoError(t, admin.BatchSetGroupRateMultipliers(ctx, 9, []GroupRateMultiplierInput{{UserID: 11, RateMultiplier: .375}}))
	broadcast()
	check(.375)
	require.NoError(t, admin.ClearGroupRateMultipliers(ctx, 9))
	broadcast()
	check(2)
	half := 0.5
	for _, rate := range []*float64{&half, nil} {
		_, err := admin.UpdateUser(ctx, 11, &UpdateUserInput{GroupRates: map[int64]*float64{9: rate}})
		require.NoError(t, err)
		broadcast()
		if rate != nil {
			check(.5)
		} else {
			check(2)
		}
	}
	require.False(t, receiver.receiveRateInvalidation("ordinary-auth-invalidation"))
}
