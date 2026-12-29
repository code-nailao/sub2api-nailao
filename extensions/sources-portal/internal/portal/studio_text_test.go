package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

const canvasConnectionPath = "/api/canvas/connection"

func TestCanvasTextCatalogIntersectsMainKeyGroupsAndModels(t *testing.T) {
	f := videoFixture(t)
	f.role = "user"
	f.available = append(f.available,
		StudioGroup{ID: 33, Name: "Messages only", Platform: "anthropic", Status: "active", ClaudeCodeOnly: true},
		StudioGroup{ID: 34, Name: "Inactive platform", Platform: "typesafe", Status: "active"},
		StudioGroup{ID: 35, Name: "General", Description: "For writing", Platform: "gemini", Status: "active", IsExclusive: true},
	)
	f.keys = []studioKey{studioGuideFixtureKey(1, 26), studioGuideFixtureKey(2, 27), studioGuideFixtureKey(3, 35)}
	f.keys[1].RouteMode = "smart"
	f.Studio.registry.VideoGroups = []StudioVideoGroup{{GroupID: 26, Models: []string{"grok-imagine-video"}}}

	const plaza = `{"code":0,"data":{"groups":[
		{"id":35,"platform":"gemini","models":[
			{"name":"gemini-chat","platform":"gemini","pricing":{"billing_mode":"token"}},
			{"name":"gemini-flash-image","platform":"gemini","pricing":{"billing_mode":"token"}}]},
		{"id":26,"platform":"grok","models":[
			{"name":"writer","platform":"grok","pricing":{"billing_mode":"token"}},
			{"name":"writer","platform":"grok","pricing":{"billing_mode":"token"}},
			{"name":"grok-imagine-video","platform":"grok","pricing":{"billing_mode":"video"}},
			{"name":"grok-imagine-image","platform":"grok","pricing":{"billing_mode":"token"}},
			{"name":"cross-platform","platform":"openai","pricing":{"billing_mode":"token"}}]},
		{"id":27,"platform":"composite","models":[
			{"name":"writer","platform":"openai","pricing":{"billing_mode":"token"}},
			{"name":"writer","platform":"grok","pricing":{"billing_mode":"token"}},
			{"name":"second","platform":"anthropic","pricing":{"billing_mode":"token"}},
			{"name":"invalid","platform":"unknown","pricing":{"billing_mode":"token"}}]},
		{"id":28,"platform":"openai","models":[
			{"name":"only-image","platform":"openai","pricing":{"billing_mode":"image"}},
			{"name":"gpt-audio","platform":"openai","pricing":{"billing_mode":"token"}},
			{"name":"text-embedding-3","platform":"openai","pricing":{"billing_mode":"token"}},
			{"name":"gpt-realtime","platform":"openai","pricing":{"billing_mode":"token"}},
			{"name":"gpt-image-2","platform":"openai","pricing":{"billing_mode":"token"}},
			{"name":"whisper","platform":"openai","pricing":{"billing_mode":"token"}},
			{"name":"bad id","platform":"openai","pricing":{"billing_mode":"token"}},
			{"name":"unpriced","platform":"openai","pricing":null}]},
		{"id":29,"platform":"grok","models":[{"name":"inactive","platform":"grok","pricing":{"billing_mode":"token"}}]},
		{"id":30,"platform":"grok","models":[{"name":"engine","platform":"grok","pricing":{"billing_mode":"token"}}]},
		{"id":31,"platform":"grok","models":[{"name":"unauthorized","platform":"grok","pricing":{"billing_mode":"token"}}]},
		{"id":32,"platform":"openai","models":[{"name":"moved","platform":"openai","pricing":{"billing_mode":"token"}}]},
		{"id":33,"platform":"anthropic","models":[{"name":"messages","platform":"anthropic","pricing":{"billing_mode":"token"}}]},
		{"id":34,"platform":"typesafe","models":[{"name":"unsupported","platform":"typesafe","pricing":{"billing_mode":"token"}}]}
	]}}`
	reads := 0
	base := f.AuthClient.Transport
	f.AuthClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == mainCanvasModelsPath {
			if r.Method != http.MethodGet || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer fixture" {
				t.Fatal("catalog access must use the signed-in viewer on the fixed read path")
			}
			reads++
			return reply(200, plaza), nil
		}
		return base.RoundTrip(r)
	})
	raw := f.call(t, "GET", "/api/canvas/guide", "", 200)
	var guide struct {
		Images []studioGuideGroup `json:"groups"`
		Videos []studioGuideGroup `json:"video_groups"`
		Texts  []studioGuideGroup `json:"text_groups"`
	}
	if err := json.Unmarshal([]byte(raw), &guide); err != nil || len(guide.Images) != 2 || len(guide.Videos) != 1 ||
		len(guide.Texts) != 3 || strings.Contains(raw, "fixture-credential") || strings.Contains(raw, "unauthorized") {
		t.Fatal("wrong catalog or credential exposure")
	}
	if reads != 1 || f.catalogs != 1 || f.reads != 1 || f.creates != 0 || f.adminReads != 0 {
		t.Fatal("guide used duplicate reads, writes or administrator access")
	}
	if guide.Texts[0].ID != 26 || !slices.Equal(guide.Texts[0].Models, []string{"writer"}) ||
		len(guide.Texts[0].Keys) != 1 || guide.Texts[0].Keys[0].ID != 1 || len(guide.Images[0].Keys) != 1 || len(guide.Videos[0].Keys) != 1 ||
		guide.Texts[1].ID != 27 || !slices.Equal(guide.Texts[1].Models, []string{"writer", "second"}) || len(guide.Texts[1].Keys) != 0 ||
		guide.Texts[2].ID != 35 || !slices.Equal(guide.Texts[2].Models, []string{"gemini-chat"}) || guide.Texts[2].Description != "For writing" {
		t.Fatal("incorrect platform, key or model filtering")
	}
	for _, path := range []string{"/api/studio/groups", "/api/studio/guide", "/api/canvas/groups?session_check=1"} {
		if got := f.call(t, "GET", path, "", 200); strings.Contains(got, "text_groups") || reads != 1 {
			t.Fatal("image-only or heartbeat request accessed text models")
		}
	}
	if got := f.call(t, "GET", "/api/canvas/groups", "", 200); !strings.Contains(got, "text_groups") || reads != 2 {
		t.Fatal("ordinary group listing excluded text")
	}
	f.call(t, "POST", canvasConnectionPath, `{"group_id":26,"key_id":1}`, 200)
	f.call(t, "POST", canvasConnectionPath, `{"group_id":26,"media_type":"video","key_id":1}`, 200)
	if reads != 2 {
		t.Fatal("image/video authorization depended on the text catalog")
	}
	for _, id := range []int{28, 29, 30, 31, 32, 33, 34} {
		f.call(t, "POST", canvasConnectionPath, fmt.Sprintf(`{"group_id":%d,"media_type":"text","create_key":true}`, id), 403)
	}
	if f.creates != 0 {
		t.Fatal("attempted to create a key for an ineligible text group")
	}
}

func TestCanvasTextUsesExplicitKeyAndRevalidatesOnEveryConnection(t *testing.T) {
	var keys []studioKey
	var creates int
	available := true
	s := setupStudioGuide(t, func(r *http.Request) (*http.Response, error) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + mainCanvasModelsPath:
			if !available {
				return reply(200, `{"code":0,"data":{"groups":[]}}`), nil
			}
			return reply(200, `{"code":0,"data":{"groups":[{"id":28,"platform":"openai","models":[{"name":"gpt-4.1-mini","platform":"openai","pricing":{"billing_mode":"token"}}]}]}}`), nil
		case "GET /api/v1/keys":
			if r.URL.Query().Has("search") {
				return studioGuideNativeReply(map[string]any{"items": []studioKey{}})
			}
			return studioGuidePage(r, keys)
		case "POST /api/v1/keys":
			var fields map[string]any
			if json.NewDecoder(r.Body).Decode(&fields) != nil || len(fields) != 2 || fields["group_id"] != float64(28) ||
				fields["name"] == nil || r.Header.Get("Idempotency-Key") == "" {
				t.Fatal("unexpected key settings, expiry or missing idempotency")
			}
			creates++
			key := studioGuideFixtureKey(4, 28)
			key.Name = fields["name"].(string)
			keys = append(keys, key)
			return studioGuideNativeReply(key)
		case "PATCH /api/v1/keys/4/name":
			var rename struct{ Name string }
			if json.NewDecoder(r.Body).Decode(&rename) != nil || !strings.HasPrefix(rename.Name, "文本 · ") {
				t.Fatal("wrong text key name")
			}
			keys[0].Name = rename.Name
			return studioGuideNativeReply(keys[0])
		}
		for _, key := range keys {
			if r.Method == http.MethodGet && r.URL.Path == fmt.Sprintf("/api/v1/keys/%d", key.ID) {
				return studioGuideNativeReply(key)
			}
		}
		if mainKeyPath.MatchString(r.URL.Path) {
			return reply(404, `{}`), nil
		}
		t.Fatal("unexpected upstream request")
		return nil, nil
	})
	authorize := func(path, body string, expected int) string {
		t.Helper()
		response := request(s, "POST", path, body, "fixture-user", s.PublicOrigin)
		if response.Code != expected {
			t.Fatalf("status %d, expected %d", response.Code, expected)
		}
		return response.Body.String()
	}
	const create = `{"group_id":28,"media_type":"text","create_key":true}`
	const restore = `{"group_id":28,"media_type":"text","key_id":4,"restore_only":true}`
	authorize("/api/studio/connection", create, 400)
	for _, body := range []string{
		`{"group_id":28,"media_type":"text"}`,
		`{"group_id":28,"media_type":"text","restore_only":true}`,
		`{"group_id":28,"media_type":"text","restore_only":true,"create_key":true}`,
		`{"group_id":28,"media_type":"text","key_id":4,"create_key":true}`,
		`{"group_id":9000000000000001,"media_type":"text","key_id":4}`,
	} {
		authorize(canvasConnectionPath, body, 400)
	}
	authorize(canvasConnectionPath, restore, 403)
	keys = []studioKey{studioGuideFixtureKey(3, 28)}
	authorize(canvasConnectionPath, create, 409)
	if creates != 0 {
		t.Fatal("implicit or duplicate key creation")
	}
	keys = nil
	raw := authorize(canvasConnectionPath, create, 200)
	var result struct {
		Surface, SelectedConnectionID string
		AuthorizationKeyID            int64
		SelectActive                  bool
		Defaults                      map[string]string
		Connections                   []struct {
			ID, Protocol string
			Transport    struct{ CredentialRef string }
		}
		Capabilities []struct {
			ID, MediaType, ConnectionID, Protocol string
			Task                                  struct {
				Engine, ResultKind, StreamPath, CreatePath string
				Modes                                      []string
			}
		}
	}
	if json.Unmarshal([]byte(raw), &result) != nil || len(result.Connections) != 1 || len(result.Capabilities) != 1 {
		t.Fatal("invalid text payload")
	}
	channel := result.Capabilities[0]
	const identity = "text-group-28-key-4"
	if result.Surface != "media" || result.SelectedConnectionID != identity || result.AuthorizationKeyID != 4 || !result.SelectActive ||
		len(result.Defaults) != 1 || result.Defaults["text"] != identity+":gpt-4.1-mini" || result.Connections[0].ID != identity ||
		result.Connections[0].Protocol != "openai_text" || result.Connections[0].Transport.CredentialRef != keys[0].Key ||
		channel.Protocol != "openai_text" || channel.MediaType != "text" || channel.ID != identity || channel.ConnectionID != identity ||
		channel.Task.Engine != "sub2api" || channel.Task.ResultKind != "text" || channel.Task.StreamPath != "/v1/responses" ||
		channel.Task.CreatePath != channel.Task.StreamPath || !slices.Equal(channel.Task.Modes, []string{"stream"}) {
		t.Fatal("incorrect text transport or identity")
	}
	keys = append(keys, studioGuideFixtureKey(5, 28))
	if next := authorize(canvasConnectionPath, `{"group_id":28,"key_id":5,"media_type":"text"}`, 200); !strings.Contains(next, "text-group-28-key-5") {
		t.Fatal("another key in the same group replaced the binding")
	}
	if old := authorize(canvasConnectionPath, restore, 200); !strings.Contains(old, `"selectActive":false`) || !strings.Contains(old, identity) || strings.Contains(old, keys[1].Key) {
		t.Fatal("restore did not use the original key exclusively")
	}
	keys[0].UserID++
	authorize(canvasConnectionPath, restore, 403)
	keys[0].UserID--
	expired := time.Now().Add(-time.Hour)
	keys[0].ExpiresAt = &expired
	authorize(canvasConnectionPath, restore, 403)
	keys[0].ExpiresAt = nil
	available = false
	authorize(canvasConnectionPath, restore, 403)
	if creates != 1 {
		t.Fatal("a selection or restoration minted an additional key")
	}
}

func TestCanvasOptionalTextCatalogFailureLeavesOtherMediaAvailable(t *testing.T) {
	f := videoFixture(t)
	f.role = "user"
	f.Studio.registry.VideoGroups = []StudioVideoGroup{{GroupID: 26, Models: []string{"grok-imagine-video"}}}
	for _, path := range []string{"/api/canvas/guide", "/api/canvas/groups"} {
		raw := f.call(t, "GET", path, "", 200)
		if !strings.Contains(raw, `"text_groups":[]`) || !strings.Contains(raw, `"text_groups_unavailable":true`) ||
			!strings.Contains(raw, `"video_groups":[{`) || !strings.Contains(raw, `"groups":[{`) {
			t.Fatal("missing catalog blocked another medium")
		}
	}
	body := f.call(t, "POST", canvasConnectionPath, `{"group_id":26,"media_type":"text","key_id":1}`, 503)
	if !strings.Contains(body, "canvas_text_catalog_unavailable") || f.creates != 0 {
		t.Fatal("catalog failure was reported as a revoked key or initiated creation")
	}
	r := httptest.NewRequest("GET", "/", nil)
	for _, deny := range []struct{ method, path string }{
		{"POST", mainCanvasModelsPath}, {"GET", mainCanvasModelsPath + "?user_id=1"}, {"GET", "/api/v1/%6dodel-plaza"},
	} {
		if f.mainAPI(r, deny.method, deny.path, nil, "", nil) != ErrCredential {
			t.Fatal("broadened Main catalog access")
		}
	}
}
