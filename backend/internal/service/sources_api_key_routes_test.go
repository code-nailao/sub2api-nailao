//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

type routeTestGroups struct {
	GroupRepository
	groups  []Group
	batches [][]int64
	singles int
	owner   int64
	err     error
}

func (r *routeTestGroups) GetByIDsLite(ctx context.Context, ids []int64) ([]Group, error) {
	r.owner, _ = ctx.Value(ctxkey.UserID).(int64)
	r.batches = append(r.batches, slices.Clone(ids))
	return r.groups, r.err
}

func (r *routeTestGroups) GetByID(_ context.Context, id int64) (*Group, error) {
	r.singles++
	for i := range r.groups {
		if r.groups[i].ID == id {
			return &r.groups[i], nil
		}
	}
	return nil, ErrGroupNotFound
}

func routeTestGroup(id int64) Group {
	return Group{ID: id, Status: StatusActive, Hydrated: true, SubscriptionType: SubscriptionTypeStandard, Platform: PlatformOpenAI}
}

func routeTestKey() *APIKey {
	id := int64(4)
	return &APIKey{
		ID: 1, UserID: 7, Key: "fixture", Status: StatusActive, GroupID: &id, RouteGroupIDs: []int64{4, 2},
		User: &User{ID: 7, Status: StatusActive, AllowedGroups: []int64{4, 2}, RestrictPublicGroups: true},
	}
}

func TestSourcesAPIKeyRouteInput(t *testing.T) {
	primary, zero, negative := int64(4), int64(0), int64(-1)
	for _, tt := range []struct {
		name    string
		primary *int64
		ids     []int64
	}{
		{"invalid primary", &negative, nil},
		{"zero primary", &zero, []int64{4, 2}},
		{"zero candidate", nil, []int64{4, 0}},
		{"negative candidate", nil, []int64{4, -1}},
		{"duplicate", nil, []int64{4, 2, 4}},
		{"mismatched primary", &primary, []int64{2, 4}},
		{"too many", nil, []int64{1, 2, 3, 4, 5, 6, 7, 8, 9}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.Error(t, validateCreateAPIKeyRequest(CreateAPIKeyRequest{GroupID: tt.primary, GroupIDs: tt.ids}))
			require.Error(t, validateUpdateAPIKeyRequest(UpdateAPIKeyRequest{GroupID: tt.primary, GroupIDs: &tt.ids}))
		})
	}
	require.NoError(t, validateCreateAPIKeyRequest(CreateAPIKeyRequest{GroupIDs: []int64{1, 2, 3, 4, 5, 6, 7, 8}}))
	require.Error(t, validateUpdateAPIKeyRequest(UpdateAPIKeyRequest{GroupIDs: &[]int64{}}))
	require.False(t, (*APIKey)(nil).IsSmartRouting())
	require.Nil(t, (*APIKey)(nil).CandidateGroupIDs())
}

func TestSourcesAPIKeyRouteCreate(t *testing.T) {
	ctx := context.Background()
	user := routeTestKey().User
	groups := &routeTestGroups{groups: []Group{routeTestGroup(2), routeTestGroup(4)}}
	groups.groups[0].Platform = PlatformGemini
	groups.groups[0].IsExclusive = true
	repo, _ := newCreateLimitStubs()
	cache := &authCacheStub{}
	svc := NewAPIKeyService(repo, &visibilityUserRepo{user: user}, groups, nil, nil, cache, &config.Config{})
	ids := []int64{4, 2}
	key, err := svc.Create(ctx, user.ID, CreateAPIKeyRequest{GroupIDs: ids})
	require.NoError(t, err)
	require.Len(t, repo.created, 1)
	require.Equal(t, &groups.groups[1], key.Group)
	require.Equal(t, int64(4), *key.GroupID)
	require.Equal(t, [][]int64{{4, 2}}, groups.batches)
	require.Equal(t, []string{svc.authCacheKey(key.Key)}, cache.deleteAuthKeys)
	ids[0] = 99
	key.CandidateGroupIDs()[1] = 99
	require.Equal(t, []int64{4, 2}, key.RouteGroupIDs)
	require.True(t, key.IsSmartRouting())

	user.AllowedGroups = []int64{4}
	_, err = svc.Create(ctx, user.ID, CreateAPIKeyRequest{GroupIDs: []int64{4, 2}})
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	require.Len(t, repo.created, 1)
}

func TestSourcesAPIKeyRouteUpdate(t *testing.T) {
	name := "renamed"
	primary, next := int64(4), int64(2)
	for _, tt := range []struct {
		name string
		req  UpdateAPIKeyRequest
		want []int64
		bind bool
	}{
		{"name only", UpdateAPIKeyRequest{Name: &name}, []int64{4, 2}, false},
		{"legacy same primary", UpdateAPIKeyRequest{GroupID: &primary, Name: &name}, []int64{4, 2}, false},
		{"legacy switch", UpdateAPIKeyRequest{GroupID: &next}, []int64{2}, true},
		{"empty plus primary", UpdateAPIKeyRequest{GroupID: &primary, GroupIDs: &[]int64{}}, []int64{4}, true},
		{"explicit single", UpdateAPIKeyRequest{GroupIDs: &[]int64{4}}, []int64{4}, true},
		{"replace", UpdateAPIKeyRequest{GroupIDs: &[]int64{4, 6, 2}}, []int64{4, 6, 2}, true},
		{"reorder", UpdateAPIKeyRequest{GroupID: &next, GroupIDs: &[]int64{2, 4}}, []int64{2, 4}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			key := routeTestKey()
			key.User.AllowedGroups = append(key.User.AllowedGroups, 6)
			svc, repo := newUpdateFieldsAPIKeyService(key)
			svc.userRepo = &visibilityUserRepo{user: key.User}
			svc.groupRepo = &routeTestGroups{groups: []Group{routeTestGroup(2), routeTestGroup(4), routeTestGroup(6)}}
			cache := &authCacheStub{}
			svc.cache = cache
			got, err := svc.Update(context.Background(), key.ID, key.UserID, tt.req)
			require.NoError(t, err)
			require.Equal(t, tt.want, got.CandidateGroupIDs())
			require.Equal(t, tt.want[0], *got.GroupID)
			if len(tt.want) == 1 {
				require.Nil(t, got.RouteGroupIDs)
			}
			wantFields := APIKeyUpdateFields{Name: tt.req.Name != nil}
			if tt.bind {
				wantFields.GroupID, wantFields.RouteGroupIDs = true, true
				wantFields.CheckExpectedGroupID, wantFields.ExpectedGroupID = true, key.GroupID
				require.Equal(t, tt.want[0], got.Group.ID)
			}
			require.Equal(t, []APIKeyUpdateFields{wantFields}, repo.updateFields)
			require.Equal(t, []string{svc.authCacheKey(key.Key)}, cache.deleteAuthKeys)
		})
	}
}

func TestSourcesAPIKeyRouteWriteRejectsInvalidGroup(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*Group)
	}{
		{"missing", func(g *Group) { g.ID = 9 }},
		{"inactive", func(g *Group) { g.Status = StatusDisabled }},
		{"partial", func(g *Group) { g.Hydrated = false }},
		{"subscription", func(g *Group) { g.SubscriptionType = SubscriptionTypeSubscription }},
		{"unknown", func(g *Group) { g.SubscriptionType = "" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			key := routeTestKey()
			svc, repo := newUpdateFieldsAPIKeyService(key)
			other := routeTestGroup(2)
			tt.change(&other)
			svc.groupRepo = &routeTestGroups{groups: []Group{routeTestGroup(4), other}}
			svc.userRepo = &visibilityUserRepo{user: key.User}
			_, err := svc.Update(context.Background(), key.ID, key.UserID, UpdateAPIKeyRequest{GroupIDs: &key.RouteGroupIDs})
			require.ErrorIs(t, err, ErrGroupNotAllowed)
			require.Empty(t, repo.updateFields)
		})
	}
}

type routeTestSubscription struct {
	UserSubscriptionRepository
	sub *UserSubscription
}

func (r routeTestSubscription) GetActiveByUserIDAndGroupID(context.Context, int64, int64) (*UserSubscription, error) {
	return r.sub, nil
}

func TestSourcesAPIKeyRouteRebindRequiresActiveOwnerAndGroup(t *testing.T) {
	key := routeTestKey()
	svc, repo := newUpdateFieldsAPIKeyService(key)
	group := routeTestGroup(2)
	groups := &routeTestGroups{groups: []Group{group}}
	svc.groupRepo = groups
	owner := &visibilityUserRepo{user: key.User}
	svc.userRepo = owner
	rebind := func() {
		t.Helper()
		_, err := svc.Update(context.Background(), key.ID, key.UserID, UpdateAPIKeyRequest{GroupID: &group.ID})
		require.ErrorIs(t, err, ErrGroupNotAllowed)
		require.Empty(t, repo.updateFields)
	}
	owner.user = nil
	rebind()
	owner.user = &User{ID: key.UserID + 1, Status: StatusActive}
	rebind()
	owner.user = key.User
	owner.user.DeletedAt = &time.Time{}
	rebind()
	require.Nil(t, svc.snapshotFromAPIKey(context.Background(), key))
	owner.user.DeletedAt = nil
	groups.groups[0].Status = StatusDisabled
	rebind()
	groups.groups[0].Status = StatusActive
	groups.groups[0].SubscriptionType = ""
	rebind()
}

func TestSourcesAPIKeyRouteSingleSubscription(t *testing.T) {
	key := routeTestKey()
	svc, repo := newUpdateFieldsAPIKeyService(key)
	group := routeTestGroup(2)
	group.SubscriptionType = SubscriptionTypeSubscription
	svc.userRepo = &visibilityUserRepo{user: key.User}
	svc.groupRepo = &routeTestGroups{groups: []Group{routeTestGroup(4), group}}
	req := UpdateAPIKeyRequest{GroupIDs: &[]int64{2}}
	_, err := svc.Update(context.Background(), key.ID, key.UserID, req)
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	svc.userSubRepo = routeTestSubscription{sub: &UserSubscription{
		UserID: key.UserID, GroupID: 2, Status: SubscriptionStatusActive, ExpiresAt: time.Now().Add(time.Hour),
	}}
	_, err = svc.Update(context.Background(), key.ID, key.UserID, UpdateAPIKeyRequest{GroupIDs: &[]int64{2, 4}})
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	got, err := svc.Update(context.Background(), key.ID, key.UserID, req)
	require.NoError(t, err)
	require.Equal(t, int64(2), *got.GroupID)
	require.Nil(t, got.RouteGroupIDs)
	require.Len(t, repo.updateFields, 1)
}

func TestSmartRouteGroupsUsesCurrentPermissionsAndGroupPolicies(t *testing.T) {
	key := routeTestKey()
	key.RouteGroupIDs = []int64{4, 2, 8, 9, 5, 6, 7, 3}
	key.Group = &Group{ID: 4, RateMultiplier: 99}
	key.User.AllowedGroups = []int64{2, 4, 9, 5, 6, 7, 3}
	groups := &routeTestGroups{groups: []Group{
		routeTestGroup(2), routeTestGroup(3), routeTestGroup(4), routeTestGroup(5),
		routeTestGroup(6), routeTestGroup(7), routeTestGroup(8), routeTestGroup(12),
	}}
	groups.groups[0].IsExclusive = true
	groups.groups[0].Platform = PlatformGemini
	groups.groups[2].RateMultiplier = 3
	groups.groups[2].DisableNonStreaming = true
	groups.groups[3].SubscriptionType = SubscriptionTypeSubscription
	groups.groups[4].Status = StatusDisabled
	groups.groups[5].Hydrated = false
	svc := &APIKeyService{groupRepo: groups}
	got, err := svc.SmartRouteGroups(context.Background(), key)
	require.NoError(t, err)
	require.Equal(t, []*Group{&groups.groups[2], &groups.groups[0], &groups.groups[1]}, got)
	require.Equal(t, [][]int64{key.RouteGroupIDs}, groups.batches)
	require.Zero(t, groups.singles)
	require.Equal(t, key.UserID, groups.owner)

	key.User.AllowedGroups = []int64{3}
	got, err = svc.SmartRouteGroups(context.Background(), key)
	require.NoError(t, err)
	require.Equal(t, []*Group{&groups.groups[1]}, got)
	require.Len(t, groups.batches, 2)
	key.User.RestrictPublicGroups = false
	got, err = svc.SmartRouteGroups(context.Background(), key)
	require.NoError(t, err)
	require.Equal(t, []*Group{&groups.groups[2], &groups.groups[6], &groups.groups[1]}, got)
}

func TestSmartRouteGroupsFailsClosed(t *testing.T) {
	ctx := context.Background()
	repo := &routeTestGroups{groups: []Group{routeTestGroup(4), routeTestGroup(2)}}
	svc := &APIKeyService{groupRepo: repo}
	for _, change := range []func(*APIKey){
		func(k *APIKey) { k.User = nil },
		func(k *APIKey) { k.User.ID++ },
		func(k *APIKey) { k.User.Status = StatusDisabled },
		func(k *APIKey) { k.User.DeletedAt = &time.Time{} },
		func(k *APIKey) { k.GroupID = nil },
		func(k *APIKey) { *k.GroupID = 2 },
		func(k *APIKey) { k.RouteGroupIDs = []int64{4, 4} },
		func(k *APIKey) { k.RouteGroupIDs = nil },
	} {
		key := routeTestKey()
		change(key)
		got, err := svc.SmartRouteGroups(ctx, key)
		require.ErrorIs(t, err, ErrGroupNotAllowed)
		require.Nil(t, got)
	}
	_, err := svc.SmartRouteGroups(context.WithValue(ctx, ctxkey.UserID, int64(10)), routeTestKey())
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	require.Empty(t, repo.batches)
	key := routeTestKey()
	key.User.AllowedGroups = nil
	got, err := svc.SmartRouteGroups(ctx, key)
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	require.Nil(t, got)
	repo.err = errors.New("unavailable")
	got, err = svc.SmartRouteGroups(ctx, routeTestKey())
	require.ErrorIs(t, err, repo.err)
	require.Nil(t, got)
}

func TestSourcesAPIKeyRouteAuthSnapshot(t *testing.T) {
	ctx := context.Background()
	key := routeTestKey()
	svc := &APIKeyService{}
	snap := svc.snapshotFromAPIKey(ctx, key)
	key.RouteGroupIDs[1], *key.GroupID, key.User.AllowedGroups[0] = 99, 99, 99
	raw, err := json.Marshal(snap)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"route_group_ids":[4,2]`)
	var decoded APIKeyAuthSnapshot
	require.NoError(t, json.Unmarshal(raw, &decoded))
	entry := &APIKeyAuthCacheEntry{Snapshot: &decoded}
	got, used, err := svc.applyAuthCacheEntry(key.Key, entry)
	require.NoError(t, err)
	require.True(t, used)
	require.True(t, got.IsSmartRouting())
	require.True(t, got.User.RestrictPublicGroups)
	got.RouteGroupIDs[0], *got.GroupID, got.User.AllowedGroups[1] = 99, 99, 99
	second, used, err := svc.applyAuthCacheEntry(key.Key, entry)
	require.NoError(t, err)
	require.True(t, used)
	require.Equal(t, []int64{4, 2}, second.RouteGroupIDs)
	require.Equal(t, int64(4), *second.GroupID)
	require.Equal(t, []int64{4, 2}, second.User.AllowedGroups)

	decoded.RouteGroupIDs = []int64{2, 4}
	_, used, err = svc.applyAuthCacheEntry(key.Key, entry)
	require.True(t, used)
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	decoded.Version = 31
	decoded.RouteGroupIDs = nil
	_, used, err = svc.applyAuthCacheEntry(key.Key, entry)
	require.NoError(t, err)
	require.False(t, used)
}

// The cached primary may be disabled or have lost its grant. A later deletion
// must still stop dispatch even if the old snapshot contains both route IDs.
func TestSourcesAPIKeyRouteCachedPrimary(t *testing.T) {
	ctx := context.Background()
	key := routeTestKey()
	primary := routeTestGroup(4)
	primary.IsExclusive = true
	primary.Status = "inactive"
	primary.RequestSpeedSelectionEnabled = true
	tier := RequestSpeedUltrafast
	key.RequestSpeedTier = &tier
	key.Group = &primary
	other := routeTestGroup(2)
	other.RequestSpeedSelectionEnabled = true
	other.DefaultRequestSpeedTier = RequestSpeedFast
	groups := &routeTestGroups{groups: []Group{other, primary}}
	loads := 0
	repo := &authRepoStub{
		getByKeyForAuth: func(context.Context, string) (*APIKey, error) {
			loads++
			return key, nil
		},
		listKeysByUserID: func(_ context.Context, userID int64) ([]string, error) {
			require.Equal(t, key.UserID, userID)
			return []string{key.Key}, nil
		},
	}
	cache := &authCacheStub{}
	svc := NewAPIKeyService(repo, nil, groups, nil, nil, cache, &config.Config{
		APIKeyAuth: config.APIKeyAuthCacheConfig{L1Size: 100, L1TTLSeconds: 60, L2TTLSeconds: 60},
	})
	require.NotNil(t, svc.authCacheL1)
	t.Cleanup(svc.authCacheL1.Close)
	load := func() *APIKey {
		t.Helper()
		got, err := svc.GetByKey(ctx, key.Key)
		require.NoError(t, err)
		svc.authCacheL1.Wait()
		require.True(t, got.IsSmartRouting())
		require.Equal(t, int64(4), *got.GroupID)
		require.Equal(t, RequestSpeedUltrafast, *got.RequestSpeedTier)
		return got
	}

	// Mutating a request copy must not change the next request's speed.
	first := load()
	*first.RequestSpeedTier = RequestSpeedFast
	cached := load()
	require.Equal(t, 1, loads)
	got, err := svc.SmartRouteGroups(ctx, cached)
	require.NoError(t, err)
	require.Equal(t, []*Group{&other}, got)

	groups.groups[1].Status = StatusActive
	primary.Status = StatusActive
	got, err = svc.SmartRouteGroups(ctx, cached)
	require.NoError(t, err)
	require.Equal(t, []*Group{&primary, &other}, got)
	key.User.AllowedGroups = []int64{2}
	svc.InvalidateAuthCacheByUserID(ctx, key.UserID)
	require.Equal(t, []string{svc.authCacheKey(key.Key)}, cache.deleteAuthKeys)
	reloaded := load()
	require.Equal(t, 2, loads)
	got, err = svc.SmartRouteGroups(ctx, reloaded)
	require.NoError(t, err)
	require.Equal(t, []*Group{&other}, got)
	require.Equal(t, RequestSpeedUltrafast, *reloaded.RequestSpeedTier)
	routed, err := reloaded.ForSmartRoute(got[0])
	require.NoError(t, err)
	speed, err := ResolveAPIKeyRequestSpeed(routed)
	require.NoError(t, err)
	require.Equal(t, RequestSpeedFast, speed)
	require.Equal(t, RequestSpeedUltrafast, *reloaded.RequestSpeedTier)

	groups.groups[1].Status = "deleted"
	got, err = svc.SmartRouteGroups(ctx, reloaded)
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	require.Nil(t, got)
	// The batch reader marks an existing but unavailable primary without
	// returning privileged policy or pricing data.
	groups.groups[1] = Group{ID: 4, Status: StatusDisabled, Platform: PlatformOpenAI, Hydrated: true}
	got, err = svc.SmartRouteGroups(ctx, cached)
	require.NoError(t, err)
	require.Equal(t, []*Group{&other}, got)
	groups.groups = groups.groups[:1]
	got, err = svc.SmartRouteGroups(ctx, reloaded)
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	require.Nil(t, got)
}

type toolPrimaryReaderStub struct {
	GroupRepository
	primary int64
	price   float64
	rate    float64
	checks  int
}

func (r *toolPrimaryReaderStub) GetSmartToolPrimary(_ context.Context, k *APIKey, _ string) (*Group, error) {
	r.checks++
	if *k.GroupID != r.primary {
		return nil, nil
	}
	g := ratedToolsKey(.75).Group
	g.ID, g.Status, g.Hydrated = r.primary, StatusActive, true
	g.ModelPricing[1] = ratedTool("search", r.price)
	return g, g.FreezeSmartRouteRate(k.UserID, r.rate)
}

func TestSmartToolPrimaryFreezesOneQuote(t *testing.T) {
	ctx := t.Context()
	cached := routeTestKey()
	groups := &toolPrimaryReaderStub{primary: 2, price: 4, rate: .375}
	loads := 0
	keys := &authRepoStub{getByKeyForAuth: func(context.Context, string) (*APIKey, error) {
		loads++
		k := routeTestKey()
		k.RouteGroupIDs = []int64{2, 4}
		k.GroupID = &k.RouteGroupIDs[0]
		return k, nil
	}}
	svc := NewAPIKeyService(keys, nil, groups, nil, nil, nil, nil)
	frozen, err := svc.SmartToolPrimary(ctx, cached)
	require.NoError(t, err)
	require.Equal(t, 1, loads)
	require.Equal(t, 2, groups.checks)
	require.Equal(t, int64(2), frozen.SmartRoutePrimaryID)
	require.Equal(t, int64(4), *cached.GroupID)
	check := func(key *APIKey, amount float64) {
		t.Helper()
		rate := (&OpenAIGatewayService{}).deepSeekToolRate(ctx, key)
		estimate, ok := deepSeekToolEstimate(key.Group, &DeepSeekToolRequest{Operation: "search", EstimateUnits: 1}, rate)
		require.True(t, ok)
		require.Equal(t, amount, estimate)
	}
	groups.price, groups.rate = 0, .75
	fresh, err := svc.SmartToolPrimary(ctx, cached)
	require.NoError(t, err)
	check(fresh, 0)
	check(frozen, .0015)
	groups.price, groups.rate = 4, 0
	free, err := svc.SmartToolPrimary(ctx, cached)
	require.NoError(t, err)
	check(free, 0)
	groups.rate = .75
	regular, err := svc.SmartToolPrimary(ctx, cached)
	require.NoError(t, err)
	check(regular, .003)
	check(frozen, .0015)
}

func TestSmartToolPrimaryRejectsUnconfirmedReload(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail bool
	}{
		{"rebound again before the quote", false},
		{"lookup failed", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			groups := &toolPrimaryReaderStub{primary: 2}
			loads := 0
			keys := &authRepoStub{getByKeyForAuth: func(context.Context, string) (*APIKey, error) {
				loads++
				if tc.fail {
					return nil, errors.New("lookup failed")
				}
				k := routeTestKey()
				k.RouteGroupIDs = []int64{2, 4}
				k.GroupID = &k.RouteGroupIDs[0]
				groups.primary = 4
				return k, nil
			}}
			svc := NewAPIKeyService(keys, nil, groups, nil, nil, nil, nil)
			got, err := svc.SmartToolPrimary(t.Context(), routeTestKey())
			require.Error(t, err)
			require.Nil(t, got)
			require.Equal(t, 1, loads)
			if tc.fail {
				require.ErrorContains(t, err, "lookup failed")
				require.Equal(t, 1, groups.checks)
			} else {
				require.ErrorIs(t, err, ErrGroupNotAllowed)
				require.Equal(t, 2, groups.checks)
			}
		})
	}
}
