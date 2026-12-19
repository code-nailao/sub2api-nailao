//go:build unit

package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type wsRouteKeyRepo struct {
	service.APIKeyRepository
	key *service.APIKey
	err error
}

func (r *wsRouteKeyRepo) GetByID(context.Context, int64) (*service.APIKey, error) {
	if r.err != nil {
		return nil, r.err
	}
	copyKey := *r.key
	return &copyKey, nil
}

type wsRouteGroups struct {
	service.GroupRepository
	list []service.Group
}

func (r *wsRouteGroups) GetByIDsLite(_ context.Context, _ []int64) ([]service.Group, error) {
	return slices.Clone(r.list), nil
}

func wsRouteFixture(t *testing.T) (*gin.Context, *service.APIKeyService, *wsRouteKeyRepo, *wsRouteGroups, *service.APIKey) {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
	groups := &wsRouteGroups{}
	for _, id := range []int64{1, 2, 3} {
		groups.list = append(groups.list, service.Group{ID: id, Status: service.StatusActive,
			Hydrated: true, Platform: service.PlatformOpenAI, SubscriptionType: service.SubscriptionTypeStandard})
	}
	user := &service.User{ID: 7, Status: service.StatusActive, Concurrency: 2, RestrictPublicGroups: true, AllowedGroups: []int64{1, 2, 3}}
	primary := groups.list[0]
	row := &service.APIKey{ID: 9, UserID: user.ID, Key: "fixture-client", User: user, Status: service.StatusActive,
		GroupID: &primary.ID, Group: &primary, RouteGroupIDs: []int64{1, 2, 3}}
	repo := &wsRouteKeyRepo{key: row}
	keys := service.NewAPIKeyService(repo, nil, groups, nil, nil, nil, &config.Config{})
	backup := groups.list[1]
	conn, err := row.ForSmartRoute(&backup)
	require.NoError(t, err)
	ctx := context.WithValue(c.Request.Context(), ctxkey.Group, conn.Group)
	c.Request = c.Request.WithContext(context.WithValue(ctx, ctxkey.UserID, conn.UserID))
	return c, keys, repo, groups, conn
}

func TestSmartWebSocketFirstFrameUsesFreshBinding(t *testing.T) {
	c, keys, repo, groups, _ := wsRouteFixture(t)
	original := *repo.key
	handshake, err := original.ForSmartRoute(original.Group)
	require.NoError(t, err)
	c.Request = c.Request.WithContext(service.WithRequestSpeed(c.Request.Context(), 1, service.RequestSpeedFast))
	repo.key.RouteGroupIDs = []int64{1, 3}
	groups.list[2].RequestSpeedSelectionEnabled = true
	groups.list[2].DefaultRequestSpeedTier = service.RequestSpeedUltrafast
	calls := 0
	c.Set(smartWSKeyContext, smartWSKey{&original, keys, func(c *gin.Context, key *service.APIKey, frame []byte) (*service.APIKey, func(), error) {
		calls++
		require.Equal(t, []int64{1, 3}, key.RouteGroupIDs)
		allowed, err := keys.SmartRouteGroups(c.Request.Context(), key)
		require.NoError(t, err)
		require.Len(t, allowed, 2)
		routed, err := key.ForSmartRoute(allowed[1])
		return routed, nil, err
	}})
	got, _, err := PickSmartWebSocketKey(c, handshake, []byte("first"))
	require.NoError(t, err)
	require.Equal(t, int64(3), *got.GroupID)
	require.Equal(t, int64(1), got.SmartRoutePrimaryID)
	require.Equal(t, int64(1), *handshake.GroupID)
	ctx := c.Request.Context()
	require.Same(t, got.Group, ctx.Value(ctxkey.Group))
	auth, ok := GetAPIKeyFromContext(c)
	require.True(t, ok)
	require.Same(t, got, auth)
	require.Equal(t, service.RequestSpeedUltrafast, service.RequestSpeedFromContext(ctx))
	require.Equal(t, int64(3), service.RequestSpeedGroupIDFromContext(ctx))
	require.Nil(t, service.ValidateRequestSpeedConfiguration(ctx))
	groups.list[2].RateMultiplier = 3
	next, err := RefreshSmartWebSocketKey(ctx, c, keys, got)
	require.NoError(t, err)
	require.Equal(t, 3.0, next.Group.RateMultiplier)
	require.Zero(t, got.Group.RateMultiplier)
	groups.list[2].DefaultRequestSpeedTier = service.RequestSpeedFast
	_, err = RefreshSmartWebSocketKey(ctx, c, keys, got)
	require.ErrorIs(t, err, service.ErrRequestSpeedInvalid)
	require.Equal(t, 1, calls)
}

func TestSmartWebSocketRefreshDeniesStaleAuthorization(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*service.APIKey, *service.Group)
	}{
		{"disabled key", func(k *service.APIKey, _ *service.Group) { k.Status = service.StatusAPIKeyDisabled }},
		{"expired", func(k *service.APIKey, _ *service.Group) { past := time.Now().Add(-time.Hour); k.ExpiresAt = &past }},
		{"exhausted", func(k *service.APIKey, _ *service.Group) { k.Quota, k.QuotaUsed = 1, 1 }},
		{"credential replaced", func(k *service.APIKey, _ *service.Group) { k.Key = "replacement" }},
		{"owner changed", func(k *service.APIKey, _ *service.Group) { k.UserID++ }},
		{"inactive owner", func(k *service.APIKey, _ *service.Group) { k.User.Status = service.StatusDisabled }},
		{"ip policy", func(k *service.APIKey, _ *service.Group) { k.IPWhitelist = []string{"192.0.2.99"} }},
		{"primary changed", func(k *service.APIKey, _ *service.Group) {
			k.GroupID = &k.RouteGroupIDs[2]
			k.RouteGroupIDs = []int64{3, 2}
		}},
		{"single group", func(k *service.APIKey, _ *service.Group) { k.RouteGroupIDs = nil }},
		{"removed candidate", func(k *service.APIKey, _ *service.Group) { k.RouteGroupIDs = []int64{1, 3} }},
		{"revoked grant", func(k *service.APIKey, _ *service.Group) { k.User.AllowedGroups = []int64{1, 3} }},
		{"disabled group", func(_ *service.APIKey, g *service.Group) { g.Status = service.StatusDisabled }},
		{"changed platform", func(_ *service.APIKey, g *service.Group) { g.Platform = service.PlatformGrok }},
		{"subscription", func(_ *service.APIKey, g *service.Group) { g.SubscriptionType = service.SubscriptionTypeSubscription }},
		{"HTTP only", func(_ *service.APIKey, g *service.Group) { g.UpstreamRejectionBillingEnabled = true }},
		{"client restriction", func(_ *service.APIKey, g *service.Group) { g.ClaudeCodeOnly = true }},
		{"speed enabled", func(_ *service.APIKey, g *service.Group) { g.RequestSpeedSelectionEnabled = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, keys, repo, groups, conn := wsRouteFixture(t)
			tc.edit(repo.key, &groups.list[1])
			got, err := RefreshSmartWebSocketKey(c.Request.Context(), c, keys, conn)
			require.Error(t, err)
			require.Nil(t, got)
			require.Equal(t, int64(2), *conn.GroupID)
			require.Equal(t, service.StatusActive, conn.User.Status)
		})
	}
}

func TestSmartWebSocketLookupFailureAndOrdinaryKey(t *testing.T) {
	c, keys, repo, _, conn := wsRouteFixture(t)
	plain := *conn
	plain.SmartRoutePrimaryID = 0
	got, finish, err := PickSmartWebSocketKey(c, &plain, nil)
	require.NoError(t, err)
	require.Nil(t, finish)
	require.Same(t, &plain, got)
	repo.err = errors.New("unavailable")
	c.Set(smartWSKeyContext, smartWSKey{repo.key, keys, func(*gin.Context, *service.APIKey, []byte) (*service.APIKey, func(), error) {
		t.Fatal("must not select with a stale configuration")
		return nil, nil, nil
	}})
	_, _, err = PickSmartWebSocketKey(c, conn, []byte("first"))
	require.ErrorIs(t, err, repo.err)
	_, err = RefreshSmartWebSocketKey(c.Request.Context(), c, keys, conn)
	require.ErrorIs(t, err, repo.err)
}
