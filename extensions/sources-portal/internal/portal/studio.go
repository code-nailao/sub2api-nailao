package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type StudioGroup struct {
	ModelHub       *canvasModelHub `json:"model_hub,omitempty"`
	RateMultiplier *float64        `json:"rate_multiplier,omitempty"`
	IsExclusive    bool            `json:"is_exclusive"`
	ID             int64           `json:"id"`
	Name           string          `json:"name"`
	Description    string          `json:"description"`
	Platform       string          `json:"platform"`
	Status         string          `json:"status"`
	AllowImages    bool            `json:"allow_image_generation"`
	ClaudeCodeOnly bool            `json:"claude_code_only,omitempty"`
}
type StudioCapability struct {
	modelHub    *canvasModelHub
	DisplayName string   `json:"-"`
	Protocol    string   `json:"-"`
	GroupID     int64    `json:"group_id"`
	Models      []string `json:"models"`
	Engine      string   `json:"engine"`
}
type StudioBinding struct {
	Attempted bool      `json:"attempted"`
	UserID    int64     `json:"user_id"`
	GroupID   int64     `json:"group_id"`
	KeyID     int64     `json:"key_id"`
	Operation string    `json:"operation"`
	CreatedAt time.Time `json:"created_at"`
}
type StudioService struct {
	mu       sync.Mutex
	locks    map[string]chan struct{}
	failed   error
	path     string
	bindings map[string]StudioBinding
	// Capabilities is the operator's registry file and does not change while
	// the process runs. Users are served from capabilities(), which applies the
	// groups an administrator manages in the browser on top of it.
	Capabilities     []StudioCapability
	effective        []StudioCapability
	registry         studioRegistryState
	registryPath     string
	registryFailed   bool
	custom           map[string]StudioCustomBinding
	customPath       string
	customFailed     bool
	APIOrigin        string
	deploymentLabels []string
	// mediaEngine is the canonical engine value of media engine capabilities
	// and the value the Studio client receives.
	mediaEngine string
}

// studioMediaEngineNeutral is the media engine value of a fresh install. Main
// reads the same registry and accepts the same values.
const studioMediaEngineNeutral = "media"

// studioMediaEngineLegacyName matches Main's check of the same setting.
var studioMediaEngineLegacyName = regexp.MustCompile(`^[a-z0-9]{2,32}$`)

// studioMediaEngineSelector returns the engine value to emit. A deployment
// whose registry and Studio client already use an earlier value configures it
// as the legacy name, so the client keeps receiving exactly that value.
func studioMediaEngineSelector(legacyName string) (string, error) {
	if legacyName == "" {
		return studioMediaEngineNeutral, nil
	}
	// "sub2api" is the registry's other engine value and cannot name this one.
	if !studioMediaEngineLegacyName.MatchString(legacyName) || legacyName == "sub2api" {
		return "", errors.New("invalid media engine legacy name")
	}
	return legacyName, nil
}

type studioKeyGroup struct {
	Name     string    `json:"name"`
	Platform string    `json:"platform"`
	ModelHub *struct{} `json:"model_hub,omitempty"`
}

type studioKey struct {
	ID          int64           `json:"id"`
	UserID      int64           `json:"user_id"`
	GroupID     int64           `json:"group_id"`
	GroupIDs    []int64         `json:"group_ids"`
	RouteMode   string          `json:"route_mode"`
	TeamID      int64           `json:"team_id"`
	Key         string          `json:"key"`
	Name        string          `json:"name"`
	Status      string          `json:"status"`
	ExpiresAt   *time.Time      `json:"expires_at"`
	LastUsedAt  *time.Time      `json:"last_used_at"`
	IPWhitelist []string        `json:"ip_whitelist"`
	IPBlacklist []string        `json:"ip_blacklist"`
	Quota       float64         `json:"quota"`
	QuotaUsed   float64         `json:"quota_used"`
	RateLimit5h float64         `json:"rate_limit_5h"`
	RateLimit1d float64         `json:"rate_limit_1d"`
	RateLimit7d float64         `json:"rate_limit_7d"`
	Usage5h     float64         `json:"usage_5h"`
	Usage1d     float64         `json:"usage_1d"`
	Usage7d     float64         `json:"usage_7d"`
	Group       *studioKeyGroup `json:"group"`
}

// CheckStudioCapabilities validates registration configuration without loading
// bindings, so startup can reject invalid environment values before writing state.
func CheckStudioCapabilities(capabilities []StudioCapability, mediaEngineLegacyName string) error {
	_, _, err := prepareStudioCapabilities(capabilities, mediaEngineLegacyName)
	return err
}

func prepareStudioCapabilities(capabilities []StudioCapability, mediaEngineLegacyName string) ([]StudioCapability, string, error) {
	mediaEngine, err := studioMediaEngineSelector(mediaEngineLegacyName)
	if err != nil {
		return nil, "", err
	}
	// Copy before canonicalizing so the caller's configuration is not rewritten.
	capabilities = append([]StudioCapability(nil), capabilities...)
	seen := map[int64]bool{}
	for i, c := range capabilities {
		if c.Engine == studioMediaEngineNeutral || c.Engine == mediaEngine {
			capabilities[i].Engine = mediaEngine
		} else if c.Engine != "sub2api" {
			return nil, "", errors.New("invalid_studio_config_or_engine_not_integrated")
		}
		if c.GroupID < 1 || c.GroupID >= studioReservedGroupID || seen[c.GroupID] || len(c.Models) == 0 || len(c.Models) > 32 {
			return nil, "", errors.New("invalid_studio_config_or_engine_not_integrated")
		}
		seen[c.GroupID] = true
	}
	return capabilities, mediaEngine, nil
}

// OpenStudio accepts either the neutral or the legacy media engine value in
// capabilities; mediaEngineLegacyName is "" on a fresh install.
func OpenStudio(dir, origin string, capabilities []StudioCapability, mediaEngineLegacyName string, customAPILabels ...[]string) (*StudioService, error) {
	capabilities, mediaEngine, err := prepareStudioCapabilities(capabilities, mediaEngineLegacyName)
	if err != nil {
		return nil, err
	}
	s := &StudioService{path: filepath.Join(dir, "studio-bindings.json"), registryPath: filepath.Join(dir, "studio-registry.json"), customPath: filepath.Join(dir, "studio-custom.json"), bindings: map[string]StudioBinding{}, custom: map[string]StudioCustomBinding{}, locks: map[string]chan struct{}{}, APIOrigin: origin, Capabilities: capabilities, mediaEngine: mediaEngine}
	if len(customAPILabels) > 0 {
		labels := customAPILabels[0]
		if err := validateStudioAPILabels(labels, firstStudioAPILabel(labels)); err != nil {
			return nil, err
		}
		s.deploymentLabels = append([]string(nil), labels...)
	}
	b, e := os.ReadFile(s.path)
	if e == nil {
		if json.Unmarshal(b, &s.bindings) != nil || s.bindings == nil {
			return nil, errors.New("invalid_studio_bindings")
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	if e = s.loadRegistry(); e != nil {
		return nil, ErrStudioRegistry
	}
	if e = s.loadCustom(); e != nil {
		return nil, errors.New("invalid_studio_custom_connections")
	}
	return s, nil
}

// Each list has its own capability for a group. A single ordinary key may
// be eligible in several lists, but each protocol has its own connection ID.
type studioCatalog struct {
	Groups      []StudioGroup
	ByID        map[int64]StudioCapability
	recommended []int64
}

type studioCatalogSet struct {
	images, videos, audios, texts studioCatalog
	hubVideoHistory               []int64
	ordered, textUnavailable      bool
}

// A connection only looks up its requested media type. Studio never needs
// the per-user text catalog, nor do the Canvas session heartbeat or video calls.
func (s *Server) studioCatalogs(r *http.Request, scope string, requested *studioConnectionRequest) (studioCatalogSet, error) {
	canvas := scope == "canvas"
	var available []StudioGroup
	if err := s.mainAPI(r, http.MethodGet, "/api/v1/groups/available", nil, "", &available); err != nil {
		return studioCatalogSet{}, err
	}
	st := s.Studio
	st.mu.Lock()
	state, capabilities := st.registry, st.effective
	st.mu.Unlock()
	images := studioCatalog{Groups: []StudioGroup{}, ByID: map[int64]StudioCapability{}}
	videos := studioCatalog{Groups: []StudioGroup{}, ByID: map[int64]StudioCapability{}}
	audios := studioCatalog{Groups: []StudioGroup{}, ByID: map[int64]StudioCapability{}}
	var hubVideoHistory []int64
	rates := s.canvasGroupRates(r, available, requested)
	for i, g := range available {
		available[i].RateMultiplier = nil
		if g.Status != "active" {
			continue
		}
		if g.ModelHub != nil {
			// Presence is authoritative, including a paused or empty catalog.
			// These protocols are unavailable on the standalone image client.
			if !canvas && (requested == nil || r.URL.Path != "/api/canvas/connection" || requested.GroupID != g.ID) ||
				g.Platform != "openai" || g.ID <= 0 || g.ID >= studioReservedGroupID || st.mediaEngineGroup(g.ID) {
				continue
			}
			if canvas {
				hubVideoHistory = append(hubVideoHistory, g.ID)
			}
			if canvas || scope == "image" {
				images.addCanvasHub(g, "image", rates, false)
			}
			if canvas || scope == "video" {
				videos.addCanvasHub(g, "video", rates, requested != nil && requested.RestoreOnly)
			}
			if canvas || scope == "audio" {
				audios.addCanvasHub(g, "audio", rates, false)
			}
			continue
		}
		g.RateMultiplier = nil
		if (canvas || scope == "image") && g.AllowImages {
			for _, c := range capabilities {
				if c.GroupID != g.ID {
					continue
				}
				if !(c.Engine == "sub2api" && studioNativePlatform(g.Platform) || c.Engine == st.mediaEngine && (g.Platform == "openai" || g.Platform == "gemini")) {
					break
				}
				c.DisplayName = g.Name
				c.Protocol = "openai_images"
				switch {
				case g.Platform == "grok":
					c.Protocol = "grok_image"
				case g.Platform == "gemini" && c.Engine == "sub2api":
					// 原生 Gemini 同步返回。媒体引擎继续使用原持久任务。
					c.Protocol = "gemini_native"
				}
				images.Groups = append(images.Groups, g)
				images.ByID[g.ID] = c
				break
			}
		}
		if (canvas || scope == "video") && st.videoEligible(g.ID, g.Status, g.Platform, g.AllowImages) {
			for _, v := range state.VideoGroups {
				if v.GroupID == g.ID {
					videos.Groups = append(videos.Groups, g)
					videos.ByID[g.ID] = StudioCapability{GroupID: g.ID, DisplayName: g.Name, Engine: "sub2api", Protocol: "grok_video", Models: v.Models}
					break
				}
			}
		}
	}
	state.applyDisplay(images.Groups)
	state.applyDisplay(videos.Groups)
	state.applyDisplay(audios.Groups)
	images.recommended = state.Recommendations["image"]
	videos.recommended = state.Recommendations["video"]
	audios.recommended = state.Recommendations["audio"]
	result := studioCatalogSet{images: images, videos: videos, audios: audios, hubVideoHistory: hubVideoHistory, ordered: len(state.DisplayOrder) > 0}
	heartbeat := r.URL.Path == "/api/canvas/groups" && r.URL.Query().Get("session_check") == "1"
	if scope == "text" || canvas && !heartbeat {
		texts, err := s.canvasTextCatalog(r, state.TextVisibility.filter(available), canvas)
		if err != nil && !canvas {
			return studioCatalogSet{}, errCanvasTextCatalogUnavailable
		}
		state.applyDisplay(texts.Groups)
		texts.recommended = state.Recommendations["text"]
		result.texts, result.textUnavailable = texts, err != nil
	}
	return result, nil
}

// An omitted key is the legacy group binding. An explicitly invalid key
// must not silently pick the current binding or trigger legacy creation.
type studioRequestKeyID int64

func (id *studioRequestKeyID) UnmarshalJSON(data []byte) error {
	value, err := strconv.ParseInt(string(data), 10, 64)
	if err != nil || value <= 0 || value > 1<<53-1 {
		return ErrCredential
	}
	*id = studioRequestKeyID(value)
	return nil
}

type studioConnectionRequest struct {
	GroupID     int64              `json:"group_id"`
	KeyID       studioRequestKeyID `json:"key_id"`
	CreateKey   bool               `json:"create_key"`
	RestoreOnly bool               `json:"restore_only"`
	MediaType   string             `json:"media_type"`
}

func (s *Server) studioRegisteredCapability(r *http.Request, in studioConnectionRequest) (StudioCapability, error) {
	catalogs, err := s.studioCatalogs(r, in.MediaType, &in)
	if err != nil {
		return StudioCapability{}, err
	}
	media := catalogs.images
	switch in.MediaType {
	case "video":
		media = catalogs.videos
	case "audio":
		media = catalogs.audios
	case "text":
		media = catalogs.texts
	}
	if capability, ok := media.ByID[in.GroupID]; ok {
		if capability.modelHub != nil && in.KeyID == 0 && !in.CreateKey {
			return StudioCapability{}, errStudioExistingAuthorizationRequired
		}
		return capability, nil
	}
	return StudioCapability{}, ErrCredential
}

func studioBindingIndex(userID, groupID int64) string {
	return fmt.Sprintf("%d:%d", userID, groupID)
}

func (s *Server) studioConnection(r *http.Request, capability StudioCapability, in studioConnectionRequest) (studioKey, error) {
	user := r.Context().Value(identityKey{}).(Identity)
	groupID := in.GroupID
	st := s.Studio
	index := studioBindingIndex(user.ID, groupID)
	unlock, e := st.lock(r.Context(), index)
	if e != nil {
		return studioKey{}, e
	}
	defer unlock()
	st.mu.Lock()
	binding, exists := st.bindings[index]
	failed := st.failed
	st.mu.Unlock()
	if in.RestoreOnly && binding.KeyID == 0 {
		return studioKey{}, errStudioExistingAuthorizationRequired
	}
	if failed != nil {
		return studioKey{}, ErrPersistenceUncertain
	}
	if in.CreateKey && binding.KeyID == 0 && !binding.Attempted {
		now := time.Now()
		hasKey := false
		if err := s.studioVisitKeys(r, groupID, func(key studioKey) {
			hasKey = hasKey || key.studioDirect(user.ID, groupID, now, false)
		}); err != nil {
			return studioKey{}, errStudioKeyListUnavailable
		}
		if hasKey {
			return studioKey{}, errStudioExistingKeyAvailable
		}
	}
	if !exists {
		binding = StudioBinding{UserID: user.ID, GroupID: groupID, Operation: randomID(), CreatedAt: time.Now().UTC()}
		if e = st.save(index, binding); e != nil {
			return studioKey{}, e
		}
	}
	var key studioKey
	if binding.KeyID > 0 {
		e = s.mainAPI(r, "GET", "/api/v1/keys/"+strconv.FormatInt(binding.KeyID, 10), nil, "", &key)
		if e == nil && key.ID != binding.KeyID {
			e = ErrCredential
		}
		if in.CreateKey && (errors.Is(e, ErrNotFound) || errors.Is(e, ErrCredential)) {
			return studioKey{}, errStudioKeyCreationBlocked
		}
	} else {
		// Reconcile an ambiguous create before retrying its idempotent operation. Never
		// make a new operation ID just because the HTTP response was lost.
		name := "图片工作台 · " + binding.Operation
		var list struct {
			Items []studioKey `json:"items"`
		}
		e = s.mainAPI(r, "GET", "/api/v1/keys?search="+binding.Operation+"&page_size=100", nil, "", &list)
		if e != nil {
			return key, e
		}
		for _, candidate := range list.Items {
			if candidate.Name == name && candidate.GroupID == groupID {
				if key.ID != 0 {
					return key, ErrConflict
				}
				key = candidate
			}
		}
		if key.ID == 0 {
			if binding.Attempted {
				return key, ErrConflict
			}
			binding.Attempted = true
			if e = st.save(index, binding); e != nil {
				return key, e
			}
			e = s.mainAPI(r, "POST", "/api/v1/keys", map[string]any{"name": name, "group_id": groupID}, "studio-"+binding.Operation, &key)
			if e != nil {
				return key, e
			}
		}
		if key.ID > 0 && key.UserID == user.ID && key.GroupID == groupID {
			binding.KeyID = key.ID
			if e = st.save(index, binding); e != nil {
				return studioKey{}, e
			}
		}
	}
	if e != nil {
		return studioKey{}, e
	}
	if in.CreateKey && !key.studioDirect(user.ID, groupID, time.Now(), false) {
		return studioKey{}, errStudioKeyCreationBlocked
	}
	if key.ID == 0 || key.UserID != user.ID || key.GroupID != groupID || key.Key == "" ||
		(key.Status != "active" && (!in.RestoreOnly || key.Status != "quota_exhausted")) ||
		(key.ExpiresAt != nil && !key.ExpiresAt.After(time.Now())) {
		return studioKey{}, ErrCredential
	}
	if in.RestoreOnly {
		return key, nil
	}
	// The operation name is needed until KeyID has been durably saved: a lost
	// create response must remain reconcilable. Native conditional rename also
	// protects a concurrent user rename, which this Portal-only lock cannot do.
	if key.Name == "图片工作台 · "+binding.Operation {
		var renamed struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}
		name := studioKeyDisplayName(capability.DisplayName)
		switch in.MediaType {
		case "video":
			name = studioNamedKey("视频 · ", capability.DisplayName)
		case "audio":
			name = studioNamedKey("语音 · ", capability.DisplayName)
		case "text":
			name = studioNamedKey("文本 · ", capability.DisplayName)
		}
		err := s.mainAPI(r, http.MethodPatch, "/api/v1/keys/"+strconv.FormatInt(key.ID, 10)+"/name", map[string]any{"name": name, "expected_name": key.Name, "expected_group_id": groupID}, "", &renamed)
		if err == nil && renamed.ID == key.ID && renamed.Name == html.EscapeString(name) {
			key.Name = renamed.Name
		}
		// Unsupported old Main, conflicts, or unknown outcomes never fall back
		// to unconditional PUT. A later connection re-reads the same saved KeyID.
	}
	return key, nil
}

func studioKeyDisplayName(groupName string) string {
	return studioNamedKey("生图 · ", groupName)
}

func studioNamedKey(name, groupName string) string {
	for _, r := range strings.TrimSpace(groupName) {
		next := name + string(r)
		if len(html.EscapeString(next)) > 100 {
			break
		}
		name = next
	}
	return strings.TrimSpace(name)
}

func studioViewer(user Identity) map[string]any {
	name := strings.TrimSpace(user.Username)
	return map[string]any{"displayName": name, "balance": user.Balance}
}
func (s *Server) studioRoutes(mux *http.ServeMux) {
	if s.Studio == nil {
		return
	}
	mux.HandleFunc("GET /api/studio/groups", func(w http.ResponseWriter, r *http.Request) {
		catalogs, e := s.studioCatalogs(r, "image", nil)
		if e != nil {
			apiError(w, e)
			return
		}
		user := r.Context().Value(identityKey{}).(Identity)
		jsonResponse(w, 200, map[string]any{"user_id": user.ID, "groups": catalogs.images.Groups, "studio_url": s.StudioURL, "main_origin": s.SubOrigin, "viewer": studioViewer(user), "custom": s.studioCustomInfo(user), "can_manage": user.Role == "admin", "manage_id": studioManageID})
	})
	mux.HandleFunc("GET /api/studio/guide", s.studioGuide)
	connection := func(w http.ResponseWriter, r *http.Request) {
		var in studioConnectionRequest
		if decode(w, r, &in) != nil {
			jsonResponse(w, 400, map[string]string{"error": "invalid_json"})
			return
		}
		if in.MediaType == "" {
			in.MediaType = "image"
		}
		canvas := r.URL.Path == "/api/canvas/connection"
		canvasOnly := in.MediaType == "video" || in.MediaType == "audio" || in.MediaType == "text"
		// Only legacy image requests can omit both fields. Other media
		// always need a chosen key or an explicit creation action.
		if (in.MediaType != "image" && !canvasOnly) || canvasOnly && (!canvas || in.GroupID >= studioReservedGroupID || in.KeyID == 0 && !in.CreateKey) ||
			in.GroupID < 1 || in.CreateKey && (in.KeyID > 0 || in.RestoreOnly) ||
			in.GroupID == studioCustomGroupID && (in.CreateKey || !canvas && in.KeyID > 0) {
			jsonResponse(w, 400, map[string]string{"error": "invalid_studio_connection"})
			return
		}
		var key studioKey
		var c StudioCapability
		var task map[string]any
		var e error
		// basePath is set only by a custom connection under a prefix the Studio
		// client must be given as part of its base address.
		basePath := ""
		connectionID := fmt.Sprintf("group-%d", in.GroupID)
		apiOrigin := s.Studio.APIOrigin
		if in.GroupID == studioCustomGroupID {
			// The user's own key: nothing is created here, so a restore and a
			// first connection read the same saved binding.
			key, c, apiOrigin, basePath, task, e = s.studioCustomConnection(r, canvas, int64(in.KeyID))
			if e == nil && in.KeyID > 0 {
				connectionID = fmt.Sprintf("group-%d-key-%d", in.GroupID, key.ID)
			}
			if errors.Is(e, errStudioCustomNone) {
				jsonResponse(w, 403, map[string]string{"error": "existing_authorization_required"})
				return
			}
			if errors.Is(e, errStudioCustomStale) {
				jsonResponse(w, 409, map[string]string{"error": errStudioCustomStale.Error(), "message": "这把密钥所在的分组已经变化，原来选的接口不能再用；请重新打开“自定义连接”保存一次。"})
				return
			}
		} else {
			c, e = s.studioRegisteredCapability(r, in)
			if e == nil {
				if in.KeyID > 0 {
					key, connectionID, e = s.studioPersonalConnection(r, in)
				} else {
					key, e = s.studioConnection(r, c, in)
				}
			}
			task = studioTask(c.Engine, c.Protocol)
		}
		if e != nil {
			studioConnectionError(w, e, in)
			return
		}
		if canvasOnly {
			connectionID = fmt.Sprintf("%s-group-%d-key-%d", in.MediaType, in.GroupID, key.ID)
		} else if c.modelHub != nil {
			connectionID = fmt.Sprintf("group-%d-key-%d", in.GroupID, key.ID)
		}
		models := []map[string]any{}
		inputs := []string{"text", "image"}
		if c.modelHub != nil {
			models, inputs = c.canvasHubModels()
		} else {
			for i, m := range c.Models {
				models = append(models, map[string]any{"id": m, "label": m, "isDefault": i == 0, "parameters": studioModelParameters(c.Engine == s.Studio.mediaEngine, c.Protocol, m)})
			}
		}
		defaults := map[string]string{}
		if len(c.Models) > 0 {
			defaults[in.MediaType] = connectionID + ":" + c.Models[0]
		}
		transport := map[string]any{"baseUrl": apiOrigin + basePath, "credentialRef": key.Key}
		if key.ExpiresAt != nil {
			transport["expiresAt"] = key.ExpiresAt.Unix()
		}
		payload := map[string]any{"version": 2, "surface": "image_studio", "retainGrantedConnections": true, "connections": []any{map[string]any{"id": connectionID, "protocol": c.Protocol, "transport": transport}}, "capabilities": []any{map[string]any{"id": connectionID, "displayName": c.DisplayName, "connectionId": connectionID, "protocol": c.Protocol, "mediaType": in.MediaType, "inputModes": inputs, "models": models, "task": task}}, "defaults": defaults, "limits": map[string]int{"maxParallelRequests": 2, "timeoutSeconds": 1800}}
		payload["selectedConnectionId"] = connectionID
		payload["selectActive"] = !in.RestoreOnly
		payload["authorizationName"] = key.displayName()
		payload["authorizationKeyId"] = key.ID
		if canvas {
			payload["surface"] = "media"
			payload["user_id"] = r.Context().Value(identityKey{}).(Identity).ID
			payload["main_origin"] = s.SubOrigin
		}
		jsonResponse(w, 200, payload)
	}
	mux.HandleFunc("POST /api/studio/connection", connection)
	s.studioRegistryRoutes(mux)
	s.studioCustomRoutes(mux)
	if s.CanvasURL != "" {
		mux.HandleFunc("GET /api/canvas/guide", s.studioGuide)
		mux.HandleFunc("PUT /api/studio/admin/video-groups", s.saveCanvasVideoGroups)
		mux.HandleFunc("POST /api/canvas/connection", connection)
		mux.HandleFunc("GET /api/canvas/groups", func(w http.ResponseWriter, r *http.Request) {
			catalogs, e := s.studioCatalogs(r, "canvas", nil)
			if e != nil {
				apiError(w, e)
				return
			}
			user := r.Context().Value(identityKey{}).(Identity)
			out := map[string]any{"user_id": user.ID, "groups": catalogs.images.Groups, "video_groups": catalogs.videos.Groups, "audio_groups": catalogs.audios.Groups, "canvas_url": s.CanvasURL, "main_origin": s.SubOrigin, "custom": s.studioCustomInfo(user), "can_manage": user.Role == "admin"}
			if catalogs.texts.Groups != nil {
				out["text_groups"] = catalogs.texts.Groups
			}
			if catalogs.textUnavailable {
				out["text_groups_unavailable"] = true
			}
			jsonResponse(w, 200, out)
		})
		mux.HandleFunc("GET /canvas", func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, webFiles, "web/canvas.html") })
	}
	mux.HandleFunc("GET /studio", func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, webFiles, "web/studio.html") })
}

func (s *StudioService) lock(ctx context.Context, index string) (func(), error) {
	s.mu.Lock()
	ch, ok := s.locks[index]
	if !ok {
		ch = make(chan struct{}, 1)
		s.locks[index] = ch
	}
	s.mu.Unlock()
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (s *StudioService) save(index string, binding StudioBinding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed != nil {
		return ErrPersistenceUncertain
	}
	next := make(map[string]StudioBinding, len(s.bindings)+1)
	for k, v := range s.bindings {
		next[k] = v
	}
	next[index] = binding
	e := writeJSONAtomic(s.path, next)
	if e == nil || writeCommitted(e) {
		s.bindings = next
	}
	if e != nil {
		s.failed = e
	}
	return e
}

// studioTask declares the native endpoint and result contract for each protocol.
func studioTask(engine, protocol string) map[string]any {
	if protocol == "openai_text" {
		return map[string]any{"engine": engine, "modes": []string{"stream"}, "createPath": "/v1/responses", "streamPath": "/v1/responses", "resultKind": "text"}
	}
	if protocol == "hub_image" {
		return map[string]any{"engine": engine, "modes": []string{"sync"}, "createPath": "/v1/images/generations", "resultKind": "image"}
	}
	if protocol == "hub_speech" {
		return map[string]any{"engine": engine, "modes": []string{"sync"}, "createPath": "/v1/audio/speech", "resultKind": "audio"}
	}
	if protocol == "grok_video" || protocol == "hub_video" {
		return map[string]any{"engine": engine, "modes": []string{"async"}, "createPath": "/v1/videos", "statusPathTemplate": "/v1/videos/{id}", "resultKind": "video"}
	}
	if protocol == "gemini_native" {
		// 原生 Gemini 同步返回 inlineData，不宣称存在异步任务查询接口。
		return map[string]any{"engine": engine, "modes": []string{"sync"}, "createPath": "/v1beta/models/{model}:generateContent", "editPath": "/v1beta/models/{model}:generateContent", "resultKind": "image"}
	}
	return map[string]any{"engine": engine, "modes": []string{"async"}, "createPath": "/v1/images/generations/async", "editPath": "/v1/images/edits/async", "statusPathTemplate": "/v1/images/tasks/{task_id}", "resultKind": "image"}
}

// These declarations describe the adapter contract, not inferred capabilities
// from a model's name. Main validates the same allowlist before staging inputs.
func studioModelParameters(mediaEngine bool, protocol, model string) []any {
	if protocol == "grok_video" {
		return []any{map[string]any{"key": "duration", "type": "integer", "supported": true, "min": 1, "max": 15}}
	}
	if protocol == "gemini_native" {
		return []any{
			map[string]any{"key": "size", "type": "string", "supported": true},
			map[string]any{"key": "n", "type": "integer", "supported": true, "min": 1},
			map[string]any{"key": "reference_images", "type": "array", "supported": true},
			map[string]any{"key": "output_format", "type": "enum", "supported": true, "default": "png", "options": []any{map[string]string{"value": "png", "label": "PNG"}}},
			map[string]any{"key": "quality", "type": "string", "supported": false},
			map[string]any{"key": "mask", "type": "image", "supported": false, "reason": "此分组不支持遮罩编辑"},
			map[string]any{"key": "stream", "type": "boolean", "supported": false},
		}
	}
	if protocol == "grok_image" {
		// This is the pinned upstream geometry contract, not the old private
		// managed-images endpoint. The native 202 task path remains unchanged.
		options := func(values ...string) []any {
			out := make([]any, 0, len(values))
			for _, value := range values {
				out = append(out, map[string]string{"value": value, "label": value})
			}
			return out
		}
		return []any{
			map[string]any{"key": "resolution", "type": "enum", "supported": true, "default": "1k", "options": options("1k", "2k")},
			map[string]any{"key": "aspect_ratio", "type": "enum", "supported": true, "default": "1:1", "options": options("1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "2:1", "1:2", "19.5:9", "9:19.5", "20:9", "9:20")},
			map[string]any{"key": "n", "type": "integer", "supported": true, "min": 1},
		}
	}

	if !mediaEngine {
		return []any{}
	}
	out := []any{
		map[string]any{"key": "size", "type": "string", "supported": true},
		map[string]any{"key": "n", "type": "number", "supported": true, "min": 1, "max": 1},
		map[string]any{"key": "output_format", "type": "string", "supported": true, "options": []any{map[string]string{"value": "png", "label": "PNG"}, map[string]string{"value": "jpeg", "label": "JPEG"}, map[string]string{"value": "webp", "label": "WebP"}}},
		map[string]any{"key": "reference_images", "type": "array", "supported": true, "max": 4},
		map[string]any{"key": "mask", "type": "image", "supported": false, "reason": "此分组不支持遮罩编辑"},
		map[string]any{"key": "stream", "type": "boolean", "supported": false},
	}
	if model == "gpt-image-2" || model == "gpt-image-medium" {
		out = append(out, map[string]any{"key": "quality", "type": "string", "supported": true, "options": []any{map[string]string{"value": "low", "label": "Low"}, map[string]string{"value": "medium", "label": "Medium"}, map[string]string{"value": "high", "label": "High"}}})
	}
	return out
}
