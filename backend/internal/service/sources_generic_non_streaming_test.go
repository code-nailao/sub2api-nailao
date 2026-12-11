//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func TestGenericNonStreamingScheduling(t *testing.T) {
	const model = "claude-test"
	groupID := int64(1)
	for _, tc := range []struct {
		name      string
		loadAware bool
		force     bool
		routed    bool
		sticky    bool
	}{
		{name: "legacy mixed priority"},
		{name: "legacy mixed sticky", sticky: true},
		{name: "legacy mixed routed sticky", routed: true, sticky: true},
		{name: "legacy single platform routed sticky", force: true, routed: true, sticky: true},
		{name: "load aware sticky", loadAware: true, sticky: true},
		{name: "load aware routed sticky", loadAware: true, routed: true, sticky: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			accounts := []Account{
				{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Priority: 1, Concurrency: 1, GroupIDs: []int64{groupID}, Extra: map[string]any{SupportsNonStreamingExtraKey: false}},
				{ID: 2, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Priority: 2, Concurrency: 1, GroupIDs: []int64{groupID}},
			}
			repo := &mockAccountRepoForPlatform{accounts: accounts, accountsByID: map[int64]*Account{1: &accounts[0], 2: &accounts[1]}}
			group := &Group{ID: groupID, Platform: PlatformAnthropic, Status: StatusActive, Hydrated: true}
			if tc.routed {
				group.ModelRoutingEnabled = true
				group.ModelRouting = map[string][]int64{model: {1}}
			}
			cache := &mockGatewayCacheForPlatform{sessionBindings: make(map[string]int64)}
			cfg := testConfig()
			cfg.Gateway.Scheduling.LoadBatchEnabled = tc.loadAware
			cfg.Gateway.Scheduling.FallbackWaitTimeout = time.Second
			svc := &GatewayService{
				accountRepo: repo,
				groupRepo:   &mockGroupRepoForGateway{groups: map[int64]*Group{groupID: group}},
				cache:       cache,
				cfg:         cfg,
			}
			if tc.loadAware {
				svc.concurrencyService = NewConcurrencyService(&mockConcurrencyCache{})
			}
			ctx := context.Background()
			if tc.force {
				ctx = context.WithValue(ctx, ctxkey.ForcePlatform, PlatformAnthropic)
			}
			for _, req := range []struct {
				name string
				ctx  context.Context
				want int64
			}{
				{name: "nonstream skips preferred account", ctx: WithTextGenerationStream(ctx, false), want: 2},
				{name: "stream uses preferred account", ctx: WithTextGenerationStream(ctx, true), want: 1},
				{name: "unmarked operation uses preferred account", ctx: ctx, want: 1},
			} {
				t.Run(req.name, func(t *testing.T) {
					session := ""
					if tc.sticky {
						session = "sticky"
						cache.sessionBindings[session] = 1
					}
					selection, err := svc.SelectAccountWithLoadAwareness(req.ctx, &groupID, session, model, nil, "", 0)
					require.NoError(t, err)
					require.Equal(t, req.want, selection.Account.ID)
					if selection.ReleaseFunc != nil {
						selection.ReleaseFunc()
					}
				})
			}
		})
	}
}
