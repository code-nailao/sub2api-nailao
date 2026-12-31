package hub

import (
	"slices"
	"testing"
)

func TestReferenceSecondPrices(t *testing.T) {
	for _, tc := range []struct {
		name    string
		params  Params
		pricing map[string]string
		want    []ReferencePrice
	}{
		{
			name:   "resolution takes precedence over the base price",
			params: Params{Resolutions: []string{"720p", "2k", "2K"}},
			pricing: map[string]string{
				"duration_seconds": "3", "duration_seconds_720p": "1.5",
				"duration_seconds_1080p": "0.5", "input_video_seconds_720p": "1", "reference_input_images": "1",
			},
			want: []ReferencePrice{
				{Unit: "second", Variant: "video", Resolution: "720p", USD: "1.5", Credit: "3"},
				{Unit: "second", Variant: "video", Resolution: "2K", USD: "3", Credit: "6"},
			},
		},
		{
			name:   "cost per reference image applies to frames",
			params: Params{Resolutions: []string{"480p"}, Frames: []string{"first_frame"}},
			pricing: map[string]string{
				"cents_per_video_output_second_480p": "35", "cents_per_image_input": "2.5",
				"minimum_cents_per_generation": "125", "cents_per_second_video_continuation_480p": "9",
			},
			want: []ReferencePrice{
				{Unit: "second", Variant: "video", Resolution: "480p", USD: "0.35", Credit: "0.7"},
				{Unit: "image", Variant: "reference_image", USD: "0.025", Credit: "0.05"},
				{Unit: "request", Variant: "minimum", USD: "1.25", Credit: "2.5"},
			},
		},
		{
			name:   "only available quality and reference modes",
			params: Params{Resolutions: []string{"4K"}, Qualities: []string{"high", "internal"}, Inputs: []string{Text, Video}},
			pricing: map[string]string{
				"cents_per_second_output_high_4k": "130", "cents_per_second_reference_high_4k": "150",
				"cents_per_second_output_low_4k": "20", "cents_per_second_output_internal_4k": "7",
				"video_input_seconds": "2", "reference_images": "0.25",
			},
			want: []ReferencePrice{
				{Unit: "second", Variant: "video", Resolution: "4K", Quality: "high", USD: "1.3", Credit: "2.6"},
				{Unit: "second", Variant: "video_input", Resolution: "4K", USD: "2", Credit: "4"},
				{Unit: "second", Variant: "reference", Resolution: "4K", Quality: "high", USD: "1.5", Credit: "3"},
			},
		},
		{
			name:   "audio disabled and reference video unavailable",
			params: Params{Resolutions: []string{"720p"}},
			pricing: map[string]string{
				"duration_seconds_with_audio_720p": "4", "duration_seconds_without_audio": "2",
				"reference_duration_seconds_720p": "3", "input_video_seconds_720p": "1",
			},
			want: []ReferencePrice{
				{Unit: "second", Variant: "video_without_audio", Resolution: "720p", USD: "2", Credit: "4"},
			},
		},
		{
			name:   "audio variants with no resolution",
			params: Params{GenerateAudio: true},
			pricing: map[string]string{
				"duration_seconds_with_audio": "7", "duration_seconds_without_audio": "5",
				"duration_seconds_with_audio_720p": "3",
			},
			want: []ReferencePrice{
				{Unit: "second", Variant: "video_with_audio", USD: "7", Credit: "14"},
				{Unit: "second", Variant: "video_without_audio", USD: "5", Credit: "10"},
			},
		},
		{
			name:   "base and reference output rates with a separate frame charge",
			params: Params{Resolutions: []string{"768P"}, Frames: []string{"first_frame"}},
			pricing: map[string]string{
				"duration_seconds_768p": "1.125", "reference_duration_seconds_768p": "2",
				"reference_input_images": "3", "long_duration_seconds_768p": "10",
			},
			want: []ReferencePrice{
				{Unit: "second", Variant: "video", Resolution: "768p", USD: "1.125", Credit: "2.25"},
				{Unit: "second", Variant: "reference", Resolution: "768p", USD: "2", Credit: "4"},
				{Unit: "image", Variant: "reference_image", USD: "3", Credit: "6"},
			},
		},
		{
			name:   "separate output and input seconds",
			params: Params{Resolutions: []string{"720p"}, Inputs: []string{Text, Video}},
			pricing: map[string]string{
				"video_output_seconds_720p": "0.125", "video_input_seconds": "0.375",
			},
			want: []ReferencePrice{
				{Unit: "second", Variant: "video", Resolution: "720p", USD: "0.125", Credit: "0.25"},
				{Unit: "second", Variant: "video_input", Resolution: "720p", USD: "0.375", Credit: "0.75"},
			},
		},
		{
			name:   "no fallthrough from malformed or unpublished skus",
			params: Params{Resolutions: []string{"1080p", "private", "720p"}, Inputs: []string{Text}},
			pricing: map[string]string{
				"duration_seconds": "1", "duration_seconds_private": "1",
				"duration_seconds_1080p": "-2", "duration_seconds_720p": "0",
				"long_duration_seconds_1080p": "9", "video_input_seconds": "3", "reference_images": "5",
				"cents_per_second_reference_720p": "90", "cents_per_second_video_continuation": "3",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Model{ID: "unit/sample", Capability: Video, Params: tc.params, Pricing: tc.pricing,
				Enabled: true, Verified: true, Available: true, MaxCost: "50"}
			got := ReferencePrices(m, 2)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
