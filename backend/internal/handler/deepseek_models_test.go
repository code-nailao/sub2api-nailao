package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func deepSeekDiscoveryTestGroup() *service.Group {
	price := 2.0
	return &service.Group{
		ID: 10, Platform: service.PlatformDeepseek, SubscriptionType: service.SubscriptionTypeStandard,
		SearchPricePer1k: &price,
		DeepSeekTools: service.DeepSeekToolsConfig{
			Enabled: true, FetchPricePer1K: &price, OCRPricePer1KPages: &price,
			ASRPricePerHour: &price, TTSPricePer10KChars: &price,
		},
	}
}

func deepSeekDiscoveryTestHandler(group *service.Group, modelIDs ...string) *GatewayHandler {
	mapping := make(map[string]any, len(modelIDs))
	for _, id := range modelIDs {
		mapping[id] = id
	}
	account := service.Account{
		ID: 1, Platform: group.Platform, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true,
	}
	if len(mapping) != 0 {
		account.Credentials = map[string]any{"model_mapping": mapping}
	}
	return newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{group.ID: {account}}})
}

func deepSeekDiscoveryTestRequest(h *GatewayHandler, group *service.Group, path, modelID, forcedPlatform string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, path, nil)
	c.Set(string(middleware2.ContextKeyAPIKey), &service.APIKey{Group: group})
	if forcedPlatform != "" {
		c.Set(string(middleware2.ContextKeyForcePlatform), forcedPlatform)
	}
	if modelID != "" {
		c.Params = gin.Params{{Key: "model", Value: modelID}}
	}
	h.Models(c)
	return rec
}

func deepSeekDiscoveryTestList(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var response struct {
		Data []struct{ ID, Type, Endpoint, Method string }
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	require.NotNil(t, response.Data, "an empty model catalog must use an array")
	ids := make([]string, 0, len(response.Data))
	for _, item := range response.Data {
		require.Equal(t, "model", item.Type)
		require.Empty(t, item.Endpoint)
		require.Empty(t, item.Method)
		ids = append(ids, item.ID)
	}
	return ids
}

func TestDeepSeekModelsDiscoveryExcludeToolsAndKeepAccountAliases(t *testing.T) {
	gin.SetMode(gin.TestMode)
	group := deepSeekDiscoveryTestGroup()
	h := deepSeekDiscoveryTestHandler(group, "deepseek-flash", "deepseek-fetch", "deepseek-tools-experimental", "DEEPSEEK-TOOLS-SEARCH", "deepseek-tools-tts")
	for _, path := range []string{"/v1/models", "/models"} {
		t.Run(path, func(t *testing.T) {
			items := deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, path, "", ""))
			require.Equal(t, []string{"deepseek-fetch", "deepseek-flash", "deepseek-tools-experimental"}, items)
			for _, id := range []string{"DEEPSEEK-TOOLS-SEARCH", "deepseek-tools-fetch", "deepseek-tools-ocr", "deepseek-tools-asr", "deepseek-tools-tts"} {
				rec := deepSeekDiscoveryTestRequest(h, group, path+"/"+id, id, "")
				require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
				require.Contains(t, rec.Body.String(), "model_not_found")
			}
			rec := deepSeekDiscoveryTestRequest(h, group, path+"/deepseek-fetch", "deepseek-fetch", "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), `"id":"deepseek-fetch"`)
		})
	}
	group.DeepSeekTools.Enabled = false
	require.Equal(t, []string{"deepseek-fetch", "deepseek-flash", "deepseek-tools-experimental"}, deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, "/v1/models", "", "")))
}

func TestDeepSeekModelsDiscoveryDoesNotFallbackWhenMappingHasOnlyTools(t *testing.T) {
	group := deepSeekDiscoveryTestGroup()
	h := deepSeekDiscoveryTestHandler(group, "deepseek-tools-ocr", "deepseek-tools-tts")
	require.Empty(t, deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, "/v1/models", "", "")))
	group.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{claude.DefaultModels[0].ID, "deepseek-tools-*"}}
	require.Empty(t, deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, "/v1/models", "", "")))
}

func TestDeepSeekModelsDiscoveryUsesDefaultsForSchedulableUnmappedAccount(t *testing.T) {
	group := deepSeekDiscoveryTestGroup()
	h := deepSeekDiscoveryTestHandler(group)
	path := "/v1/models"
	ids := deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, path, "", ""))
	require.Contains(t, ids, "deepseek-flash")
	require.Contains(t, ids, "deepseek-v4-pro")
	account := &service.Account{Platform: service.PlatformDeepseek}
	for _, id := range ids {
		require.True(t, account.IsModelSupported(id), "%q must be supported by an unmapped account", id)
	}
	group.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{"deepseek-flash", claude.DefaultModels[0].ID, "deepseek-tools-search"}}
	// A second request also checks that the account-default signal survives the listing cache.
	require.Equal(t, []string{"deepseek-flash"}, deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, path, "", "")))
}

type deepSeekDiscoveryCountingRepo struct {
	gatewayModelsAccountRepoStub
	calls int
}

func (r *deepSeekDiscoveryCountingRepo) ListSchedulableByGroupID(ctx context.Context, groupID int64) ([]service.Account, error) {
	r.calls++
	return r.gatewayModelsAccountRepoStub.ListSchedulableByGroupID(ctx, groupID)
}

func TestDeepSeekModelsDiscoveryMergesDefaultsFromUnmappedAccount(t *testing.T) {
	for _, tc := range []struct {
		name         string
		mappings     map[string]any
		wantMappings []string
		wantAllowed  []string
	}{
		{
			name: "chat models and reserved tools",
			mappings: map[string]any{
				"deepseek-fetch": "deepseek-v4-pro", "deepseek-flash": "deepseek-flash", "deepseek-tools-search": "deepseek-tools-search",
			},
			wantMappings: []string{"deepseek-fetch", "deepseek-flash", "deepseek-tools-search"},
			wantAllowed:  []string{"deepseek-fetch", "deepseek-flash", "deepseek-v4-pro"},
		},
		{
			name:         "only reserved tools",
			mappings:     map[string]any{"deepseek-tools-search": "deepseek-tools-search"},
			wantMappings: []string{"deepseek-tools-search"},
			wantAllowed:  []string{"deepseek-flash", "deepseek-v4-pro"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group := deepSeekDiscoveryTestGroup()
			unmapped := service.Account{ID: 1, Platform: service.PlatformDeepseek, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true}
			mapped := unmapped
			mapped.ID = 2
			mapped.Credentials = map[string]any{"model_mapping": tc.mappings}
			repo := &deepSeekDiscoveryCountingRepo{gatewayModelsAccountRepoStub: gatewayModelsAccountRepoStub{
				byGroup: map[int64][]service.Account{group.ID: {mapped, unmapped}},
			}}
			h := newGatewayModelsHandlerForTest(repo)
			path := "/v1/models"
			ids := deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, path, "", ""))
			for _, id := range tc.wantAllowed {
				require.Contains(t, ids, id)
			}
			require.NotContains(t, ids, "deepseek-tools-search")
			seen := map[string]bool{}
			for _, id := range ids {
				require.False(t, seen[id], "duplicate model %q", id)
				seen[id] = true
			}
			group.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{
				"deepseek-fetch", "deepseek-flash", "deepseek-v4-pro", "deepseek-tools-search", claude.DefaultModels[0].ID,
			}}
			require.Equal(t, tc.wantAllowed, deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, path, "", "")))
			// Mapping-only consumers, including composite discovery, share this cached
			// account lookup but must not see the dedicated catalog's defaults.
			require.Equal(t, tc.wantMappings, h.gatewayService.GetAvailableModels(context.Background(), &group.ID, service.PlatformDeepseek))
			require.Equal(t, 1, repo.calls, "all three reads should reuse the same account lookup")
		})
	}
}

func TestDeepSeekModelsDiscoveryDoesNotAdvertiseDefaultsWithoutAccount(t *testing.T) {
	group := deepSeekDiscoveryTestGroup()
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{})
	path := "/v1/models"
	require.Empty(t, deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, path, "", "")))
	group.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{"deepseek-flash", claude.DefaultModels[0].ID}}
	require.Empty(t, deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, path, "", "")))
}

func TestDeepSeekModelsDiscoveryAllowlistDoesNotReintroduceTools(t *testing.T) {
	group := deepSeekDiscoveryTestGroup()
	group.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{
		"DEEPSEEK-TOOLS-TTS", "deepseek-fetch", "deepseek-tools-search-thinking", "deepseek-tools-f*", "deepseek-flash", "no-such-model",
	}}
	h := deepSeekDiscoveryTestHandler(group, "deepseek-*", "deepseek-tools-search", "deepseek-flash", "hidden-model")
	path := "/v1/models"
	items := deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, path, "", ""))
	require.Equal(t, []string{"deepseek-fetch", "deepseek-tools-search-thinking", "deepseek-tools-f*", "deepseek-flash"}, items)
	rec := deepSeekDiscoveryTestRequest(h, group, path+"/DEEPSEEK-TOOLS-TTS", "DEEPSEEK-TOOLS-TTS", "")
	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestDeepSeekModelsDiscoveryPlatformIsolation(t *testing.T) {
	group := deepSeekDiscoveryTestGroup()
	key := "deepseek-tools-search"
	account := func(platform string) service.Account {
		return service.Account{Platform: platform, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"model_mapping": map[string]any{key: key}}}
	}
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{group.ID: {account(service.PlatformDeepseek), account(service.PlatformKimi)}}})
	path := "/v1/models"
	require.Empty(t, deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, path, "", "")))
	require.Equal(t, []string{key}, deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, path, "", service.PlatformKimi)))
	group.Platform = service.PlatformKimi
	require.Equal(t, []string{key}, deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, path, "", "")))
}

func TestDeepSeekCodexModelsExcludeToolsAndKeepAccountAliases(t *testing.T) {
	group := deepSeekDiscoveryTestGroup()
	h := deepSeekDiscoveryTestHandler(group, "deepseek-flash", "deepseek-fetch", "deepseek-tools-*", "DEEPSEEK-TOOLS-SEARCH", "deepseek-tools-tts")
	manifestIDs := func() []string {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/models?client_version=0.150.0", nil)
		c.Set(string(middleware2.ContextKeyAPIKey), &service.APIKey{Group: group})
		h.CodexModels(c)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var response codexModelsResponseForTest
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
		ids := make([]string, 0, len(response.Models))
		for _, model := range response.Models {
			ids = append(ids, model.Slug)
		}
		return ids
	}
	require.ElementsMatch(t, []string{"deepseek-fetch", "deepseek-flash"}, manifestIDs())
	group.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{"deepseek-flash", "deepseek-tools-tts", "deepseek-tools-ocr", "deepseek-tools-*"}}
	require.Equal(t, []string{"deepseek-flash"}, manifestIDs())
	group.ModelAllowlist.Models = []string{"deepseek-tools-*"}
	require.Empty(t, manifestIDs())
}
