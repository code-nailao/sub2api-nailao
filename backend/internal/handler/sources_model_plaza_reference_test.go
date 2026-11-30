//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestModelPlazaReferenceOverlayIsDisplayOnly(t *testing.T) {
	groups := []service.PlazaGroup{{ID: 1, Platform: "kimi", Models: []service.PlazaModel{{Name: "MODEL-A", Platform: "kimi", Pricing: &service.ChannelModelPricing{InputPrice: testPtr(4e-6)}, OfficialPricing: &service.PlazaOfficialPricing{InputPrice: testPtr(3e-6), OutputPrice: testPtr(8e-6), CacheWrite1hPrice: testPtr(9e-6)}}}}, {ID: 2, IsExclusive: true, Models: []service.PlazaModel{{Name: "secret-model", Platform: "kimi"}}}}
	visible := toLocalizedModelPlazaGroups(filterPlazaVisibleGroups(groups, nil, false), nil, "")
	refs := &service.ModelPlazaReferencePrices{Entries: []service.ModelPlazaReferenceEntry{{Platform: "kimi", Model: "model-a", Currency: "CNY", SourceURL: "https://example.com/pricing", ModelPlazaReferenceAmounts: service.ModelPlazaReferenceAmounts{InputPrice: testPtr(20e-6), CacheReadPrice: testPtr(0)}}}}
	before, _ := json.Marshal(visible[0].Models[0].Pricing)
	applyModelPlazaReferences(visible, refs)
	require.Len(t, visible, 1)
	m := visible[0].Models[0]
	require.Equal(t, "CREDIT", m.PricingCurrency)
	require.Equal(t, "CNY", m.OfficialPricing.Currency)
	require.Equal(t, 20e-6, *m.OfficialPricing.InputPrice)
	require.NotNil(t, m.OfficialPricing.CacheReadPrice)
	require.Zero(t, *m.OfficialPricing.CacheReadPrice)
	require.Nil(t, m.OfficialPricing.OutputPrice)
	require.Nil(t, m.OfficialPricing.CacheWrite1hPrice)
	after, _ := json.Marshal(m.Pricing)
	require.Equal(t, string(before), string(after))
	require.Equal(t, 3e-6, *groups[0].Models[0].OfficialPricing.InputPrice)
}

func TestModelPlazaReferenceCurrencyAndExactMatch(t *testing.T) {
	for _, tc := range []struct{ platform, model string }{{"deepseek", "model"}, {"openai", "glm-test"}, {"openai", "hystrix"}, {"openai", "qwen3"}, {"openai", "gpt-test"}} {
		dto := toModelPlazaGroupDTO(&service.PlazaGroup{Models: []service.PlazaModel{{Platform: tc.platform, Name: tc.model}}}, nil)
		require.Equal(t, "CREDIT", dto.Models[0].PricingCurrency)
	}
	groups := []modelPlazaGroup{{Models: []modelPlazaModel{{Name: "model-a", Platform: "openai", OfficialPricing: &modelPlazaOfficialPricing{Currency: "USD", InputPrice: testPtr(1)}}, {Name: "model-ab", Platform: "kimi", OfficialPricing: &modelPlazaOfficialPricing{Currency: "USD", InputPrice: testPtr(2)}}}}}
	applyModelPlazaReferences(groups, &service.ModelPlazaReferencePrices{Entries: []service.ModelPlazaReferenceEntry{{Platform: "kimi", Model: "model-a", Currency: "CNY", ModelPlazaReferenceAmounts: service.ModelPlazaReferenceAmounts{InputPrice: testPtr(3)}}}})
	require.Equal(t, "CREDIT", groups[0].Models[0].PricingCurrency)
	require.Equal(t, "CREDIT", groups[0].Models[1].PricingCurrency)
	require.Equal(t, "USD", groups[0].Models[0].OfficialPricing.Currency)
	require.Equal(t, "USD", groups[0].Models[1].OfficialPricing.Currency)
}

func TestModelPlazaReferenceIntervalImagePrices(t *testing.T) {
	groups := []modelPlazaGroup{{Models: []modelPlazaModel{{Name: "model-a", Platform: "kimi"}}}}
	refs := &service.ModelPlazaReferencePrices{Entries: []service.ModelPlazaReferenceEntry{{Platform: "kimi", Model: "model-a", Currency: "CNY", Intervals: []service.ModelPlazaReferenceInterval{{MinTokens: 0, ModelPlazaReferenceAmounts: service.ModelPlazaReferenceAmounts{InputPrice: testPtr(2), ImageInputPrice: testPtr(3), ImageOutputPrice: testPtr(0)}}}}}}
	applyModelPlazaReferences(groups, refs)
	raw, err := json.Marshal(groups[0].Models[0].OfficialPricing)
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(raw, &decoded))
	interval := decoded["intervals"].([]any)[0].(map[string]any)
	require.Equal(t, float64(3), interval["image_input_price"])
	require.Equal(t, float64(0), interval["image_output_price"])
	require.Equal(t, float64(2), interval["input_price"])
}

type referenceFailureSettings struct{ service.SettingRepository }

func (referenceFailureSettings) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	for _, key := range keys {
		if key == service.SettingKeyModelPlazaReferencePrices {
			return nil, errors.New("reference storage unavailable")
		}
	}
	return map[string]string{service.SettingKeyModelPlazaEnabled: "true"}, nil
}
func TestModelPlazaReferenceReadFailureStopsResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewModelPlazaHandler(service.NewModelPlazaService(plazaVaryChannelRepo{}, plazaVaryGroupRepo{}, nil, nil, nil), nil, service.NewSettingService(referenceFailureSettings{}, &config.Config{}))
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/model-plaza", nil)
	h.Get(c)
	require.Equal(t, http.StatusInternalServerError, w.Code)
}
