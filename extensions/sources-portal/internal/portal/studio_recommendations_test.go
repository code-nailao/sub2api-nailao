package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const displayRegistryPath = "/api/studio/admin/registry?display=1"

type recommendationFixture struct {
	*canvasVideoFixture
	textReads int
	textDown  bool
}

func newRecommendationFixture(t *testing.T) *recommendationFixture {
	t.Helper()
	f := &recommendationFixture{canvasVideoFixture: videoFixture(t)}
	f.Studio.registry.VideoGroups = []StudioVideoGroup{
		{GroupID: 26, Models: []string{"grok-imagine-video"}},
		{GroupID: 27, Models: []string{"grok-imagine-video"}},
		{GroupID: 31, Models: []string{"grok-imagine-video"}},
	}
	base := f.AuthClient.Transport
	f.AuthClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case mainCanvasModelsPath:
			f.textReads++
			if f.textDown {
				return reply(503, `{}`), nil
			}
			return reply(200, `{"code":0,"data":{"groups":[
				{"id":26,"platform":"grok","models":[{"name":"writer","platform":"grok","pricing":{"billing_mode":"token"}}]},
				{"id":28,"platform":"openai","models":[{"name":"image-1","platform":"openai","pricing":{"billing_mode":"token"}}]},
				{"id":32,"platform":"grok","models":[{"name":"editor","platform":"grok","pricing":{"billing_mode":"token"}}]}
			]}}`), nil
		case "/api/v1/groups/available":
			// Even if Main were to add a recommendation field, it could
			// not override the separate settings for the creation tools.
			data, err := json.Marshal(f.available)
			if err != nil {
				t.Fatal(err)
			}
			return reply(200, `{"code":0,"data":`+strings.ReplaceAll(string(data), `"id":`, `"recommended":true,"id":`)+`}`), nil
		}
		return base.RoundTrip(r)
	})
	return f
}

type recommendationView struct {
	Revision        int64                `json:"revision"`
	Recommendations map[string][]int64   `json:"recommendations"`
	Groups          []studioRegistryRow  `json:"groups"`
	TextUnavailable bool                 `json:"text_groups_unavailable"`
	TextVisibility  canvasTextVisibility `json:"text_visibility"`
}

func (f *recommendationFixture) view(t *testing.T) recommendationView {
	t.Helper()
	var v recommendationView
	if err := json.Unmarshal([]byte(f.call(t, "GET", displayRegistryPath, "", 200)), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func (f *recommendationFixture) checkGuide(t *testing.T, path string, want map[string][]int64) {
	t.Helper()
	raw := f.call(t, "GET", path, "", 200)
	if strings.Contains(raw, `"recommendations"`) || strings.Contains(raw, "Hidden") || strings.Contains(raw, `"id":31,`) {
		t.Fatal("a private recommendation crossed the group visibility boundary")
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"groups", "video_groups", "text_groups"} {
		if path == "/api/studio/guide" && field != "groups" {
			if data[field] != nil {
				t.Fatal("image guide returned another media type")
			}
			continue
		}
		var entries []struct {
			ID          int64 `json:"id"`
			Recommended *bool `json:"recommended"`
		}
		if err := json.Unmarshal(data[field], &entries); err != nil {
			t.Fatal(err)
		}
		var picks []int64
		for _, entry := range entries {
			if entry.Recommended == nil {
				t.Fatal("missing recommendation flag")
			}
			if *entry.Recommended {
				picks = append(picks, entry.ID)
			}
		}
		if !slices.Equal(picks, want[field]) {
			t.Fatalf("unexpected %s recommendation flags %v", field, picks)
		}
	}
}

func TestStudioRecommendationsArePerUseAndPrivate(t *testing.T) {
	f := newRecommendationFixture(t)
	f.role = "user"
	const config = `{"revision":0,"recommendations":{"image":[28,26],"video":[27,31],"text":[26,32]}}`
	f.call(t, "GET", displayRegistryPath, "", 403)
	f.call(t, "PUT", displayPath, config, 403)
	if f.adminReads != 0 || f.textReads != 0 {
		t.Fatal("ordinary user reached admin metadata")
	}
	f.checkGuide(t, "/api/studio/guide", nil)
	f.checkGuide(t, "/api/canvas/guide", nil)
	f.role = "admin"
	prev := f.textReads
	f.call(t, "GET", "/api/studio/admin/registry", "", 200)
	if f.textReads != prev {
		t.Fatal("non-display registry read requested text models")
	}
	view := f.view(t)
	if !reflect.DeepEqual(view.Recommendations, map[string][]int64{"image": {}, "video": {}, "text": {}}) || view.TextUnavailable {
		t.Fatal("a fresh install should have no defaults")
	}
	for _, g := range view.Groups {
		if g.TextEligible != (g.GroupID == 26 || g.GroupID == 32) {
			t.Fatalf("wrong text eligibility for %d", g.GroupID)
		}
	}
	f.call(t, "PUT", displayPath, config, 200)
	f.call(t, "PUT", displayPath, `{"revision":0,"recommendations":{"text":[]}}`, 409)
	f.role = "user"
	f.checkGuide(t, "/api/studio/guide", map[string][]int64{"groups": {26, 28}})
	f.checkGuide(t, "/api/canvas/guide", map[string][]int64{"groups": {26, 28}, "video_groups": {27}, "text_groups": {26, 32}})
	f.call(t, "POST", canvasConnectionPath, `{"media_type":"video","group_id":31,"create_key":true}`, 403)
	if f.creates != 0 {
		t.Fatal("recommendations granted access or created a key")
	}

	f.role = "admin"
	// Other editors predate recommendations. Saving through them preserves
	// every list and cannot mutate a reader's previous registry snapshot.
	before, _ := f.Studio.registrySnapshot()
	f.call(t, "PUT", displayPath, `{"revision":1,"order":[28,26],"descriptions":[{"group_id":26,"text":"Curated"}]}`, 200)
	f.call(t, "PUT", "/api/studio/admin/registry", `{"revision":2,"groups":[]}`, 200)
	f.call(t, "PUT", displayPath, `{"revision":3,"recommendations":{"image":[]}}`, 200)
	var err error
	f.Studio, err = OpenStudio(f.dir, f.SubOrigin, f.Studio.Capabilities, "")
	if err != nil {
		t.Fatal(err)
	}
	state, _ := f.Studio.registrySnapshot()
	want := map[string][]int64{"image": {}, "video": {27, 31}, "text": {26, 32}}
	if !slices.Equal(before.Recommendations["image"], []int64{28, 26}) || !reflect.DeepEqual(f.view(t).Recommendations, want) ||
		state.Revision != 4 || state.DisplayDescriptions[26] != "Curated" || !slices.Equal(state.DisplayOrder, []int64{28, 26}) {
		t.Fatal("a partial update or restart changed other settings")
	}
	f.checkGuide(t, "/api/canvas/guide", map[string][]int64{"video_groups": {27}, "text_groups": {26, 32}})
}

func TestStudioRecommendationsRejectInvalidOrIneligiblePicksAtomically(t *testing.T) {
	f := newRecommendationFixture(t)
	for _, invalid := range []string{
		`{"image":[0]}`, `{"image":[-1]}`, `{"image":[26,26]}`, `{"video":[26,26]}`, `{"text":null}`,
		`{"other":[]}`, `{"audio":[26]}`, `{"audio":null}`, `{"text":[9000000000000001]}`, `{"image":[9000000000000001]}`,
		`{"image":[32]}`, `{"image":[30]}`, `{"image":[27]}`, `{"video":[28]}`, `{"video":[32]}`,
		`{"text":[28]}`, `{"text":[99]}`, `{"image":[28],"text":[27]}`,
	} {
		f.call(t, "PUT", displayPath, `{"revision":0,"order":[26],"recommendations":`+invalid+`}`, 400)
	}
	f.call(t, "PUT", displayPath, `{"revision":0,"recommendations":{}}`, 400)
	f.call(t, "PUT", displayPath, `{"recommendations":{"video":[26]}}`, 400)
	f.call(t, "PUT", displayPath, `{"revision":0,"recommendations":{"text":[32]},"order":[32]}`, 400)
	f.call(t, "PUT", displayPath, `{"revision":0,"recommendations":{"text":[32]},"descriptions":[{"group_id":32,"text":"Not registered"}]}`, 400)
	f.all[0].AllowImages = false
	for _, kind := range []string{"image", "video"} {
		f.call(t, "PUT", displayPath, fmt.Sprintf(`{"revision":0,"recommendations":{"%s":[26]}}`, kind), 400)
	}
	f.all[0].ClaudeCodeOnly = true
	f.call(t, "PUT", displayPath, `{"revision":0,"recommendations":{"text":[26]}}`, 400)
	if state, _ := f.Studio.registrySnapshot(); state.Revision != 0 || len(state.Recommendations) != 0 || len(state.DisplayOrder) != 0 {
		t.Fatal("invalid recommendation applied a partial write")
	}
}

func TestStudioRecommendationsSurviveRegistrationChangesAndCatalogOutages(t *testing.T) {
	f := newRecommendationFixture(t)
	f.call(t, "PUT", displayPath, `{"revision":0,"recommendations":{"image":[26],"video":[26],"text":[26,32]}}`, 200)
	f.call(t, "PUT", videoRegistryPath, `{"revision":1,"groups":[]}`, 200)
	f.call(t, "PUT", "/api/studio/admin/registry", `{"revision":2,"groups":[{"group_id":26,"enabled":false,"models":["image"]}]}`, 200)
	f.checkGuide(t, "/api/canvas/guide", map[string][]int64{"text_groups": {26, 32}})
	f.all = slices.Delete(f.all, len(f.all)-1, len(f.all))
	f.textDown = true
	view := f.view(t)
	gone := view.Groups[len(view.Groups)-1]
	if !view.TextUnavailable || gone.GroupID != 32 || !slices.Contains(gone.Blockers, "group_missing") || gone.TextEligible ||
		!slices.Equal(view.Recommendations["video"], []int64{26}) || !slices.Equal(view.Recommendations["text"], []int64{26, 32}) {
		t.Fatal("temporarily inaccessible picks should remain removable in the editor")
	}
	reads := f.textReads
	f.call(t, "PUT", displayPath, `{"revision":3,"recommendations":{"image":[26,28],"text":[26]}}`, 200)
	f.call(t, "PUT", displayPath, `{"revision":4,"recommendations":{"text":[],"video":[]}}`, 200)
	if f.textReads != reads {
		t.Fatal("unrelated changes required the text catalog")
	}
	got := f.call(t, "PUT", displayPath, `{"revision":5,"recommendations":{"text":[26],"image":[]}}`, 503)
	if !strings.Contains(got, "canvas_text_catalog_unavailable") || f.view(t).Revision != 5 {
		t.Fatal("catalog outage committed an incomplete edit")
	}
	f.checkGuide(t, "/api/canvas/guide", map[string][]int64{"groups": {28}})
	f.textDown = false
	f.call(t, "PUT", "/api/studio/admin/registry", `{"revision":5,"groups":[]}`, 200)
	f.checkGuide(t, "/api/canvas/guide", map[string][]int64{"groups": {26, 28}})
}

func TestStudioRecommendationFileValidationAndCompatibility(t *testing.T) {
	dir := t.TempDir()
	for _, raw := range []string{
		`{"revision":1,"recommendations":{"image":[26,26]}}`,
		`{"revision":1,"recommendations":{"unknown":[26]}}`,
		`{"revision":1,"recommendations":{"text":null}}`,
		`{"revision":1,"recommendations":{"video":[9000000000000001]}}`,
		`{"revision":1,"display_order":[26]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, "studio-registry.json"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		s, err := OpenStudio(dir, "https://main.example", nil, "")
		if !strings.Contains(raw, "display_order") {
			if err != ErrStudioRegistry {
				t.Fatal("invalid recommendation file accepted")
			}
		} else if err != nil || len(s.registry.Recommendations) != 0 {
			t.Fatal("legacy file must load with no recommendations")
		}
	}
}

func TestStudioRecommendationRechecksRevisionAfterLookingUpEligibility(t *testing.T) {
	f := newRecommendationFixture(t)
	base := f.AuthClient.Transport
	f.AuthClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == mainGroupListPath {
			// While the display editor is validating a new pick, another
			// administrator changes the image registry at the same revision.
			if err := f.Studio.saveRegistry(0, true, nil, 1, nil, ""); err != nil {
				t.Fatal(err)
			}
		}
		return base.RoundTrip(r)
	})
	f.call(t, "PUT", displayPath, `{"revision":0,"recommendations":{"image":[26]},"order":[28]}`, 409)
	state, _ := f.Studio.registrySnapshot()
	if state.Revision != 1 || !state.CustomDisabled || len(state.DisplayOrder) != 0 || len(state.Recommendations) != 0 {
		t.Fatal("stale display save overwrote a concurrent registry change")
	}
}

func TestStudioRecommendationCannotAddGroupsWithoutCheckingMain(t *testing.T) {
	f := newRecommendationFixture(t)
	f.call(t, "PUT", displayPath, `{"revision":0,"recommendations":{"image":[26]}}`, 200)
	base := f.AuthClient.Transport
	status := 403
	f.AuthClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == mainGroupListPath {
			return reply(status, `{}`), nil
		}
		return base.RoundTrip(r)
	})
	const edit = `{"revision":1,"recommendations":{"image":[28]}}`
	for _, status = range []int{403, 503} {
		got := f.call(t, "PUT", displayPath, edit, status)
		if !strings.Contains(got, "studio_registry_unavailable") {
			t.Fatal("unexpected Main validation failure")
		}
	}
	f.call(t, "PUT", displayPath, `{"revision":1,"recommendations":{"image":[]}}`, 200)
	f.checkGuide(t, "/api/studio/guide", nil)
}
