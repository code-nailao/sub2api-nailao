package portal

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func (f *recommendationFixture) checkTextGroups(t *testing.T, want ...int64) {
	t.Helper()
	for _, path := range []string{"/api/canvas/guide", "/api/canvas/groups"} {
		raw := f.call(t, "GET", path, "", 200)
		var data struct {
			Texts []StudioGroup `json:"text_groups"`
		}
		if json.Unmarshal([]byte(raw), &data) != nil || data.Texts == nil ||
			strings.Contains(raw, "text_visibility") || strings.Contains(raw, "text_groups_unavailable") {
			t.Fatalf("%s: invalid catalog or leaked administrator settings", path)
		}
		var ids []int64
		for _, g := range data.Texts {
			ids = append(ids, g.ID)
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("%s: got text groups %v, expected %v", path, ids, want)
		}
	}
}

func TestCanvasTextVisibilityOnlyNarrowsText(t *testing.T) {
	f := newRecommendationFixture(t)
	f.keys = []studioKey{studioGuideFixtureKey(1, 26), studioGuideFixtureKey(2, 32)}
	if v := f.view(t).TextVisibility; v.Mode != "all" || v.GroupIDs == nil || len(v.GroupIDs) != 0 {
		t.Fatal("fresh registry should list all eligible groups by default")
	}
	f.checkTextGroups(t, 26, 32)
	const edit = `{"revision":0,"text_visibility":{"mode":"include","group_ids":[32]},"recommendations":{"image":[26],"video":[26],"text":[26,32]}}`
	f.role = "user"
	f.call(t, "PUT", displayPath, edit, 403)
	f.call(t, "POST", canvasConnectionPath, `{"group_id":26,"media_type":"text","key_id":1}`, 200)
	f.role = "admin"
	reads := f.textReads
	f.call(t, "PUT", displayPath, edit, 200)
	if f.textReads != reads+1 {
		t.Fatal("combined edits must validate against one catalog")
	}
	view := f.view(t)
	if !view.Groups[0].TextEligible || !slices.Equal(view.Recommendations["text"], []int64{26, 32}) {
		t.Fatal("hiding changed eligibility or cleared a recommendation")
	}
	f.role = "user"
	f.checkTextGroups(t, 32)
	f.checkGuide(t, "/api/studio/guide", map[string][]int64{"groups": {26}})
	f.checkGuide(t, "/api/canvas/guide", map[string][]int64{"groups": {26}, "video_groups": {26}, "text_groups": {32}})
	for _, body := range []string{
		`{"group_id":26,"key_id":1}`,
		`{"group_id":26,"media_type":"video","key_id":1}`,
		`{"group_id":32,"media_type":"text","key_id":2}`,
	} {
		f.call(t, "POST", canvasConnectionPath, body, 200)
	}
	// The existing key is still valid in Main. Even a direct restore with
	// the original key ID must stop before any key lookup or creation.
	base := f.AuthClient.Transport
	f.AuthClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/keys") {
			t.Fatal("hidden group reached key operations")
		}
		return base.RoundTrip(r)
	})
	for _, body := range []string{
		`{"group_id":26,"media_type":"text","key_id":1}`,
		`{"group_id":26,"media_type":"text","key_id":1,"restore_only":true}`,
		`{"group_id":26,"media_type":"text","create_key":true}`,
	} {
		f.call(t, "POST", canvasConnectionPath, body, 403)
	}
	// The administrator's selection cannot grant an inaccessible group.
	f.available = f.available[:len(f.available)-1]
	f.call(t, "POST", canvasConnectionPath, `{"group_id":32,"media_type":"text","key_id":2}`, 403)
	f.AuthClient.Transport = base
	f.checkTextGroups(t)
}

func TestCanvasTextVisibilityModesAndPersistence(t *testing.T) {
	f := newRecommendationFixture(t)
	const edit = `{"revision":0,"text_visibility":{"mode":"exclude","group_ids":[32]}}`
	f.call(t, "PUT", displayPath, edit, 200)
	f.call(t, "PUT", displayPath, edit, 409)
	f.call(t, "PUT", displayPath, `{"revision":1,"recommendations":{"text":[32]},"order":[26]}`, 200)
	f.call(t, "PUT", "/api/studio/admin/registry", `{"revision":2,"groups":[]}`, 200)
	reopen := func() {
		t.Helper()
		var err error
		f.Studio, err = OpenStudio(f.dir, f.SubOrigin, f.Studio.Capabilities, "")
		if err != nil {
			t.Fatal(err)
		}
	}
	reopen()
	view := f.view(t)
	if view.TextVisibility.Mode != "exclude" || !slices.Equal(view.TextVisibility.GroupIDs, []int64{32}) ||
		!slices.Equal(view.Recommendations["text"], []int64{32}) {
		t.Fatal("visibility and recommendations should persist independently")
	}
	f.checkTextGroups(t, 26)
	f.checkGuide(t, "/api/canvas/guide", nil)
	f.call(t, "PUT", displayPath, `{"revision":3,"text_visibility":{"mode":"exclude","group_ids":[]}}`, 200)
	f.checkTextGroups(t, 26, 32)
	f.call(t, "PUT", displayPath, `{"revision":4,"text_visibility":{"mode":"include","group_ids":[]}}`, 200)
	reopen()
	reads := f.textReads
	f.checkTextGroups(t)
	if f.textReads != reads {
		t.Fatal("an empty include list must not depend on model availability")
	}
	f.call(t, "PUT", displayPath, `{"revision":5,"text_visibility":{"mode":"all","group_ids":[]}}`, 200)
	f.checkTextGroups(t, 26, 32)
	f.checkGuide(t, "/api/canvas/guide", map[string][]int64{"text_groups": {32}})
}

func TestCanvasTextVisibilityValidationIsAtomic(t *testing.T) {
	f := newRecommendationFixture(t)
	for _, invalid := range []string{
		`null`, `{}`, `{"mode":"include"}`, `{"mode":"exclude","group_ids":null}`,
		`{"mode":"include","group_ids":[],"extra":true}`, `{"mode":"all","group_ids":[26]}`,
		`{"mode":"other","group_ids":[]}`, `{"mode":"exclude","group_ids":[26,26]}`,
		`{"mode":"include","group_ids":[0]}`, `{"mode":"exclude","group_ids":[-1]}`,
		`{"mode":"include","group_ids":[9000000000000001]}`, `{"mode":"include","group_ids":[28]}`,
		`{"mode":"exclude","group_ids":[99]}`,
	} {
		f.call(t, "PUT", displayPath, `{"revision":0,"order":[26],"recommendations":{"image":[26]},"text_visibility":`+invalid+`}`, 400)
	}
	f.call(t, "PUT", displayPath, `{"revision":0,"order":[32],"text_visibility":{"mode":"exclude","group_ids":[26]}}`, 400)
	if state, _ := f.Studio.registrySnapshot(); state.Revision != 0 || len(state.Recommendations) != 0 ||
		len(state.DisplayOrder) != 0 || state.TextVisibility.Mode != "" {
		t.Fatal("invalid combined update partially applied")
	}
	path := filepath.Join(f.dir, "studio-registry.json")
	for _, raw := range []string{
		`{"revision":1,"text_visibility":{"mode":"include"}}`,
		`{"revision":1,"text_visibility":null}`,
		`{"revision":1,"text_visibility":{"mode":"all","group_ids":[26]}}`,
		`{"revision":1,"text_visibility":{"mode":"unknown","group_ids":[]}}`,
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStudio(f.dir, f.SubOrigin, nil, ""); err != ErrStudioRegistry {
			t.Fatal("invalid rule in registry file accepted")
		}
	}
	if err := os.WriteFile(path, []byte(`{"revision":1,"recommendations":{"text":[26]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	var err error
	f.Studio, err = OpenStudio(f.dir, f.SubOrigin, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	f.checkTextGroups(t, 26, 32)
}

func TestCanvasTextVisibilityKeepsStaleEntriesRemovable(t *testing.T) {
	f := newRecommendationFixture(t)
	f.call(t, "PUT", displayPath, `{"revision":0,"text_visibility":{"mode":"include","group_ids":[32]}}`, 200)
	f.all = f.all[:len(f.all)-1]
	f.textDown = true
	view := f.view(t)
	last := view.Groups[len(view.Groups)-1]
	if !view.TextUnavailable || !slices.Equal(view.TextVisibility.GroupIDs, []int64{32}) ||
		last.GroupID != 32 || last.TextEligible || !slices.Contains(last.Blockers, "group_missing") {
		t.Fatal("stale visibility entry missing from editor")
	}
	f.call(t, "PUT", displayPath, `{"revision":1,"text_visibility":{"mode":"include","group_ids":[26,32]}}`, 503)
	reads := f.textReads
	f.call(t, "PUT", displayPath, `{"revision":1,"text_visibility":{"mode":"include","group_ids":[]}}`, 200)
	if f.textReads != reads {
		t.Fatal("removing stale visibility entries depends on the text catalog")
	}
	f.checkTextGroups(t)
}
