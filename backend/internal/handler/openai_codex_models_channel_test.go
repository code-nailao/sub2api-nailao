package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type codexCatalogChannelRepo struct {
	service.ChannelRepository
	models []string
	err    error
}

func (r *codexCatalogChannelRepo) ListAll(context.Context) ([]service.Channel, error) {
	return []service.Channel{{
		ID: 1, Status: service.StatusActive, GroupIDs: []int64{1}, RestrictModels: true,
		ModelPricing: []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: r.models}},
	}}, r.err
}

func (*codexCatalogChannelRepo) GetGroupPlatforms(context.Context, []int64) (map[int64]string, error) {
	return map[int64]string{1: service.PlatformOpenAI}, nil
}

func newCodexChannelHandler(repo *codexCatalogChannelRepo, upstream *codexModelsPinnedHTTPUpstream) (*OpenAIGatewayHandler, *service.ChannelService) {
	channel := service.NewChannelService(repo, nil, nil, nil, nil)
	mapped := newPinnedCodexAccount(2, service.StatusActive, true, false)
	mapped.Credentials["model_mapping"] = map[string]any{"public-a": "target", "public-b": "target"}
	s := service.NewOpenAIGatewayService(
		codexModelsFailoverAccountRepo{accounts: []service.Account{newPinnedCodexAccount(1, service.StatusActive, true, false), mapped}},
		nil, nil, nil, nil, nil, nil, &config.Config{RunMode: config.RunModeSimple}, nil, nil, nil, nil, nil,
		upstream, nil, nil, nil, nil, channel, nil, nil, nil,
	)
	return &OpenAIGatewayHandler{gatewayService: s, maxAccountSwitches: 1}, channel
}

func TestPinnedModelsChannelRevalidatesAfterPolicyChange(t *testing.T) {
	for _, codex := range []bool{true, false} {
		body := `{"data":[{"id":"target","custom":{"kept":true}}]}`
		name, field := "ordinary", "data"
		if codex {
			body = `{"models":[{"slug":"target","custom":{"kept":true}}]}`
			name, field = "codex", "models"
		}
		t.Run(name, func(t *testing.T) {
			upstream := &codexModelsPinnedHTTPUpstream{bodies: map[int64]string{2: body}}
			repo := &codexCatalogChannelRepo{models: []string{"public-a", "public-b"}}
			h, channel := newCodexChannelHandler(repo, upstream)
			group := &service.Group{ID: 1, Platform: service.PlatformOpenAI,
				ModelAllowlist:            service.GroupModelAllowlist{Enabled: true, Models: []string{"public-b", "public-*"}},
				CodexModelsManifestConfig: service.GroupCodexModelsManifestConfig{Enabled: true, AccountIDs: []int64{2}, FallbackToScheduler: true}}
			ordinary := &GatewayHandler{openAIGatewayService: h.gatewayService}
			get := func(etag string) *httptest.ResponseRecorder {
				if codex {
					return performPinnedCodexModelsRequest(t, h, group, etag)
				}
				return requestModelForTest(ordinary, group, "", etag)
			}
			ids := ordinaryPinnedModelIDs
			if codex {
				ids = codexHandlerManifestSlugs
			}
			first := get("")
			require.Equal(t, http.StatusOK, first.Code, first.Body.String())
			require.Equal(t, []string{"public-b", "public-a"}, ids(t, first))
			oldTag := first.Header().Get("ETag")
			repo.models = []string{"public-a"}
			channel.InvalidateCache()
			second := get(oldTag)
			require.Equal(t, http.StatusOK, second.Code)
			require.Equal(t, []string{"public-a"}, ids(t, second))
			require.True(t, gjson.GetBytes(second.Body.Bytes(), field+".0.custom.kept").Bool())
			tag := second.Header().Get("ETag")
			require.Equal(t, service.CodexModelsManifestETag(second.Body.Bytes()), tag)
			require.NotEqual(t, oldTag, tag)
			same := get(tag)
			require.Equal(t, http.StatusNotModified, same.Code)
			require.Empty(t, same.Body.Bytes())
			require.Equal(t, tag, same.Header().Get("ETag"))
			if !codex {
				require.Equal(t, http.StatusNotFound, requestModelForTest(ordinary, group, "public-b", tag).Code)
				require.Equal(t, http.StatusOK, requestModelForTest(ordinary, group, "public-a", tag).Code)
			}
			repo.models = []string{"target"}
			channel.InvalidateCache()
			empty := get(tag)
			require.Equal(t, http.StatusOK, empty.Code)
			require.Equal(t, "[]", gjson.GetBytes(empty.Body.Bytes(), field).Raw)
			require.Equal(t, http.StatusNotModified, get(empty.Header().Get("ETag")).Code)
			repo.err = errors.New("fixture unavailable")
			channel.InvalidateCache()
			failed := get("*")
			require.Equal(t, http.StatusServiceUnavailable, failed.Code)
			require.Equal(t, "api_error", gjson.GetBytes(failed.Body.Bytes(), "error.type").String())
			require.NotContains(t, failed.Body.String(), "fixture unavailable")
			require.Empty(t, failed.Header().Get("ETag"))
			require.Equal(t, []int64{2}, upstream.accountIDs(), "neither filtering nor a policy error may trigger scheduler fallback")
		})
	}
}

func TestPinnedModelsChannelSchedulerAndLocalFallback(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		codex      bool
		allowed    string
		fail       bool
	}{
		{"ordinary scheduler", `{"data":[{"id":"shown"},{"id":"blocked"}]}`, false, "shown", false},
		{"codex scheduler", `{"models":[{"slug":"shown"},{"slug":"blocked"}]}`, true, "shown", false},
		{"empty upstream uses local", `{"models":[]}`, true, "local-a", false},
		{"upstream failures use local", "", true, "local-a", false},
		{"empty upstream fails closed", `{"models":[]}`, true, "local-a", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &codexModelsPinnedHTTPUpstream{bodies: map[int64]string{1: tc.body}, statuses: map[int64]int{2: 503}}
			if tc.body == "" {
				upstream.statuses[1] = 503
			}
			repo := &codexCatalogChannelRepo{models: []string{tc.allowed}}
			if tc.fail {
				repo.err = errors.New("policy unavailable")
			}
			h, _ := newCodexChannelHandler(repo, upstream)
			group := &service.Group{ID: 1, Platform: service.PlatformOpenAI,
				ModelAllowlist:            service.GroupModelAllowlist{Enabled: true, Models: []string{"shown", "blocked", "local-a", "local-b"}},
				CodexModelsManifestConfig: service.GroupCodexModelsManifestConfig{Enabled: true, AccountIDs: []int64{99}, FallbackToScheduler: true}}
			if !tc.codex {
				res := performOrdinaryPinnedModelsRequest(t, h, group, "/v1/models", "")
				require.Equal(t, http.StatusOK, res.Code, res.Body.String())
				require.Equal(t, []string{tc.allowed}, ordinaryPinnedModelIDs(t, res))
				return
			}
			res := performCodexModelsRequestForGroup(t, h, group, "")
			if tc.fail {
				require.Equal(t, http.StatusServiceUnavailable, res.Code, res.Body.String())
				require.Empty(t, res.Header().Get("ETag"))
				return
			}
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			require.Equal(t, []string{tc.allowed}, codexHandlerManifestSlugs(t, res))
			require.Equal(t, http.StatusNotModified, performCodexModelsRequestForGroup(t, h, group, res.Header().Get("ETag")).Code)
		})
	}
}
