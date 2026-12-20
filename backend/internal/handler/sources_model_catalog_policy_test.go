//go:build unit

package handler

import (
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestModelCatalogSingleAndDetails(t *testing.T) {
	g := smartModelsGroup(11, service.PlatformOpenAI)
	accounts := &gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{g.ID: {smartModelsAccount(g.Platform, "unpriced", "alias")}}}
	repo := &poolAttemptFakeChannelRepo{platforms: map[int64]string{g.ID: g.Platform}, channels: []service.Channel{
		{ID: 1, GroupIDs: []int64{g.ID}, Status: service.StatusActive, RestrictModels: true,
			ModelMapping: map[string]map[string]string{g.Platform: {"alias": "target"}},
			ModelPricing: []service.ChannelModelPricing{{Platform: g.Platform, Models: []string{"target"}}}},
	}}
	h, channels := smartModelsChannelHandler(accounts, repo)
	request := func(path string) *httptest.ResponseRecorder {
		key := &service.APIKey{Group: g, GroupID: &g.ID}
		return smartModelsGet(h, path, func(c *gin.Context) { c.Set(string(middleware.ContextKeyAPIKey), key) })
	}
	smartModelsList(t, request("/models"), "alias")
	require.Equal(t, 200, request("/v1/models/alias").Code)
	require.Equal(t, 404, request("/v1/models/unpriced").Code)
	repo.channels[0].ModelPricing[0].Models = []string{openai.DefaultModelIDs()[0]}
	channels.InvalidateCache()
	smartModelsList(t, request("/v1/models"))
	require.Equal(t, 404, request("/models/alias").Code)
	// Only missing catalogs get defaults, filtered against the new policy.
	accounts.byGroup[g.ID] = nil
	h.gatewayService.InvalidateAvailableModelsCache(&g.ID, g.Platform)
	visible := request("/models")
	require.True(t, gjson.GetBytes(visible.Body.Bytes(), "data.#").Int() > 0)
	require.Less(t, gjson.GetBytes(visible.Body.Bytes(), "data.#").Int(), int64(len(openai.DefaultModelIDs())))
	repo.channels[0].RestrictModels = false
	channels.InvalidateCache()
	require.Equal(t, int64(len(openai.DefaultModelIDs())), gjson.GetBytes(request("/models").Body.Bytes(), "data.#").Int())
}

func TestModelCatalogAnthropicUnionAndLongContext(t *testing.T) {
	standard := claude.DefaultModels[0].ID
	g := smartModelsGroup(10, service.PlatformAnthropic, "alias[1m]", "blocked[1m]", standard)
	a := smartModelsAccount(g.Platform, "alias", "blocked")
	a.SetUpstreamModelMetadataSnapshot(service.UpstreamModelMetadataSnapshot{
		Models: map[string]service.UpstreamModelMetadata{"internal-target": {ContextWindow: 1_000_000}}})
	h, _ := smartModelsChannelHandler(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{g.ID: {a}}},
		&poolAttemptFakeChannelRepo{platforms: map[int64]string{g.ID: g.Platform}, channels: []service.Channel{
			{ID: 1, GroupIDs: []int64{g.ID}, Status: service.StatusActive, RestrictModels: true,
				ModelMapping: map[string]map[string]string{g.Platform: {"alias": "target"}},
				ModelPricing: []service.ChannelModelPricing{{Platform: g.Platform, Models: []string{"target", standard}}}},
		}})
	smartModelsList(t, requestModelForTest(h, g, "", ""), "alias[1m]", standard)
}

func restrictedModelsFixture(g *service.Group, names ...string) (*GatewayHandler, *service.ChannelService) {
	return smartModelsChannelHandler(&gatewayModelsAccountRepoStub{}, &poolAttemptFakeChannelRepo{
		platforms: map[int64]string{g.ID: g.Platform}, channels: []service.Channel{
			{ID: 1, GroupIDs: []int64{g.ID}, Status: service.StatusActive, RestrictModels: true, ModelPricing: []service.ChannelModelPricing{{Platform: g.Platform, Models: names}}},
		},
	})
}

func TestModelCatalogGeminiNativeDeclaredAndUpstream(t *testing.T) {
	const allowed, denied = "gemini-test-public", "gemini-test-denied"
	for _, declared := range []bool{true, false} {
		a := service.Account{ID: 1, Platform: service.PlatformGemini, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture"}}
		if declared {
			a.Credentials["model_mapping"] = map[string]any{allowed: allowed, denied: denied}
		}
		f := newGeminiDeclaredModelsFixture(t, []service.Account{a})
		h, _ := restrictedModelsFixture(smartModelsGroup(f.groupID, service.PlatformGemini), allowed)
		f.handler.gatewayService = h.gatewayService
		f.upstream.byAccount = map[int64]string{1: `{"models":[{"name":"models/gemini-test-public","custom":42},{"name":"models/gemini-test-denied"}],"nextPageToken":"next"}`}
		require.Equal(t, 404, f.get(denied).Code)
		require.Zero(t, f.upstream.calls)
		require.Equal(t, []string{"models/" + allowed}, f.list(service.GroupModelAllowlist{}))
		require.Empty(t, f.list(service.GroupModelAllowlist{Enabled: true, Models: []string{denied}}))
		if declared {
			require.Equal(t, 200, f.get(allowed).Code)
			require.Zero(t, f.upstream.calls)
			continue
		}
		c, rec := f.context("/v1beta/models", "", service.GroupModelAllowlist{})
		f.handler.GeminiV1BetaListModels(c)
		require.JSONEq(t, `{"models":[{"name":"models/gemini-test-public","custom":42}],"nextPageToken":"next"}`, rec.Body.String())
		f.upstream.byAccount[1] = `{"models":"invalid"}`
		c, rec = f.context("/v1beta/models", "", service.GroupModelAllowlist{})
		f.handler.GeminiV1BetaListModels(c)
		require.Equal(t, 502, rec.Code)
	}
}

func TestModelCatalogAntigravityDefaults(t *testing.T) {
	defaults := antigravity.DefaultModels()
	require.GreaterOrEqual(t, len(defaults), 2)
	g := smartModelsGroup(92, service.PlatformAntigravity)
	h, _ := restrictedModelsFixture(g, defaults[0].ID)
	request := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest("GET", "/antigravity/models", nil)
		c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{Group: g, GroupID: &g.ID})
		h.AntigravityModels(c)
		return rec
	}
	require.Equal(t, defaults[0].ID, gjson.Get(request().Body.String(), "data.0.id").String())
	require.Equal(t, int64(1), gjson.Get(request().Body.String(), "data.#").Int())
	g.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{"missing"}}
	require.JSONEq(t, `{"object":"list","data":[]}`, request().Body.String())
}

func TestModelCatalogCompositeResolvesAliasesBeforePricing(t *testing.T) {
	g := smartModelsGroup(93, service.PlatformComposite)
	repo := &poolAttemptFakeChannelRepo{platforms: map[int64]string{g.ID: g.Platform}, channels: []service.Channel{
		{ID: 1, GroupIDs: []int64{g.ID}, Status: service.StatusActive, RestrictModels: true, ModelPricing: []service.ChannelModelPricing{
			{Platform: service.PlatformOpenAI, Models: []string{"priced", "different-platform", "shadowed"}},
			{Platform: service.PlatformGemini, Models: []string{"priced-here"}},
		}},
	}}
	h, _ := smartModelsChannelHandler(&gatewayModelsAccountRepoStub{}, repo)
	policy, err := h.gatewayService.ModelCatalogPolicy(t.Context(), g.ID)
	require.NoError(t, err)
	accounts := &gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{
		g.ID: {smartModelsAccount(service.PlatformGemini, "different-platform", "priced-here"), smartModelsAccount(service.PlatformOpenAI, "shadowed")},
	}}
	rr := &gatewayModelsRouteRepoStub{routes: []service.CompositeModelRoute{
		{PublicModel: "via-alias", TargetPlatform: service.PlatformOpenAI, UpstreamModel: "priced", MatchType: service.CompositeRouteMatchExact, Enabled: true},
		{PublicModel: "wrong-alias", TargetPlatform: service.PlatformGemini, UpstreamModel: "priced", MatchType: service.CompositeRouteMatchExact, Enabled: true},
		{PublicModel: "shadowed", TargetPlatform: service.PlatformGemini, UpstreamModel: "absent", MatchType: service.CompositeRouteMatchExact, Enabled: true},
		{PublicModel: "image-only", Endpoint: service.CompositeRouteEndpointImages, TargetPlatform: service.PlatformOpenAI, UpstreamModel: "priced", MatchType: service.CompositeRouteMatchExact, Enabled: true},
	}}
	gateway := newGatewayModelsHandlerForTest(accounts, rr).gatewayService
	got, err := compositeCatalogIDs(t.Context(), gateway, g, policy, "")
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"via-alias", "priced-here", "image-only"}, got)
	got, err = compositeCatalogIDs(t.Context(), gateway, g, policy, service.CompositeRouteEndpointResponses)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"via-alias", "priced-here"}, got)
	rr.err = errors.New("catalog unavailable")
	_, err = compositeCatalogIDs(t.Context(), gateway, g, policy, "")
	require.Error(t, err)
}
