package portal

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const guideUserID = 9

func setupStudioGuide(t *testing.T, transport func(*http.Request) (*http.Response, error)) *Server {
	t.Helper()
	s := testServer(t, "user")
	var err error
	s.Studio, err = OpenStudio(t.TempDir(), s.SubOrigin, []StudioCapability{
		{GroupID: 26, Models: []string{"image-a", "image-b"}, Engine: "sub2api"},
		{GroupID: 27, Models: []string{"image-c"}, Engine: "sub2api"},
		{GroupID: 28, Models: []string{"image-d"}, Engine: "sub2api"},
		{GroupID: 29, Models: []string{"image-e"}, Engine: "sub2api"},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	s.StudioURL, s.CanvasURL = "https://studio.example/", "https://canvas.example/"
	s.AuthClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/v1/auth/me":
			if r.Header.Get("Authorization") != "Bearer fixture-user" {
				return reply(401, ""), nil
			}
			return reply(200, `{"code":0,"data":{"id":9,"role":"user","status":"active","username":"fixture","balance":1}}`), nil
		case "/api/v1/groups/available":
			return reply(200, `{"code":0,"data":[
				{"id":27,"name":"Images C","description":"Group C description","platform":"openai","status":"active","allow_image_generation":true},
				{"id":26,"name":"Images A","description":"Group A description","platform":"openai","status":"active","allow_image_generation":true},
				{"id":28,"name":"No images","platform":"openai","status":"active","allow_image_generation":false},
				{"id":32,"name":"Unregistered","platform":"openai","status":"active","allow_image_generation":true}
			]}`), nil
		default:
			return transport(r)
		}
	})
	return s
}

func studioGuideFixtureKey(id, groupID int64) studioKey {
	return studioKey{ID: id, UserID: guideUserID, GroupID: groupID, GroupIDs: []int64{groupID},
		Key: "fixture-credential-" + strconv.FormatInt(id, 10), Name: "Fixture", Status: "active", RouteMode: "single"}
}

func studioGuideNativeReply(data any) (*http.Response, error) {
	body, err := json.Marshal(map[string]any{"code": 0, "data": data})
	if err != nil {
		return nil, err
	}
	return reply(200, string(body)), nil
}

func studioGuidePage(r *http.Request, keys []studioKey) (*http.Response, error) {
	const pageSize = 100
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	start := (page - 1) * pageSize
	if start < 0 || start > len(keys) || r.URL.Query().Get("page_size") != "100" {
		return nil, fmt.Errorf("unexpected fixture pagination")
	}
	if len(keys) == 0 {
		keys = []studioKey{}
	}
	return studioGuideNativeReply(map[string]any{
		"items": keys[start:min(start+pageSize, len(keys))],
		"page":  page, "page_size": pageSize, "total": len(keys), "pages": max(1, (len(keys)+pageSize-1)/pageSize),
	})
}

func TestStudioGuideReadsAllPagesWithMetadataOnly(t *testing.T) {
	now := time.Now()
	expired := now.Add(-time.Hour)
	keys := make([]studioKey, 101)
	for i := range keys {
		// A valid personal key for a group outside the Studio registry.
		keys[i] = studioGuideFixtureKey(int64(i+1), 32)
	}
	for i := range 10 {
		keys[i] = studioGuideFixtureKey(int64(i+1), 26)
	}
	keys[0].Name = "First valid"
	keys[1].Name, keys[1].LastUsedAt = "Recently used", &now
	keys[2].UserID = 10
	keys[3].TeamID = 10
	keys[4].RouteMode, keys[4].GroupIDs = "smart", []int64{26, 27}
	keys[5].ExpiresAt = &expired
	keys[6].Quota, keys[6].QuotaUsed = 1, 1
	keys[7].RateLimit1d, keys[7].Usage1d = 1, 1
	keys[8].IPWhitelist = []string{"192.0.2.0/24"}
	keys[9].Status = "disabled"
	keys[100] = studioGuideFixtureKey(101, 27)
	keys[100].Name = "Second page " + keys[100].Key

	pages := []string{}
	s := setupStudioGuide(t, func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/keys" ||
			r.Header.Get("Authorization") != "Bearer fixture-user" ||
			r.URL.Query().Get("status") != "active" || r.URL.Query().Get("sort_by") != "id" ||
			r.URL.Query().Get("sort_order") != "asc" || r.URL.Query().Has("group_id") {
			t.Fatalf("unexpected Main request: %s %s", r.Method, r.URL.Path)
		}
		pages = append(pages, r.URL.Query().Get("page"))
		return studioGuidePage(r, keys)
	})
	for _, binding := range []StudioBinding{
		{Attempted: true, UserID: guideUserID, GroupID: 26, KeyID: 1, Operation: "fixture-old-valid", CreatedAt: now},
		{Attempted: true, UserID: guideUserID, GroupID: 27, KeyID: 102, Operation: "fixture-old-missing", CreatedAt: now},
	} {
		if err := s.Studio.save(studioBindingIndex(binding.UserID, binding.GroupID), binding); err != nil {
			t.Fatal(err)
		}
	}
	r := request(s, http.MethodGet, "/api/studio/guide", "", "fixture-user", s.PublicOrigin)
	if r.Code != 200 || r.Header().Get("Cache-Control") != "no-store" || !slices.Equal(pages, []string{"1", "2"}) {
		t.Fatal("guide must be a private live read of every page", r.Code, pages)
	}
	if strings.Contains(r.Body.String(), "fixture-credential") || strings.Contains(r.Body.String(), "credentialRef") {
		t.Fatal("guide exposed the credential")
	}
	var got struct {
		UserID     int64              `json:"user_id"`
		StudioURL  string             `json:"studio_url"`
		CanvasURL  string             `json:"canvas_url"`
		MainOrigin string             `json:"main_origin"`
		ManageID   int64              `json:"manage_id"`
		CanManage  bool               `json:"can_manage"`
		Groups     []studioGuideGroup `json:"groups"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.UserID != guideUserID || got.CanvasURL != s.CanvasURL || got.StudioURL != s.StudioURL ||
		got.MainOrigin != s.SubOrigin || got.ManageID != studioManageID || got.CanManage || len(got.Groups) != 2 {
		t.Fatalf("unexpected guide metadata: %+v", got)
	}
	secondPage, firstPage := got.Groups[0], got.Groups[1]
	if secondPage.ID != 27 || secondPage.Description != "Group C description" || !slices.Equal(secondPage.Models, []string{"image-c"}) ||
		!secondPage.CreateBlocked || secondPage.BoundKeyID != 102 || len(secondPage.Keys) != 1 ||
		secondPage.Keys[0].ID != 101 || secondPage.Keys[0].Name != "Second page ••••" {
		t.Fatalf("missing group data from later page: %+v", secondPage)
	}
	if firstPage.ID != 26 || firstPage.Description != "Group A description" || !slices.Equal(firstPage.Models, []string{"image-a", "image-b"}) ||
		firstPage.CreateBlocked || firstPage.BoundKeyID != 1 || len(firstPage.Keys) != 2 ||
		firstPage.Keys[0].ID != 2 || firstPage.Keys[0].Name != "Recently used" ||
		firstPage.Keys[0].Hint != "al-2" || firstPage.Keys[0].LastUsedAt == nil || firstPage.Keys[1].ID != 1 {
		t.Fatalf("incorrect key eligibility or group order: %+v", firstPage)
	}
}

func TestStudioGuideRequiresMainSessionAndSameOrigin(t *testing.T) {
	s := setupStudioGuide(t, func(r *http.Request) (*http.Response, error) {
		t.Fatalf("unauthorized guide reached the key list: %s", r.URL.Path)
		return nil, io.EOF
	})
	for _, test := range []struct {
		token  string
		origin string
		status int
	}{
		{"", s.PublicOrigin, 401},
		{"wrong-fixture", s.PublicOrigin, 401},
		{"fixture-user", "https://unrelated.example", 403},
	} {
		r := request(s, http.MethodGet, "/api/studio/guide", "", test.token, test.origin)
		if r.Code != test.status || strings.Contains(r.Body.String(), `"groups"`) {
			t.Fatalf("unauthorized guide response: %d", r.Code)
		}
	}
}

func TestStudioGuideAndCreateFailClosedOnIncompleteKeyList(t *testing.T) {
	for _, broken := range []string{"transport", "missing_page", "count_changed", "duplicates"} {
		t.Run(broken, func(t *testing.T) {
			keys := make([]studioKey, 101)
			for i := range keys {
				keys[i] = studioGuideFixtureKey(int64(i+1), 28)
			}
			s := setupStudioGuide(t, func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/keys" || r.URL.Query().Get("search") != "" {
					t.Fatalf("incomplete list allowed a side effect: %s %s", r.Method, r.URL.Path)
				}
				if r.URL.Query().Get("page") == "2" {
					switch broken {
					case "transport":
						return nil, io.EOF
					case "missing_page":
						return studioGuideNativeReply(map[string]any{"items": []studioKey{}})
					case "count_changed":
						return studioGuidePage(r, append(keys, studioGuideFixtureKey(102, 28)))
					case "duplicates":
						duplicate := slices.Clone(keys)
						duplicate[100] = duplicate[99]
						return studioGuidePage(r, duplicate)
					}
				}
				return studioGuidePage(r, keys)
			})
			for _, hit := range []struct{ method, path, body string }{
				{http.MethodGet, "/api/studio/guide", ""},
				{http.MethodPost, "/api/canvas/connection", `{"group_id":26,"create_key":true}`},
			} {
				r := request(s, hit.method, hit.path, hit.body, "fixture-user", s.PublicOrigin)
				if r.Code != 503 || !strings.Contains(r.Body.String(), errStudioKeyListUnavailable.Error()) {
					t.Fatalf("%s %s %d %s", hit.method, hit.path, r.Code, r.Body.String())
				}
			}
			if len(s.Studio.bindings) != 0 {
				t.Fatal("failed read wrote an allocation attempt")
			}
		})
	}
}

func TestStudioPersonalConnectionsPreserveTaskCredentialIDs(t *testing.T) {
	oldKey := studioGuideFixtureKey(19, 26)
	personal := studioGuideFixtureKey(23, 26)
	before := StudioBinding{Attempted: true, UserID: guideUserID, GroupID: 26, KeyID: oldKey.ID,
		Operation: "old-fixture-attempt", CreatedAt: time.Now().UTC()}
	s := setupStudioGuide(t, func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet {
			t.Fatalf("existing key was mutated: %s %s", r.Method, r.URL.Path)
		}
		switch r.URL.Path {
		case "/api/v1/keys/19":
			return studioGuideNativeReply(oldKey)
		case "/api/v1/keys/23":
			return studioGuideNativeReply(personal)
		default:
			t.Fatalf("unexpected credential lookup: %s", r.URL.Path)
			return nil, io.EOF
		}
	})
	index := studioBindingIndex(guideUserID, before.GroupID)
	if err := s.Studio.save(index, before); err != nil {
		t.Fatal(err)
	}
	assertConnection := func(path, body string, key studioKey, wantID string, active bool) {
		t.Helper()
		r := request(s, http.MethodPost, path, body, "fixture-user", s.PublicOrigin)
		var out struct {
			SelectedID  string `json:"selectedConnectionId"`
			Active      bool   `json:"selectActive"`
			AuthID      int64  `json:"authorizationKeyId"`
			Connections []struct {
				ID        string `json:"id"`
				Transport struct {
					Credential string `json:"credentialRef"`
				} `json:"transport"`
			} `json:"connections"`
		}
		if json.Unmarshal(r.Body.Bytes(), &out) != nil || r.Code != 200 || out.SelectedID != wantID ||
			out.Active != active || out.AuthID != key.ID || len(out.Connections) != 1 ||
			out.Connections[0].ID != wantID || out.Connections[0].Transport.Credential != key.Key {
			t.Fatalf("incorrect authorization response for %s: %d", body, r.Code)
		}
	}
	assertConnection("/api/studio/connection", `{"group_id":26,"key_id":23}`, personal, "group-26-key-23", true)
	assertConnection("/api/canvas/connection", `{"group_id":26,"key_id":19}`, oldKey, "group-26", true)
	assertConnection("/api/canvas/connection", `{"group_id":26,"restore_only":true}`, oldKey, "group-26", false)
	assertConnection("/api/canvas/connection", `{"group_id":26,"key_id":23,"restore_only":true}`, personal, "group-26-key-23", false)
	assertConnection("/api/canvas/connection", `{"group_id":26,"key_id":19,"restore_only":true}`, oldKey, "group-26-key-19", false)

	// A request for an unrelated group cannot reuse this key. A key that
	// spent its funds can still read a task but cannot start a new one.
	r := request(s, http.MethodPost, "/api/studio/connection", `{"group_id":27,"key_id":23}`, "fixture-user", s.PublicOrigin)
	if r.Code != 403 || !strings.Contains(r.Body.String(), "studio_key_unavailable") {
		t.Fatal("another group's key was accepted")
	}
	personal.Status, personal.Quota, personal.QuotaUsed = "quota_exhausted", 1, 1
	assertConnection("/api/canvas/connection", `{"group_id":26,"key_id":23,"restore_only":true}`, personal, "group-26-key-23", false)
	r = request(s, http.MethodPost, "/api/studio/connection", `{"group_id":26,"key_id":23}`, "fixture-user", s.PublicOrigin)
	if r.Code != 403 {
		t.Fatal("exhausted key was available for new work")
	}

	personal.UserID = 10
	r = request(s, http.MethodPost, "/api/canvas/connection", `{"group_id":26,"key_id":23,"restore_only":true}`, "fixture-user", s.PublicOrigin)
	if r.Code != 403 {
		t.Fatal("foreign task credential")
	}
	restored, err := OpenStudio(filepath.Dir(s.Studio.path), s.SubOrigin, s.Studio.Capabilities, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.bindings) != 1 || !reflect.DeepEqual(restored.bindings[index], before) {
		t.Fatal("personal connection changed the durable legacy binding")
	}
	contents, err := os.ReadFile(s.Studio.path)
	if err != nil || strings.Contains(string(contents), "fixture-credential") {
		t.Fatal("credential material entered binding store", err)
	}
}

func TestStudioExplicitCreationChecksForKeysAndDoesNotRepeatUncertainWrite(t *testing.T) {
	for _, scenario := range []string{"other_key", "lost_response", "revoked_binding"} {
		t.Run(scenario, func(t *testing.T) {
			creates := 0
			s := setupStudioGuide(t, func(r *http.Request) (*http.Response, error) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/api/v1/keys/25" && scenario == "revoked_binding":
					return reply(404, ""), nil
				case r.URL.Path == "/api/v1/keys" && r.Method == http.MethodPost:
					creates++
					if r.Header.Get("Idempotency-Key") == "" {
						t.Fatal("create without idempotency")
					}
					return nil, io.EOF
				case r.URL.Path == "/api/v1/keys" && r.URL.Query().Has("search"):
					return studioGuideNativeReply(map[string]any{"items": []studioKey{}})
				case r.URL.Path == "/api/v1/keys":
					if r.URL.Query().Get("group_id") != "26" {
						t.Fatal("create did not recheck its own group")
					}
					if scenario == "other_key" {
						return studioGuidePage(r, []studioKey{studioGuideFixtureKey(25, 26)})
					}
					return studioGuidePage(r, nil)
				default:
					t.Fatalf("unexpected call %s %s", r.Method, r.URL.Path)
					return nil, io.EOF
				}
			})
			if scenario == "revoked_binding" {
				if err := s.Studio.save(studioBindingIndex(guideUserID, 26), StudioBinding{
					Attempted: true, UserID: guideUserID, GroupID: 26, KeyID: 25, Operation: "fixture-revoked", CreatedAt: time.Now(),
				}); err != nil {
					t.Fatal(err)
				}
			}
			call := func() *httptest.ResponseRecorder {
				return request(s, http.MethodPost, "/api/studio/connection", `{"group_id":26,"create_key":true}`, "fixture-user", s.PublicOrigin)
			}
			resp := call()
			switch scenario {
			case "other_key":
				if resp.Code != 409 || !strings.Contains(resp.Body.String(), errStudioExistingKeyAvailable.Error()) ||
					creates != 0 || len(s.Studio.bindings) != 0 {
					t.Fatal("creation ignored an already available key")
				}
			case "lost_response":
				if resp.Code != 503 || creates != 1 {
					t.Fatal("lost create response was reported as success")
				}
				var err error
				s.Studio, err = OpenStudio(filepath.Dir(s.Studio.path), s.SubOrigin, s.Studio.Capabilities, "")
				if err != nil {
					t.Fatal(err)
				}
				fallthrough
			case "revoked_binding":
				again := call()
				if again.Code != 409 || !strings.Contains(again.Body.String(), errStudioKeyCreationBlocked.Error()) ||
					(scenario == "lost_response" && creates != 1) || (scenario == "revoked_binding" && creates != 0) {
					t.Fatal("attempt was replaced or repeated")
				}
			}
		})
	}
}

func TestStudioGuideListsModelsOnlyForUsableCustomConnection(t *testing.T) {
	key := studioGuideFixtureKey(100, 32)
	if err := json.Unmarshal([]byte(`{"group":{"name":"Custom","platform":"openai"}}`), &key); err != nil {
		t.Fatal(err)
	}
	s := setupStudioGuide(t, func(r *http.Request) (*http.Response, error) {
		return studioGuidePage(r, []studioKey{key})
	})
	binding := StudioCustomBinding{KeyID: key.ID, Protocol: "openai_images", Prefix: "/v1", Models: []string{"image-a", "image-b", "image-c"}}
	if err := s.Studio.saveCustom(guideUserID, &binding); err != nil {
		t.Fatal(err)
	}
	for _, usable := range []bool{true, false} {
		if !usable {
			key.Status = "disabled"
		}
		response := request(s, http.MethodGet, "/api/studio/guide", "", "fixture-user", s.PublicOrigin)
		var out struct {
			Custom struct {
				Usable   bool     `json:"usable"`
				Models   []string `json:"models"`
				Platform string   `json:"platform"`
			} `json:"custom"`
		}
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &out) != nil || out.Custom.Usable != usable {
			t.Fatal("unexpected custom connection state")
		}
		if (usable && out.Custom.Platform != "openai") || (!usable && out.Custom.Platform != "") {
			t.Fatal("only a usable custom connection should expose its platform")
		}
		if (usable && !slices.Equal(out.Custom.Models, binding.Models)) || (!usable && out.Custom.Models != nil) {
			t.Fatal("guide model list did not follow saved connection availability")
		}
	}
}

func TestStudioGuidePlatformSprite(t *testing.T) {
	s := testServer(t, "user")
	sprite := request(s, http.MethodGet, "/ops-assets/creation-platforms.svg", "", "", "")
	if sprite.Code != 200 || sprite.Header().Get("Content-Type") != "image/svg+xml" ||
		!strings.Contains(sprite.Header().Get("Cache-Control"), "private") || !strings.Contains(sprite.Body.String(), `<symbol id="generic"`) {
		t.Fatal("missing local platform marks")
	}
	for _, path := range []string{"/ops-assets/creation-guide.js", "/api/canvas/guide", "/api/studio/guide"} {
		if got := request(s, http.MethodGet, path, "", "", ""); got.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected cache policy on %s", path)
		}
	}
}
