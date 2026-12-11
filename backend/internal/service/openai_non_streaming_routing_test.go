//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestOpenAISelectNonStreamingAccount(t *testing.T) {
	for _, mode := range []struct {
		name, advanced string
		loadBatch      bool
	}{
		{name: "legacy"},
		{name: "legacy_load_batch", loadBatch: true},
		{name: "advanced", advanced: "true", loadBatch: true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			defer resetOpenAIAdvancedSchedulerSettingCacheForTest()
			const session = "text-stream-mode"
			groupID := int64(81)
			streamOnly := Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 1, GroupIDs: []int64{groupID}, Extra: map[string]any{SupportsNonStreamingExtraKey: false}}
			compatible := Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 1, Priority: 5, GroupIDs: []int64{groupID}}
			ctx := context.Background()
			cfg := &config.Config{}
			cfg.Gateway.Scheduling.LoadBatchEnabled = mode.loadBatch
			var acquired []int64
			svc := &OpenAIGatewayService{
				accountRepo:        schedulerTestOpenAIAccountRepo{accounts: []Account{streamOnly, compatible}},
				cache:              &schedulerTestGatewayCache{},
				cfg:                cfg,
				concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{acquiredIDs: &acquired}),
				rateLimitService:   newOpenAIAdvancedSchedulerRateLimitService(mode.advanced),
			}
			selectAccount := func(stream bool) int64 {
				t.Helper()
				require.NoError(t, svc.BindStickySession(ctx, &groupID, session, streamOnly.ID))
				selection, _, err := svc.SelectAccountWithSchedulerForCapability(WithTextGenerationStream(ctx, stream), &groupID, "", session, "gpt-5.1", nil, OpenAIUpstreamTransportAny, OpenAIEndpointCapabilityChatCompletions, false, false, true)
				require.NoError(t, err)
				require.NotNil(t, selection)
				require.NotNil(t, selection.Account)
				if selection.ReleaseFunc != nil {
					defer selection.ReleaseFunc()
				}
				return selection.Account.ID
			}
			require.Equal(t, compatible.ID, selectAccount(false))
			require.NotContains(t, acquired, streamOnly.ID)
			require.Equal(t, streamOnly.ID, selectAccount(true))
		})
	}
}

// The persisted configuration can change after the pre-selection owner check.
// A stale snapshot must not let the continuation fall through to a new account.
func TestOpenAIPreviousResponseNonStreamingOwnerChange(t *testing.T) {
	ctx := WithTextGenerationStream(context.Background(), false)
	groupID := int64(81)
	owner := Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 1, GroupIDs: []int64{groupID}}
	latest := owner
	latest.Extra = map[string]any{SupportsNonStreamingExtraKey: false}
	svc := &OpenAIGatewayService{
		accountRepo: schedulerTestOpenAIAccountRepo{accounts: []Account{latest}},
		cfg:         &config.Config{},
		schedulerSnapshot: &SchedulerSnapshotService{cache: &openAISnapshotCacheStub{
			accountsByID: map[int64]*Account{owner.ID: &owner},
		}},
	}
	store := svc.getOpenAIWSStateStore()
	const responseID = "resp_test_owner"
	require.NoError(t, store.BindResponseAccount(ctx, groupID, responseID, owner.ID, time.Minute))

	selection, err := svc.selectAccountByPreviousResponseIDForCapability(ctx, &groupID, responseID, "gpt-5.1", nil, OpenAIEndpointCapabilityChatCompletions, false)
	require.ErrorIs(t, err, ErrNonStreamingAccountUnsupported)
	require.Nil(t, selection)
	require.True(t, svc.HasPreviousResponseBinding(ctx, &groupID, responseID))
}
