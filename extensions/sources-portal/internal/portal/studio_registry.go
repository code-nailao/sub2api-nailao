package portal

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// These reserved IDs keep custom settings and legacy connections distinct
// from Main groups, including connections qualified by a personal key ID.
const (
	studioReservedGroupID int64 = 9_000_000_000_000_000
	// studioCustomGroupID is the user's own-key connection.
	studioCustomGroupID = studioReservedGroupID + 1
	// The next two are menu entries of the Portal page. They are never
	// connected to: choosing one opens a settings dialog.
	studioCustomSetupID = studioReservedGroupID + 2
	studioManageID      = studioReservedGroupID + 3
)

var studioModelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,127}$`)

var (
	ErrStudioRegistry      = errors.New("invalid_studio_registry")
	ErrStudioServerManaged = errors.New("studio_group_is_server_managed")
)

// StudioManagedGroup is an ordinary group an administrator added or changed in
// the browser. The engine is never taken from a request: a managed group is
// always a native one. Media engine groups stay in the operator's registry
// file, because Main reads the same file to pick accounts and check models.
type StudioManagedGroup struct {
	GroupID int64    `json:"group_id"`
	Models  []string `json:"models"`
	Enabled bool     `json:"enabled"`
}

type studioRegistryState struct {
	Revision            int64                `json:"revision"`
	UpdatedAt           time.Time            `json:"updated_at"`
	UpdatedBy           int64                `json:"updated_by"`
	CustomAPILabels     []string             `json:"custom_api_labels,omitempty"`
	CustomAPIDefault    string               `json:"custom_api_default,omitempty"`
	CustomDisabled      bool                 `json:"custom_disabled"`
	Groups              []StudioManagedGroup `json:"groups"`
	VideoGroups         []StudioVideoGroup   `json:"video_groups,omitempty"`
	DisplayOrder        []int64              `json:"display_order,omitempty"`
	DisplayDescriptions map[int64]string     `json:"display_descriptions,omitempty"`
	Recommendations     map[string][]int64   `json:"recommendations,omitempty"`
	TextVisibility      canvasTextVisibility `json:"text_visibility,omitzero"`
}

// studioModels trims and de-duplicates a model list; ok is false when a model
// ID is malformed or the list is empty or longer than a capability may hold.
func studioModels(in []string) ([]string, bool) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, model := range in {
		model = strings.TrimSpace(model)
		if !studioModelID.MatchString(model) {
			return nil, false
		}
		if !seen[model] {
			seen[model] = true
			out = append(out, model)
		}
	}
	return out, len(out) > 0 && len(out) <= 32
}

func studioManagedGroups(in []StudioManagedGroup) ([]StudioManagedGroup, error) {
	if len(in) > 200 {
		return nil, ErrStudioRegistry
	}
	out := make([]StudioManagedGroup, 0, len(in))
	seen := map[int64]bool{}
	for _, group := range in {
		models, ok := studioModels(group.Models)
		if group.GroupID < 1 || group.GroupID >= studioReservedGroupID || seen[group.GroupID] || !ok {
			return nil, ErrStudioRegistry
		}
		seen[group.GroupID] = true
		out = append(out, StudioManagedGroup{GroupID: group.GroupID, Models: models, Enabled: group.Enabled})
	}
	return out, nil
}

// mergeStudioCapabilities applies the managed groups on top of the registry
// file. A managed entry replaces a native file entry of the same group, and a
// disabled one hides it. A media engine entry is never replaced: if the file
// later claims a managed group for the media engine, the file wins.
func mergeStudioCapabilities(file []StudioCapability, managed []StudioManagedGroup) []StudioCapability {
	byID := make(map[int64]StudioManagedGroup, len(managed))
	for _, group := range managed {
		byID[group.GroupID] = group
	}
	out := make([]StudioCapability, 0, len(file)+len(managed))
	inFile := make(map[int64]bool, len(file))
	for _, c := range file {
		inFile[c.GroupID] = true
		group, ok := byID[c.GroupID]
		if !ok || c.Engine != "sub2api" {
			out = append(out, c)
		} else if group.Enabled {
			out = append(out, StudioCapability{GroupID: c.GroupID, Engine: "sub2api", Models: group.Models})
		}
	}
	for _, group := range managed {
		if !inFile[group.GroupID] && group.Enabled {
			out = append(out, StudioCapability{GroupID: group.GroupID, Engine: "sub2api", Models: group.Models})
		}
	}
	return out
}

func (s *StudioService) loadRegistry() error {
	b, e := os.ReadFile(s.registryPath)
	if os.IsNotExist(e) {
		s.effective = mergeStudioCapabilities(s.Capabilities, nil)
		return nil
	}
	if e != nil {
		return e
	}
	var state studioRegistryState
	if json.Unmarshal(b, &state) != nil || state.Revision < 1 {
		return ErrStudioRegistry
	}
	if state.Groups, e = studioManagedGroups(state.Groups); e != nil {
		return e
	}
	if state.VideoGroups, e = studioVideoGroups(state.VideoGroups); e != nil {
		return e
	}
	if e = validateStudioAPILabels(state.CustomAPILabels, state.CustomAPIDefault); e != nil {
		return e
	}
	if !validStudioDisplay(state.DisplayOrder, state.DisplayDescriptions) || !validStudioRecommendations(state.Recommendations) {
		return ErrStudioRegistry
	}
	s.registry = state
	s.effective = mergeStudioCapabilities(s.Capabilities, state.Groups)
	return nil
}

// capabilities is the list users are served from: the registry file with the
// managed groups applied. The slice is replaced on save, never changed in place.
func (s *StudioService) capabilities() []StudioCapability {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.effective
}

func (s *StudioService) registrySnapshot() (studioRegistryState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.registry, !s.registryFailed
}

func (s *StudioService) customAllowed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.registry.CustomDisabled
}

// saveRegistry replaces the managed groups if revision is still the current
// one. The change takes effect for the next request; nothing restarts.
func (s *StudioService) saveRegistry(revision int64, customDisabled bool, groups []StudioManagedGroup, admin int64, labels []string, defaultLabel string) error {
	if e := validateStudioAPILabels(labels, defaultLabel); e != nil {
		return e
	}
	labels = append([]string(nil), labels...)
	groups, e := studioManagedGroups(groups)
	if e != nil {
		return e
	}
	for _, group := range groups {
		for _, c := range s.Capabilities {
			if c.GroupID == group.GroupID && c.Engine != "sub2api" {
				return ErrStudioServerManaged
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.registry
	next.CustomDisabled, next.Groups = customDisabled, groups
	next.CustomAPILabels, next.CustomAPIDefault = labels, defaultLabel
	return s.commitRegistryLocked(next, revision, admin)
}

// Capability and presentation edits share a single revision and atomic file.
// The caller holds s.mu and replaces only the fields it owns.
func (s *StudioService) commitRegistryLocked(next studioRegistryState, revision, admin int64) error {
	if s.registryFailed {
		return ErrPersistenceUncertain
	}
	if revision != s.registry.Revision {
		return ErrConflict
	}
	next.Revision, next.UpdatedAt, next.UpdatedBy = revision+1, time.Now().UTC(), admin
	e := writeJSONAtomic(s.registryPath, next)
	if e != nil && !writeCommitted(e) {
		return e
	}
	s.registry = next
	s.effective = mergeStudioCapabilities(s.Capabilities, next.Groups)
	if e != nil {
		// The file was replaced but the directory sync failed. Memory matches the
		// file; further edits wait for an operator to check and restart.
		s.registryFailed = true
		return ErrPersistenceUncertain
	}
	return nil
}

// studioRegistryRow is one group as the settings dialog shows it.
type studioRegistryRow struct {
	ModelHub           *canvasModelHub `json:"model_hub,omitempty"`
	AudioEligible      bool            `json:"audio_eligible,omitempty"`
	AudioModels        []string        `json:"audio_models,omitempty"`
	TextEligible       bool            `json:"text_eligible"`
	VideoEligible      bool            `json:"video_eligible"`
	VideoModels        []string        `json:"video_models"`
	Description        string          `json:"description"`
	DisplayDescription string          `json:"display_description,omitempty"`
	GroupID            int64           `json:"group_id"`
	Name               string          `json:"name"`
	Platform           string          `json:"platform"`
	// Source is "file", "managed", "override", "model_hub" (Main only) or "none".
	Source string `json:"source"`
	// Locked groups are managed outside the Portal registry.
	Locked  bool     `json:"locked"`
	Enabled bool     `json:"enabled"`
	Models  []string `json:"models"`
	// FileModels is what removing an override goes back to.
	FileModels []string `json:"file_models,omitempty"`
	// Blockers says why users do not see a registered group yet.
	Blockers []string `json:"blockers"`
}

func studioNativePlatform(platform string) bool {
	return platform == "openai" || platform == "grok" || platform == "gemini"
}

// The display editor and save validation use the same Main metadata and
// eligibility rules. Other registry operations never need the text catalog.
func (s *Server) studioRegistryRows(r *http.Request, state studioRegistryState, withText bool) ([]studioRegistryRow, bool, error) {
	var groups []StudioGroup
	if e := s.mainAPI(r, http.MethodGet, mainGroupListPath, nil, "", &groups); e != nil {
		return nil, false, e
	}
	var texts studioCatalog
	var textErr error
	if withText && s.CanvasURL != "" {
		texts, textErr = s.canvasTextCatalog(r, groups, true)
	}
	managed := make(map[int64]StudioManagedGroup, len(state.Groups))
	for _, group := range state.Groups {
		managed[group.GroupID] = group
	}
	videos := make(map[int64][]string, len(state.VideoGroups))
	for _, group := range state.VideoGroups {
		videos[group.GroupID] = group.Models
	}
	file := make(map[int64]StudioCapability, len(s.Studio.Capabilities))
	for _, c := range s.Studio.Capabilities {
		file[c.GroupID] = c
	}
	row := func(id int64) studioRegistryRow {
		out := studioRegistryRow{GroupID: id, Source: "none", Models: []string{}, Blockers: []string{}}
		out.VideoModels = videos[id]
		if out.VideoModels == nil {
			out.VideoModels = []string{}
		}
		c, inFile := file[id]
		group, isManaged := managed[id]
		if inFile {
			out.Source, out.Enabled, out.Models, out.Locked = "file", true, c.Models, c.Engine != "sub2api"
		}
		if isManaged && !out.Locked {
			out.Source, out.Enabled, out.Models = "managed", group.Enabled, group.Models
			if inFile {
				out.Source, out.FileModels = "override", c.Models
			}
		}
		return out
	}
	rows := make([]studioRegistryRow, 0, len(groups)+len(state.Groups))
	listed := make(map[int64]bool, len(groups))
	for _, g := range groups {
		if g.ID < 1 || listed[g.ID] {
			continue
		}
		listed[g.ID] = true
		out := row(g.ID)
		out.Name, out.Platform = g.Name, g.Platform
		_, out.TextEligible = texts.ByID[g.ID]
		out.VideoEligible = s.CanvasURL != "" && s.Studio.videoEligible(g.ID, g.Status, g.Platform, g.AllowImages)
		out.Description, out.DisplayDescription = g.Description, state.DisplayDescriptions[g.ID]
		if g.Status != "active" {
			out.Blockers = append(out.Blockers, "group_inactive")
		}
		if !g.AllowImages {
			out.Blockers = append(out.Blockers, "image_generation_disabled")
		}
		if !studioNativePlatform(g.Platform) || out.Locked && g.Platform == "grok" {
			out.Blockers = append(out.Blockers, "unsupported_platform")
		}
		if g.ModelHub != nil {
			out.Source, out.Locked = "model_hub", true
			out.ModelHub = &canvasModelHub{Icon: g.ModelHub.Icon, Models: []canvasHubModel{}}
			out.Models, out.VideoModels, out.FileModels = []string{}, []string{}, nil
			if s.CanvasURL != "" && !s.Studio.mediaEngineGroup(g.ID) {
				out.Models = g.canvasHubCapability("image", nil).Models
				out.VideoModels = g.canvasHubCapability("video", nil).Models
				out.AudioModels = g.canvasHubCapability("audio", nil).Models
			}
			out.Enabled = len(out.Models) > 0
			out.VideoEligible = len(out.VideoModels) > 0
			out.AudioEligible = len(out.AudioModels) > 0
		}
		rows = append(rows, out)
	}
	// A registered group Main no longer lists is shown so it can be removed.
	missing := func(id int64) {
		if !listed[id] {
			listed[id] = true
			out := row(id)
			out.Blockers = []string{"group_missing"}
			rows = append(rows, out)
		}
	}
	for _, c := range s.Studio.Capabilities {
		missing(c.GroupID)
	}
	for _, group := range state.Groups {
		missing(group.GroupID)
	}
	for _, group := range state.VideoGroups {
		missing(group.GroupID)
	}
	if withText {
		// Selections survive temporary unavailability. In particular,
		// text-only groups need not have any entry in the image registry.
		for _, kind := range []string{"image", "video", "audio", "text"} {
			for _, id := range state.Recommendations[kind] {
				missing(id)
			}
		}
		for _, id := range state.TextVisibility.GroupIDs {
			missing(id)
		}
	}
	return rows, textErr != nil, nil
}

func (s *Server) studioRegistryView(r *http.Request) (map[string]any, error) {
	state, writable := s.Studio.registrySnapshot()
	display := r.Method == http.MethodGet && r.URL.Query().Get("display") == "1"
	rows, unavailable, err := s.studioRegistryRows(r, state, display)
	if err != nil {
		return nil, err
	}
	_, _, source := s.Studio.customAPISettings()
	out := map[string]any{
		"revision": state.Revision, "writable": writable, "groups": rows, "display_order": state.DisplayOrder,
		"video_candidates": studioVideoCandidates,
		"custom_disabled":  state.CustomDisabled, "api_host": s.Studio.customAPIHost(),
		"custom_api_labels": state.CustomAPILabels, "custom_api_default": state.CustomAPIDefault,
		"deployment_api_labels":  s.Studio.deploymentLabels,
		"deployment_api_default": firstStudioAPILabel(s.Studio.deploymentLabels),
		"custom_api_source":      source,
	}
	if display {
		recommendations := map[string][]int64{}
		for _, kind := range []string{"image", "video", "text"} {
			recommendations[kind] = append([]int64{}, state.Recommendations[kind]...)
		}
		if len(state.Recommendations["audio"]) > 0 {
			recommendations["audio"] = append([]int64{}, state.Recommendations["audio"]...)
		}
		out["recommendations"] = recommendations
		visibility := state.TextVisibility
		if visibility.Mode == "" {
			visibility = canvasTextVisibility{Mode: "all", GroupIDs: []int64{}}
		}
		out["text_visibility"] = visibility
		if unavailable {
			out["text_groups_unavailable"] = true
		}
	}
	return out, nil
}

func studioAdmin(w http.ResponseWriter, r *http.Request) (Identity, bool) {
	user := r.Context().Value(identityKey{}).(Identity)
	if user.Role != "admin" {
		jsonResponse(w, 403, map[string]string{"error": "admin_required"})
		return user, false
	}
	return user, true
}

// Full-list edits must keep any previous Portal settings for groups now
// controlled by Main. The browser does not see or submit their old rows.
func (s *Server) studioRegistrationGroups(w http.ResponseWriter, r *http.Request) (map[int64]StudioGroup, bool) {
	var groups []StudioGroup
	if err := s.mainAPI(r, http.MethodGet, mainGroupListPath, nil, "", &groups); err != nil || groups == nil {
		status := http.StatusServiceUnavailable
		if errors.Is(err, ErrCredential) {
			status = http.StatusForbidden
		}
		jsonResponse(w, status, map[string]string{"error": "studio_registry_unavailable"})
		return nil, false
	}
	out := make(map[int64]StudioGroup, len(groups))
	for _, g := range groups {
		out[g.ID] = g
	}
	return out, true
}

// The /api/studio/ prefix is open to every signed-in user, so each of these
// routes checks the administrator role itself.
func (s *Server) studioRegistryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PUT /api/studio/admin/display", s.saveStudioDisplay)
	view := func(w http.ResponseWriter, r *http.Request) {
		out, e := s.studioRegistryView(r)
		if e != nil {
			status := 503
			if errors.Is(e, ErrCredential) {
				status = 403
			}
			jsonResponse(w, status, map[string]string{"error": "studio_registry_unavailable"})
			return
		}
		jsonResponse(w, 200, out)
	}
	mux.HandleFunc("GET /api/studio/admin/registry", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := studioAdmin(w, r); ok {
			view(w, r)
		}
	})
	mux.HandleFunc("PUT /api/studio/admin/registry", func(w http.ResponseWriter, r *http.Request) {
		admin, ok := studioAdmin(w, r)
		if !ok {
			return
		}
		var in struct {
			Revision         int64                `json:"revision"`
			CustomAPILabels  []string             `json:"custom_api_labels,omitempty"`
			CustomAPIDefault string               `json:"custom_api_default,omitempty"`
			CustomDisabled   bool                 `json:"custom_disabled"`
			Groups           []StudioManagedGroup `json:"groups"`
		}
		if decode(w, r, &in) != nil {
			jsonResponse(w, 400, map[string]string{"error": "invalid_json"})
			return
		}
		state, _ := s.Studio.registrySnapshot()
		if len(in.Groups) > 0 || len(state.Groups) > 0 {
			mainGroups, ok := s.studioRegistrationGroups(w, r)
			if !ok {
				return
			}
			for _, g := range in.Groups {
				if mainGroups[g.GroupID].ModelHub != nil {
					jsonResponse(w, http.StatusConflict, map[string]string{"error": ErrStudioServerManaged.Error()})
					return
				}
			}
			for _, g := range state.Groups {
				if mainGroups[g.GroupID].ModelHub != nil {
					in.Groups = append(in.Groups, g)
				}
			}
		}
		switch e := s.Studio.saveRegistry(in.Revision, in.CustomDisabled, in.Groups, admin.ID, in.CustomAPILabels, in.CustomAPIDefault); {
		case e == nil:
			view(w, r)
		case errors.Is(e, ErrStudioRegistry):
			jsonResponse(w, 400, map[string]string{"error": ErrStudioRegistry.Error()})
		case errors.Is(e, ErrStudioServerManaged), errors.Is(e, ErrConflict):
			jsonResponse(w, 409, map[string]string{"error": e.Error()})
		case errors.Is(e, ErrPersistenceUncertain):
			jsonResponse(w, 500, map[string]string{"error": ErrPersistenceUncertain.Error()})
		default:
			jsonResponse(w, 500, map[string]string{"error": "storage_unavailable"})
		}
	})
	mux.HandleFunc("GET /api/studio/admin/groups/{id}/models", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := studioAdmin(w, r); !ok {
			return
		}
		id, e := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if e != nil || id < 1 || id >= studioReservedGroupID {
			jsonResponse(w, 400, map[string]string{"error": "invalid_group"})
			return
		}
		var reply struct {
			Models []string `json:"models"`
		}
		if e = s.mainAPI(r, "GET", "/api/v1/admin/groups/"+strconv.FormatInt(id, 10)+"/model-allowlist-candidates", nil, "", &reply); e != nil {
			status := 503
			if errors.Is(e, ErrNotFound) {
				status = 404
			}
			jsonResponse(w, status, map[string]string{"error": "studio_models_unavailable"})
			return
		}
		models := make([]string, 0, len(reply.Models))
		for _, model := range reply.Models {
			if len(models) < 1000 && studioModelID.MatchString(model) {
				models = append(models, model)
			}
		}
		jsonResponse(w, 200, map[string]any{"models": models})
	})
}
