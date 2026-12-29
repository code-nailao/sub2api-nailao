//go:build unit

package service

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func sourcesQualityCard() ChannelModelPricing {
	return ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{"gpt-image-2"}, BillingMode: BillingModeImage,
		PerRequestPrice: testPtrFloat64(1), Intervals: []PricingInterval{
			{TierLabel: "quality=high", PerRequestPrice: testPtrFloat64(2)},
			{TierLabel: "quality=max", PerRequestPrice: testPtrFloat64(3)},
			{TierLabel: "quality=xhigh", PerRequestPrice: testPtrFloat64(3)},
			{TierLabel: "size>2560", PerRequestPrice: testPtrFloat64(4)},
		}}
}

func TestSourcesImageQualityPricing(t *testing.T) {
	card := sourcesQualityCard()
	require.NoError(t, validateChannelConfig([]ChannelModelPricing{card}, nil))
	for _, tc := range []struct {
		quality, size string
		explicit      bool
		price         float64
	}{
		{"", "auto", false, 1}, {"medium", "2560x1536", false, 1}, {"", "2049x2049", false, 1},
		{"high", "2560x2560", false, 2}, {"max", "1024x1024", false, 3}, {"xhigh", "", false, 3},
		{"low", "2561x768", false, 4}, {"high", "768×2561", false, 4}, {"max", "768*2800", false, 4},
		{"", "4k", false, 4}, {"high", "1024x1024", true, 4}, {"high", "auto", false, 2},
	} {
		t.Run(tc.quality+"_"+tc.size, func(t *testing.T) {
			bs, r := newTokenCostTestEnv(t, PlatformOpenAI, []ChannelModelPricing{card}, nil)
			svc := &OpenAIGatewayService{resolver: r, billingService: bs}
			g := enabledGroup(PlatformOpenAI)
			k := &APIKey{Group: g, GroupID: &g.ID}
			attr := SourcesImagePricingRequest{Quality: tc.quality, Size: tc.size, Explicit4K: tc.explicit}
			result := &OpenAIForwardResult{ImageCount: 2, ImageEndpoint: true, ImagePricing: attr, ImageSize: "4K"}
			ctx := context.Background()
			got := svc.calculateOpenAIImageCost(ctx, "gpt-image-2", k, result, .75)
			require.InDelta(t, 2*tc.price*.75, got.ActualCost, 1e-10)
			dep := inflightEstimateDeps{resolver: r, billing: bs, cfg: &config.Config{}}
			held := dep.estimateOne(ctx, k, "gpt-image-2", InflightEstimateRequest{Kind: InflightEstimateImage, Units: 2, ImagePricing: attr}, 1, .75)
			require.InDelta(t, got.ActualCost, held, 1e-10)
			// A configured fixed group price still overrides a channel card.
			g.ImagePrice4K = testPtrFloat64(5)
			require.InDelta(t, 7.5, svc.calculateOpenAIImageCost(ctx, "gpt-image-2", k, result, .75).ActualCost, 1e-10)
			g.ModelPricing = []ChannelModelPricing{card}
			require.InDelta(t, got.ActualCost, svc.calculateOpenAIImageCost(ctx, "gpt-image-2", k, result, .75).ActualCost, 1e-10)
		})
	}
}

func TestSourcesImageQualityForwardAndCharge(t *testing.T) {
	for _, tc := range []struct {
		name         string
		edit, stream bool
		field, value string
		want         float64
	}{
		{"generation", false, false, "quality", "high", 2},
		{"edit", true, false, "quality", "xhigh", 3},
		{"stream", false, true, "quality", "max", 3},
		{"edit_stream", true, true, "quality", "high", 2},
		{"alternate", false, false, "image_size", "4K", 4},
		{"edit_resolution", true, false, "resolution", "4k", 4},
		{"output_resolution", false, false, "output_resolution", "4K", 4},
		{"size", true, false, "size", "2752x1536", 4},
		{"normal", false, false, "quality", "medium", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := "gpt-image-2"
			path, typ := openAIImagesGenerationsEndpoint, "application/json"
			body := []byte(fmt.Sprintf(`{"model":"%s","prompt":"fixture","stream":%t,"%s":"%s"}`, model, tc.stream, tc.field, tc.value))
			if tc.edit {
				path = openAIImagesEditsEndpoint
				var buf bytes.Buffer
				w := multipart.NewWriter(&buf)
				require.NoError(t, w.WriteField("model", model))
				require.NoError(t, w.WriteField("prompt", "fixture"))
				require.NoError(t, w.WriteField("stream", fmt.Sprint(tc.stream)))
				require.NoError(t, w.WriteField(tc.field, tc.value))
				file, err := w.CreateFormFile("image", "fixture.png")
				require.NoError(t, err)
				_, err = file.Write(b64BackfillPNGBytes)
				require.NoError(t, err)
				require.NoError(t, w.Close())
				body, typ = buf.Bytes(), w.FormDataContentType()
			}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
			c.Request.Header.Set("Content-Type", typ)
			reply, mime := `{"data":[{"b64_json":"aW1hZ2U="}]}`, "application/json"
			if tc.stream {
				event := "image_generation.completed"
				if tc.edit {
					event = "image_edit.completed"
				}
				reply, mime = fmt.Sprintf("data: {\"type\":\"%s\",\"b64_json\":\"aW1hZ2U=\",\"size\":\"1024x1024\"}\n\n", event), "text/event-stream"
			}
			upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {mime}, "X-Request-Id": {"fixture"}}, Body: io.NopCloser(strings.NewReader(reply))}}
			usage := &openAIRecordUsageLogRepoStub{inserted: true}
			user := &openAIRecordUsageUserRepoStub{}
			svc := newOpenAIRecordUsageServiceForTest(usage, user, &openAIRecordUsageSubRepoStub{}, nil)
			svc.httpUpstream = upstream
			_, svc.resolver = newTokenCostTestEnv(t, PlatformOpenAI, []ChannelModelPricing{sourcesQualityCard()}, nil)
			g := enabledGroup(PlatformOpenAI)
			g.RateMultiplier = 1
			key := &APIKey{ID: 10, GroupID: &g.ID, Group: g}
			c.Set("api_key", key)
			req, err := svc.ParseOpenAIImagesRequest(c, body)
			require.NoError(t, err)
			acct := sourcesImageResultAccount()
			result, err := svc.ForwardImages(c.Request.Context(), c, acct, body, req, "")
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Equal(t, 1, result.ImageCount)
			require.Equal(t, req.ImagePricingRequest(), result.ImagePricing)
			require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{Result: result, APIKey: key, User: &User{ID: 20}, Account: acct}))
			require.NotNil(t, usage.lastLog)
			require.Nil(t, usage.lastLog.ReasoningEffort)
			require.InDelta(t, tc.want, usage.lastLog.ActualCost, 1e-10)
			require.InDelta(t, tc.want, user.lastAmount, 1e-10)
		})
	}
}

func TestSourcesImageQualityConditionValidation(t *testing.T) {
	for _, change := range []func(*ChannelModelPricing){
		func(p *ChannelModelPricing) { p.Intervals = append(p.Intervals, p.Intervals[0]) },
		func(p *ChannelModelPricing) { p.Intervals[0].PerRequestPrice = nil },
		func(p *ChannelModelPricing) { p.Intervals[0].TierLabel = "quality=HIGH" },
		func(p *ChannelModelPricing) { p.Intervals[0].TierLabel = "size>256" },
		func(p *ChannelModelPricing) { p.PerRequestPrice = nil },
	} {
		card := sourcesQualityCard()
		change(&card)
		require.Error(t, validateChannelConfig([]ChannelModelPricing{card}, nil))
	}
}

func TestSourcesImageQualityDoesNotStack(t *testing.T) {
	card := sourcesQualityCard()
	card.ReasoningEffortMultipliers = map[string]float64{"high": 3}
	bs, r := newTokenCostTestEnv(t, PlatformOpenAI, []ChannelModelPricing{card}, nil)
	svc := &OpenAIGatewayService{resolver: r, billingService: bs}
	g := enabledGroup(PlatformOpenAI)
	k := &APIKey{Group: g, GroupID: &g.ID}
	effort := "high"
	result := &OpenAIForwardResult{ImageCount: 1, ImagePricing: SourcesImagePricingRequest{Quality: "high"}, ReasoningEffort: &effort}
	cost := func() float64 {
		return svc.calculateOpenAIImageCost(context.Background(), "gpt-image-2", k, result, 1).ActualCost
	}
	require.Equal(t, 2., cost())
	result.ImagePricing = SourcesImagePricingRequest{}
	require.Equal(t, 3., cost())
	result.ReasoningEffort = nil
	require.Equal(t, 1., cost())
	card.Intervals = nil
	g.ModelPricing = []ChannelModelPricing{card}
	result.ImagePricing.Quality = "high"
	require.Equal(t, 1., cost(), "quality must not activate an old reasoning multiplier")
}
