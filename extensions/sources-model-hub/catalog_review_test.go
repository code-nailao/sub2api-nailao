package hub

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestCatalogReviewFollowsExactlyOneOffer(t *testing.T) {
	offered := Model{ID: "sample/visual", Capability: Video, Available: true, Params: Params{Durations: []int{2, 5}, MaxInput: 64, GenerateAudio: true}, Pricing: map[string]string{"_digest": "original"}}
	initial := MergeCatalog(nil, []Model{offered}, false)
	if initial[0].Enabled || initial[0].Verified || initial[0].DiscoveredParams == nil {
		t.Fatal("new discovery was enabled or lacks source constraints")
	}
	edit := Model{ID: offered.ID, Capability: Video, Enabled: true, Verified: true, MaxCost: "1", Params: Params{Durations: []int{2}, MaxInput: 60},
		Name: "ignored", Pricing: map[string]string{"_digest": "ignored"}}
	reviewed, err := ReviewCatalog(initial, []Model{edit})
	if err != nil || !reviewed[0].Available || reviewed[0].Name != "" || reviewed[0].Pricing["_digest"] != "original" {
		t.Fatal("edit replaced server-owned fields")
	}
	kept := MergeCatalog(reviewed, []Model{offered}, true)
	if !kept[0].Enabled || !kept[0].Verified || kept[0].Params.MaxInput != 60 ||
		kept[0].Params.GenerateAudio || !kept[0].DiscoveredParams.GenerateAudio || !slices.Equal(kept[0].Params.Durations, []int{2}) {
		t.Fatal("unchanged offer did not retain review")
	}
	// Clearing a narrower selection restores the original range, never unlimited.
	edit.Params = Params{}
	restored, err := ReviewCatalog(kept, []Model{edit})
	if err != nil || !slices.Equal(restored[0].Params.Durations, offered.Params.Durations) || restored[0].Params.MaxInput != 64 {
		t.Fatal("restored limits are not the original discovery")
	}
	changedPrice := offered
	changedPrice.Pricing = map[string]string{"_digest": "revised"}
	changedParams := offered
	changedParams.Params.MaxInput++
	withdrawn := MergeCatalog(reviewed, nil, true)
	if len(withdrawn) != 1 || withdrawn[0].Available || withdrawn[0].Verified || withdrawn[0].Enabled {
		t.Fatal("did not withdraw an absent model")
	}
	if _, err := ReviewCatalog(withdrawn, []Model{edit}); err == nil {
		t.Fatal("operator resurrected a withdrawn offer")
	}
	for _, observed := range [][]Model{
		MergeCatalog(reviewed, []Model{offered}, false),
		MergeCatalog(reviewed, []Model{changedPrice}, true),
		MergeCatalog(reviewed, []Model{changedParams}, true),
		MergeCatalog(withdrawn, []Model{offered}, true),
	} {
		if len(observed) != 1 || observed[0].Enabled || observed[0].Verified || observed[0].MaxCost != "" {
			t.Fatal("changed offer inherited a stale review")
		}
	}
}

func TestCatalogReviewRejectsInvalidChanges(t *testing.T) {
	video := Model{ID: "sample/dual", Capability: Video, Available: true,
		Params: Params{Inputs: []string{Text, Video}, RequiredInputs: []string{Video}, Durations: []int{2, 5}, MaxInput: 64, MaxVideos: 4}}
	text := Model{ID: video.ID, Capability: Text, Available: true}
	stored := MergeCatalog(nil, []Model{video, text}, false)
	for _, bad := range [][]Model{{}, {video, video}, {text, text}, {{ID: "sample/new", Capability: Text}, video}} {
		if _, err := ReviewCatalog(stored, bad); err == nil {
			t.Fatal("accepted missing, duplicate or injected model")
		}
	}
	edit := video
	edit.Enabled, edit.MaxCost = true, "1"
	if _, err := ReviewCatalog(stored, []Model{text, edit}); err == nil {
		t.Fatal("accepted missing review")
	}
	edit.Verified = true
	for _, cost := range []string{"", "0", "-1", "1e5", "1.0000000000001", "1000001"} {
		edit.MaxCost = cost
		if _, err := ReviewCatalog(stored, []Model{text, edit}); err == nil {
			t.Fatalf("accepted %q", cost)
		}
	}
	edit.MaxCost = "1"
	for _, invalid := range []Params{
		{MaxInput: 65}, {MaxInput: -1}, {Durations: []int{4}}, {Durations: []int{2, 2}},
		{Inputs: []string{Text}}, {Inputs: []string{Video, Image}}, {MaxVideos: 5},
		{GenerateAudio: true}, {Frames: []string{"unsupported"}}, {Resolutions: []string{"invalid\nvalue"}},
	} {
		edit.Params = invalid
		if _, err := ReviewCatalog(stored, []Model{text, edit}); err == nil {
			t.Fatalf("accepted %#v", invalid)
		}
	}
	edit.Params = Params{MaxVideos: 2}
	result, err := ReviewCatalog(stored, []Model{text, edit})
	if err != nil || result[1].Enabled || !result[0].Enabled || result[0].Params.MaxVideos != 2 {
		t.Fatal("edits crossed capabilities or failed to apply missing manual limit")
	}
}

func TestCatalogReviewMediaRanges(t *testing.T) {
	for _, tc := range []struct {
		kind         string
		source, edit Params
		ok           bool
	}{
		{Image, Params{AllowSize: true}, Params{Sizes: []string{"256x512"}}, true},
		{Image, Params{}, Params{Sizes: []string{"256x512"}}, false},
		{Image, Params{AllowSize: true}, Params{Sizes: []string{"9000x512"}}, false},
		{Image, Params{AllowSize: true}, Params{Sizes: []string{"0256x512"}}, false},
		{Speech, Params{MinSpeed: 0.5, MaxSpeed: 2}, Params{MinSpeed: 0.8, MaxSpeed: 1.2}, true},
		{Speech, Params{MinSpeed: 0.5, MaxSpeed: 2}, Params{MinSpeed: 0.4}, false},
		{Speech, Params{}, Params{MinSpeed: 0.01, MaxSpeed: 8}, false},
		{Transcription, Params{}, Params{Formats: []string{"mp3", "wav"}}, true},
		{Transcription, Params{}, Params{Formats: []string{"unknown"}}, false},
		{Embeddings, Params{}, Params{Formats: []string{"float"}}, true},
	} {
		if _, ok := reviewParams(tc.kind, tc.source, tc.edit); ok != tc.ok {
			t.Errorf("unexpected restriction for %#v", tc)
		}
	}
}

func TestCatalogCommonRequiresPerAccountAgreement(t *testing.T) {
	first := Model{ID: "sample/dual", Capability: Text, Available: true}
	second := Model{ID: first.ID, Capability: Image, Available: true}
	changed := second
	changed.Pricing = map[string]string{"_digest": "different"}
	common := CommonCatalog([]Model{first, second}, []Model{changed, first})
	if len(common) != 1 || common[0].Capability != Text || len(CommonCatalog(common, nil)) != 0 {
		t.Fatal("included inconsistent offers")
	}
}

func TestCatalogReviewSurvivesStoredEmptyMediaLists(t *testing.T) {
	pages := catalogPages(catalogRow(Video, "videos"))
	pages[videoModelsPath] = []byte(`{"data":[{
        "id":"sample/video","input_modalities":[{"type":"text"}],"output_modalities":[{"type":"video"}],
        "supported_durations":[2,5],"supported_sizes":[],"supported_resolutions":[],
        "supported_qualities":[],"supported_aspect_ratios":[]
    }]}`)
	discovered, err := ParseCatalog(pages)
	if err != nil || len(discovered) != 1 {
		t.Fatalf("expected a valid offer: %v", err)
	}
	initial := MergeCatalog(nil, discovered, false)
	edit := initial[0]
	edit.Enabled, edit.Verified, edit.MaxCost = true, true, "1"
	edit.Params.Durations = []int{2}
	reviewed, err := ReviewCatalog(initial, []Model{edit})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(reviewed)
	if err != nil {
		t.Fatal(err)
	}
	var stored []Model
	if err = json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	refreshed := MergeCatalog(stored, discovered, true)
	if len(refreshed) != 1 || !refreshed[0].Enabled || !refreshed[0].Verified ||
		refreshed[0].MaxCost != edit.MaxCost || !slices.Equal(refreshed[0].Params.Durations, edit.Params.Durations) {
		t.Fatal("empty optional lists revoked the stored review")
	}
	discovered[0].Params.Sizes = []string{"1280x720"}
	if MergeCatalog(stored, discovered, true)[0].Verified {
		t.Fatal("real size change must trigger review")
	}
}
