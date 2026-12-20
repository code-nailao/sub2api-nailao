//go:build unit

package service

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Record writes as well as the final value so a rejected candidate cannot
// temporarily take over the session and then restore it unnoticed.
type stickyTransportCache struct {
	schedulerTestGatewayCache
	writes []int64
}

func (c *stickyTransportCache) SetSessionAccountID(ctx context.Context, groupID int64, key string, id int64, ttl time.Duration) error {
	c.writes = append(c.writes, id)
	return c.schedulerTestGatewayCache.SetSessionAccountID(ctx, groupID, key, id, ttl)
}

func TestOpenAIStickyTransport_HTTPFallbackAndWSRebind(t *testing.T) {
	t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
	ctx := context.Background()
	groupID := int64(11)
	const session = "transport-switch"
	const wsEnabled = "openai_apikey_responses_websockets_v2_enabled"
	for _, mode := range []struct {
		name               string
		advanced, weighted bool
	}{
		{"legacy", false, false},
		{"advanced", true, false},
		{"weighted", true, true},
	} {
		for _, batch := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/batch=%t", mode.name, batch), func(t *testing.T) {
				accounts := newLegacySchedulerDecisionTestAccounts(groupID, false)
				peer, original := &accounts[0], &accounts[1]
				peer.Extra[wsEnabled] = false
				var acquired, released []int64
				svc := newLegacySchedulerDecisionTestService(accounts, batch, schedulerTestConcurrencyCache{
					acquiredIDs: &acquired, releasedIDs: &released,
				})
				cache := &stickyTransportCache{}
				svc.cache = cache
				svc.rateLimitService = newOpenAIAdvancedSchedulerRateLimitService(strconv.FormatBool(mode.advanced), strconv.FormatBool(mode.weighted))
				require.Equal(t, mode.advanced, svc.isOpenAIAdvancedSchedulerEnabled(ctx))
				require.Equal(t, mode.weighted, svc.isOpenAIAdvancedSchedulerStickyWeightedEnabled(ctx))
				key := svc.openAISessionCacheKey(session)
				selectFor := func(transport OpenAIUpstreamTransport, excluded map[int64]struct{}) (*AccountSelectionResult, OpenAIAccountScheduleDecision, error) {
					return svc.SelectAccountWithSchedulerForCapability(ctx, &groupID, "", session, "gpt-5.1", excluded,
						transport, OpenAIEndpointCapabilityResponses, false, true, false)
				}

				rejectWS := func() {
					t.Helper()
					bound := cache.sessionBindings[key]
					before, writes := len(acquired), len(cache.writes)
					ws, _, err := selectFor(OpenAIUpstreamTransportResponsesWebsocketV2Ingress, nil)
					require.ErrorIs(t, err, ErrNoAvailableAccounts)
					require.Nil(t, ws)
					require.Equal(t, bound, cache.sessionBindings[key])
					require.Empty(t, cache.deletedSessions)
					require.Len(t, cache.writes, writes)
					// Legacy validates transport after selection and must release
					// every rejected slot. Advanced filters before acquisition.
					require.Equal(t, acquired, released)
					if mode.advanced {
						require.Len(t, acquired, before)
					}
				}
				rejectWS()
				require.Empty(t, cache.sessionBindings)

				// Exclude the higher-priority peer only on the first HTTP turn.
				// It is available on fallback, so a cold selection cannot mask a miss.
				first, _, err := selectFor(OpenAIUpstreamTransportAny, map[int64]struct{}{peer.ID: {}})
				require.NoError(t, err)
				require.True(t, first.Acquired)
				require.Equal(t, original.ID, first.Account.ID)
				first.ReleaseFunc()
				require.Equal(t, original.ID, cache.sessionBindings[key])
				require.Equal(t, acquired, released)

				for range 3 {
					rejectWS()
					http, decision, err := selectFor(OpenAIUpstreamTransportHTTPSSE, nil)
					require.NoError(t, err)
					require.True(t, decision.StickySessionHit)
					require.True(t, http.Acquired)
					require.Equal(t, original.ID, http.Account.ID)
					http.ReleaseFunc()
					require.Equal(t, acquired, released)
				}

				peer.Extra[wsEnabled] = true
				before, writes := len(acquired), len(cache.writes)
				ws, decision, err := selectFor(OpenAIUpstreamTransportResponsesWebsocketV2Ingress, nil)
				require.NoError(t, err)
				require.False(t, decision.StickySessionHit)
				require.True(t, ws.Acquired)
				require.Equal(t, peer.ID, ws.Account.ID)
				require.Equal(t, []int64{peer.ID}, cache.writes[writes:])
				require.Equal(t, peer.ID, cache.sessionBindings[key])
				require.Empty(t, cache.deletedSessions)
				if mode.advanced {
					require.Equal(t, []int64{peer.ID}, acquired[before:])
				}
				ws.ReleaseFunc()
				require.Equal(t, acquired, released)
			})
		}
	}
}

func TestOpenAIStickyTransport_AdvancedInvalidationAndRecheck(t *testing.T) {
	t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
	ctx := context.Background()
	groupID := int64(11)
	const session = "transport-recheck"
	const mode = "openai_apikey_responses_websockets_v2_mode"
	snapshot := Account{
		ID: 21, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, GroupIDs: []int64{groupID},
		Status: StatusActive, Schedulable: true, Concurrency: 1,
		Extra: map[string]any{mode: OpenAIWSIngressModeCtxPool},
	}
	httpOnly := snapshot
	httpOnly.Extra = map[string]any{mode: OpenAIWSIngressModeOff}
	disabled := httpOnly
	disabled.Schedulable = false
	moved := httpOnly
	moved.GroupIDs = []int64{groupID + 1}
	revoked := httpOnly
	revoked.Credentials = map[string]any{"model_mapping": map[string]any{"other": "other"}}

	for _, tc := range []struct {
		name          string
		latest        *Account
		staleSnapshot bool
		keep          bool
	}{
		{"disabled", &disabled, false, false},
		{"missing", nil, false, false},
		{"left_group", &moved, false, false},
		{"recheck_disabled", &disabled, true, false},
		{"recheck_deleted", nil, true, false},
		{"recheck_left_group", &moved, true, false},
		{"recheck_model_revoked", &revoked, true, false},
		{"recheck_only_ws_disabled", &httpOnly, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var accounts []Account
			if tc.latest != nil {
				accounts = append(accounts, *tc.latest)
			}
			var acquired, released []int64
			svc := newLegacySchedulerDecisionTestService(accounts, true, schedulerTestConcurrencyCache{
				acquiredIDs: &acquired, releasedIDs: &released,
			})
			svc.cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = true
			svc.rateLimitService = newOpenAIAdvancedSchedulerRateLimitService("true", "false")
			if tc.staleSnapshot {
				svc.schedulerSnapshot = &SchedulerSnapshotService{cfg: svc.cfg, cache: &openAISnapshotCacheStub{
					snapshotAccounts: []*Account{&snapshot},
					accountsByID:     map[int64]*Account{snapshot.ID: &snapshot},
				}}
			}
			key := svc.openAISessionCacheKey(session)
			cache := &stickyTransportCache{}
			cache.sessionBindings = map[string]int64{key: snapshot.ID}
			svc.cache = cache

			ws, _, err := svc.SelectAccountWithScheduler(ctx, &groupID, "", session, "gpt-5.1", nil,
				OpenAIUpstreamTransportResponsesWebsocketV2Ingress, false)
			require.ErrorIs(t, err, ErrNoAvailableAccounts)
			require.Nil(t, ws)
			require.Empty(t, cache.writes)
			if tc.staleSnapshot {
				// Load balancing can retry with refreshed load data. Every slot
				// acquired from the stale candidate list must be released.
				require.Contains(t, acquired, snapshot.ID)
			} else {
				require.Empty(t, acquired)
			}
			require.Equal(t, acquired, released)
			if !tc.keep {
				require.NotContains(t, cache.sessionBindings, key)
				require.Equal(t, 1, cache.deletedSessions[key])
				return
			}
			require.Empty(t, cache.deletedSessions)
			require.Equal(t, snapshot.ID, cache.sessionBindings[key])
			http, decision, err := svc.SelectAccountWithScheduler(ctx, &groupID, "", session, "gpt-5.1", nil,
				OpenAIUpstreamTransportHTTPSSE, false)
			require.NoError(t, err)
			require.True(t, decision.StickySessionHit)
			require.Equal(t, snapshot.ID, http.Account.ID)
			http.ReleaseFunc()
			require.Equal(t, acquired, released)
		})
	}
}

// Waiting for a compatible peer is not yet a successful switch.
func TestOpenAIStickyTransport_AdvancedWaitKeepsHTTPBinding(t *testing.T) {
	t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
	ctx := context.Background()
	groupID := int64(11)
	const session = "transport-wait"
	accounts := newLegacySchedulerDecisionTestAccounts(groupID, false)
	peer, original := &accounts[0], &accounts[1]
	var attempted, released []int64
	svc := newLegacySchedulerDecisionTestService(accounts, true, schedulerTestConcurrencyCache{
		acquireResults: map[int64]bool{peer.ID: false},
		acquiredIDs:    &attempted, releasedIDs: &released,
	})
	svc.rateLimitService = newOpenAIAdvancedSchedulerRateLimitService("true", "false")
	cache := &stickyTransportCache{}
	key := svc.openAISessionCacheKey(session)
	cache.sessionBindings = map[string]int64{key: original.ID}
	svc.cache = cache

	ws, _, err := svc.SelectAccountWithScheduler(ctx, &groupID, "", session, "gpt-5.1", nil,
		OpenAIUpstreamTransportResponsesWebsocketV2, false)
	require.NoError(t, err)
	require.False(t, ws.Acquired)
	require.Nil(t, ws.ReleaseFunc)
	require.NotNil(t, ws.WaitPlan)
	require.Equal(t, peer.ID, ws.WaitPlan.AccountID)
	require.Contains(t, attempted, peer.ID)
	require.NotContains(t, attempted, original.ID)
	require.Empty(t, released)
	require.Empty(t, cache.writes)
	require.Empty(t, cache.deletedSessions)
	require.Equal(t, original.ID, cache.sessionBindings[key])
}
