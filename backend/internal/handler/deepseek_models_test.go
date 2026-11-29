package handler

import (
	"context"
	"encoding/json"
	"math"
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

func deepSeekDiscoveryTestHandler(group *service.Group, modelIDs []string) *GatewayHandler {
	mapping := make(map[string]any, len(modelIDs))
	for _, id := range modelIDs {
		mapping[id] = id
	}
	accounts := []service.Account{}
	if len(mapping) != 0 {
		accounts = append(accounts, service.Account{
			ID: 1, Platform: group.Platform, Type: service.AccountTypeAPIKey,
			Credentials: map[string]any{"model_mapping": mapping},
		})
	}
	return newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{group.ID: accounts}})
}

func deepSeekDiscoveryTestRequest(h *GatewayHandler, group *service.Group, modelID, forcedPlatform string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	c.Set(string(middleware2.ContextKeyAPIKey), &service.APIKey{Group: group, DeepSeekToolMode: "disabled"})
	if forcedPlatform != "" {
		c.Set(string(middleware2.ContextKeyForcePlatform), forcedPlatform)
	}
	if modelID != "" {
		c.Params = gin.Params{{Key: "model", Value: modelID}}
	}
	h.Models(c)
	return rec
}

func deepSeekDiscoveryTestList(t *testing.T, rec *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body struct {
		Object string           `json:"object"`
		Data   []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "list", body.Object)
	return body.Data
}

func TestDeepSeekModelsDiscoveryPreservesOrdinaryEntries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, models := range [][]string{{"deepseek-flash"}, nil} {
		group := deepSeekDiscoveryTestGroup()
		h := deepSeekDiscoveryTestHandler(group, models)
		group.DeepSeekTools.Enabled = false
		before := deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, "", ""))
		group.DeepSeekTools.Enabled = true
		after := deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, "", ""))
		require.Len(t, after, len(before)+5)
		require.Equal(t, before, after[:len(before)], "preserve all ordinary fields, including fallback metadata")
		for index, operation := range []string{"search", "fetch", "ocr", "asr", "tts"} {
			item := after[len(before)+index]
			require.Equal(t, "deepseek-tools-"+operation, item["id"])
			require.Equal(t, "tool", item["type"])
			require.Equal(t, "/v1/tools/"+operation, item["endpoint"])
			require.Equal(t, "POST", item["method"])
		}
	}
}

func TestDeepSeekModelsDiscoveryEligibility(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		name string
		edit func(*service.Group)
	}{
		{"disabled", func(g *service.Group) { g.DeepSeekTools.Enabled = false }},
		{"other platform", func(g *service.Group) { g.Platform = service.PlatformOpenAI }},
		{"subscription", func(g *service.Group) { g.SubscriptionType = service.SubscriptionTypeSubscription }},
		{"missing search", func(g *service.Group) { g.SearchPricePer1k = nil }},
		{"missing fetch", func(g *service.Group) { g.DeepSeekTools.FetchPricePer1K = nil }},
		{"negative price", func(g *service.Group) { price := -1.0; g.DeepSeekTools.OCRPricePer1KPages = &price }},
		{"nonfinite price", func(g *service.Group) { price := math.Inf(1); g.DeepSeekTools.ASRPricePerHour = &price }},
	} {
		t.Run(test.name, func(t *testing.T) {
			group := deepSeekDiscoveryTestGroup()
			test.edit(group)
			h := deepSeekDiscoveryTestHandler(group, []string{"ordinary-model"})
			items := deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, "", ""))
			require.Len(t, items, 1)
			require.Equal(t, "ordinary-model", items[0]["id"])
			require.NotContains(t, items[0], "endpoint")
		})
	}
	group := deepSeekDiscoveryTestGroup()
	h := deepSeekDiscoveryTestHandler(group, []string{"ordinary-model"})
	items := deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, "", service.PlatformAnthropic))
	for _, item := range items {
		require.NotEqual(t, "tool", item["type"], "a forced platform must not inherit DeepSeek tools")
	}
}

func TestDeepSeekModelsDiscoveryOptionalFreeAndDuplicateTools(t *testing.T) {
	gin.SetMode(gin.TestMode)
	group := deepSeekDiscoveryTestGroup()
	zero := 0.0
	group.DeepSeekTools.OCRPricePer1KPages = nil
	group.DeepSeekTools.TTSPricePer10KChars = nil
	group.DeepSeekTools.ASRPricePerHour = &zero
	h := deepSeekDiscoveryTestHandler(group, []string{"deepseek-flash", "deepseek-tools-search"})
	items := deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, "", ""))
	ids := make([]string, 0, len(items))
	for _, item := range items {
		id, ok := item["id"].(string)
		require.True(t, ok, "model ID must be a string")
		ids = append(ids, id)
		if item["id"] == "deepseek-tools-search" {
			require.Equal(t, "tool", item["type"])
			require.Equal(t, "/v1/tools/search", item["endpoint"])
		}
	}
	require.Equal(t, []string{"deepseek-flash", "deepseek-tools-search", "deepseek-tools-fetch", "deepseek-tools-asr"}, ids)
	group.DeepSeekTools.Enabled = false
	items = deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, "", ""))
	require.Len(t, items, 2, "disabled tools must not remove existing account mapping entries")
	require.Equal(t, "model", items[1]["type"])
}

func TestDeepSeekModelsDiscoveryAllowlistAndExactLookup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	group := deepSeekDiscoveryTestGroup()
	group.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{
		"DEEPSEEK-TOOLS-TTS", "deepseek-flash", "deepseek-tools-search-thinking", "deepseek-tools-f*", "deepseek-tools-tts",
	}}
	h := deepSeekDiscoveryTestHandler(group, []string{"deepseek-flash", "hidden-model"})
	items := deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, "", ""))
	require.Len(t, items, 4)
	for i, id := range []string{"DEEPSEEK-TOOLS-TTS", "deepseek-flash", "deepseek-tools-search-thinking", "deepseek-tools-fetch"} {
		require.Equal(t, id, items[i]["id"])
		if i != 1 {
			require.Equal(t, "tool", items[i]["type"])
			require.NotEmpty(t, items[i]["endpoint"])
		}
		rec := deepSeekDiscoveryTestRequest(h, group, id, "")
		require.Equal(t, http.StatusOK, rec.Code)
		var detail map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &detail))
		require.Equal(t, items[i], detail, "single retrieval must return the exact collection entry")
	}
	for _, missing := range []string{"deepseek-tools-asr", "deepseek-tools-tts", "hidden-model", "unknown"} {
		rec := deepSeekDiscoveryTestRequest(h, group, missing, "")
		require.Equal(t, http.StatusNotFound, rec.Code)
		require.Contains(t, rec.Body.String(), "model_not_found")
	}
	group.DeepSeekTools.TTSPricePer10KChars = nil
	require.Equal(t, http.StatusNotFound, deepSeekDiscoveryTestRequest(h, group, "DEEPSEEK-TOOLS-TTS", "").Code)
}

func TestDeepSeekModelsDiscoveryDoesNotChangeCodexCatalog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	group := deepSeekDiscoveryTestGroup()
	h := deepSeekDiscoveryTestHandler(group, []string{"deepseek-flash"})
	before := h.codexModelIDsForGroup(context.Background(), group, "")
	require.Equal(t, []string{"deepseek-flash"}, before)
	deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, "", ""))
	after := h.codexModelIDsForGroup(context.Background(), group, "")
	require.Equal(t, before, after)
	group.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{"deepseek-tools-*", "deepseek-flash"}}
	require.Equal(t, before, h.codexModelIDsForGroup(context.Background(), group, ""))
}

func TestDeepSeekModelsDiscoveryAllowlistFallbackMetadata(t *testing.T) {
	group := deepSeekDiscoveryTestGroup()
	group.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{claude.DefaultModels[0].ID, "deepseek-tools-search"}}
	h := deepSeekDiscoveryTestHandler(group, nil)
	group.DeepSeekTools.Enabled = false
	before := deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, "", ""))
	group.DeepSeekTools.Enabled = true
	after := deepSeekDiscoveryTestList(t, deepSeekDiscoveryTestRequest(h, group, "", ""))
	require.Len(t, after, 2)
	require.Equal(t, before[0], after[0])
}
