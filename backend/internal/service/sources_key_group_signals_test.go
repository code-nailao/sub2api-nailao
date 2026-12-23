//go:build unit

package service

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type keyGroupSignalReaderStub struct {
	visibilityGroupRepo
	changes map[int64]GroupRateChange
	err     error
	calls   int
	user    int64
	ids     []int64
	since   time.Time
}

func (r *keyGroupSignalReaderStub) LatestGroupRateChanges(_ context.Context, userID int64, ids []int64, since time.Time) (map[int64]GroupRateChange, error) {
	r.calls++
	r.user, r.ids, r.since = userID, ids, since
	return r.changes, r.err
}

func TestKeyGroupSignalsEligibilityAndAge(t *testing.T) {
	now := time.Date(2025, 2, 1, 0, 0, 0, 0, time.UTC)
	normal := Group{ID: 1, SubscriptionType: SubscriptionTypeStandard, Status: StatusActive, CreatedAt: now.Add(-72 * time.Hour), RateMultiplier: 0.1234}
	reader := &keyGroupSignalReaderStub{changes: map[int64]GroupRateChange{}}
	svc := &APIKeyService{groupRepo: reader}
	read := func(g Group, from, to float64, at time.Time) KeyGroupSignal {
		reader.changes[g.ID] = GroupRateChange{PreviousRate: from, CurrentRate: to, ChangedAt: at}
		return svc.keyGroupSignals(context.Background(), 5, []Group{g}, now)[g.ID]
	}
	t.Run("changes", func(t *testing.T) {
		for _, c := range []struct {
			from, to float64
			at       time.Time
		}{
			{0.1235, 0.1234, now.Add(-48*time.Hour + time.Microsecond)},
			{0, 0.1234, now}, {0.1234, 0, now},
		} {
			g := normal
			g.RateMultiplier = c.to
			result := read(g, c.from, c.to, c.at)
			require.Equal(t, &GroupRateChange{PreviousRate: c.from, CurrentRate: c.to, ChangedAt: c.at}, result.RecentRateChange)
			require.False(t, result.IsNew)
		}
		for _, c := range []struct {
			from, to float64
			at       time.Time
		}{
			{0.1235, 0.1234, now.Add(-48 * time.Hour)}, {1, 0.1234, now.Add(time.Microsecond)},
			{0.1234, 0.1234, now}, {1, 0.1235, now}, {-1, 0.1234, now},
			{math.NaN(), 0.1234, now}, {math.Inf(1), 0.1234, now}, {1, 0.1234, time.Time{}},
		} {
			require.Empty(t, read(normal, c.from, c.to, c.at))
		}
	})
	t.Run("launch only from real creation, change takes priority", func(t *testing.T) {
		g := normal
		g.UpdatedAt = now
		delete(reader.changes, g.ID)
		for _, at := range []time.Time{time.Time{}, now.Add(-24 * time.Hour), now.Add(time.Microsecond)} {
			g.CreatedAt = at
			require.Empty(t, svc.keyGroupSignals(context.Background(), 5, []Group{g}, now))
		}
		g.CreatedAt = now.Add(-24*time.Hour + time.Microsecond)
		result := read(g, 0.2, 0.1234, now)
		require.NotNil(t, result.RecentRateChange)
		require.False(t, result.IsNew)
		require.Nil(t, result.LaunchedAt)
		result = read(g, 0.2, 0.1234, g.CreatedAt.Add(-time.Second))
		require.True(t, result.IsNew)
		require.Equal(t, &g.CreatedAt, result.LaunchedAt)
		require.Nil(t, result.RecentRateChange)
		reader.err = errors.New("history not available")
		result = read(g, 0.2, 0.1234, now)
		require.True(t, result.IsNew)
		require.Nil(t, result.RecentRateChange, "discard partial results on error")
	})
}

func TestKeyGroupSignalsRespectBindingAndSubscriptions(t *testing.T) {
	now := time.Now().UTC()
	makeGroup := func(id int64) Group {
		return Group{ID: id, SubscriptionType: SubscriptionTypeStandard, Status: StatusActive, CreatedAt: now.Add(-72 * time.Hour), RateMultiplier: 1}
	}
	allowed, restricted, subscription, second := makeGroup(4), makeGroup(5), makeGroup(6), makeGroup(7)
	subscription.SubscriptionType = SubscriptionTypeSubscription
	reader := &keyGroupSignalReaderStub{
		visibilityGroupRepo: visibilityGroupRepo{groups: []Group{allowed, restricted, subscription, second}},
		changes:             map[int64]GroupRateChange{},
	}
	for _, g := range reader.groups {
		reader.changes[g.ID] = GroupRateChange{PreviousRate: 0.5, CurrentRate: 1, ChangedAt: now.Add(-time.Minute)}
	}
	svc := &APIKeyService{
		userRepo:  &visibilityUserRepo{user: &User{ID: 9, RestrictPublicGroups: true, AllowedGroups: []int64{4, 7}}},
		groupRepo: reader,
		userSubRepo: &visibilitySubRepo{subscriptions: []UserSubscription{
			{UserID: 9, GroupID: 6, Status: SubscriptionStatusActive, ExpiresAt: now.Add(time.Hour)},
		}},
	}
	ctx := context.Background()
	groups, err := svc.GetAvailableGroups(ctx, 9)
	require.NoError(t, err)
	require.Equal(t, []Group{allowed, subscription, second}, groups)
	require.Zero(t, reader.calls, "non-picker consumers do not query history")
	got, signals, err := svc.GetAvailableKeyGroups(ctx, 9)
	require.NoError(t, err)
	require.Equal(t, groups, got)
	require.Equal(t, 1, reader.calls)
	require.Equal(t, int64(9), reader.user)
	require.Equal(t, []int64{4, 7}, reader.ids)
	require.False(t, reader.since.Before(now.Add(-48*time.Hour)))
	require.False(t, reader.since.After(time.Now().Add(-48*time.Hour)))
	require.Len(t, signals, 2)
	require.NotNil(t, signals[4].RecentRateChange)
	require.NotNil(t, signals[7].RecentRateChange)
	require.NotContains(t, signals, 5)
	require.NotContains(t, signals, 6)
	reader.err = errors.New("read failed")
	got, signals, err = svc.GetAvailableKeyGroups(ctx, 9)
	require.NoError(t, err)
	require.Equal(t, groups, got)
	require.Empty(t, signals)
	require.Empty(t, svc.keyGroupSignals(ctx, 0, groups, now))
	require.Empty(t, svc.keyGroupSignals(ctx, 9, nil, now))
	require.Empty(t, svc.keyGroupSignals(ctx, 9, []Group{subscription}, now))
	require.Equal(t, 2, reader.calls)
	svc.userRepo = &visibilityUserRepo{err: errors.New("lookup failed")}
	_, _, err = svc.GetAvailableKeyGroups(ctx, 9)
	require.Error(t, err)
	require.Equal(t, 2, reader.calls)
}
