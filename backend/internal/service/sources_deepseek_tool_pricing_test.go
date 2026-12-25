//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/sjson"
)

func ratedTool(op string, price float64) ChannelModelPricing {
	return ChannelModelPricing{Platform: PlatformDeepseek, Models: []string{"deepseek-tools-" + op}, BillingMode: "tool", ToolUnit: deepSeekToolUnit(op), ToolPrice: &price}
}

func ratedToolsKey(rate float64) *APIKey {
	key := deepSeekToolsTestKey(deepSeekToolsTestPrices{}, 10)
	key.Group.RateMultiplier = rate
	key.Group.DeepSeekTools.AutoInject = true
	key.Group.ModelPricing = []ChannelModelPricing{
		{Platform: PlatformDeepseek, Models: []string{"deepseek-flash", "deepseek-pro"}, BillingMode: BillingModeToken, InputPrice: deepSeekPrice(.0001), OutputPrice: deepSeekPrice(0)},
		ratedTool("search", 6), ratedTool("fetch", 4), ratedTool("ocr", 3), ratedTool("asr", .36), ratedTool("tts", 2),
	}
	return key
}

func TestDeepSeekGroupToolPricingValidationCacheAndCopy(t *testing.T) {
	ctx := context.Background()
	key := ratedToolsKey(2)
	for _, change := range []func(*ChannelModelPricing){
		func(p *ChannelModelPricing) { p.Platform = PlatformGrok },
		func(p *ChannelModelPricing) { p.ToolUnit = "per_hour" },
		func(p *ChannelModelPricing) { p.ToolPrice = nil },
		func(p *ChannelModelPricing) { p.ToolPrice = deepSeekPrice(-1) },
		func(p *ChannelModelPricing) { p.ToolPrice = deepSeekPrice(math.Inf(1)) },
		func(p *ChannelModelPricing) { p.ToolPrice = deepSeekPrice(math.NaN()) },
		func(p *ChannelModelPricing) { p.InputPrice = deepSeekPrice(0) },
		func(p *ChannelModelPricing) { p.PerRequestPrice = deepSeekPrice(1) },
		func(p *ChannelModelPricing) { p.BillingMode = BillingModeToken },
		func(p *ChannelModelPricing) { p.Models = []string{"deepseek-tools-*"} },
		func(p *ChannelModelPricing) { p.Models = []string{"deepseek-tools-search", "deepseek-flash"} },
		func(p *ChannelModelPricing) { p.Models = []string{"deepseek-tools-other"} },
	} {
		p := ratedTool("search", 1)
		change(&p)
		_, err := normalizeGroupModelPricing(PlatformDeepseek, []ChannelModelPricing{p})
		require.Error(t, err)
	}
	p := ratedTool("search", 0)
	p.Models[0] = " DEEPSEEK-TOOLS-SEARCH "
	_, err := normalizeGroupModelPricing(PlatformDeepseek, []ChannelModelPricing{p, ratedTool("search", 1)})
	require.Error(t, err)
	_, err = normalizeGroupModelPricing(PlatformGrok, []ChannelModelPricing{p})
	require.Error(t, err)
	require.Error(t, validatePricingEntries([]ChannelModelPricing{p}))
	rows, err := normalizeGroupModelPricing(PlatformDeepseek, []ChannelModelPricing{{Models: []string{"deepseek-*"}, BillingMode: BillingModeToken}, p})
	require.NoError(t, err)
	require.Equal(t, "deepseek-tools-search", rows[1].Models[0])
	require.Nil(t, matchGroupModelPricing(key.Group, "deepseek-tools-ocr"))
	for _, name := range []string{"deepseek-flash", "deepseek-pro"} {
		require.Equal(t, BillingModeToken, matchGroupModelPricing(key.Group, name).BillingMode)
	}
	legacy := plazaToolTestGroup()
	clone := cloneGroupForDuplicate(&legacy, "fixture")
	require.Equal(t, ConfiguredDeepSeekToolPricing(&legacy), ConfiguredDeepSeekToolPricing(clone))
	repo := &groupRepoStubForAdmin{getByID: &legacy}
	svc := &adminServiceImpl{groupRepo: repo}
	_, err = svc.UpdateGroup(ctx, legacy.ID, &UpdateGroupInput{RateMultiplier: deepSeekPrice(2)})
	require.NoError(t, err)
	require.Equal(t, 2., ConfiguredDeepSeekToolPricing(repo.updated)[0].Price)
	_, err = svc.UpdateGroup(ctx, legacy.ID, &UpdateGroupInput{ModelPricing: &key.Group.ModelPricing})
	require.Error(t, err, "mixed legacy and metered prices")
	_, err = svc.UpdateGroup(ctx, legacy.ID, &UpdateGroupInput{ModelPricing: &key.Group.ModelPricing, SearchPricePer1k: deepSeekPrice(-1), DeepSeekTools: &key.Group.DeepSeekTools})
	require.NoError(t, err)
	require.Equal(t, 12., ConfiguredDeepSeekToolPricing(repo.updated)[0].Price)
	require.Equal(t, 6., *ConfiguredDeepSeekToolPricing(repo.updated)[0].BasePrice)
	require.Nil(t, repo.updated.SearchPricePer1k)
	clone = cloneGroupForDuplicate(key.Group, "fixture")
	require.Equal(t, ConfiguredDeepSeekToolPricing(key.Group), ConfiguredDeepSeekToolPricing(clone))
	auth := &APIKeyService{}
	snapshot := auth.snapshotFromAPIKey(ctx, key)
	raw, err := json.Marshal(snapshot)
	require.NoError(t, err)
	var cached APIKeyAuthSnapshot
	require.NoError(t, json.Unmarshal(raw, &cached))
	restored := auth.snapshotToAPIKey("fixture", &cached)
	require.Equal(t, key.Group.ModelPricing, restored.Group.ModelPricing)
	require.NoError(t, validateGroupTools(restored.Group))
	restored.Group.ModelPricing = restored.Group.ModelPricing[:2]
	require.Error(t, validateGroupTools(restored.Group))
	require.NoError(t, validateGroupTools(key.Group))
}

func TestDeepSeekGroupToolEstimates(t *testing.T) {
	for i, rate := range []float64{1, .35, 2} {
		key := ratedToolsKey(rate)
		key.Group.ID += int64(i)
		for _, tc := range []struct {
			op    string
			units int
			base  float64
		}{
			{"search", 2, .012}, {"fetch", 1, .004}, {"ocr", 3, .009}, {"asr", 62, .0062}, {"tts", 8, .0016},
		} {
			charge, ok := DeepSeekToolEstimate(key.Group, &DeepSeekToolRequest{Operation: tc.op, EstimateUnits: tc.units})
			require.True(t, ok)
			require.InDelta(t, tc.base*rate, charge, 1e-12)
		}
	}
	key := ratedToolsKey(2)
	key.Group.ModelPricing[1] = ratedTool("search", .000004)
	charge, ok := DeepSeekToolEstimate(key.Group, &DeepSeekToolRequest{Operation: "search", EstimateUnits: 1})
	require.True(t, ok)
	require.Equal(t, 1e-8, charge, "multiply before rounding")
	key.Group.ModelPricing[3] = ratedTool("ocr", 0)
	key.Group.ModelPricing = key.Group.ModelPricing[:4]
	require.Nil(t, DeepSeekToolGroupPrice(key.Group, "tts"))
	require.Zero(t, *DeepSeekToolGroupPrice(key.Group, "ocr"))
	require.Len(t, ConfiguredDeepSeekToolPricing(key.Group), 3)
}

func TestDeepSeekGroupToolStandalone(t *testing.T) {
	ctx := context.Background()
	ocrType, ocr := deepSeekMultipart(t, map[string]string{"purpose": "text_recognition"}, "page.png", []byte("\x89PNG\r\n\x1a\nimage"))
	asrType, asr := deepSeekMultipart(t, nil, "sound.wav", deepSeekWAV(2))
	for _, tc := range []struct {
		op, typ string
		body    []byte
		reply   string
		base    float64
	}{
		{"ocr", ocrType, ocr, `{"page_count":3,"pages":[{"text":"a"},{"text":"b"},{"text":"c"}]}`, .009},
		{"asr", asrType, asr, `{"duration_ms":61001,"text":"ok"}`, .0062},
		{"tts", "application/json", []byte(`{"text":"你好, ab"}`), "", .0016},
		{"fetch", "application/json", []byte(`{"url":"https://example.com/page"}`), `{"content":"value"}`, .004},
	} {
		t.Run(tc.op, func(t *testing.T) {
			key := ratedToolsKey(2)
			h := newDeepSeekToolsHarness(t, []Account{deepSeekToolsTestAccount(11, true)}, func(call deepSeekToolsCall) (*http.Response, error) {
				if tc.op == "tts" {
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"audio/wav"}}, Body: io.NopCloser(strings.NewReader("RIFFaudio"))}, nil
				}
				return deepSeekJSONResponse(200, tc.reply), nil
			})
			w := httptest.NewRecorder()
			h.serve(t, ctx, w, key, tc.op, tc.typ, tc.body)
			require.Equal(t, 200, w.Code)
			cp := h.journal.settled(t)
			require.NotNil(t, cp)
			require.InDelta(t, tc.base, cp.Usage.TotalCost, 1e-12)
			require.InDelta(t, tc.base*2, cp.Command.BalanceCost, 1e-12)
			require.Equal(t, 2., cp.Usage.RateMultiplier)
			h.requireReservationReleased(t)
		})
	}
}

func TestDeepSeekGroupToolOverrideAdmissionRetryAndFailure(t *testing.T) {
	ctx := context.Background()
	for _, mode := range []string{"retry", "timeout", "quota", "team", "zero", "missing", "empty"} {
		t.Run(mode, func(t *testing.T) {
			key := ratedToolsKey(2)
			key.User.Balance = .003
			op := "search"
			switch mode {
			case "quota":
				key.Quota = .002
			case "team":
				key.team = &teamRequest{}
			case "zero":
				key.Group.ModelPricing[1] = ratedTool("search", 0)
			case "missing":
				key.Group.ModelPricing = key.Group.ModelPricing[:3]
				op = "tts"
			}
			accounts := []Account{deepSeekToolsTestAccount(11, true), deepSeekToolsTestAccount(12, true)}
			for i := range accounts {
				accounts[i].Extra["deepseek_search_cost_per_call"] = .005
			}
			var h *deepSeekToolsHarness
			repo := &userGroupRateResolverRepoStub{rate: deepSeekPrice(.5)}
			h = newDeepSeekToolsHarness(t, accounts, func(call deepSeekToolsCall) (*http.Response, error) {
				if mode != "zero" {
					h.cache.mu.Lock()
					var pending float64
					for _, amount := range h.cache.res {
						pending += amount
					}
					h.cache.mu.Unlock()
					require.Equal(t, .003, pending)
				}
				if mode == "retry" && h.callCount() == 1 {
					repo.rate = deepSeekPrice(3)
					h.svc.userGroupRateResolver.cache.Flush()
					return deepSeekJSONResponse(429, "{}"), nil
				}
				if mode == "timeout" {
					return deepSeekJSONResponse(408, "{}"), nil
				}
				if mode == "empty" {
					return deepSeekJSONResponse(200, `{"results":[]}`), nil
				}
				return deepSeekJSONResponse(200, `{"results":[{"title":"A","url":"https://example.com"}]}`), nil
			})
			h.svc.userGroupRateResolver = newUserGroupRateResolver(repo, nil, time.Minute, nil, "test")
			w := httptest.NewRecorder()
			body := []byte(`{"query":"fixture"}`)
			if op == "tts" {
				body = []byte(`{"text":"fixture"}`)
			}
			h.serve(t, ctx, w, key, op, "application/json", body)
			switch mode {
			case "team", "quota", "missing":
				require.GreaterOrEqual(t, w.Code, 400)
				require.Zero(t, h.callCount())
				require.Nil(t, h.journal.settled(t))
			case "timeout":
				require.Equal(t, 1, h.callCount())
				require.Nil(t, h.journal.settled(t))
				h.requireReservationReleased(t)
			case "zero", "empty":
				require.Equal(t, 200, w.Code)
				require.Zero(t, h.journal.settled(t).Command.BalanceCost)
				require.Zero(t, h.cache.count())
			case "retry":
				require.Equal(t, 2, h.callCount())
				cp := h.journal.settled(t)
				require.Equal(t, .003, cp.Command.BalanceCost)
				require.Equal(t, .005, *cp.Usage.AccountStatsCost)
				require.Equal(t, .5, cp.Usage.RateMultiplier)
				require.Equal(t, 1, repo.calls)
				h.requireReservationReleased(t)
			}
		})
	}
}

func TestDeepSeekGroupToolHostedFrozenRate(t *testing.T) {
	for _, protocol := range []string{"chat", "messages", "responses"} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", protocol, stream), func(t *testing.T) {
				key := ratedToolsKey(2)
				require.NoError(t, key.Group.FreezeSmartRouteRate(key.UserID, .5))
				account := deepSeekToolsTestAccount(11, true)
				account.Credentials["api_protocol"] = "chat_completions"
				account.Extra["deepseek_search_cost_per_call"] = .005
				account.Extra["deepseek_fetch_cost_per_call"] = .001
				models := 0
				var h *deepSeekToolsHarness
				h = newDeepSeekToolsHarness(t, []Account{account}, func(call deepSeekToolsCall) (*http.Response, error) {
					switch call.path {
					case "/v1/tools/search":
						return deepSeekJSONResponse(200, `{"results":[{"title":"A","url":"https://example.com"}]}`), nil
					case "/v1/tools/fetch":
						return deepSeekJSONResponse(200, `{"content":"answer"}`), nil
					}
					models++
					id := ""
					if models <= 3 {
						id = fmt.Sprintf("call_%d", models)
					}
					req := httptest.NewRequest("POST", "/", bytes.NewReader(call.body))
					raw := deepSeekModelFixtureBody(t, req, id, fmt.Sprint(models))
					if models == 3 {
						raw = strings.Replace(raw, "sources_web_search_", "sources_web_fetch_", 1)
						var err error
						raw, err = sjson.Set(raw, "choices.0.message.tool_calls.0.function.arguments", `{"url":"https://example.com/page"}`)
						require.NoError(t, err)
					}
					return deepSeekFixtureModelResponse(t, stream, raw), nil
				})
				h.svc.resolver = NewModelPricingResolver(nil, h.svc.billingService)
				h.svc.userGroupRateResolver = newUserGroupRateResolver(&userGroupRateResolverRepoStub{rate: deepSeekPrice(4)}, nil, time.Minute, nil, "test")
				body := map[string]any{"model": "deepseek-flash", "stream": stream}
				if protocol == "responses" {
					body["input"] = "fixture"
				} else {
					body["messages"] = []any{map[string]any{"role": "user", "content": "fixture"}}
				}
				if protocol == "messages" {
					body["max_tokens"] = 128
				}
				wire, err := json.Marshal(body)
				require.NoError(t, err)
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest("POST", "/", bytes.NewReader(wire))
				c.Set("api_key", key)
				meta := OpenAIRecordUsageInput{APIKey: key, User: key.User, Account: &account, PricingAt: time.Now()}
				SetDeepSeekBillingInput(c, &meta)
				ctx := c.Request.Context()
				result, _, handled, err := h.svc.tryForwardDeepSeekTools(ctx, c, &account, wire, protocol, "")
				require.NoError(t, err)
				require.True(t, handled)
				require.Equal(t, 4, models)
				require.Len(t, h.journal.checkpoints, 7)
				for i, amount := range []float64{.005, .008, .013, .016, .021, .023, .028} {
					require.InDelta(t, amount, h.journal.checkpoints[i].Command.BalanceCost, 1e-12)
				}
				require.Equal(t, 3, h.cache.count())
				meta.Result = result
				require.NoError(t, h.svc.RecordUsage(ctx, &meta))
				require.Zero(t, h.cache.count())
				require.Equal(t, int32(3), h.cache.releaseCt.Load())
				cp := h.journal.settled(t)
				require.InDelta(t, .056, cp.Usage.TotalCost, 1e-12)
				require.InDelta(t, .028, cp.Usage.ActualCost, 1e-12)
				require.InDelta(t, .028, cp.Command.BalanceCost, 1e-12)
				require.InDelta(t, .011, cp.Usage.BillingSnapshot.DeepSeekTools.SupplierCost(), 1e-12)
				require.InDelta(t, .008, cp.Usage.BillingSnapshot.DeepSeekTools.Cost(), 1e-12)
				require.Equal(t, .5, cp.Usage.RateMultiplier)
			})
		}
	}
}

func TestDeepSeekGroupToolNoCallsOrFailedCall(t *testing.T) {
	for _, called := range []bool{false, true} {
		modelTurns := 0
		result, journal, _, err := deepSeekHostedTestFixture(t, map[string]any{"stream": true}, func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "/tools/search") {
				return deepSeekJSONResponse(200, `{"results":[]}`), nil
			}
			modelTurns++
			id := ""
			if called && modelTurns == 1 {
				id = "search"
			}
			return deepSeekFixtureModelResponse(t, true, deepSeekModelFixtureBody(t, req, id, "fixture")), nil
		}, func(c *gin.Context) {
			key := c.MustGet("api_key").(*APIKey)
			configured := ratedToolsKey(2)
			key.Group.ModelPricing = configured.Group.ModelPricing
			key.Group.SearchPricePer1k = nil
			key.Group.DeepSeekTools = configured.Group.DeepSeekTools
			key.Group.RateMultiplier = 2
		})
		require.NoError(t, err)
		require.Zero(t, result.DeepSeekTools.Cost())
		last := journal.checkpoints[len(journal.checkpoints)-1]
		require.Greater(t, last.Usage.TotalCost, 0.)
		require.InDelta(t, last.Usage.TotalCost*2, last.Usage.ActualCost, 1e-12)
	}
}

func TestDeepSeekGroupToolDefaultCacheAfterEdit(t *testing.T) {
	ctx := t.Context()
	key := ratedToolsKey(2)
	key.Group.ModelPricing[1] = ratedTool("search", 8)
	repo := &userGroupRateResolverRepoStub{}
	resolver := newUserGroupRateResolver(repo, nil, time.Minute, nil, "test")
	groups := &groupRepoStubForAdmin{getByID: key.Group}
	admin := &adminServiceImpl{groupRepo: groups}
	for i, want := range []float64{.016, .004, .004} {
		h := newDeepSeekToolsHarness(t, []Account{deepSeekToolsTestAccount(11, true), deepSeekToolsTestAccount(12, true)}, func(call deepSeekToolsCall) (*http.Response, error) {
			if i == 0 && key.Group.RateMultiplier == 2 {
				_, err := admin.UpdateGroup(ctx, key.Group.ID, &UpdateGroupInput{RateMultiplier: deepSeekPrice(.5)})
				require.NoError(t, err)
				require.Equal(t, 4., ConfiguredDeepSeekToolPricing(groups.updated)[0].Price)
				return deepSeekJSONResponse(429, "{}"), nil
			}
			return deepSeekJSONResponse(200, `{"results":[{"title":"fixture","url":"https://example.invalid/"}]}`), nil
		})
		h.svc.userGroupRateResolver = resolver
		if i == 2 {
			resolver.cache.Flush()
		}
		h.serve(t, ctx, httptest.NewRecorder(), key, "search", "application/json", []byte(`{"query":"fixture"}`))
		h.requireReservationReleased(t)
		cp := h.journal.settled(t)
		require.NotNil(t, cp)
		require.Equal(t, want, cp.Command.BalanceCost)
		require.Equal(t, want, *cp.Usage.BillingSnapshot.DeepSeekTools.ActualCost)
		require.Equal(t, want/.008, cp.Usage.RateMultiplier)
		if i == 0 {
			require.Equal(t, 2, h.callCount())
		}
	}
	require.Equal(t, 2, repo.calls)
}

func TestDeepSeekGroupToolDecimalBoundary(t *testing.T) {
	for _, tc := range []struct{ base, rate, want float64 }{
		{1.005, .375, .00037688}, {2.05, .3333, .00068327}, {.000004, 1, 0},
	} {
		for _, op := range []string{"search", "fetch"} {
			t.Run(fmt.Sprintf("%s/%g", op, tc.base), func(t *testing.T) {
				key := ratedToolsKey(tc.rate)
				key.Group.ModelPricing[1], key.Group.ModelPricing[2] = ratedTool("search", tc.base), ratedTool("fetch", tc.base)
				cfg := ConfiguredDeepSeekToolPricing(key.Group)
				require.Equal(t, tc.base, *cfg[0].BasePrice)
				estimate, ok := DeepSeekToolEstimate(key.Group, &DeepSeekToolRequest{Operation: op, EstimateUnits: 1})
				require.True(t, ok)
				require.Equal(t, tc.want, estimate)
				req := `{"query":"fixture"}`
				if op == "fetch" {
					req = `{"url":"https://example.com/page"}`
				}
				account := deepSeekToolsTestAccount(11, true)
				account.Extra["deepseek_"+op+"_cost_per_call"] = .005
				var h *deepSeekToolsHarness
				h = newDeepSeekToolsHarness(t, []Account{account}, func(call deepSeekToolsCall) (*http.Response, error) {
					h.cache.mu.Lock()
					var reserved float64
					for _, v := range h.cache.res {
						reserved += v
					}
					h.cache.mu.Unlock()
					require.Equal(t, tc.want, reserved)
					return deepSeekJSONResponse(200, `{"results":[{"title":"fixture","url":"https://example.invalid/"}],"content":"fixture"}`), nil
				})
				h.serve(t, t.Context(), httptest.NewRecorder(), key, op, "application/json", []byte(req))
				require.Zero(t, h.cache.count())
				cp := h.journal.settled(t)
				require.NotNil(t, cp)
				require.Equal(t, tc.want, cp.Command.BalanceCost)
				require.Equal(t, tc.want, cp.Usage.ActualCost)
				u := cp.Usage.BillingSnapshot.DeepSeekTools
				require.Equal(t, tc.want, u.Cost())
				require.Equal(t, tc.base, *u.SearchPricePer1K)
				require.Equal(t, tc.base, *u.FetchPricePer1K)
				require.Equal(t, .005, u.SupplierCost())
				require.Contains(t, cp.Command.DeepSeekToolFingerprint, ":per1k=")

				turn := 0
				_, journal, _, err := deepSeekHostedTestFixture(t, map[string]any{"stream": true}, func(req *http.Request) (*http.Response, error) {
					if strings.HasSuffix(req.URL.Path, "/tools/"+op) {
						return deepSeekJSONResponse(200, `{"results":[{"title":"fixture","url":"https://example.invalid/"}],"content":"fixture"}`), nil
					}
					turn++
					id := ""
					if turn <= 2 {
						id = fmt.Sprintf("call_%d", turn)
					}
					raw := deepSeekModelFixtureBody(t, req, id, fmt.Sprint(turn))
					if op == "fetch" && id != "" {
						raw = strings.Replace(raw, "sources_web_search_", "sources_web_fetch_", 1)
						var err error
						raw, err = sjson.Set(raw, "choices.0.message.tool_calls.0.function.arguments", `{"url":"https://example.com/page"}`)
						require.NoError(t, err)
					}
					return deepSeekFixtureModelResponse(t, true, raw), nil
				}, func(c *gin.Context) {
					k := c.MustGet("api_key").(*APIKey)
					k.Group.RateMultiplier = tc.rate
					k.Group.SearchPricePer1k = nil
					k.Group.DeepSeekTools = key.Group.DeepSeekTools
					k.Group.ModelPricing = key.Group.ModelPricing
				})
				require.NoError(t, err)
				require.Len(t, journal.checkpoints, 5)
				require.Equal(t, tc.want, journal.checkpoints[1].Usage.BillingSnapshot.DeepSeekTools.Cost())
				wantTwice := map[float64]float64{1.005: .00075375, 2.05: .00136653, .000004: .00000001}[tc.base]
				require.Equal(t, wantTwice, journal.checkpoints[3].Usage.BillingSnapshot.DeepSeekTools.Cost(), "round after aggregating")
			})
		}
	}
}
