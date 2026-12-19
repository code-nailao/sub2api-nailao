package service

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func codexModelsChannel(groupID int64, models ...string) Channel {
	return Channel{
		ID: groupID, Status: StatusActive, GroupIDs: []int64{groupID}, RestrictModels: true,
		ModelPricing: []ChannelModelPricing{{Platform: PlatformOpenAI, Models: models}},
	}
}

func codexModelsChannels(channels ...Channel) *ChannelService {
	platforms := make(map[int64]string)
	for _, ch := range channels {
		for _, id := range ch.GroupIDs {
			platforms[id] = PlatformOpenAI
		}
	}
	s := &ChannelService{}
	s.cache.Store(populateChannelCache(channels, platforms))
	return s
}

func TestCodexModelsChannelLocalCatalogAndFallback(t *testing.T) {
	group := &Group{ID: 31, Platform: PlatformOpenAI}
	mapped := newCodexFallbackAPIKeyAccount(map[string]any{"local-a": "target", "local-b": "target"})
	plain := newCodexFallbackAPIKeyAccount(nil)
	plain.ID++
	s := newCodexFallbackTestService([]Account{mapped, plain})
	ch := codexModelsChannel(group.ID, "price-*")
	ch.ModelMapping = map[string]map[string]string{PlatformOpenAI: {"local-a": "price-a"}}

	for _, tc := range []struct {
		name  string
		build func(context.Context, *Group, string) (*OpenAIModelsResponse, bool, error)
	}{
		{"configured", s.BuildGroupConfiguredCodexModelsManifest},
		{"fallback", s.BuildLocalCodexModelsFallbackManifest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.channelService = codexModelsChannels(ch)
			first, ok, err := tc.build(t.Context(), group, "")
			require.NoError(t, err)
			require.True(t, ok)
			require.Equal(t, []string{"local-a"}, codexFallbackManifestSlugs(t, first))
			require.Equal(t, CodexModelsManifestETag(first.Body), first.ETag)

			s.channelService = codexModelsChannels(codexModelsChannel(group.ID, "other"))
			empty, ok, err := tc.build(t.Context(), group, first.ETag)
			require.NoError(t, err)
			require.True(t, ok)
			require.False(t, empty.NotModified)
			require.JSONEq(t, `{"models":[]}`, string(empty.Body))
			require.Equal(t, CodexModelsManifestETag(empty.Body), empty.ETag)
			cached, ok, err := tc.build(t.Context(), group, empty.ETag)
			require.NoError(t, err)
			require.True(t, ok)
			require.True(t, cached.NotModified)
			require.Empty(t, cached.Body)

			s.channelService.storeErrorCache()
			failed, ok, err := tc.build(t.Context(), group, "*")
			require.ErrorIs(t, err, ErrOpenAIModelCatalogUnavailable)
			require.False(t, ok)
			require.Nil(t, failed)
		})
	}
	// Without a configured source, ordinary live discovery remains possible.
	s = newCodexFallbackTestService([]Account{plain})
	s.channelService = codexModelsChannels(ch)
	m, ok, err := s.BuildGroupConfiguredCodexModelsManifest(t.Context(), group, "")
	require.NoError(t, err)
	require.False(t, ok)
	require.Nil(t, m)
}

func TestCodexModelsChannelMergeAuthorizesFinalSlugs(t *testing.T) {
	group := keepHiddenAutoModesGroup(32, true)
	account := newCodexFallbackAPIKeyAccount(map[string]any{"alias-keep": "target", "alias-drop": "target"})
	s := newCodexFallbackTestService([]Account{account})
	const source = `{"revision":42,"models":[{"slug":"live","extension":{"quota":9007199254740993}},{"slug":"denied"},{"slug":"codex-auto-review","visibility":"hide"},{"slug":"codex-auto-other","visibility":"hide"},{"slug":"blocked","Slug":"live"},{"id":"slugless"},null]}`
	fetch := func(etag string) *OpenAIModelsResponse {
		m := &OpenAIModelsResponse{Body: []byte(source), ETag: `"upstream"`, sourceETags: []string{`"one"`, `"two"`}}
		require.NoError(t, s.MergeGroupConfiguredCodexModels(t.Context(), group, m, etag))
		require.Equal(t, []string{`"one"`, `"two"`}, m.upstreamCatalogETags())
		return m
	}
	s.channelService = codexModelsChannels(codexModelsChannel(group.ID, "live", "alias-keep", "codex-auto-review"))
	m := fetch(`"upstream"`)
	require.Equal(t, []string{"live", "codex-auto-review", "alias-keep"}, codexManifestModelSlugs(t, m.Body))
	require.Equal(t, "9007199254740993", gjson.GetBytes(m.Body, "models.0.extension.quota").Raw)
	require.Equal(t, "hide", gjson.GetBytes(m.Body, "models.1.visibility").String())
	require.Equal(t, int64(42), gjson.GetBytes(m.Body, "revision").Int())
	require.Equal(t, CodexModelsManifestETag(m.Body), m.ETag)
	require.True(t, fetch(`"other", `+m.ETag).NotModified)
	group.ModelAllowlist = GroupModelAllowlist{Enabled: true, Models: []string{"codex-auto-other", "codex-auto-review", "alias-*"}}
	next := fetch(m.ETag)
	require.Equal(t, []string{"codex-auto-review", "alias-keep"}, codexManifestModelSlugs(t, next.Body))
	require.Equal(t, "list", gjson.GetBytes(next.Body, "models.0.visibility").String())
	s.channelService.storeErrorCache()
	require.ErrorIs(t, s.MergeGroupConfiguredCodexModels(t.Context(), group, m, "*"), ErrOpenAIModelCatalogUnavailable)
}

func TestCodexModelsChannelSharedOAuthCache(t *testing.T) {
	const raw = `{"models":[{"slug":"alpha","context_window":8000},{"slug":"beta"}]}`
	_, calls := newCodexModelsOAuthCacheServer(t, raw)
	account := newCodexModelsTestAccount()
	account.Status, account.Schedulable = StatusActive, true
	accounts := []Account{*account}
	s := &OpenAIGatewayService{
		accountRepo:    splitCodexModelsAccountRepo{all: map[int64][]Account{41: accounts, 42: accounts, 43: accounts}},
		channelService: codexModelsChannels(codexModelsChannel(41, "alpha"), codexModelsChannel(42, "beta", "gpt-image-2")),
	}
	type result struct {
		manifest, list    *OpenAIModelsResponse
		codexErr, listErr error
	}
	results := make([]result, 3)
	var wg sync.WaitGroup
	for i := range results {
		group := &Group{ID: int64(41 + i), Platform: PlatformOpenAI, AllowImageGeneration: i < 2,
			CodexModelsManifestConfig: GroupCodexModelsManifestConfig{Enabled: true, AccountIDs: []int64{account.ID}}}
		wg.Go(func() {
			results[i].manifest, _, results[i].codexErr = s.FetchPinnedCodexModelsManifest(t.Context(), group, CodexCanonicalClientVersion())
		})
		wg.Go(func() {
			results[i].list, _, results[i].listErr = s.FetchPinnedOpenAIModelsList(t.Context(), group, 1, "")
		})
	}
	wg.Wait()
	for i, r := range results {
		require.NoError(t, r.codexErr)
		require.NoError(t, r.listErr)
		require.Equal(t, [][]string{{"alpha"}, {"beta"}, {"alpha", "beta"}}[i], codexManifestModelSlugs(t, r.manifest.Body))
		var list struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(r.list.Body, &list))
		var ids []string
		for _, model := range list.Data {
			ids = append(ids, model.ID)
		}
		require.Equal(t, [][]string{{"alpha"}, {"beta", "gpt-image-2"}, {"alpha", "beta"}}[i], ids)
	}
	require.Equal(t, int64(8000), gjson.GetBytes(results[0].list.Body, "data.0.context_window").Int())
	require.Equal(t, raw, string(results[2].manifest.Body))
	require.EqualValues(t, 1, calls.Load())
}

func TestCodexModelsChannelStalePinnedSources(t *testing.T) {
	group := &Group{ID: 51, Platform: PlatformOpenAI,
		CodexModelsManifestConfig: GroupCodexModelsManifestConfig{Enabled: true, AccountIDs: []int64{1, 2}}}
	first, second := newCodexFallbackAPIKeyAccount(nil), newCodexFallbackAPIKeyAccount(nil)
	second.ID = 2
	tags := map[int64]string{1: `"source-a"`, 2: `"source-b"`}
	bodies := map[int64]string{1: `{"models":[{"slug":"one"}],"revision":1}`, 2: `{"models":[{"slug":"two","custom":true}]}`}
	validators := make(chan string, 2)
	s := newCodexModelsAPIKeyTestService(&codexModelsHTTPUpstreamStub{do: func(req *http.Request, _ string, id int64, _ int) (*http.Response, error) {
		if tag := req.Header.Get("If-None-Match"); tag != "" {
			validators <- tag
			return &http.Response{StatusCode: http.StatusNotModified, Body: http.NoBody}, nil
		}
		response := ordinaryModelsUpstreamResponse(bodies[id])
		response.Header.Set("ETag", tags[id])
		return response, nil
	}})
	s.accountRepo = splitCodexModelsAccountRepo{all: map[int64][]Account{group.ID: {first, second}}}
	get := func(allowed, etag string) *OpenAIModelsResponse {
		s.channelService = codexModelsChannels(codexModelsChannel(group.ID, allowed))
		m, _, err := s.FetchPinnedCodexModelsManifest(t.Context(), group, "")
		require.NoError(t, err)
		require.Equal(t, []string{tags[1], tags[2]}, m.upstreamCatalogETags())
		m.ApplyIfNoneMatch(etag)
		return m
	}
	before := get("one", "")
	require.Equal(t, []string{"one"}, codexManifestModelSlugs(t, before.Body))
	expireCodexModelsManifestCache(s, time.Second)
	after := get("two", before.ETag)
	require.False(t, after.NotModified)
	require.Equal(t, []string{"two"}, codexManifestModelSlugs(t, after.Body))
	require.True(t, gjson.GetBytes(after.Body, "models.0.custom").Bool())
	require.Equal(t, int64(1), gjson.GetBytes(after.Body, "revision").Int())
	require.Equal(t, CodexModelsManifestETag(after.Body), after.ETag)
	// Revalidation of the raw account cache still uses each upstream's tag.
	require.Eventually(t, func() bool {
		s.openAIModelsCache.mu.Lock()
		defer s.openAIModelsCache.mu.Unlock()
		for _, entry := range s.openAIModelsCache.entries {
			if time.Now().After(entry.expiresAt) {
				return false
			}
		}
		return len(validators) == 2
	}, 3*time.Second, time.Millisecond)
	require.ElementsMatch(t, []string{tags[1], tags[2]}, []string{<-validators, <-validators})
	require.True(t, get("two", after.ETag).NotModified)
}

func TestCodexModelsChannelRequiresBodyForRevalidation(t *testing.T) {
	group := &Group{ID: 61, Platform: PlatformOpenAI}
	s := &OpenAIGatewayService{channelService: codexModelsChannels(codexModelsChannel(group.ID, "visible"))}
	m := &OpenAIModelsResponse{ETag: `"source"`, Body: []byte(`{"models":[{"slug":"visible"}]}`)}
	require.NoError(t, s.MergeGroupConfiguredCodexModels(t.Context(), group, m, m.ETag))
	require.False(t, m.NotModified)
	require.Equal(t, CodexModelsManifestETag(m.Body), m.ETag)
	cold := &OpenAIModelsResponse{ETag: m.ETag, NotModified: true}
	require.Error(t, s.MergeGroupConfiguredCodexModels(t.Context(), group, cold, m.ETag))
}
