package hub

import (
	"slices"
	"testing"
)

func TestReferencePricesNonVideoUnits(t *testing.T) {
	for _, tc := range []struct {
		capability string
		inputs     []string
		pricing    map[string]string
		want       []ReferencePrice
	}{
		{Image, []string{Text, Image}, map[string]string{
			"image_output": "0.000002", "image_token": "0.000002", "image": "0.25",
		}, []ReferencePrice{
			{Unit: "million_tokens", Variant: "output", USD: "2", Credit: "3"},
			{Unit: "image", Variant: "reference_image", USD: "0.25", Credit: "0.375"},
		}},
		{Image, []string{Text}, map[string]string{"image_output": "0.000002", "image": "0.25"},
			[]ReferencePrice{{Unit: "million_tokens", Variant: "output", USD: "2", Credit: "3"}}},
		{Text, nil, map[string]string{"prompt": "0.000002", "completion": "0.000004"},
			[]ReferencePrice{
				{Unit: "million_tokens", Variant: "input", USD: "2", Credit: "3"},
				{Unit: "million_tokens", Variant: "output", USD: "4", Credit: "6"},
			}},
		{Speech, []string{Text}, map[string]string{"prompt": "0.000012", "completion": "0", "_digest": "private"},
			[]ReferencePrice{{Unit: "million_characters", Variant: "input", USD: "12", Credit: "18"}}},
		{Transcription, []string{"audio"}, map[string]string{"prompt": "0.00012", "completion": "0.0"},
			[]ReferencePrice{{Unit: "second", Variant: "audio", USD: "0.00012", Credit: "0.00018"}}},
		{Decisions, nil, map[string]string{"request": "0.125"},
			[]ReferencePrice{{Unit: "request", USD: "0.125", Credit: "0.1875"}}},
		{Rerank, nil, map[string]string{"request": "0.125"},
			[]ReferencePrice{{Unit: "search_unit", USD: "0.125", Credit: "0.1875"}}},
		{Rerank, nil, map[string]string{"prompt": "0.00000004", "completion": "0"},
			[]ReferencePrice{{Unit: "million_tokens", Variant: "input", USD: "0.04", Credit: "0.06"}}},
		{Embeddings, nil, map[string]string{"prompt": "0.00000002"},
			[]ReferencePrice{{Unit: "million_tokens", Variant: "input", USD: "0.02", Credit: "0.03"}}},
	} {
		m := Model{ID: "unit/sample", Capability: tc.capability, Enabled: true, Verified: true, Available: true,
			MaxCost: "10", Params: Params{Inputs: tc.inputs}, Pricing: tc.pricing}
		if got := ReferencePrices(m, 1.5); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.capability, got, tc.want)
		}
	}
}

func TestReferencePricesAmbiguousAudioTariffs(t *testing.T) {
	for _, capability := range []string{Speech, Transcription} {
		for _, pricing := range []map[string]string{
			{"prompt": "0.0002"},
			{"prompt": "0.0002", "completion": "."},
			{"prompt": "0.0002", "completion": "0.0003"},
			{"prompt": "0.0002", "completion": "0", "audio_output": "0.003"},
		} {
			m := Model{ID: "unit/sample", Capability: capability, Enabled: true, Verified: true,
				Available: true, MaxCost: "10", Pricing: pricing}
			if got := ReferencePrices(m, 1.5); len(got) != 0 {
				t.Errorf("%s: ambiguous audio units published %+v", capability, got)
			}
		}
	}
}
