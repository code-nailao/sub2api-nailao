//go:build integration

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestGroupRatePrecisionPersistenceAndAtomicity(t *testing.T) {
	ctx := t.Context()
	c := testEntClient(t)
	fixture := newDeepSeekIntegrationFixture(t)
	g := &service.Group{Name: "precision-" + uuid.NewString(), Platform: service.PlatformDeepseek, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard, RateMultiplier: .3333}
	fixture.group = g
	require.NoError(t, NewGroupRepository(c, integrationDB).Create(ctx, g))
	u := mustCreateUser(t, c, &service.User{Email: uuid.NewString() + "@fixture.test", Username: "before"})
	fixture.user = u
	users := newUserRepositoryWithSQL(c, integrationDB)
	rates := NewUserGroupRateRepository(integrationDB)
	rpm := 7
	require.NoError(t, rates.SyncGroupRPMOverrides(ctx, g.ID, []service.GroupRPMOverrideInput{{UserID: u.ID, RPMOverride: &rpm}}))
	check := func(want *float64) {
		got, err := rates.GetByUserAndGroup(ctx, u.ID, g.ID)
		require.NoError(t, err)
		require.Equal(t, want, got)
		override, err := rates.GetRPMOverrideByUserAndGroup(ctx, u.ID, g.ID)
		require.NoError(t, err)
		require.Equal(t, &rpm, override)
	}
	for _, v := range []float64{.0001, .3333, .375, 999999.9999} {
		require.NoError(t, rates.SyncUserGroupRates(ctx, u.ID, map[int64]*float64{g.ID: &v}))
		check(&v)
		require.NoError(t, rates.SyncGroupRateMultipliers(ctx, g.ID, []service.GroupRateMultiplierInput{{UserID: u.ID, RateMultiplier: v}}))
		check(&v)
	}
	v := .375
	require.NoError(t, rates.SyncUserGroupRates(ctx, u.ID, map[int64]*float64{g.ID: &v}))
	bad := .00001
	require.Error(t, rates.SyncGroupRateMultipliers(ctx, g.ID, []service.GroupRateMultiplierInput{{UserID: u.ID, RateMultiplier: 1}, {UserID: u.ID, RateMultiplier: bad}}))
	check(&v)
	u.Username = "after"
	u.AllowedGroups = []int64{g.ID}
	fields := service.UserUpdateFields{Username: true, AllowedGroups: true}
	// A missing group causes a real FK failure after the profile, grants
	// and first clear. All three operations must roll back.
	err := users.UpdateWithGroupRates(ctx, u, fields, map[int64]*float64{g.ID: nil, -1: &v})
	require.Error(t, err)
	check(&v)
	got, err := users.GetByID(ctx, u.ID)
	require.NoError(t, err)
	require.Equal(t, "before", got.Username)
	require.Empty(t, got.AllowedGroups)
	require.NoError(t, users.UpdateWithGroupRates(ctx, u, fields, map[int64]*float64{g.ID: nil}))
	check(nil)
	got, err = users.GetByID(ctx, u.ID)
	require.NoError(t, err)
	require.Equal(t, "after", got.Username)
	require.Equal(t, []int64{g.ID}, got.AllowedGroups)
	_, err = integrationDB.ExecContext(ctx, "UPDATE user_group_rate_multipliers SET rate_multiplier=0 WHERE user_id=$1 AND group_id=$2", u.ID, g.ID)
	require.NoError(t, err)
	require.NoError(t, rates.SyncGroupRateMultipliers(ctx, g.ID, []service.GroupRateMultiplierInput{{UserID: u.ID, KeepExisting: true}}))
	check(new(float64))
	require.NoError(t, rates.SyncGroupRateMultipliers(ctx, g.ID, nil))
	check(nil)
	require.NoError(t, rates.SyncGroupRateMultipliers(ctx, g.ID, []service.GroupRateMultiplierInput{{UserID: u.ID, KeepExisting: true}}))
	check(nil)
}
