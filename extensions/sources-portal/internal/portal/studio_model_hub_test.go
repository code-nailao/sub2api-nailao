package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

type canvasHubFixture struct {
	*canvasVideoFixture
	rates     map[int64]float64
	ratesDown bool
	rateReads int
}

func newCanvasHubFixture(t *testing.T) *canvasHubFixture {
	t.Helper()
	f := &canvasHubFixture{canvasVideoFixture: videoFixture(t)}
	f.role = "user"
	baseRate := 2.0
	group := StudioGroup{ID: 26, Name: "Media", Platform: "openai", Status: "active", RateMultiplier: &baseRate, AllowImages: true,
		ModelHub: &canvasModelHub{Icon: "/ops-assets/media.svg"}}
	add := func(id, capability string, params canvasHubOptions) *canvasHubModel {
		model := canvasHubModel{ID: id, Name: "Demo " + id, Capability: capability, Params: params, Enabled: true, Verified: true, Available: true, MaxCost: "1.000000001"}
		group.ModelHub.Models = append(group.ModelHub.Models, model)
		return &group.ModelHub.Models[len(group.ModelHub.Models)-1]
	}
	add("still", "image", canvasHubOptions{Sizes: []string{"square"}, MaxImages: 1, Inputs: []string{"image"}})
	add("clip", "video", canvasHubOptions{Durations: []int{4, 6}, Frames: []string{"first_frame"}, RequiredInputs: []string{"image"}}).AllowAdaptiveAspect = true
	add("read", "speech", canvasHubOptions{Voices: []string{"demo: a"}, Formats: []string{"wav"}, MinSpeed: 0.5, MaxSpeed: 2, MaxInput: 32})
	add("writer", "text", canvasHubOptions{})
	add("listen", "transcription", canvasHubOptions{})
	add("unverified", "video", canvasHubOptions{}).Verified = false
	add("unlisted", "image", canvasHubOptions{}).Enabled = false
	add("gone", "speech", canvasHubOptions{}).Available = false
	add("invalid", "speech", canvasHubOptions{}).MaxCost = "1/2"
	add("free", "video", canvasHubOptions{}).MaxCost = "0"
	add("clip", "video", canvasHubOptions{})
	f.all = []StudioGroup{group}
	f.available = slices.Clone(f.all)
	key := studioGuideFixtureKey(7, group.ID)
	key.Group = &studioKeyGroup{Platform: group.Platform, Name: group.Name, ModelHub: &struct{}{}}
	f.keys = []studioKey{key}
	base := f.AuthClient.Transport
	f.AuthClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case mainGroupRatesPath:
			if r.Method != http.MethodGet || r.URL.RawQuery != "" {
				t.Fatal("unexpected rate request")
			}
			f.rateReads++
			if f.ratesDown {
				return reply(503, `{}`), nil
			}
			return studioGuideNativeReply(f.rates)
		case mainCanvasModelsPath:
			// This group would qualify for Responses if the marker were ignored.
			return reply(200, `{"code":0,"data":{"groups":[{"id":26,"platform":"openai","models":[{"name":"writer","platform":"openai","pricing":{"billing_mode":"token"}}]}]}}`), nil
		}
		return base.RoundTrip(r)
	})
	return f
}

func TestCanvasHubGuideIsPerUseAndKeepsCustomAndTextSeparate(t *testing.T) {
	f := newCanvasHubFixture(t)
	f.rates = map[int64]float64{26: 1.5}
	var guide struct {
		Images []studioGuideGroup `json:"groups"`
		Videos []studioGuideGroup `json:"video_groups"`
		Audio  []studioGuideGroup `json:"audio_groups"`
		Text   []studioGuideGroup `json:"text_groups"`
	}
	raw := f.call(t, "GET", "/api/canvas/guide", "", 200)
	if err := json.Unmarshal([]byte(raw), &guide); err != nil {
		t.Fatal(err)
	}
	if len(guide.Text) != 0 || strings.Contains(raw, f.keys[0].Key) || strings.Contains(raw, "rate_multiplier") || f.reads != 1 || f.rateReads != 1 {
		t.Fatal("guide leaked credentials or queried personal data more than once")
	}
	for id, rows := range map[string][]studioGuideGroup{"still": guide.Images, "clip": guide.Videos, "read": guide.Audio} {
		if len(rows) != 1 || len(rows[0].Keys) != 1 || rows[0].Keys[0].ID != 7 || !slices.Equal(rows[0].Models, []string{id}) {
			t.Fatal("incorrect guide entry", id)
		}
		h := rows[0].ModelHub
		if h == nil || h.Icon != "/ops-assets/media.svg" || len(h.Models) != 1 || h.Models[0].ID != id || h.Models[0].MaxCredits != "1.50000001" {
			t.Fatal("wrong selected models or ceiling", id)
		}
	}
	for _, path := range []string{"/api/studio/guide", "/api/studio/groups"} {
		result := f.call(t, "GET", path, "", 200)
		var studio struct{ Groups []studioGuideGroup }
		if json.Unmarshal([]byte(result), &studio) != nil || len(studio.Groups) != 1 || strings.Contains(result, f.keys[0].Key) || strings.Contains(result, "rate_multiplier") {
			t.Fatal("incorrect Studio group projection")
		}
		g := studio.Groups[0]
		if g.ModelHub == nil || len(g.ModelHub.Models) != 1 || g.ModelHub.Models[0].ID != "still" {
			t.Fatal("Studio must only receive published image models")
		}
		if path == "/api/studio/guide" && (!slices.Equal(g.Models, []string{"still"}) || len(g.Keys) != 1 || g.ModelHub.Models[0].MaxCredits != "1.50000001") {
			t.Fatal("missing guide key or effective ceiling")
		}
	}
	if groups, err := f.intelligenceGroups(httptest.NewRequest("GET", "/", nil)); err != nil || len(groups) != 0 {
		t.Fatal("hub leaked into a legacy text-only picker")
	}
	raw = f.call(t, "POST", "/api/studio/connection", `{"group_id":26,"key_id":7}`, 200)
	for _, part := range []string{`"surface":"image_studio"`, `"protocol":"hub_image"`, `"modes":["sync"]`, `"createPath":"/v1/images/generations"`, `"selectedConnectionId":"group-26-key-7"`, `"max_credits":"1.50000001"`} {
		if !strings.Contains(raw, part) {
			t.Fatal("missing Studio image contract", part)
		}
	}
	f.call(t, "POST", "/api/studio/connection", `{"group_id":26}`, 403)
	f.call(t, "POST", "/api/studio/connection", `{"group_id":26,"media_type":"audio","key_id":7}`, 400)
	f.call(t, "POST", canvasConnectionPath, `{"group_id":26,"media_type":"text","key_id":7}`, 403)
	f.call(t, "POST", canvasConnectionPath, `{"group_id":26}`, 403)
	f.call(t, "POST", canvasConnectionPath, `{"group_id":26,"media_type":"audio"}`, 400)
	f.call(t, "POST", canvasConnectionPath, `{"group_id":26,"media_type":"audio","restore_only":true,"create_key":true}`, 400)
	f.call(t, "POST", "/api/studio/custom/models", `{"key_id":7,"protocol":"openai_images"}`, 403)
	if !strings.Contains(f.call(t, "GET", "/api/studio/custom", "", 200), `"blocker":"model_hub_group"`) || f.creates != 0 {
		t.Fatal("a legacy path exposed this key or initiated creation")
	}
	f.available[0].AllowImages = false
	f.call(t, "POST", "/api/studio/connection", `{"group_id":26,"key_id":7}`, 403)
	raw = f.call(t, "GET", "/api/canvas/groups", "", 200)
	if !strings.Contains(raw, `"groups":[]`) || !strings.Contains(raw, `"video_groups":[]`) || !strings.Contains(raw, `"audio_groups":[{`) {
		t.Fatal("visual permissions must not affect speech")
	}
	f.call(t, "POST", canvasConnectionPath, `{"group_id":26,"media_type":"video","key_id":7}`, 403)
	f.call(t, "POST", canvasConnectionPath, `{"group_id":26,"media_type":"audio","key_id":7}`, 200)
}

func TestCanvasHubAuthorizesOneKeyAcrossMediaAndRestoresOnlyThatKey(t *testing.T) {
	f := newCanvasHubFixture(t)
	f.keys = nil
	for _, tc := range []struct{ kind, protocol, path, mode, id, model, action string }{
		{"video", "hub_video", "/v1/videos", "async", "video-group-26-key-45", "clip", `"create_key":true`},
		{"image", "hub_image", "/v1/images/generations", "sync", "group-26-key-45", "still", `"key_id":45`},
		{"audio", "hub_speech", "/v1/audio/speech", "sync", "audio-group-26-key-45", "read", `"key_id":45`},
	} {
		body := fmt.Sprintf(`{"group_id":26,"media_type":%q,%s}`, tc.kind, tc.action)
		raw := f.call(t, "POST", canvasConnectionPath, body, 200)
		var config struct {
			SelectedConnectionID string
			AuthorizationKeyID   int64
			Defaults             map[string]string
			Connections          []struct {
				ID, Protocol string
				Transport    struct{ BaseURL, CredentialRef string }
			}
			Capabilities []struct {
				Protocol, ConnectionID, MediaType string
				InputModes                        []string
				Task                              struct {
					CreatePath, StatusPathTemplate, ResultKind, Engine string
					Modes                                              []string
				}
				Models []struct {
					ID, Label  string
					Parameters []canvasHubParameters
				}
			}
		}
		if err := json.Unmarshal([]byte(raw), &config); err != nil || len(config.Capabilities) != 1 || len(config.Connections) != 1 {
			t.Fatal("invalid grant", err)
		}
		connection, c := config.Connections[0], config.Capabilities[0]
		if config.AuthorizationKeyID != 45 || config.SelectedConnectionID != tc.id || connection.ID != tc.id || c.ConnectionID != tc.id ||
			connection.Protocol != tc.protocol || c.Protocol != tc.protocol || c.MediaType != tc.kind || connection.Transport.BaseURL != f.SubOrigin ||
			connection.Transport.CredentialRef != f.keys[0].Key || config.Defaults[tc.kind] != tc.id+":"+tc.model ||
			c.Task.CreatePath != tc.path || !slices.Equal(c.Task.Modes, []string{tc.mode}) || c.Task.ResultKind != tc.kind || c.Task.Engine != "sub2api" ||
			len(c.Models) != 1 || c.Models[0].ID != tc.model || c.Models[0].Label != "Demo "+tc.model || len(c.Models[0].Parameters) != 1 {
			t.Fatal("incorrect managed protocol or key", tc.kind)
		}
		p := c.Models[0].Parameters[0]
		if p.MaxCredits != "2.00000001" || p.MaxCost != "1.000000001" {
			t.Fatal("wrong base-rate ceiling")
		}
		switch tc.kind {
		case "video":
			if !p.AllowAdaptiveAspect || c.Task.StatusPathTemplate != "/v1/videos/{id}" || !slices.Equal(p.Durations, []int{4, 6}) || !slices.Equal(p.RequiredInputs, []string{"image"}) || !slices.Contains(c.InputModes, "image") {
				t.Fatal("missing video constraints")
			}
		case "image":
			if p.MaxImages != 1 || !slices.Equal(p.Sizes, []string{"square"}) {
				t.Fatal("missing image constraints")
			}
		case "audio":
			if !slices.Equal(c.InputModes, []string{"text"}) || !slices.Equal(p.Voices, []string{"demo: a"}) || p.MinSpeed != 0.5 || p.MaxInput != 32 {
				t.Fatal("missing speech constraints")
			}
		}
	}
	if f.creates != 1 {
		t.Fatal("a second key was created")
	}
	f.keys = append(f.keys, studioGuideFixtureKey(46, 26))
	f.call(t, "POST", canvasConnectionPath, `{"group_id":26,"media_type":"video","key_id":46}`, 200)
	f.keys[0].Status = "quota_exhausted"
	f.available[0].ModelHub.Models = nil
	f.available[0].AllowImages = false
	guide := f.call(t, "GET", "/api/canvas/guide", "", 200)
	if !strings.Contains(guide, `"hub_video_history_groups":[26]`) || !strings.Contains(guide, `"video_groups":[]`) || strings.Contains(guide, f.keys[0].Key) {
		t.Fatal("history entry was dropped or made selectable after the last model was paused")
	}
	const restore = `{"group_id":26,"media_type":"video","key_id":45,"restore_only":true}`
	reads := f.rateReads
	raw := f.call(t, "POST", canvasConnectionPath, restore, 200)
	if f.rateReads != reads || !strings.Contains(raw, `"models":[]`) || !strings.Contains(raw, `"defaults":{}`) || !strings.Contains(raw, `"selectActive":false`) ||
		!strings.Contains(raw, `"protocol":"hub_video"`) || !strings.Contains(raw, f.keys[0].Key) || strings.Contains(raw, f.keys[1].Key) {
		t.Fatal("history silently switched key, offered generation or requested rates")
	}
	f.call(t, "POST", canvasConnectionPath, `{"group_id":26,"media_type":"video","key_id":46}`, 403)
	f.call(t, "POST", canvasConnectionPath, `{"group_id":26,"key_id":46}`, 403)
	f.keys[0].UserID++
	f.call(t, "POST", canvasConnectionPath, restore, 403)
	f.keys[0].UserID--
	f.keys[0].RouteMode = "smart"
	f.call(t, "POST", canvasConnectionPath, restore, 403)
	f.keys[0].RouteMode = "single"
	f.available = nil
	if strings.Contains(f.call(t, "GET", "/api/canvas/guide", "", 200), "hub_video_history_groups") {
		t.Fatal("revoked group remained in the user's history candidates")
	}
	f.call(t, "POST", canvasConnectionPath, restore, 403)
	if f.creates != 1 {
		t.Fatal("a restore minted a replacement key")
	}
}

func TestCanvasHubPreviewNeverGuessesUserRate(t *testing.T) {
	f := newCanvasHubFixture(t)
	const audio = `{"group_id":26,"media_type":"audio","key_id":7}`
	f.rates = map[int64]float64{26: 0}
	if !strings.Contains(f.call(t, "POST", canvasConnectionPath, audio, 200), `"max_credits":"0"`) {
		t.Fatal("lost zero personal rate")
	}
	f.ratesDown = true
	raw := f.call(t, "POST", canvasConnectionPath, audio, 200)
	if strings.Contains(raw, "max_credits") || !strings.Contains(raw, "max_cost") {
		t.Fatal("guessed personal rate during outage")
	}
	req := httptest.NewRequest("GET", "/", nil)
	for _, bad := range []struct{ method, path string }{{"POST", mainGroupRatesPath}, {"GET", mainGroupRatesPath + "?user_id=1"}, {"GET", "/api/v1/groups/%72ates"}} {
		if f.mainAPI(req, bad.method, bad.path, nil, "", nil) != ErrCredential {
			t.Fatal("unexpected rates API access")
		}
	}
}

func TestCanvasHubAdminRecommendationsDoNotReopenPausedCatalog(t *testing.T) {
	f := newCanvasHubFixture(t)
	f.role = "admin"
	f.all[0].ID = 34
	f.available[0].ID = 34
	const edit = `{"revision":0,"recommendations":{"image":[34],"audio":[34],"video":[34]},"order":[34],"descriptions":[{"group_id":34,"text":"Canvas"}]}`
	f.call(t, "PUT", displayPath, edit, 200)
	f.call(t, "PUT", displayPath, `{"revision":1,"recommendations":{"text":[34]}}`, 400)
	f.call(t, "PUT", displayPath, `{"revision":1,"recommendations":{"audio":[99]}}`, 400)
	f.call(t, "PUT", displayPath, `{"revision":1,"order":[34]}`, 200)
	var view recommendationView
	if err := json.Unmarshal([]byte(f.call(t, "GET", displayRegistryPath, "", 200)), &view); err != nil || len(view.Groups) == 0 || !slices.Equal(view.Recommendations["audio"], []int64{34}) {
		t.Fatal("missing admin settings", err)
	}
	row := view.Groups[0]
	if !row.Locked || row.Source != "model_hub" || !row.AudioEligible || !row.VideoEligible || !row.Enabled || row.TextEligible || !slices.Equal(row.AudioModels, []string{"read"}) {
		t.Fatal("incorrect admin visibility")
	}
	f.role = "user"
	if strings.Count(f.call(t, "GET", "/api/canvas/guide", "", 200), `"recommended":true`) != 3 {
		t.Fatal("recommendations lost")
	}
	if strings.Count(f.call(t, "GET", "/api/studio/guide", "", 200), `"recommended":true`) != 1 {
		t.Fatal("Studio should receive the shared image recommendation only")
	}
	f.available[0].ModelHub.Models = nil
	if strings.Contains(f.call(t, "GET", "/api/canvas/guide", "", 200), "recommended") {
		t.Fatal("recommendations reopened a paused catalog")
	}
}

func TestCanvasHubPreservesDormantRegistrations(t *testing.T) {
	f := newCanvasHubFixture(t)
	f.role = "admin"
	// These registrations predate the external binding. The editor hides
	// them, but replacing the other rows must not delete them.
	f.Studio.registry.Groups = []StudioManagedGroup{{GroupID: 26, Enabled: true, Models: []string{"original"}}}
	f.Studio.registry.VideoGroups = []StudioVideoGroup{{GroupID: 26, Models: []string{studioVideoCandidates[0]}}}
	const registry = "/api/studio/admin/registry"
	f.call(t, "PUT", registry, `{"revision":0,"groups":[{"group_id":26,"enabled":true,"models":["replacement"]}]}`, 409)
	f.call(t, "PUT", registry, `{"revision":0,"groups":[]}`, 200)
	f.call(t, "PUT", videoRegistryPath, `{"revision":1,"groups":[]}`, 200)
	state, _ := f.Studio.registrySnapshot()
	if len(state.Groups) != 1 || len(state.VideoGroups) != 1 || !slices.Equal(state.Groups[0].Models, []string{"original"}) || state.VideoGroups[0].GroupID != 26 {
		t.Fatal("unrelated saves changed locked registrations")
	}
}

func TestCanvasHubCatalogBoundsAndNestedKeyLimit(t *testing.T) {
	f := newCanvasHubFixture(t)
	id := "demo/" + strings.Repeat("v", 150) + ":test"
	f.available[0].ModelHub.Models[0].ID = id
	f.available[0].Description = strings.Repeat("x", 1<<20)
	raw := f.call(t, "GET", "/api/canvas/groups", "", 200)
	if !strings.Contains(raw, id) {
		t.Fatal("catalog with a supported long model id was rejected")
	}

	base := f.AuthClient.Transport
	f.AuthClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/v1/keys/7":
			return studioGuideNativeReply(map[string]string{"padding": strings.Repeat("x", 1<<20)})
		case "/api/v1/groups/available":
			return reply(200, strings.Repeat(" ", 8<<20)+`{"code":0,"data":[]}`), nil
		}
		return base.RoundTrip(r)
	})
	req := httptest.NewRequest("GET", "/", nil)
	for _, path := range []string{"/api/v1/groups/available", "/api/v1/keys/7"} {
		if f.mainAPI(req, http.MethodGet, path, nil, "", nil) != ErrResponse {
			t.Fatal("oversized response accepted", path)
		}
	}
}

func TestStudioHubOnlyCreatesExplicitlyAndRechecksPublishedImages(t *testing.T) {
	f := newCanvasHubFixture(t)
	f.renamePrefix = "生图 · "
	f.keys = nil
	f.call(t, "POST", "/api/studio/connection", `{"group_id":26}`, 403)
	if f.creates != 0 {
		t.Fatal("unrequested creation")
	}
	raw := f.call(t, "POST", "/api/studio/connection", `{"group_id":26,"create_key":true}`, 200)
	if f.creates != 1 || !strings.Contains(raw, `"selectedConnectionId":"group-26-key-45"`) {
		t.Fatal("incorrect grant")
	}
	f.available[0].ModelHub.Models[0].Enabled = false
	f.call(t, "POST", "/api/studio/connection", `{"group_id":26,"key_id":45}`, 403)
	if s := f.call(t, "GET", "/api/studio/guide", "", 200); !strings.Contains(s, `"groups":[]`) {
		t.Fatal("unpublished image or nonimage leaked")
	}
	f.available[0].ModelHub.Models = nil
	f.call(t, "POST", "/api/studio/connection", `{"group_id":26,"create_key":true}`, 403)
	if f.creates != 1 {
		t.Fatal("unexpected key creation for paused group")
	}
}
