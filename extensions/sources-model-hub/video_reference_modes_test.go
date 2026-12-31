package hub

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

const referenceProfilePage = `{"data":[{"id":"sample/video","input_modalities":[{"type":"text"},
	{"type":"image","supported_inputs":{"role":{"values":["first_frame","last_frame"]}}},{"type":"audio"},{"type":"video"}],
	"output_modalities":[{"type":"video"}],"required_input_modalities":["text"],
	"supported_frame_images":["first_frame","last_frame"],"supported_durations":[-1,4,8],
	"supported_resolutions":["720p"],"supported_aspect_ratios":["16:9","9:16"],
	"pricing_skus":{"video_tokens":"1","video_tokens_with_video_input":"2"}}]}`

func referenceCatalog(t *testing.T, page string) []Model {
	t.Helper()
	pages := catalogPages(catalogRow(Video, "videos"))
	pages[videoModelsPath] = []byte(page)
	got, err := ParseCatalog(pages)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestVideoReferenceProfileDiscovery(t *testing.T) {
	for from, to := range map[string]string{
		`"video_tokens":"1"`:                                    `"video_tokens":"0"`,
		`"video_tokens_with_video_input":"2"`:                   `"duration_seconds":"1"`,
		`{"type":"audio"},`:                                     "",
		`,{"type":"video"}]`:                                    "]",
		`"supported_frame_images":["first_frame","last_frame"]`: `"supported_frame_images":["first_frame"]`,
		`"values":["first_frame","last_frame"]`:                 `"values":["first_frame"]`,
	} {
		records := referenceCatalog(t, strings.Replace(referenceProfilePage, from, to, 1))
		if len(records) != 1 || slices.Contains(records[0].Params.Inputs, Image) || !slices.Equal(records[0].Params.Durations, []int{4, 8}) {
			t.Errorf("unqualified reference profile for %q", from)
		}
	}
	for _, page := range []string{
		strings.Replace(referenceProfilePage, "[-1,4,8]", "[-1]", 1),
		strings.Replace(referenceProfilePage, `"id":`, `"supported_tasks":["edit"],"id":`, 1),
	} {
		if len(referenceCatalog(t, page)) != 0 {
			t.Fatal("accepted an unbounded or non-generating profile")
		}
	}
	for _, times := range []string{"[4,8]", "[-1,4,8,121]"} {
		records := referenceCatalog(t, strings.Replace(referenceProfilePage, "[-1,4,8]", times, 1))
		if len(records) != 1 || !slices.Contains(records[0].Params.Inputs, Image) || slices.Contains(records[0].Params.Durations, -1) {
			t.Fatal("invented or unbounded automatic duration")
		}
	}
}

func TestVideoReferenceReviewOptIn(t *testing.T) {
	records := MergeCatalog(nil, referenceCatalog(t, referenceProfilePage), false)
	m := records[0]
	if !slices.Equal(m.DiscoveredParams.Durations, []int{4, 8, -1}) || !slices.Equal(m.Params.Durations, []int{4, 8}) ||
		!slices.Contains(m.DiscoveredParams.Inputs, Image) {
		t.Fatal("absent reference input or automatic duration not opt-in")
	}
	m.Verified, m.Enabled, m.MaxCost = true, true, "1"
	m.Params.Durations = nil
	got, err := ReviewCatalog(records, []Model{m})
	if err != nil || !slices.Equal(got[0].Params.Durations, []int{4, 8}) {
		t.Fatal("empty selection granted automatic duration")
	}
	for _, bad := range [][]int{{-1}, {-1, 4}, {4, -1, -1}, {4, 0}, {4, -2}} {
		m.Params.Durations = bad
		if _, err := ReviewCatalog(records, []Model{m}); err == nil {
			t.Errorf("invalid duration grant %v", bad)
		}
	}
	m.Params.Durations = []int{4, -1}
	fixed := MergeCatalog(nil, referenceCatalog(t, strings.Replace(referenceProfilePage, "[-1,4,8]", "[4,8]", 1)), false)
	if _, err := ReviewCatalog(fixed, []Model{m}); err == nil {
		t.Fatal("granted automatic duration without upstream support")
	}
	for _, caps := range [][3]int{{30, 10, 10}, {10, 5, 5}, {9, 3, 3}, {31, 10, 10}, {30, 11, 10}, {30, 10, 11}} {
		m.Params.MaxImages, m.Params.MaxVideos, m.Params.MaxAudios = caps[0], caps[1], caps[2]
		_, err := ReviewCatalog(records, []Model{m})
		if (err == nil) != (caps[0] <= 30 && caps[1] <= 10 && caps[2] <= 10) {
			t.Errorf("wrong caps for %v", caps)
		}
	}
	ordinary := records[0]
	ordinary.Pricing = map[string]string{"video_tokens": "1"}
	m.Params.MaxImages, m.Params.MaxVideos, m.Params.MaxAudios = 0, 0, 0
	if _, err := ReviewCatalog([]Model{ordinary}, []Model{m}); err == nil {
		t.Fatal("accepted automatic mode on an unrecognized tariff")
	}
	m.Params.Durations = []int{4}
	m.Params.MaxImages, m.Params.MaxVideos, m.Params.MaxAudios = 9, 3, 3
	if _, err := ReviewCatalog([]Model{ordinary}, []Model{m}); err == nil {
		t.Fatal("ordinary model inherited extended bounds")
	}
}

func TestVideoReferenceLegacyCatalogRefresh(t *testing.T) {
	current := referenceCatalog(t, referenceProfilePage)[0]
	legacy := current
	legacy.Params.Inputs = []string{Text, "audio", Video}
	legacy.Params.Durations = []int{4, 8}
	stored := MergeCatalog(nil, []Model{legacy}, false)
	stored[0].Enabled, stored[0].Verified, stored[0].MaxCost = true, true, "1"
	stored[0].Params.Durations = []int{4}
	stored[0].Params.Inputs = []string{Text}
	raw, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	var loaded []Model
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		loaded = MergeCatalog(loaded, []Model{current}, true)
		g := loaded[0]
		if !g.Verified || !g.Enabled || g.MaxCost != "1" || !sameCatalogParams(g.Params, stored[0].Params) ||
			!sameCatalogParams(g.discovered(), current.Params) {
			t.Fatal("unchanged discovery lost or widened an operator grant")
		}
	}
	// Only a new explicit review grants the newly discovered modes.
	selected := loaded[0]
	selected.Params = *selected.DiscoveredParams
	selected.Params.MaxImages, selected.Params.MaxVideos, selected.Params.MaxAudios = 30, 10, 10
	reviewed, err := ReviewCatalog(loaded, []Model{selected})
	if err != nil {
		t.Fatal(err)
	}
	next := MergeCatalog(reviewed, []Model{current}, true)
	if !next[0].Enabled || !sameCatalogParams(next[0].Params, selected.Params) {
		t.Fatal("later refresh lost the newly approved reference modes")
	}
	if len(CommonCatalog([]Model{legacy}, []Model{current})) != 0 {
		t.Fatal("different accounts cannot share the upgrade exception")
	}
	changed := current
	changed.Params.AspectRatios = []string{"16:9"}
	stale := current
	stale.Pricing = maps.Clone(current.Pricing)
	stale.Pricing["_digest"] = strings.Repeat("0", 64)
	missing, rawCurrent := stored[0], current
	missing.Pricing = maps.Clone(missing.Pricing)
	delete(missing.Pricing, "_digest")
	rawCurrent.Pricing = missing.Pricing
	for _, bad := range [][]Model{
		MergeCatalog(stored, []Model{current}, false),
		MergeCatalog(stored, []Model{changed}, true),
		MergeCatalog(stored, []Model{stale}, true),
		MergeCatalog([]Model{missing}, []Model{rawCurrent}, true),
		MergeCatalog(MergeCatalog(stored, nil, true), []Model{current}, true),
	} {
		if bad[0].Verified || bad[0].Enabled || bad[0].MaxCost != "" {
			t.Fatal("changed, missing or withdrawn offer retained approval")
		}
	}
}

func TestVideoReferencePreparedRequests(t *testing.T) {
	records := MergeCatalog(nil, referenceCatalog(t, referenceProfilePage), false)
	edit := records[0]
	edit.Params = *edit.DiscoveredParams
	edit.Enabled, edit.Verified, edit.MaxCost = true, true, "1"
	edit.Params.MaxImages, edit.Params.MaxVideos, edit.Params.MaxAudios = 30, 10, 10
	selected, err := ReviewCatalog(records, []Model{edit})
	if err != nil {
		t.Fatal(err)
	}
	m := selected[0]
	m.Pricing = PublicPricing(m.Pricing)
	m.DiscoveredParams = nil
	m.AllowAdaptiveAspect = true
	prepare := func(fields string, wantOK bool) map[string]any {
		t.Helper()
		b, err := Prepare("/videos", []byte(`{"model":"sample/video","prompt":"test"`+fields+`}`), m)
		if (err == nil) != wantOK {
			t.Fatalf("unexpected acceptance of %d bytes, err=%v", len(fields), err)
		}
		var result map[string]any
		if wantOK && json.Unmarshal(b, &result) != nil {
			t.Fatal("bad result")
		}
		return result
	}
	frames := `,"frame_images":[` + firstFrame + "," + lastFrame + "]"
	refs := func(images, videos, audios int) string {
		parts := []string{}
		for i, part := range []string{imagePart, videoPart, audioPart} {
			for range []int{images, videos, audios}[i] {
				parts = append(parts, part)
			}
		}
		return `,"input_references":[` + strings.Join(parts, ",") + "]"
	}
	if out := prepare("", true); out["duration"] != float64(4) || out["aspect_ratio"] != "16:9" {
		t.Fatal("text-only default changed")
	}
	if out := prepare(frames, true); out["aspect_ratio"] != nil || out["resolution"] != "720p" {
		t.Fatal("frames lost adaptive aspect")
	}
	if out := prepare(frames+`,"aspect_ratio":"9:16"`, true); out["aspect_ratio"] != "9:16" {
		t.Fatal("explicit ratio not honored")
	}
	if out := prepare(refs(30, 10, 10)+`,"duration":-1`, true); out["duration"] != float64(-1) || out["aspect_ratio"] != nil || out["task"] != "generate" {
		t.Fatal("full mixed references not preserved")
	}
	for _, bad := range []string{frames + refs(1, 0, 0), refs(31, 0, 0), refs(0, 11, 0), refs(0, 0, 11), refs(30, 10, 11), `,"duration":-2`, `,"duration":0`, frames + `,"aspect_ratio":"4:3"`} {
		prepare(bad, false)
	}
	m.AllowAdaptiveAspect = false
	if out := prepare(refs(0, 1, 0), true); out["aspect_ratio"] != "16:9" {
		t.Fatal("narrowed ratio policy bypassed")
	}
	m.Params.MaxImages = 9
	prepare(refs(9, 0, 0), true)
	prepare(refs(10, 0, 0), false)
	m.Params.Durations = []int{4}
	prepare(`,"duration":-1`, false)
	m.Params.Durations = []int{4, -1}
	m.Pricing = nil
	prepare(refs(9, 0, 0), false)
	prepare(`,"duration":-1`, false)
}
