//go:build unit

package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const preferenceOpus = "claude-opus-4-6"

func preferenceMapping(source, target string) map[string]any {
	return map[string]any{"model_mapping": map[string]any{source: target}}
}

func requireModelPreference(t *testing.T, r *SmartKeyRouter, key *APIKey, groups []*Group, req SmartRouteRequest, want *Group) *APIKey {
	t.Helper()
	got, err := r.Select(t.Context(), key, groups, req)
	if want == nil {
		if got != nil && got.GroupID != nil {
			t.Fatalf("unexpected route for %s on %s: group %d", req.Model, req.Endpoint, *got.GroupID)
		}
		require.Error(t, err)
		require.Nil(t, got)
		return nil
	}
	require.NoError(t, err)
	require.NotNil(t, got)
	require.NotNil(t, got.GroupID)
	require.Equal(t, want.ID, *got.GroupID)
	require.NotNil(t, got.Group)
	require.Equal(t, want.ID, got.Group.ID)
	require.Equal(t, want.RateMultiplier, got.Group.RateMultiplier)
	return got
}

// Three cheaper OpenAI groups accept Messages and serve the default Opus
// dispatch target. Only the last group serves the requested model itself.
func modelPreferenceOpusFixture() (*SmartKeyRouter, *APIKey, []*Group, *keyRoutePool) {
	r, key, groups, pool := keyRouteFixture()
	third, claude := *groups[0], *groups[0]
	third.ID, third.RateMultiplier = 33, 3
	claude.ID, claude.RateMultiplier, claude.Platform = 44, 8, PlatformAnthropic
	groups = append(groups, &third, &claude)
	key.RouteGroupIDs = append(key.RouteGroupIDs, third.ID, claude.ID)
	for _, g := range groups[:3] {
		g.AllowMessagesDispatch = true
	}
	for _, g := range groups[2:] {
		a := pool.accounts[groups[0].ID][0]
		a.ID, a.Platform, a.GroupIDs = g.ID+100, g.Platform, []int64{g.ID}
		pool.accounts[g.ID] = []Account{a}
	}
	pool.accounts[claude.ID][0].Credentials = preferenceMapping(preferenceOpus, preferenceOpus)
	return r, key, groups, pool
}

func TestSmartKeyModelPreferenceOpus(t *testing.T) {
	for _, tc := range []struct {
		name string
		req  SmartRouteRequest
	}{
		{"messages", SmartRouteRequest{Model: preferenceOpus, Endpoint: CompositeRouteEndpointMessages, Text: true, Stream: true}},
		{"non-streaming messages", SmartRouteRequest{Model: preferenceOpus, Endpoint: CompositeRouteEndpointMessages, Text: true}},
		{"count tokens", SmartRouteRequest{Model: preferenceOpus, Endpoint: CompositeRouteEndpointCountTokens}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, key, groups, pool := modelPreferenceOpusFixture()
			claude := groups[3]
			if tc.req.Endpoint == CompositeRouteEndpointCountTokens {
				// Counting is not a non-streaming generation request.
				claude.DisableNonStreaming = true
				pool.accounts[claude.ID][0].Extra = map[string]any{SupportsNonStreamingExtraKey: false}
			}
			t.Run("original available", func(t *testing.T) {
				requireModelPreference(t, r, key, groups, tc.req, claude)
			})
			t.Run("original disabled", func(t *testing.T) {
				claude.Status = StatusDisabled
				requireModelPreference(t, r, key, groups, tc.req, nil)
			})
		})
	}
}

func TestSmartKeyModelPreferenceMessagesMappings(t *testing.T) {
	req := SmartRouteRequest{Model: preferenceOpus, Endpoint: CompositeRouteEndpointMessages, Text: true, Stream: true}
	t.Run("configured family is not an exact alias", func(t *testing.T) {
		r, key, groups, pool := keyRouteFixture()
		groups[0].AllowMessagesDispatch = true
		groups[0].MessagesDispatchModelConfig = OpenAIMessagesDispatchModelConfig{
			OpusMappedModel:    "gpt-5.2",
			ExactModelMappings: map[string]string{"claude-opus-4-5": "gpt-5.2"},
		}
		pool.accounts[groups[0].ID][0].Credentials = preferenceMapping("gpt-5.2", "gpt-5.2")
		requireModelPreference(t, r, key, groups, req, nil)
	})
	t.Run("exact alias needs dispatch permission", func(t *testing.T) {
		r, key, groups, _ := keyRouteFixture()
		groups[0].MessagesDispatchModelConfig.ExactModelMappings = map[string]string{preferenceOpus: "gpt-5.4"}
		requireModelPreference(t, r, key, groups, req, nil)
	})
	for _, tc := range []struct {
		name  string
		block func(*Group, *Account)
	}{
		{"disabled", func(g *Group, _ *Account) { g.Status = StatusDisabled }},
		{"group requires streaming", func(g *Group, _ *Account) { g.DisableNonStreaming = true }},
		{"account requires streaming", func(_ *Group, a *Account) { a.Extra = map[string]any{SupportsNonStreamingExtraKey: false} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, key, groups, pool := modelPreferenceOpusFixture()
			// The first two groups have only automatic mappings.
			alias, claude := groups[2], groups[3]
			alias.MessagesDispatchModelConfig.ExactModelMappings = map[string]string{preferenceOpus: "gpt-5.4"}
			q := req
			q.Stream = false
			tc.block(claude, &pool.accounts[claude.ID][0])
			requireModelPreference(t, r, key, groups, q, alias)
		})
	}
	t.Run("original beats cheaper exact alias", func(t *testing.T) {
		r, key, groups, _ := modelPreferenceOpusFixture()
		groups[0].MessagesDispatchModelConfig.ExactModelMappings = map[string]string{preferenceOpus: "gpt-5.4"}
		requireModelPreference(t, r, key, groups, req, groups[3])
	})
}

func setPreferenceChannel(r *SmartKeyRouter, g *Group, source, target string) {
	ch := Channel{
		ID: 1, Status: StatusActive, GroupIDs: []int64{g.ID},
		ModelMapping: map[string]map[string]string{g.Platform: {source: target}},
	}
	channels := newTestChannelService(makeStandardRepo(ch, map[int64]string{g.ID: g.Platform}))
	r.gateway.channelService, r.openai.channelService = channels, channels
}

func TestSmartKeyModelPreferenceAliases(t *testing.T) {
	for _, tc := range []struct {
		name      string
		configure func(*SmartKeyRouter, *Group, *Account, string)
	}{
		{"account", func(_ *SmartKeyRouter, _ *Group, a *Account, source string) {
			a.Credentials = preferenceMapping(source, "gpt-5.4")
		}},
		{"channel", func(r *SmartKeyRouter, g *Group, _ *Account, source string) {
			setPreferenceChannel(r, g, source, "gpt-5.4")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := routeQuestion()
			req.Model = "team-chat"
			t.Run("original beats rename", func(t *testing.T) {
				r, key, groups, pool := keyRouteFixture()
				tc.configure(r, groups[0], &pool.accounts[groups[0].ID][0], req.Model)
				pool.accounts[groups[1].ID][0].Credentials = preferenceMapping(req.Model, req.Model)
				requireModelPreference(t, r, key, groups, req, groups[1])
			})
			t.Run("exact alias without original", func(t *testing.T) {
				r, key, groups, pool := keyRouteFixture()
				tc.configure(r, groups[0], &pool.accounts[groups[0].ID][0], req.Model)
				requireModelPreference(t, r, key, groups, req, groups[0])
			})
			for _, pattern := range []string{"*", "team-*"} {
				t.Run(pattern, func(t *testing.T) {
					r, key, groups, pool := keyRouteFixture()
					tc.configure(r, groups[0], &pool.accounts[groups[0].ID][0], pattern)
					t.Run("cannot substitute", func(t *testing.T) {
						requireModelPreference(t, r, key, groups, req, nil)
					})
					t.Run("cannot displace exact alias", func(t *testing.T) {
						pool.accounts[groups[1].ID][0].Credentials = preferenceMapping(req.Model, "gpt-5.4")
						requireModelPreference(t, r, key, groups, req, groups[1])
					})
				})
			}
		})
	}
}

func TestSmartKeyModelPreferenceGPT(t *testing.T) {
	r, key, groups, pool := keyRouteFixture()
	req := routeQuestion()
	req.Session = ""
	groups[0].RateMultiplier = 5
	requireModelPreference(t, r, key, groups, req, groups[1])

	// An exact rename within the GPT family still changes the model.
	pool.accounts[groups[1].ID][0].Credentials = preferenceMapping(req.Model, "gpt-5.2")
	requireModelPreference(t, r, key, groups, req, groups[0])
}

func TestSmartKeyModelPreferenceResponsesCapability(t *testing.T) {
	r, key, groups, pool := keyRouteFixture()
	req := routeQuestion()
	req.RequiresResponses = true
	pool.accounts[groups[0].ID][0].Extra = map[string]any{openai_compat.ExtraKeyResponsesSupported: false}
	pool.accounts[groups[1].ID][0].Credentials = preferenceMapping(req.Model, "gpt-5.2")
	requireModelPreference(t, r, key, groups, req, groups[1])
}

func TestSmartKeyModelPreferenceSessionAndRates(t *testing.T) {
	r, key, groups, pool := keyRouteFixture()
	primary, backup := groups[0], groups[1]
	req := routeQuestion()
	alias := req
	alias.Model = "team-chat"
	for _, g := range groups {
		pool.accounts[g.ID][0].Credentials = map[string]any{"model_mapping": map[string]any{
			req.Model: req.Model, alias.Model: req.Model,
		}}
	}
	primaryRate, backupRate := primary.RateMultiplier, backup.RateMultiplier
	require.NoError(t, primary.FreezeSmartRouteRate(key.UserID, 1))
	require.NoError(t, backup.FreezeSmartRouteRate(key.UserID, 0.25))

	// Bind the alias while only the primary is available.
	pool.accounts[backup.ID][0].Schedulable = false
	chosen := requireModelPreference(t, r, key, groups, alias, primary)
	r.Observe(t.Context(), chosen, alias, true)
	pool.accounts[backup.ID][0].Schedulable = true

	// Same upstream name and session, different client models. GPT still
	// takes the better effective rate and the alias keeps its own binding.
	gpt := requireModelPreference(t, r, key, groups, req, backup)
	require.Equal(t, backupRate, gpt.Group.RateMultiplier)
	r.Observe(t.Context(), gpt, req, true)
	requireModelPreference(t, r, key, groups, alias, primary)
	alias.Session = "other-conversation"
	requireModelPreference(t, r, key, groups, alias, backup)
	require.Equal(t, primary.ID, *key.GroupID)
	require.Equal(t, primaryRate, key.Group.RateMultiplier)
}

func TestSmartKeyModelPreferenceSkipsForeignPools(t *testing.T) {
	r, key, groups, pool := modelPreferenceOpusFixture()
	// These account reads would fail. The first three groups must not
	// even be queried when the native group can serve this model.
	for _, g := range groups[:3] {
		pool.failure[g.ID] = errors.New("unrelated pool lookup")
	}
	for _, endpoint := range []string{CompositeRouteEndpointMessages, CompositeRouteEndpointResponses, CompositeRouteEndpointChatCompletions, CompositeRouteEndpointCountTokens} {
		req := routeQuestion()
		req.Endpoint, req.Model = endpoint, preferenceOpus
		requireModelPreference(t, r, key, groups, req, groups[3])
	}
	// A client-side context selector is not a model substitution.
	req := routeQuestion()
	req.Endpoint, req.Model = CompositeRouteEndpointMessages, preferenceOpus+"[1m]"
	requireModelPreference(t, r, key, groups, req, groups[3])
}

func TestSmartKeyModelPreferenceChecksActualAccount(t *testing.T) {
	r, key, groups, pool := keyRouteFixture()
	req := routeQuestion()
	direct := requireModelPreference(t, r, key, groups, req, groups[0])
	ctx := WithSmartModelSelection(t.Context(), direct)
	require.True(t, IsSmartModelSelection(ctx))
	require.False(t, IsSmartModelSelection(WithSmartModelSelection(t.Context(), key)))
	require.True(t, smartScheduledModelAllowed(ctx, &pool.accounts[11][0], req.Model, false))
	for _, pattern := range []string{"*", "gpt-*", req.Model} {
		other := pool.accounts[11][0]
		other.Credentials = preferenceMapping(pattern, "gpt-5.2")
		// A competing remap in the chosen group may not displace the direct model.
		require.False(t, smartScheduledModelAllowed(ctx, &other, req.Model, false))
		require.True(t, smartScheduledModelAllowed(t.Context(), &other, req.Model, false))
	}
	for _, pattern := range []string{"*", "gpt-*"} {
		other := pool.accounts[11][0]
		other.Credentials = preferenceMapping(pattern, "gpt-5.2")
		other.Extra = map[string]any{"openai_passthrough": true, openai_compat.ExtraKeyResponsesSupported: true}
		require.True(t, smartScheduledModelAllowed(ctx, &other, req.Model, false))
		for _, endpoint := range []string{CompositeRouteEndpointMessages, CompositeRouteEndpointChatCompletions, CompositeRouteEndpointResponses} {
			q := req
			q.Endpoint = endpoint
			q.WebSocket = endpoint == CompositeRouteEndpointResponses
			selection := q.selection(routeExact)
			require.Equal(t, routeMismatch, selection.accountMatch(&other, req.Model, false))
		}
	}
}

func TestSmartKeyModelPreferenceCompositeAlias(t *testing.T) {
	for _, tt := range []struct {
		kind, name string
		allowed    bool
	}{
		{CompositeRouteMatchExact, "team-chat", true},
		{CompositeRouteMatchPrefix, "team-", false},
	} {
		r, key, groups, _ := keyRouteFixture()
		groups[0].Platform = PlatformComposite
		r.resolver = NewCompositeRouteResolver(&smartPreferenceRouteRepo{route: CompositeModelRoute{
			GroupID: groups[0].ID, Enabled: true, MatchType: tt.kind, PublicModel: tt.name, TargetPlatform: PlatformOpenAI, UpstreamModel: "gpt-5.4",
		}})
		req := routeQuestion()
		req.Model = "team-chat"
		var wanted *Group
		if tt.allowed {
			wanted = groups[0]
		}
		requireModelPreference(t, r, key, groups, req, wanted)
	}
}

type smartPreferenceRouteRepo struct {
	CompositeModelRouteRepository
	route CompositeModelRoute
}

func (s *smartPreferenceRouteRepo) ListByGroup(context.Context, int64, bool) ([]CompositeModelRoute, error) {
	return []CompositeModelRoute{s.route}, nil
}

func TestSmartKeyModelPreferenceCompactWireNames(t *testing.T) {
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	s := routeQuestion().selection(routeAlias)
	for _, tc := range []struct {
		source            string
		ordinary, compact map[string]any
		want              smartRouteMatch
	}{
		{"team", nil, map[string]any{"team": "codex-custom-compact"}, routeAlias},
		{"team", map[string]any{"team": "gpt-5-mini"}, map[string]any{"gpt-5-mini": "codex-custom-compact"}, routeAlias},
		{"team", nil, map[string]any{"*": "another"}, routeMismatch},
		{"team", map[string]any{"team": "gpt-5.4"}, map[string]any{"gpt-*": "another"}, routeMismatch},
		{"gpt-5-mini", nil, nil, routeMismatch},
		{"gpt-5.4", nil, nil, routeExact},
	} {
		a.Credentials = map[string]any{"model_mapping": tc.ordinary, "compact_model_mapping": tc.compact}
		require.Equal(t, tc.want, s.accountMatch(a, tc.source, true), tc.source)
	}
}

func TestSmartKeyModelPreferenceMessagesEffort(t *testing.T) {
	for _, tc := range []struct{ model, base string }{
		{"gpt-5-mini-high", "gpt-5-mini"},
		{"gpt-5-nano-xhigh", "gpt-5-nano"},
		{"gpt-5.4-mini-high", "gpt-5.4-mini"},
		{"gpt-6.3-astra-high", "gpt-6.3-astra"},
	} {
		t.Run(tc.model, func(t *testing.T) {
			r, key, groups, pool := keyRouteFixture()
			g := groups[1]
			groups[0].AllowMessagesDispatch = true
			g.AllowMessagesDispatch = true
			a := &pool.accounts[g.ID][0]
			a.Credentials = preferenceMapping(tc.base, tc.base)
			a.Credentials["api_key"] = "fixture"
			a.Credentials["base_url"] = "https://example.invalid"
			a.Extra = map[string]any{openai_compat.ExtraKeyResponsesSupported: true}
			g.ModelAllowlist = GroupModelAllowlist{Enabled: true, Models: []string{tc.base}}
			req := routeQuestion()
			req.Endpoint, req.Model = CompositeRouteEndpointMessages, tc.model
			chosen := requireModelPreference(t, r, key, groups, req, g)
			ctx := WithSmartModelSelection(t.Context(), chosen)
			require.Equal(t, tc.base, MessagesRoutingModel(ctx, tc.model))
			if tc.base == "gpt-5-mini" || tc.base == "gpt-5-nano" {
				legacy := GroupModelAllowlist{Enabled: true, Models: []string{"gpt-5.4"}}
				require.False(t, legacy.AllowsRequestModel(tc.model, true))
				require.True(t, legacy.AllowsRequestModel(tc.model, false))
			}
			body := `{"model":"` + tc.model + `","max_tokens":16,"messages":[{"role":"user","content":"fixture"}],"stream":false}`
			prepared, err := prepareOpenAIInputTokensCountRequest(ctx, []byte(body), a, "")
			require.NoError(t, err)
			require.Equal(t, tc.base, prepared.UpstreamModel)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/messages", strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			upstream := &httpUpstreamRecorder{resp: openAICompatSSECompletedResponse("resp_compat", tc.base)}
			svc := &OpenAIGatewayService{httpUpstream: upstream, cfg: &config.Config{}}
			got, err := svc.ForwardAsAnthropic(ctx, c, a, []byte(body), "", "")
			require.NoError(t, err)
			require.Equal(t, tc.base, gjson.GetBytes(upstream.lastBody, "model").String())
			require.Equal(t, tc.base, got.UpstreamModel)
		})
	}
}
