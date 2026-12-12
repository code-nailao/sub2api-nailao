//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type compositeBatchSnapshotCache struct {
	SchedulerCache
	batch     []SchedulerBucket
	reads     []SchedulerBucket
	failBatch bool
	candidate map[string][]Account
}

func (c *compositeBatchSnapshotCache) GetSnapshotValuesBatch(_ context.Context, buckets []SchedulerBucket) ([][]Account, bool, error) {
	c.batch = buckets
	if c.failBatch {
		return nil, false, errors.New("batch unavailable")
	}
	values := make([][]Account, len(buckets))
	for i, bucket := range buckets {
		values[i] = append([]Account(nil), c.candidate[bucket.Platform]...)
	}
	return values, true, nil
}

func (c *compositeBatchSnapshotCache) GetSnapshot(_ context.Context, bucket SchedulerBucket) ([]*Account, bool, error) {
	c.reads = append(c.reads, bucket)
	var accounts []*Account
	for _, acc := range c.candidate[bucket.Platform] {
		copy := acc
		accounts = append(accounts, &copy)
	}
	return accounts, true, nil
}

func TestCompositePoolSnapshotBatchPreservesSelectionInputs(t *testing.T) {
	groupID := int64(87)
	cfg := &config.Config{RunMode: config.RunModeSimple, SimpleMode: config.SimpleModeConfig{GroupIsolation: true}}
	coolingUntil := time.Now().Add(time.Hour)
	candidates := map[string][]Account{
		PlatformOpenAI: {
			{ID: 1, GroupIDs: []int64{groupID}, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true},
			{ID: 2, GroupIDs: []int64{groupID}, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, RateLimitResetAt: &coolingUntil},
			{ID: 3, GroupIDs: []int64{groupID + 1}, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true},
		},
		PlatformGrok: {
			{ID: 4, GroupIDs: []int64{groupID}, Platform: PlatformGrok, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true},
		},
	}
	platforms := []string{PlatformOpenAI, PlatformGrok, PlatformDeepseek}
	ctx := WithCompositeCandidatePlatforms(context.Background(), platforms)
	ctx = WithCompositePoolDeniedPlatforms(ctx, []string{PlatformDeepseek})

	for _, tc := range []struct {
		name, mode string
		list       func(*SchedulerSnapshotService) ([]Account, error)
	}{
		{name: "generic", mode: SchedulerModeForced, list: func(snapshot *SchedulerSnapshotService) ([]Account, error) {
			return (&GatewayService{schedulerSnapshot: snapshot, cfg: cfg}).listSchedulableAccountsForCompositePool(ctx, &groupID, platforms)
		}},
		{name: "openai", mode: SchedulerModeSingle, list: func(snapshot *SchedulerSnapshotService) ([]Account, error) {
			return (&OpenAIGatewayService{schedulerSnapshot: snapshot, cfg: cfg}).listSchedulableAccountsForCompositePool(ctx, &groupID, platforms)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			buckets := []SchedulerBucket{{GroupID: groupID, Platform: PlatformOpenAI, Mode: tc.mode}, {GroupID: groupID, Platform: PlatformGrok, Mode: tc.mode}}
			cache := &compositeBatchSnapshotCache{candidate: candidates}
			snapshot := NewSchedulerSnapshotService(cache, nil, nil, nil, cfg)
			got, err := tc.list(snapshot)
			require.NoError(t, err)
			require.Equal(t, buckets, cache.batch)
			require.Empty(t, cache.reads)
			require.Equal(t, []Account{candidates[PlatformOpenAI][0], candidates[PlatformGrok][0]}, got)

			cache.failBatch = true
			fallback, err := tc.list(snapshot)
			require.NoError(t, err)
			require.Equal(t, got, fallback)
			require.Equal(t, buckets, cache.reads)
		})
	}
}
