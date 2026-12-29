package portal

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const displayPath = "/api/studio/admin/display"

func TestStudioDisplayUsesFilteredGroupsAndPersistsIndependently(t *testing.T) {
	dir := t.TempDir()
	s, role := registryFixture(t, dir)
	s.CanvasURL = "https://canvas.example/"
	saved := `{"revision":0,"order":[30,26],"descriptions":[{"group_id":30,"text":"  Art and editing  "},{"group_id":26,"text":"   Starter  "}]}`
	if got := registryCall(s, "PUT", displayPath, saved); got.Code != 403 {
		t.Fatal("user changed shared display")
	}
	*role = "admin"
	before := s.Studio.capabilities()
	if got := registryCall(s, "PUT", displayPath, saved); got.Code != 200 || !strings.Contains(got.Body.String(), `"revision":1`) {
		t.Fatalf("failed to edit display %d %s", got.Code, got.Body.String())
	}
	if !reflect.DeepEqual(s.Studio.capabilities(), before) {
		t.Fatal("presentation changed registered model or engine")
	}
	if got := registryCall(s, "PUT", displayPath, saved); got.Code != 409 {
		t.Fatal("overwrote newer settings")
	}
	if got := registryCall(s, "PUT", "/api/studio/admin/registry", `{"revision":0,"groups":[]}`); got.Code != 409 {
		t.Fatal("old capabilities were accepted")
	}
	// A legacy settings save may omit all display fields. Newly enabled
	// groups follow the explicitly ordered ones.
	if got := registryCall(s, "PUT", "/api/studio/admin/registry", `{"revision":1,"custom_disabled":true,"groups":[{"group_id":27,"models":["image-b"],"enabled":true}]}`); got.Code != 200 {
		t.Fatal(got.Code)
	}
	var err error
	s.Studio, err = OpenStudio(dir, s.SubOrigin, s.Studio.Capabilities, "")
	if err != nil {
		t.Fatal(err)
	}
	var admin struct {
		Groups []studioRegistryRow
		Order  []int64 `json:"display_order"`
	}
	v := registryCall(s, "GET", "/api/studio/admin/registry", "")
	if json.Unmarshal(v.Body.Bytes(), &admin) != nil || !reflect.DeepEqual(admin.Order, []int64{30, 26}) ||
		admin.Groups[0].Description != "" || admin.Groups[0].DisplayDescription != "Starter" {
		t.Fatal("editor lost its original or override")
	}
	*role = "user"
	for _, path := range []string{"/api/studio/groups", "/api/canvas/groups"} {
		var response struct{ Groups []StudioGroup }
		r := registryCall(s, "GET", path, "")
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &response) != nil || len(response.Groups) != 3 {
			t.Fatal("unexpected group response", r.Code)
		}
		if response.Groups[0].ID != 30 || response.Groups[0].Description != "Art and editing" || response.Groups[1].ID != 26 ||
			response.Groups[1].Description != "Starter" || response.Groups[2].ID != 27 {
			t.Fatal("presentation not shared", path)
		}
	}
	*role = "admin"
	if got := registryCall(s, "PUT", displayPath, `{"revision":2,"descriptions":[{"group_id":30,"text":"  "}]}`); got.Code != 200 {
		t.Fatal(got.Code)
	}
	state, _ := s.Studio.registrySnapshot()
	if state.DisplayDescriptions[30] != "" || state.DisplayDescriptions[26] != "Starter" || len(state.DisplayOrder) != 2 || !state.CustomDisabled {
		t.Fatal("description reset changed unrelated values")
	}
	if got := registryCall(s, "PUT", displayPath, `{"revision":3,"order":[]}`); got.Code != 200 {
		t.Fatal(got.Code)
	}
	state, _ = s.Studio.registrySnapshot()
	if len(state.DisplayOrder) != 0 || state.DisplayDescriptions[26] != "Starter" || len(state.Groups) != 1 {
		t.Fatal("reset order changed unrelated values")
	}
}

func TestStudioDisplayInvalidEditIsAtomic(t *testing.T) {
	s, role := registryFixture(t, t.TempDir())
	*role = "admin"
	for _, body := range []string{
		`{"order":[]}`, `{"revision":0}`, `{"revision":0,"order":[30,30]}`, `{"revision":0,"order":[9000000000000001]}`,
		`{"revision":0,"order":[27]}`, `{"revision":0,"descriptions":[{"group_id":30}]}`,
		`{"revision":0,"order":[26],"descriptions":[{"group_id":30,"text":"a"},{"group_id":30,"text":"b"}]}`,
		`{"revision":0,"descriptions":[{"group_id":29,"text":"a"}]}`,
		`{"revision":0,"order":[26],"groups":[]}`,
	} {
		if got := registryCall(s, "PUT", displayPath, body); got.Code != 400 {
			t.Fatalf("bad edit accepted %s code %d", body, got.Code)
		}
	}
	if st, _ := s.Studio.registrySnapshot(); st.Revision != 0 || len(st.DisplayDescriptions) > 0 || len(st.DisplayOrder) > 0 {
		t.Fatal("partial edit")
	}
}

func TestStudioGuideDisplayAppliesAfterVisibilityAndRestoresMain(t *testing.T) {
	s := setupStudioGuide(t, func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/keys" {
			t.Fatalf("unexpected Main call %s %s", r.Method, r.URL.Path)
		}
		return studioGuidePage(r, nil)
	})
	edit := func(body string) {
		var in studioDisplayEdit
		if err := json.Unmarshal([]byte(body), &in); err != nil {
			t.Fatal(err)
		}
		if err := s.Studio.editDisplay(in, 1); err != nil {
			t.Fatal(err)
		}
	}
	check := func(first int64, description string, ordered bool) {
		t.Helper()
		res := request(s, http.MethodGet, "/api/studio/guide", "", "fixture-user", s.PublicOrigin)
		var out struct {
			Groups  []studioGuideGroup
			Ordered bool `json:"display_ordered"`
		}
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &out) != nil || len(out.Groups) != 2 ||
			out.Groups[0].ID != first || out.Groups[0].Description != description || out.Ordered != ordered ||
			strings.Contains(res.Body.String(), "hidden description") || strings.Contains(res.Body.String(), `"display_order":`) {
			t.Fatal("invalid or leaked display settings")
		}
	}
	edit(`{"revision":0,"order":[29,26,27],"descriptions":[{"group_id":29,"text":"hidden description"},{"group_id":26,"text":"new description"}]}`)
	check(26, "new description", true)
	edit(`{"revision":1,"descriptions":[{"group_id":26,"text":""}]}`)
	check(26, "Group A description", true)
	edit(`{"revision":2,"order":[]}`)
	check(27, "Group C description", false)
}
