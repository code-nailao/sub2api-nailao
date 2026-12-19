package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type smartModelsGroupRepo struct {
	service.GroupRepository
	groups []service.Group
}

func (r smartModelsGroupRepo) ListActive(context.Context) ([]service.Group, error) {
	return r.groups, nil
}

func smartModelsGroup(id int64, platform string, allow ...string) *service.Group {
	return &service.Group{
		ID: id, Name: "internal-group", Platform: platform, Hydrated: true,
		Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard,
		ModelAllowlist: service.GroupModelAllowlist{Enabled: allow != nil, Models: allow},
	}
}

func smartModelsAccount(platform string, names ...string) service.Account {
	mapping := make(map[string]any, len(names))
	for _, name := range names {
		mapping[name] = "internal-target"
	}
	return service.Account{ID: 1, Platform: platform, Type: service.AccountTypeAPIKey,
		Credentials: map[string]any{"model_mapping": mapping}}
}

func smartModelsRequest(h *GatewayHandler, key service.APIKey, groups []*service.Group, path string) *httptest.ResponseRecorder {
	return smartModelsGet(h, path, func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyAPIKey), &key)
		setSmartModelGroups(c, groups)
	})
}

func smartModelsGet(h *GatewayHandler, path string, admit gin.HandlerFunc) *httptest.ResponseRecorder {
	router := gin.New()
	router.Use(admit, middleware.GroupModelAllowlist())
	for _, prefix := range []string{"/models", "/v1/models"} {
		router.GET(prefix, h.Models)
		router.GET(prefix+"/:model", h.Models)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func smartModelsList(t *testing.T, rec *httptest.ResponseRecorder, want ...string) []json.RawMessage {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code)
	var list struct {
		Object string
		Data   []json.RawMessage
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Equal(t, "list", list.Object)
	require.NotNil(t, list.Data)
	require.Len(t, list.Data, len(want))
	for i, raw := range list.Data {
		var item gatewayModelItemForTest
		require.NoError(t, json.Unmarshal(raw, &item))
		require.Equal(t, want[i], item.ID)
	}
	require.NotContains(t, rec.Body.String(), "internal-")
	require.NotContains(t, rec.Body.String(), "group_id")
	return list.Data
}

func TestSourcesSmartKeyModelsAuthorizationAndDetails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	primary := smartModelsGroup(1, service.PlatformOpenAI, "shared", "first", "blocked")
	second := smartModelsGroup(2, service.PlatformGemini, "second", "shared")
	other := smartModelsGroup(3, service.PlatformOpenAI, "other")
	private := smartModelsGroup(4, service.PlatformOpenAI)
	private.IsExclusive = true
	repo := smartModelsGroupRepo{groups: []service.Group{*private, *other, *second, *primary}}
	keys := service.NewAPIKeyService(nil, nil, repo, nil, nil, nil, nil)
	owner := &service.User{ID: 1, Status: service.StatusActive, RestrictPublicGroups: true, AllowedGroups: []int64{1, 2, 3}}
	key := service.APIKey{ID: 1, User: owner, UserID: owner.ID, Group: primary, GroupID: &primary.ID, RouteGroupIDs: []int64{1, 2, 4}}
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{
		1: {smartModelsAccount(primary.Platform, "first", "shared", "hidden"), smartModelsAccount(second.Platform, "blocked")},
		2: {smartModelsAccount(second.Platform, "second", "shared", "blocked")},
		3: {smartModelsAccount(other.Platform, "other")},
		4: {smartModelsAccount(private.Platform, "private")},
	}})
	// Use the actual discovery picker. No inference selector or observer is installed.
	picker := &smartKeyPicker{keys: keys}
	request := func(k *service.APIKey, path string) *httptest.ResponseRecorder {
		t.Helper()
		return smartModelsGet(h, path, func(c *gin.Context) {
			routed, finish, err := picker.pick(c, k, nil)
			require.NoError(t, err)
			require.Nil(t, finish)
			if c.Param("model") == "second" {
				require.Equal(t, second.ID, routed.Group.ID)
			}
			c.Set(string(middleware.ContextKeyAPIKey), routed)
		})
	}
	for _, path := range []string{"/models", "/v1/models"} {
		list := smartModelsList(t, request(&key, path), "shared", "first", "second")
		var item openai.Model
		require.NoError(t, json.Unmarshal(list[2], &item))
		require.Equal(t, "model", item.Object)
		require.NotEmpty(t, item.OwnedBy)
		require.Positive(t, item.Created)

		detail := request(&key, path+"/second")
		require.Equal(t, http.StatusOK, detail.Code)
		require.JSONEq(t, string(list[2]), detail.Body.String())
		// The first group allows the name, but only the second maps it and
		// its own allowlist excludes it. Combining the inputs first would leak it.
		blocked := request(&key, path+"/blocked")
		require.Equal(t, http.StatusNotFound, blocked.Code)
		require.Contains(t, blocked.Body.String(), "model_not_found")
	}

	// Same owner and primary group, different candidate sets, warm shared cache.
	otherKey := key
	otherKey.ID, otherKey.RouteGroupIDs = 2, []int64{1, 3}
	smartModelsList(t, request(&otherKey, "/models"), "shared", "first", "other")
	owner.AllowedGroups = []int64{1, 3}
	smartModelsList(t, request(&key, "/models"), "shared", "first")
	owner.AllowedGroups = []int64{2}
	smartModelsList(t, request(&key, "/models"), "second", "shared")
	require.Equal(t, []int64{1, 2, 4}, key.RouteGroupIDs)
}

func smartModelsChannelHandler(accounts service.AccountRepository, repo *poolAttemptFakeChannelRepo) (*GatewayHandler, *service.ChannelService) {
	channels := service.NewChannelService(repo, nil, nil, nil, nil)
	return &GatewayHandler{gatewayService: service.NewGatewayService(
		accounts, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, channels, nil, nil, nil, nil,
	)}, channels
}

func TestSourcesSmartKeyModelsChannelRestrictions(t *testing.T) {
	first := smartModelsGroup(1, service.PlatformOpenAI, "alias", "shared", "blocked")
	second := smartModelsGroup(2, service.PlatformGemini, "shared", "expanded", "denied")
	empty := smartModelsGroup(3, service.PlatformOpenAI)
	accounts := &gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{
		1: {smartModelsAccount(first.Platform, "alias", "shared", "blocked")},
		2: {smartModelsAccount(second.Platform, "shared", "expanded", "exp*", "denied")},
		3: {smartModelsAccount(empty.Platform, "restricted")},
	}}
	repo := &poolAttemptFakeChannelRepo{
		platforms: map[int64]string{1: first.Platform, 2: second.Platform, 3: empty.Platform},
		channels: []service.Channel{
			{ID: 1, GroupIDs: []int64{1}, Status: service.StatusActive, RestrictModels: true,
				ModelMapping: map[string]map[string]string{first.Platform: {"alias": "internal-rate", "blocked": "unpriced"}},
				ModelPricing: []service.ChannelModelPricing{{Platform: first.Platform, Models: []string{"internal-rate", "blocked"}}}},
			{ID: 2, GroupIDs: []int64{2}, Status: service.StatusActive, RestrictModels: true,
				BillingModelSource: service.BillingModelSourceRequested,
				ModelMapping:       map[string]map[string]string{second.Platform: {"shared": "unpriced", "denied": "expanded"}},
				ModelPricing:       []service.ChannelModelPricing{{Platform: second.Platform, Models: []string{"shared", "expanded"}}}},
			{ID: 3, GroupIDs: []int64{3}, Status: service.StatusActive, RestrictModels: true,
				ModelPricing: []service.ChannelModelPricing{{Platform: empty.Platform, Models: []string{"gpt-5.6-sol"}}}},
		},
	}
	h, channels := smartModelsChannelHandler(accounts, repo)
	key := service.APIKey{Group: first, GroupID: &first.ID, RouteGroupIDs: []int64{1, 2, 3}}
	groups := []*service.Group{first, second, empty}
	smartModelsList(t, smartModelsRequest(h, key, groups, "/models"), "alias", "shared", "expanded")
	// A single group must not reveal entries hidden in the multi-group view.
	smartModelsList(t, requestModelForTest(h, first, "", ""), "alias")
	require.Equal(t, http.StatusNotFound, smartModelsRequest(h, key, groups, "/models/blocked").Code)
	smartModelsList(t, smartModelsRequest(h, key, groups[2:], "/models"))
	// Updated pricing takes effect independently of the account mapping cache.
	repo.channels[0].ModelPricing = nil
	channels.InvalidateCache()
	smartModelsList(t, smartModelsRequest(h, key, groups, "/models"), "shared", "expanded")
	accounts.byGroup[3] = nil
	h.gatewayService.InvalidateAvailableModelsCache(&empty.ID, empty.Platform)
	// A missing account list can fall back, but channel pricing still applies.
	empty.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{"gpt-5.6-sol", "gpt-5.4-mini"}}
	smartModelsList(t, smartModelsRequest(h, key, groups[2:], "/models"), "gpt-5.6-sol")
	// The existing channel lookup also accepts the normalized public alias.
	empty.ModelAllowlist = service.GroupModelAllowlist{}
	smartModelsList(t, smartModelsRequest(h, key, groups[2:], "/models"), "gpt-5.6-sol", "gpt-5.6")
}

func TestSourcesSmartKeyModelsChannelPricingSources(t *testing.T) {
	upstream := smartModelsGroup(1, service.PlatformOpenAI, "alias")
	long := smartModelsGroup(2, service.PlatformAnthropic, "large[1m]", "denied[1m]", claude.DefaultModels[0].ID)
	pool := smartModelsGroup(3, service.PlatformComposite, "second", "wrong", "first", "shared")
	closed := smartModelsGroup(4, service.PlatformOpenAI)
	account := smartModelsAccount(long.Platform, "large", "denied")
	account.SetUpstreamModelMetadataSnapshot(service.UpstreamModelMetadataSnapshot{
		Models: map[string]service.UpstreamModelMetadata{"internal-target": {ContextWindow: 1_000_000}},
	})
	h, _ := smartModelsChannelHandler(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{
		1: {smartModelsAccount(upstream.Platform, "alias", "unlisted")},
		2: {account},
		3: {smartModelsAccount(service.PlatformOpenAI, "first", "wrong", "shared"), smartModelsAccount(service.PlatformGemini, "second", "shared")},
		4: {smartModelsAccount(closed.Platform, "unpriced")},
	}}, &poolAttemptFakeChannelRepo{
		platforms: map[int64]string{1: upstream.Platform, 2: long.Platform, 3: pool.Platform, 4: closed.Platform},
		channels: []service.Channel{
			{ID: 1, GroupIDs: []int64{1}, Status: service.StatusActive, RestrictModels: true,
				BillingModelSource: service.BillingModelSourceUpstream,
				ModelPricing:       []service.ChannelModelPricing{{Platform: upstream.Platform, Models: []string{"internal-target"}}}},
			{ID: 2, GroupIDs: []int64{2}, Status: service.StatusActive, RestrictModels: true,
				BillingModelSource: service.BillingModelSourceResponse,
				ModelMapping:       map[string]map[string]string{long.Platform: {"large": "rate-large"}},
				ModelPricing:       []service.ChannelModelPricing{{Platform: long.Platform, Models: []string{"rate-*", claude.DefaultModels[0].ID}}}},
			{ID: 3, GroupIDs: []int64{3}, Status: service.StatusActive, RestrictModels: true,
				ModelPricing: []service.ChannelModelPricing{
					{Platform: service.PlatformOpenAI, Models: []string{"first", "shared"}},
					{Platform: service.PlatformGemini, Models: []string{"second", "wrong"}},
				}},
			{ID: 4, GroupIDs: []int64{4}, Status: service.StatusActive, RestrictModels: true},
		},
	})
	key := service.APIKey{Group: upstream, GroupID: &upstream.ID, RouteGroupIDs: []int64{1, 2, 3, 4}}
	groups := []*service.Group{upstream, long, pool, closed}
	smartModelsList(t, smartModelsRequest(h, key, groups, "/models"),
		"alias", "large[1m]", claude.DefaultModels[0].ID, "second", "first", "shared")
	key.Group, key.GroupID = pool, &pool.ID
	require.Equal(t, http.StatusNotFound, smartModelsRequest(h, key, groups, "/models/wrong").Code)
}

func TestSourcesSmartKeyModelsPlatformCatalogues(t *testing.T) {
	primary := smartModelsGroup(1, service.PlatformAnthropic, "long[1m]", claude.DefaultModels[0].ID)
	gemini := smartModelsGroup(2, service.PlatformGemini, geminicli.DefaultModels[0].ID)
	composite := smartModelsGroup(3, service.PlatformComposite, "route", "mapped")
	deep := smartModelsGroup(4, service.PlatformDeepseek, "deepseek-tools-search", "chat")
	retired := smartModelsGroup(5, service.PlatformOpenAI)
	pinned := smartModelsGroup(6, service.PlatformOpenAI)
	pinned.CodexModelsManifestConfig.Enabled = true
	account := smartModelsAccount(primary.Platform, "long")
	account.SetUpstreamModelMetadataSnapshot(service.UpstreamModelMetadataSnapshot{
		Models: map[string]service.UpstreamModelMetadata{"internal-target": {ContextWindow: 1_000_000}},
	})
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{
		1: {account},
		3: {smartModelsAccount(service.PlatformOpenAI, "mapped", "hidden")},
		4: {smartModelsAccount(deep.Platform, "chat", "*")},
		5: {{Platform: retired.Platform, Type: service.AccountTypeOAuth, Credentials: map[string]any{"model_mapping": map[string]any{"retired": "gpt-5.5"}}}},
		6: {smartModelsAccount(pinned.Platform, "unpinned")},
	}}, &gatewayModelsRouteRepoStub{routes: []service.CompositeModelRoute{
		{PublicModel: "route", TargetPlatform: service.PlatformOpenAI, MatchType: service.CompositeRouteMatchExact, Enabled: true},
	}})
	groups := []*service.Group{primary, gemini, composite, deep, retired, pinned}
	key := service.APIKey{Group: primary, GroupID: &primary.ID, RouteGroupIDs: []int64{1, 2, 3, 4, 5, 6}}
	list := smartModelsList(t, smartModelsRequest(h, key, groups, "/models"),
		"long[1m]", claude.DefaultModels[0].ID, geminicli.DefaultModels[0].ID, "route", "mapped", "chat")
	var item claude.Model
	require.NoError(t, json.Unmarshal(list[0], &item))
	require.Equal(t, "model", item.Type)
	require.NotEmpty(t, item.CreatedAt)
}

func TestSourcesSmartKeyModelsCompositeDefaults(t *testing.T) {
	closed := smartModelsGroup(1, service.PlatformComposite, "gpt-5.5")
	linked := smartModelsGroup(2, service.PlatformComposite, "gpt-5.4-mini", claude.DefaultModels[0].ID)
	unconfigured := smartModelsGroup(3, service.PlatformComposite, geminicli.DefaultModels[0].ID)
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{
		1: {{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Credentials: map[string]any{"model_mapping": map[string]any{"retired": "gpt-5.5"}}}},
		2: {{Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey}},
	}})
	key := service.APIKey{Group: closed, GroupID: &closed.ID, RouteGroupIDs: []int64{1, 2, 3}}
	groups := []*service.Group{closed, linked, unconfigured}
	smartModelsList(t, smartModelsRequest(h, key, groups, "/models"), "gpt-5.4-mini", geminicli.DefaultModels[0].ID)
	require.Equal(t, http.StatusNotFound, smartModelsRequest(h, key, groups, "/models/gpt-5.5").Code)
}

func TestSourcesSmartKeyModelsEmptyAndLegacy(t *testing.T) {
	first := smartModelsGroup(1, service.PlatformGemini)
	second := smartModelsGroup(2, service.PlatformOpenAI)
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{
		1: {smartModelsAccount(first.Platform, "original"), smartModelsAccount(second.Platform, "forced")},
		2: {smartModelsAccount(second.Platform, "secondary")},
	}})
	key := service.APIKey{Group: first, GroupID: &first.ID, RouteGroupIDs: []int64{1, 2}}
	smartModelsList(t, smartModelsRequest(h, key, nil, "/models"))
	smartModelsList(t, smartModelsRequest(h, key, []*service.Group{nil, {}}, "/models"))
	require.Equal(t, http.StatusNotFound, smartModelsRequest(h, key, nil, "/models/original").Code)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/models", nil)
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{Group: first, GroupID: &first.ID})
	require.Nil(t, smartModelGroups(c))
	h.Models(c)
	smartModelsList(t, rec, "original")

	rec = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/models", nil)
	c.Set(string(middleware.ContextKeyAPIKey), &key)
	c.Set(string(middleware.ContextKeyForcePlatform), second.Platform)
	setSmartModelGroups(c, []*service.Group{first, second})
	h.Models(c)
	smartModelsList(t, rec, "forced")
}

func TestSourcesSmartKeyModelsNoImplicitSubstitutions(t *testing.T) {
	g := smartModelsGroup(1, service.PlatformOpenAI, "blocked-name", "alias", "allowed", "team-name")
	other := smartModelsGroup(2, service.PlatformOpenAI)
	accounts := &gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{
		1: {smartModelsAccount(g.Platform, "blocked-*", "alias", "allowed", "team-name"), smartModelsAccount(g.Platform, "*")},
		2: {smartModelsAccount(g.Platform, "*")},
	}}
	repo := &poolAttemptFakeChannelRepo{platforms: map[int64]string{1: g.Platform, 2: g.Platform}, channels: []service.Channel{
		{ID: 7, GroupIDs: []int64{1}, Status: service.StatusActive, ModelMapping: map[string]map[string]string{g.Platform: {"team-*": "other-model"}}},
	}}
	h, _ := smartModelsChannelHandler(accounts, repo)
	key := service.APIKey{Group: g, GroupID: &g.ID, RouteGroupIDs: []int64{1, 2}}
	for range 2 {
		// Warm caches in both directions. Normal discovery continues to
		// honor a wildcard origin, while smart routes require an exact alias.
		smartModelsList(t, requestModelForTest(h, g, "", ""), "blocked-name", "alias", "allowed", "team-name")
		smartModelsList(t, smartModelsRequest(h, key, []*service.Group{g, other}, "/v1/models"), "alias", "allowed")
		smartModelsList(t, smartModelsRequest(h, key, []*service.Group{other}, "/v1/models"))
		for _, name := range []string{"blocked-name", "team-name"} {
			require.Equal(t, http.StatusNotFound, smartModelsRequest(h, key, []*service.Group{g, other}, "/v1/models/"+name).Code)
		}
	}
}
