package hub

import (
	"maps"
	"testing"
)

func videoHoldModel() Model {
	return Model{
		ID: "example/motion", Capability: Video, Verified: true, Enabled: true, Available: true, MaxCost: "100",
		Params: Params{Durations: []int{4, 5, 15, -1}, Resolutions: []string{"480p", "720p", "1080p", "4K"},
			Sizes:  []string{"480x640", "480x1120", "1280x720", "1680x720", "1080x2520", "5040x2160"},
			Inputs: []string{Text, Video, Image, "audio"}, GenerateAudio: true, Frames: []string{"first_frame", "last_frame"}},
		Pricing: map[string]string{"video_tokens": "0.00001", "video_tokens_without_audio": "0.00001",
			"video_tokens_with_video_input": "0.000006", "video_tokens_1080p": "0.00002",
			"video_tokens_4k": "0.00003", "prompt": "0", "completion": "0", "_digest": "private"},
	}
}

func TestVideoCeilingUsesDispatchedTier(t *testing.T) {
	m := videoHoldModel()
	for _, tc := range []struct {
		request, want string
	}{
		{`"duration":4,"resolution":"480p"`, "0.6048"},
		{`"duration":4,"resolution":"720p","aspect_ratio":"16:9"`, "1.3608"},
		{`"duration":4,"size":"1280x720"`, "1.3608"},
		{`"duration":4,"resolution":"1080p","generate_audio":false`, "6.1236"},
		{`"duration":4,"resolution":"4K","generate_audio":true`, "36.7416"},
		{`"duration":-1,"resolution":"720p"`, "5.103"},
		{`"duration":4,"resolution":"720p","frame_images":[{"type":"image_url"}]`, "1.3608"},
		{`"duration":4,"resolution":"720p","input_references":[{"type":"image_url"},{"type":"audio_url"}]`, "1.3608"},
		{`"duration":4,"resolution":"720p","input_references":[{"type":"audio_url"},{"type":"video_url"},{"type":"video_url"}]`, "3.87828"},
	} {
		req := PreparedVideoSpec([]byte(`{"model":"example/motion",` + tc.request + `}`))
		if got := VideoCeiling(m, req); got != tc.want {
			t.Errorf("%s: ceiling %s, want %s", tc.request, got, tc.want)
		}
	}
	body, err := Prepare("/videos", []byte(`{"model":"example/motion","prompt":"example"}`), m)
	if err != nil || VideoCeiling(m, PreparedVideoSpec(body)) != "0.6048" {
		t.Fatal("default duration and resolution were not quoted from the prepared dispatch")
	}
}

func TestVideoCeilingUsesDiscoveredBounds(t *testing.T) {
	m := videoHoldModel()
	source := m.Params
	source.Durations = []int{4, 5, 30}
	m.DiscoveredParams = &source
	m.Params.Durations = []int{4}
	m.Params.Sizes = []string{"1280x720"}
	spec := PreparedVideoSpec([]byte(`{"model":"example/motion","duration":4,"resolution":"720p","input_references":[{"type":"video_url"}]}`))
	if got := VideoCeiling(m, spec); got != "6.94008" {
		t.Fatalf("used restricted duration or area for linked input, got %s", got)
	}
	m.Pricing["video_tokens_with_video_input"] = "0.0000001"
	if got := VideoCeiling(m, spec); got != "1.3608" {
		t.Fatalf("ignored no-input floor, got %s", got)
	}
	m.Pricing["video_tokens_with_video_input"] = "0.000006"
	source.Sizes = []string{"1280x720", "834x1112", "1470x630"}
	if got := VideoCeiling(m, PreparedVideoSpec([]byte(`{"model":"example/motion","duration":4,"resolution":"720p"}`))); got != "1.04334" {
		t.Fatalf("wrong rounded pixel budget %s", got)
	}
}

func TestVideoCeilingRetainsReviewedLimit(t *testing.T) {
	m := videoHoldModel()
	for _, bad := range []string{
		`null`, `[]`, `{}`, `{"model":"different","duration":4,"resolution":"720p"}`,
		`{"model":"example/motion","duration":99,"size":"1280x720"}`,
		`{"model":"example/motion","duration":4,"size":"1280x720","resolution":"720p"}`,
		`{"model":"example/motion","duration":4,"resolution":"other"}`,
		`{"model":"example/motion","duration":4,"size":"720x1280"}`,
		`{"model":"example/motion","duration":4,"size":"1280x720","quality":"high"}`,
		`{"model":"example/motion","duration":4,"resolution":"720p","task":"edit"}`,
		`{"model":"example/motion","duration":4,"resolution":"720p","input_references":[{"type":"other"}]}`,
		`{"model":"example/motion","duration":4,"resolution":"4K","input_references":[{"type":"video_url"}]}`,
	} {
		if got := VideoCeiling(m, PreparedVideoSpec([]byte(bad))); got != m.MaxCost {
			t.Errorf("unexpected discount on %s: %s", bad, got)
		}
	}
	spec := PreparedVideoSpec([]byte(`{"model":"example/motion","duration":4,"resolution":"720p"}`))
	for _, bad := range []func(*Model){
		func(v *Model) { v.MaxCost = "1" },
		func(v *Model) { v.Verified = false },
		func(v *Model) { v.Capability = Image },
		func(v *Model) { v.Params.Sizes = []string{"1280x720", "1200x980"} },
		func(v *Model) { v.Params.Sizes = []string{"1280x720", "invalid"} },
		func(v *Model) { v.Pricing["duration_seconds"] = "0.1" },
		func(v *Model) { v.Pricing["prompt"] = "0.1" },
		func(v *Model) { v.Pricing["video_tokens"] = "" },
		func(v *Model) { v.Pricing["video_tokens"] = "0" },
		func(v *Model) { delete(v.Pricing, "video_tokens_without_audio") },
	} {
		v := m
		v.Pricing = maps.Clone(m.Pricing)
		bad(&v)
		if got := VideoCeiling(v, spec); got != v.MaxCost {
			t.Errorf("discounted an unrecognized schedule: %s", got)
		}
	}
}

func TestVideoCeilingDoesNotNarrowOpaqueTariffs(t *testing.T) {
	m := videoHoldModel()
	p, err := catalogPricing(catalogEntry{Pricing: map[string]any{"prompt": "0", "completion": "0"}}, catalogDetail{
		SKUs: map[string]any{"video_tokens": "0.00001", "video_tokens_without_audio": "0.00001", "unknown_extra": "2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	m.Pricing = p
	spec := PreparedVideoSpec([]byte(`{"model":"example/motion","duration":4,"resolution":"720p"}`))
	if VideoCeiling(m, spec) != m.MaxCost {
		t.Fatal("incomplete rate card lowered the reservation")
	}
	if _, ok := PublicPricing(p)["_opaque_video_price"]; ok {
		t.Fatal("private flag was exposed")
	}
}
