//go:build integration

package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type delayedAuthRepo struct {
	service.APIKeyRepository
	started, release chan struct{}
	reads            atomic.Int32
}

func (r *delayedAuthRepo) GetByKeyForAuth(ctx context.Context, key string) (*service.APIKey, error) {
	got, err := r.APIKeyRepository.GetByKeyForAuth(ctx, key)
	if r.reads.Add(1) == 1 {
		close(r.started)
		select {
		case <-r.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return got, err
}

// No subscriber: exercise the gap before the first invalidation message arrives.
// Both instances use the same Redis, with independently configured local caches.
func TestDeepSeekAuthCacheRevisionAcrossInstances(t *testing.T) {
	for _, tc := range []struct {
		name          string
		l1, l2        int
		free, overlap bool
	}{
		{name: "late rate refill", l2: 60},
		{name: "late price refill", l2: 60, free: true},
		{name: "local and shared cache", l1: 60, l2: 60, overlap: true},
		{name: "local cache only", l1: 60, free: true, overlap: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			c := testEntClient(t)
			f := newDeepSeekIntegrationFixture(t)
			groups := NewGroupRepository(c, integrationDB)
			price := 8.
			g := &service.Group{Name: "auth-" + uuid.NewString(), Platform: service.PlatformDeepseek, Status: service.StatusActive,
				SubscriptionType: service.SubscriptionTypeStandard, RateMultiplier: 2, DeepSeekTools: service.DeepSeekToolsConfig{Enabled: true},
				ModelPricing: []service.ChannelModelPricing{
					{Platform: service.PlatformDeepseek, Models: []string{"deepseek-tools-search"}, BillingMode: "tool", ToolUnit: "per_1k_requests", ToolPrice: &price},
					{Platform: service.PlatformDeepseek, Models: []string{"deepseek-tools-fetch"}, BillingMode: "tool", ToolUnit: "per_1k_requests", ToolPrice: &price},
				},
			}
			f.group = g
			require.NoError(t, groups.Create(ctx, g))
			u := mustCreateUser(t, c, &service.User{Email: uuid.NewString() + "@fixture.test", Balance: 1})
			f.user = u
			repo := &delayedAuthRepo{APIKeyRepository: NewAPIKeyRepository(c, integrationDB), started: make(chan struct{}), release: make(chan struct{})}
			k := &service.APIKey{Name: "fixture", UserID: u.ID, Key: "fixture-" + uuid.NewString(), Status: service.StatusActive, GroupID: &g.ID}
			require.NoError(t, repo.Create(ctx, k))
			rates := NewUserGroupRateRepository(integrationDB)
			if tc.free {
				require.NoError(t, rates.SyncGroupRateMultipliers(ctx, g.ID, []service.GroupRateMultiplierInput{{UserID: u.ID, RateMultiplier: .375}}))
			}
			redis := testRedis(t)
			cfg := &config.Config{APIKeyAuth: config.APIKeyAuthCacheConfig{L1Size: 128, L1TTLSeconds: tc.l1, L2TTLSeconds: tc.l2, Singleflight: true}}
			newReader := func() *service.APIKeyService {
				return service.NewAPIKeyService(repo, nil, groups, nil, nil, NewAPIKeyCache(redis), cfg)
			}
			reader, peer := newReader(), newReader()
			// A quote that was fully authenticated before the edit stays frozen.
			frozen, err := service.NewAPIKeyService(repo.APIKeyRepository, nil, groups, nil, nil, nil, &config.Config{}).GetByKey(ctx, k.Key)
			require.NoError(t, err)
			beforeEdit := *frozen.Group
			previousRate := g.RateMultiplier
			if tc.free {
				previousRate = .375
			}
			require.NoError(t, beforeEdit.FreezeSmartRouteRate(u.ID, previousRate))
			require.Equal(t, &beforeEdit, frozen.Group)
			type result struct {
				key *service.APIKey
				err error
			}
			request := func(s *service.APIKeyService) <-chan result {
				ch := make(chan result, 1)
				go func() { key, err := s.GetByKey(ctx, k.Key); ch <- result{key, err} }()
				return ch
			}
			check := func(ch <-chan result, rate, unit, estimate float64) {
				t.Helper()
				select {
				case got := <-ch:
					require.NoError(t, got.err)
					require.Equal(t, u.ID, got.key.UserID)
					require.Equal(t, u.ID, got.key.User.ID)
					require.Equal(t, k.ID, got.key.ID)
					require.Equal(t, g.ID, *got.key.GroupID)
					require.Equal(t, g.ID, got.key.Group.ID)
					require.Equal(t, rate, got.key.Group.RateMultiplier)
					require.Equal(t, unit, *service.DeepSeekToolGroupPrice(got.key.Group, "search"))
					expected := *got.key.Group
					require.NoError(t, expected.FreezeSmartRouteRate(u.ID, rate))
					require.Equal(t, &expected, got.key.Group, "the request must carry the confirmed effective rate")
					cost, ok := service.DeepSeekToolEstimate(got.key.Group, &service.DeepSeekToolRequest{Operation: "search", EstimateUnits: 1})
					require.True(t, ok)
					require.Equal(t, estimate, cost)
				case <-time.After(5 * time.Second):
					t.Fatal("auth query blocked on an earlier revision")
				}
			}
			unblock := sync.OnceFunc(func() { close(repo.release) })
			defer unblock()
			old := request(reader)
			select {
			case <-repo.started:
			case <-time.After(5 * time.Second):
				t.Fatal("no initial read")
			}
			rate, unit, cost := .5, 8., .004
			if tc.free {
				rate, unit, cost = 2, 0, 0
			}
			created := g.UpdatedAt
			// Exercise both edit orders during the same blocked cold read. The
			// free-first order never offered the old base at the inherited rate.
			if tc.free && tc.overlap {
				require.NoError(t, rates.SyncGroupRateMultipliers(ctx, g.ID, nil))
			}
			g.RateMultiplier = rate
			g.ModelPricing[0].ToolPrice = &unit
			require.NoError(t, groups.Update(ctx, g))
			require.False(t, g.UpdatedAt.Equal(created))
			if tc.free && !tc.overlap {
				require.NoError(t, rates.SyncGroupRateMultipliers(ctx, g.ID, nil))
			}
			peer.InvalidateAuthCacheByGroupID(ctx, g.ID)
			if tc.overlap {
				check(request(reader), rate, unit, cost)
			}
			unblock()
			// The slow read had not yet established an effective price.
			check(old, rate, unit, cost)
			require.Equal(t, &beforeEdit, frozen.Group)
			require.Equal(t, 2., frozen.Group.RateMultiplier)
			require.Equal(t, 8., *service.DeepSeekToolGroupPrice(frozen.Group, "search"))
			check(request(reader), rate, unit, cost)
			if tc.l2 > 0 {
				before := repo.reads.Load()
				check(request(newReader()), rate, unit, cost)
				require.Equal(t, before, repo.reads.Load(), "a third reader must hit the fresh L2")
			}
			// A warm L1 must also pick up a second edit before Pub/Sub.
			g.RateMultiplier = .25
			require.NoError(t, groups.Update(ctx, g))
			disconnected, cancel := context.WithCancel(ctx)
			cancel()
			peer.InvalidateAuthCacheByKey(disconnected, k.Key)
			check(request(reader), .25, unit, unit*.25/1000)
			// Prime the replacement, then force a second committed row with
			// exactly the same timestamp and a different base price.
			check(request(reader), .25, unit, unit*.25/1000)
			_, err = integrationDB.ExecContext(ctx, `UPDATE groups SET model_pricing =
				jsonb_set(model_pricing,'{0,tool_price}','4') WHERE id=$1`, g.ID)
			require.NoError(t, err)
			check(request(reader), .25, 4, .001)
			previous := g.UpdatedAt
			g.DeepSeekTools.Enabled = false
			require.NoError(t, groups.Update(ctx, g))
			require.False(t, g.UpdatedAt.Equal(previous))
			peer.InvalidateAuthCacheByGroupID(ctx, g.ID)
			disabled, err := reader.GetByKey(ctx, k.Key)
			require.NoError(t, err)
			require.False(t, disabled.Group.DeepSeekTools.Enabled)
			previous = g.UpdatedAt
			g.DeepSeekTools.Enabled = true
			require.NoError(t, groups.Update(ctx, g))
			require.False(t, g.UpdatedAt.Equal(previous))
			peer.InvalidateAuthCacheByGroupID(ctx, g.ID)
			check(request(reader), .25, unit, unit*.25/1000)
			if tc.l2 > 0 {
				sum := sha256.Sum256([]byte(k.Key))
				digest := hex.EncodeToString(sum[:])
				cache := NewAPIKeyCache(redis)
				old, err := cache.GetAuthCache(ctx, digest)
				require.NoError(t, err)
				require.NotEmpty(t, old.Snapshot.Group.ToolRowVersion)
				old.Snapshot.Group.UpdatedAt = time.Time{}
				old.Snapshot.Group.RateMultiplier = 9
				for _, legacy := range []bool{false, true} {
					if legacy {
						old.Snapshot.Version = 34
					}
					require.NoError(t, cache.SetAuthCache(ctx, digest, old, time.Minute))
					before := repo.reads.Load()
					check(request(newReader()), .25, unit, unit*.25/1000)
					require.Greater(t, repo.reads.Load(), before, "unstamped and previous-format snapshots require a fresh binding")
				}
			}
			// The permissions used by middleware must also match the binding at
			// the quote check, even if no invalidation was delivered.
			if tc.l1 > 0 && tc.l2 > 0 {
				_, err = integrationDB.ExecContext(ctx, `UPDATE users SET restrict_public_groups=TRUE WHERE id=$1`, u.ID)
				require.NoError(t, err)
				restricted, err := reader.GetByKey(ctx, k.Key)
				require.NoError(t, err)
				require.False(t, restricted.User.CanBindGroup(g.ID, restricted.Group.IsExclusive))
				_, err = integrationDB.ExecContext(ctx, `INSERT INTO user_allowed_groups(user_id,group_id) VALUES($1,$2)`, u.ID, g.ID)
				require.NoError(t, err)
				allowed, err := reader.GetByKey(ctx, k.Key)
				require.NoError(t, err)
				require.True(t, allowed.User.CanBindGroup(g.ID, allowed.Group.IsExclusive))
				_, err = integrationDB.ExecContext(ctx, `DELETE FROM user_allowed_groups WHERE user_id=$1 AND group_id=$2`, u.ID, g.ID)
				require.NoError(t, err)
				denied, err := reader.GetByKey(ctx, k.Key)
				require.NoError(t, err)
				require.False(t, denied.User.CanBindGroup(g.ID, denied.Group.IsExclusive))
				require.True(t, allowed.User.CanBindGroup(g.ID, allowed.Group.IsExclusive))
			}
		})
	}
}
