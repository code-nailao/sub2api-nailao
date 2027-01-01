package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const videoRegistryPath = "/api/studio/admin/video-groups"
const videoRegistration = `{"revision":0,"groups":[{"group_id":26,"models":["grok-imagine-video-1.5","grok-imagine-video"]},{"group_id":27,"models":["grok-imagine-video"]},{"group_id":31,"models":["grok-video-1.5"]}]}`

type canvasVideoFixture struct {
	*Server
	dir, role, renamePrefix              string
	available, all                       []StudioGroup
	keys                                 []studioKey
	creates, reads, catalogs, adminReads int
}

func videoFixture(t *testing.T) *canvasVideoFixture {
	t.Helper()
	f := &canvasVideoFixture{Server: testServer(t, "user"), dir: t.TempDir(), role: "admin", renamePrefix: "视频 · "}
	f.CanvasURL = "https://canvas.example/"
	f.StudioURL = "https://studio.example/"
	var err error
	f.Studio, err = OpenStudio(f.dir, f.SubOrigin, []StudioCapability{
		{GroupID: 26, Engine: "sub2api", Models: []string{"grok-imagine-image"}},
		{GroupID: 28, Engine: "sub2api", Models: []string{"image-model"}},
		{GroupID: 30, Engine: "media", Models: []string{"image-model"}},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	f.all = []StudioGroup{
		{ID: 26, Name: "Both", Platform: "grok", AllowImages: true, Status: "active"},
		{ID: 27, AllowImages: true, Name: "Video", Platform: "composite", Status: "active"},
		{ID: 28, Name: "Image", Platform: "openai", AllowImages: true, Status: "active"},
		{ID: 29, AllowImages: true, Name: "Disabled", Platform: "grok", Status: "inactive"},
		{ID: 30, AllowImages: true, Name: "Engine", Platform: "grok", Status: "active"},
		{ID: 31, AllowImages: true, Name: "Hidden", Platform: "grok", Status: "active"},
		{ID: 32, AllowImages: true, Name: "Unregistered", Platform: "grok", Status: "active"},
	}
	f.available = slices.Delete(slices.Clone(f.all), 5, 6)
	f.AuthClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/auth/me":
			return studioGuideNativeReply(map[string]any{"id": guideUserID, "status": "active", "role": f.role})
		case "GET " + mainCanvasModelsPath:
			return reply(404, `{}`), nil
		case "GET " + mainGroupListPath:
			f.adminReads++
			if f.role != "admin" {
				t.Fatal("user accessed admin API")
			}
			return studioGuideNativeReply(f.all)
		case "GET /api/v1/groups/available":
			f.catalogs++
			return studioGuideNativeReply(f.available)
		case "GET /api/v1/keys":
			f.reads++
			if r.URL.Query().Has("search") {
				return studioGuideNativeReply(map[string]any{"items": []studioKey{}})
			}
			return studioGuidePage(r, f.keys)
		case "POST /api/v1/keys":
			var fields map[string]any
			if json.NewDecoder(r.Body).Decode(&fields) != nil || fields["group_id"] != float64(26) || fields["name"] == nil || len(fields) != 2 || r.Header.Get("Idempotency-Key") == "" {
				t.Fatal("non-minimal video key request")
			}
			f.creates++
			key := studioGuideFixtureKey(45, 26)
			key.Name = fields["name"].(string)
			f.keys = append(f.keys, key)
			return studioGuideNativeReply(key)
		case "PATCH /api/v1/keys/45/name":
			var in struct {
				Name     string
				Expected string `json:"expected_name"`
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || !strings.HasPrefix(in.Name, f.renamePrefix) || in.Expected != f.keys[0].Name {
				t.Fatal("invalid conditional rename")
			}
			f.keys[0].Name = in.Name
			return studioGuideNativeReply(f.keys[0])
		}
		for _, key := range f.keys {
			if r.Method == http.MethodGet && r.URL.Path == fmt.Sprintf("/api/v1/keys/%d", key.ID) {
				return studioGuideNativeReply(key)
			}
		}
		if r.Method == http.MethodGet && mainKeyPath.MatchString(r.URL.Path) {
			return reply(404, `{}`), nil
		}
		t.Fatalf("unexpected Main request %s %s", r.Method, r.URL.Path)
		return nil, nil
	})
	return f
}

func (f *canvasVideoFixture) call(t *testing.T, method, path, body string, status int) string {
	t.Helper()
	r := registryCall(f.Server, method, path, body)
	if r.Code != status {
		t.Fatalf("%s %s: got %d, want %d", method, path, r.Code, status)
	}
	return r.Body.String()
}

func TestCanvasVideoRegistrationAndGuideIsolation(t *testing.T) {
	f := videoFixture(t)
	f.role = "user"
	f.call(t, "PUT", videoRegistryPath, videoRegistration, 403)
	if f.adminReads != 0 {
		t.Fatal("registration reached Main before authorization")
	}
	before := f.call(t, "GET", "/api/canvas/guide", "", 200)
	if !strings.Contains(before, `"video_groups":[]`) {
		t.Fatal("video was enabled without registration")
	}
	f.role = "admin"
	for _, invalid := range []string{
		`{"revision":0}`, `{"revision":0,"groups":null}`, `{"groups":[]}`,
		`{"revision":0,"groups":[{"group_id":26,"models":[]}]}`,
		`{"revision":0,"groups":[{"group_id":26,"models":["grok-imagine-image"]}]}`,
		`{"revision":0,"groups":[{"group_id":26,"models":["grok-imagine-video-unknown"]}]}`,
		`{"revision":0,"groups":[{"group_id":26,"models":["grok-imagine-video"],"engine":"media"}]}`,
		`{"revision":0,"groups":[{"group_id":26,"models":["grok-imagine-video"]},{"group_id":26,"models":["grok-imagine-video"]}]}`,
		`{"revision":0,"groups":[{"group_id":999,"models":["grok-imagine-video"]}]}`,
		`{"revision":0,"groups":[{"group_id":28,"models":["grok-imagine-video"]}]}`,
		`{"revision":0,"groups":[{"group_id":29,"models":["grok-imagine-video"]}]}`,
		`{"revision":0,"groups":[{"group_id":30,"models":["grok-imagine-video"]}]}`,
		`{"revision":0,"groups":[{"group_id":9000000000000001,"models":["grok-imagine-video"]}]}`,
	} {
		f.call(t, "PUT", videoRegistryPath, invalid, 400)
	}
	f.all[1].AllowImages = false
	f.call(t, "PUT", videoRegistryPath, videoRegistration, 400)
	f.all[1].AllowImages = true
	f.call(t, "PUT", videoRegistryPath, videoRegistration, 200)
	f.call(t, "PUT", videoRegistryPath, `{"revision":0,"groups":[]}`, 409)
	f.call(t, "PUT", displayPath, `{"revision":1,"order":[27,26],"descriptions":[{"group_id":27,"text":"Video only"}]}`, 200)
	f.call(t, "PUT", "/api/studio/admin/registry", `{"revision":2,"groups":[]}`, 200)
	var err error
	f.Studio, err = OpenStudio(f.dir, f.SubOrigin, f.Studio.Capabilities, "")
	if err != nil {
		t.Fatal(err)
	}
	var admin struct {
		Groups     []studioRegistryRow
		Revision   int64
		Candidates []string `json:"video_candidates"`
	}
	if json.Unmarshal([]byte(f.call(t, "GET", "/api/studio/admin/registry", "", 200)), &admin) != nil || admin.Revision != 3 ||
		!slices.Equal(admin.Candidates, studioVideoCandidates) || len(admin.Groups) != 7 {
		t.Fatal("registration did not persist")
	}
	for _, row := range admin.Groups {
		if row.VideoEligible != slices.Contains([]int64{26, 27, 31, 32}, row.GroupID) || row.VideoModels == nil ||
			(len(row.VideoModels) > 0) != slices.Contains([]int64{26, 27, 31}, row.GroupID) {
			t.Fatal("invalid admin video metadata", row.GroupID)
		}
	}
	f.role = "user"
	f.keys = []studioKey{studioGuideFixtureKey(1, 26), studioGuideFixtureKey(2, 27), studioGuideFixtureKey(3, 31)}
	f.catalogs, f.reads = 0, 0
	raw := f.call(t, "GET", "/api/canvas/guide", "", 200)
	if f.reads != 1 || f.catalogs != 1 || strings.Contains(raw, "fixture-credential") || strings.Contains(raw, "Hidden") {
		t.Fatal("duplicate reads or unauthorized data in guide")
	}
	var guide struct {
		Groups  []studioGuideGroup
		Videos  []studioGuideGroup `json:"video_groups"`
		Ordered bool               `json:"display_ordered"`
	}
	if json.Unmarshal([]byte(raw), &guide) != nil || !guide.Ordered || len(guide.Groups) != 2 || len(guide.Videos) != 2 ||
		guide.Videos[0].ID != 27 || guide.Videos[0].Description != "Video only" || guide.Videos[1].ID != 26 ||
		guide.Groups[0].ID != 26 || guide.Groups[1].ID != 28 ||
		len(guide.Videos[0].Keys) != 1 || guide.Videos[0].Keys[0].ID != 2 ||
		len(guide.Videos[1].Keys) != 1 || guide.Videos[1].Keys[0].ID != 1 ||
		len(guide.Groups[0].Keys) != 1 || guide.Groups[0].Keys[0].ID != 1 ||
		!slices.Equal(guide.Videos[1].Models, []string{"grok-imagine-video-1.5", "grok-imagine-video"}) ||
		!slices.Equal(guide.Groups[0].Models, []string{"grok-imagine-image"}) {
		t.Fatal("incorrect video/image group intersection")
	}
	for _, path := range []string{"/api/studio/guide", "/api/studio/groups"} {
		result := f.call(t, "GET", path, "", 200)
		if strings.Contains(result, "video_groups") || strings.Contains(result, "Video only") || strings.Contains(result, "grok-imagine-video") {
			t.Fatal("video leaked into image workspace")
		}
	}
	f.role = "admin"
	f.call(t, "PUT", videoRegistryPath, `{"revision":3,"groups":[]}`, 200)
	if result := f.call(t, "GET", "/api/canvas/groups", "", 200); !strings.Contains(result, `"video_groups":[]`) || !strings.Contains(result, "Both") {
		t.Fatal("clearing video removed images")
	}
}

func TestCanvasVideoAuthorizationAndOriginalKey(t *testing.T) {
	f := videoFixture(t)
	f.call(t, "PUT", videoRegistryPath, videoRegistration, 200)
	f.role = "user"
	const path = "/api/canvas/connection"
	const authorize = `{"group_id":26,"media_type":"video","create_key":true}`
	const restore = `{"group_id":26,"media_type":"video","key_id":45,"restore_only":true}`
	f.call(t, "POST", "/api/studio/connection", authorize, 400)
	for _, body := range []string{
		`{"media_type":"video","group_id":26}`, `{"media_type":"video","group_id":26,"restore_only":true}`,
		`{"media_type":"video","group_id":26,"create_key":true,"key_id":45}`,
		`{"media_type":"video","group_id":26,"create_key":true,"restore_only":true}`,
		`{"media_type":"video","group_id":9000000000000001,"create_key":true}`,
		`{"media_type":"other","group_id":26,"create_key":true}`,
	} {
		f.call(t, "POST", path, body, 400)
	}
	for _, id := range []int{28, 29, 30, 31, 32} {
		f.call(t, "POST", path, fmt.Sprintf(`{"group_id":%d,"media_type":"video","create_key":true}`, id), 403)
	}
	f.call(t, "POST", path, restore, 403)
	f.keys = []studioKey{studioGuideFixtureKey(41, 26)}
	f.call(t, "POST", path, authorize, 409)
	if f.creates != 0 {
		t.Fatal("implicit, unauthorized or duplicate creation")
	}
	f.keys = nil
	raw := f.call(t, "POST", path, authorize, 200)
	var response struct {
		Surface, SelectedConnectionID string
		SelectActive                  bool
		AuthorizationKeyID            int64
		Defaults                      map[string]string
		Connections                   []struct {
			ID, Protocol string
			Transport    struct {
				CredentialRef string
				ExpiresAt     *int64
			}
		}
		Capabilities []struct {
			ID, Protocol, MediaType, ConnectionID string
			Task                                  struct {
				CreatePath, StatusPathTemplate, ResultKind string
				Modes                                      []string
			}
		}
	}
	if json.Unmarshal([]byte(raw), &response) != nil || len(response.Capabilities) != 1 || len(response.Connections) != 1 {
		t.Fatal("invalid video payload")
	}
	c := response.Capabilities[0]
	const videoID = "video-group-26-key-45"
	if response.Surface != "media" || response.AuthorizationKeyID != 45 || !response.SelectActive || response.SelectedConnectionID != videoID ||
		response.Connections[0].ID != videoID || response.Connections[0].Protocol != "grok_video" || response.Connections[0].Transport.CredentialRef != f.keys[0].Key ||
		response.Connections[0].Transport.ExpiresAt != nil || c.ID != videoID || c.Protocol != "grok_video" || c.MediaType != "video" || c.ConnectionID != videoID ||
		c.Task.CreatePath != "/v1/videos" || c.Task.StatusPathTemplate != "/v1/videos/{id}" || c.Task.ResultKind != "video" || !slices.Equal(c.Task.Modes, []string{"async"}) ||
		len(response.Defaults) != 1 || response.Defaults["video"] != videoID+":grok-imagine-video-1.5" {
		t.Fatal("video did not select its explicit key and own default")
	}
	f.keys = append(f.keys, studioGuideFixtureKey(46, 26), studioGuideFixtureKey(47, 27))
	if raw := f.call(t, "POST", path, `{"group_id":26,"key_id":45}`, 200); !strings.Contains(raw, `"selectedConnectionId":"group-26"`) || strings.Contains(raw, "grok_video") {
		t.Fatal("image identity changed")
	}
	if raw := f.call(t, "POST", path, `{"group_id":26,"media_type":"video","key_id":46}`, 200); !strings.Contains(raw, `"selectedConnectionId":"video-group-26-key-46"`) {
		t.Fatal("video did not change exact key")
	}
	if raw := f.call(t, "POST", path, restore, 200); !strings.Contains(raw, `"selectActive":false`) || !strings.Contains(raw, videoID) || !strings.Contains(raw, f.keys[0].Key) || strings.Contains(raw, f.keys[1].Key) {
		t.Fatal("restore switched or lost original key")
	}
	f.call(t, "POST", path, `{"group_id":27,"media_type":"video","key_id":47}`, 200)
	f.call(t, "POST", path, `{"group_id":27,"key_id":47}`, 403)
	f.call(t, "POST", path, `{"group_id":27,"media_type":"video","key_id":45}`, 403)
	f.keys[0].UserID = 10
	f.call(t, "POST", path, restore, 403)
	f.keys[0].UserID = guideUserID
	past := time.Now().Add(-time.Hour)
	f.keys[0].ExpiresAt = &past
	f.call(t, "POST", path, restore, 403)
	f.keys[0].ExpiresAt = nil
	f.available[0].AllowImages = false
	f.call(t, "POST", path, `{"group_id":26,"media_type":"video","key_id":45}`, 403)
	if raw := f.call(t, "GET", "/api/canvas/guide", "", 200); strings.Contains(raw, "Both") {
		t.Fatal("group without generation permission was offered")
	}
	f.available[0].AllowImages = true
	f.available[0].Platform = "gemini"
	f.call(t, "POST", path, restore, 403)
	f.available[0].Platform = "grok"
	f.available[0].Status = "inactive"
	f.call(t, "POST", path, restore, 403)
	if f.creates != 1 {
		t.Fatal("restore or switch created a key")
	}
}

func TestCanvasVideoRegistrationRejectsInvalidStoredModels(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "studio-registry.json"), []byte(`{"revision":1,"video_groups":[{"group_id":26,"models":["invalid-model"]}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStudio(dir, "https://main.example", nil, ""); err != ErrStudioRegistry {
		t.Fatal("loaded invalid stored video group")
	}
}
