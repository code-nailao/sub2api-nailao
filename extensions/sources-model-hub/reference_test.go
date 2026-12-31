package hub

import (
	"math"
	"slices"
	"testing"
)

func referenceTokenFixture() Model {
	return Model{
		ID: "unit/synthetic", Capability: Video, Enabled: true, Verified: true, Available: true,
		Params: Params{
			Resolutions: []string{"480p", "720p", "1080p", "4K"},
			Inputs:      []string{Text, Video}, GenerateAudio: true,
		},
		Pricing: map[string]string{
			"video_tokens": "0.000001", "video_tokens_without_audio": "0.0000005",
			"video_tokens_with_video_input": "0.00000025", "video_tokens_1080p": "0.000002",
			"video_tokens_1080p_with_video_input": "0.0000015", "video_tokens_4k": "0.000003",
			"video_tokens_4k_with_video_input": "0.0000025",
		},
	}
}

func TestReferenceTokenRates(t *testing.T) {
	m := referenceTokenFixture()
	rows := ReferencePrices(m, 2.5)
	if len(rows) != 24 {
		t.Fatalf("unexpected quote count: %d", len(rows))
	}
	for _, want := range []ReferencePrice{
		{Unit: "second", Variant: "video_with_audio", Resolution: "480p", Estimated: true, USD: "0.0096075", Credit: "0.02401875"},
		{Unit: "second", Variant: "video_without_audio", Resolution: "720p", Estimated: true, USD: "0.0108", Credit: "0.027"},
		{Unit: "second", Variant: "video_input", Resolution: "720p", Estimated: true, USD: "0.0054", Credit: "0.0135"},
		{Unit: "second", Variant: "video_without_audio", Resolution: "1080p", Estimated: true, USD: "0.0972", Credit: "0.243"},
		{Unit: "second", Variant: "video_input", Resolution: "1080p", Estimated: true, USD: "0.0729", Credit: "0.18225"},
		{Unit: "second", Variant: "video_with_audio", Resolution: "4K", Estimated: true, USD: "0.5832", Credit: "1.458"},
		{Unit: "million_tokens", Variant: "video_input", Resolution: "4K", USD: "2.5", Credit: "6.25"},
	} {
		if !slices.Contains(rows, want) {
			t.Errorf("missing quote %+v", want)
		}
	}
}

func TestReferencePublishedDimensionsOnly(t *testing.T) {
	m := referenceTokenFixture()
	m.DiscoveredParams = new(m.Params)
	m.Params = Params{Resolutions: []string{"720p", "720P", "unrecognized"}, Inputs: []string{Text}}
	m.Pricing["_digest"] = "secret"
	m.Pricing["untrusted"] = "1"
	m.Pricing["video_tokens_unrecognized"] = "2"
	got := ReferencePrices(m, 0)
	want := []ReferencePrice{
		{Unit: "second", Variant: "video_without_audio", Resolution: "720p", Estimated: true, USD: "0.0108", Credit: "0"},
		{Unit: "million_tokens", Variant: "video_without_audio", Resolution: "720p", USD: "0.5", Credit: "0"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("unexpected published rates: %+v", got)
	}
	m.Params.AspectRatios = []string{"1:1"}
	if got := ReferencePrices(m, 0); !slices.Equal(got, want[1:]) {
		t.Fatal("should omit estimates for unsupported frame geometry")
	}
	m.Params.RequiredInputs = []string{Video}
	if got := ReferencePrices(m, 1); len(got) != 0 {
		t.Fatal("required video and missing permission should not show ordinary output rates")
	}
}

func TestReferencePricesFailClosed(t *testing.T) {
	m := referenceTokenFixture()
	for _, flag := range []*bool{&m.Available, &m.Verified, &m.Enabled} {
		*flag = false
		if got := ReferencePrices(m, 1); got != nil {
			t.Fatal("disabled model may not publish reference prices")
		}
		*flag = true
	}
	for _, rate := range []float64{math.NaN(), math.Inf(1), -1} {
		if got := ReferencePrices(m, rate); got != nil {
			t.Fatal("invalid multiplier should not produce a quote")
		}
	}
	m.MaxCost = "99"
	m.Params = Params{Resolutions: []string{"720p"}}
	m.Pricing = map[string]string{"video_tokens": "1"}
	for _, raw := range []string{"", "-1", "NaN", " 1", "1.2.3", "1e10", "0", "0.0", "99999999999999999"} {
		m.Pricing["video_tokens_720p"] = raw
		if got := ReferencePrices(m, 1); got != nil {
			t.Errorf("malformed or zero tariff must not fall through to a generic tariff or ceiling: %q", raw)
		}
	}
}

func TestReferenceTokenGeometryAndInputFallback(t *testing.T) {
	m := referenceTokenFixture()
	m.Pricing = map[string]string{"video_tokens": "0.000003", "video_tokens_2k": "0.000006"}
	m.Params.Resolutions = []string{"2K"}
	m.DisableAudio = true
	want := []ReferencePrice{{Unit: "million_tokens", Variant: "video_without_audio", Resolution: "2K", USD: "6", Credit: "9"}}
	if got := ReferencePrices(m, 1.5); !slices.Equal(got, want) {
		t.Fatalf("no speculative frame or input costs: %+v", got)
	}
	m.Params.Resolutions = nil
	want[0].Resolution, want[0].USD, want[0].Credit = "", "3", "4.5"
	if got := ReferencePrices(m, 1.5); !slices.Equal(got, want) {
		t.Fatalf("unexpected base token rate: %+v", got)
	}
}
