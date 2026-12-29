package portal

import (
	"errors"
	"net/http"
	"slices"
)

// The video API is asynchronous. Main's canonical video models and compatible
// aliases use the same protocol. Neither text nor image models are candidates.
var studioVideoCandidates = []string{
	"grok-imagine-video", "grok-imagine-video-1.5",
	"grok-imagine-video-1.5-preview", "grok-video-1.5",
}

// StudioVideoGroup is explicitly registered for Canvas, independently of
// the image registry. Omission from this list disables video access here.
type StudioVideoGroup struct {
	GroupID int64    `json:"group_id"`
	Models  []string `json:"models"`
}

func studioVideoGroups(in []StudioVideoGroup) ([]StudioVideoGroup, error) {
	if len(in) > 200 {
		return nil, ErrStudioRegistry
	}
	seen := make(map[int64]bool, len(in))
	out := make([]StudioVideoGroup, 0, len(in))
	for _, group := range in {
		models, ok := studioModels(group.Models)
		if group.GroupID < 1 || group.GroupID >= studioReservedGroupID || seen[group.GroupID] || !ok {
			return nil, ErrStudioRegistry
		}
		for _, model := range models {
			if !slices.Contains(studioVideoCandidates, model) {
				return nil, ErrStudioRegistry
			}
		}
		seen[group.GroupID] = true
		out = append(out, StudioVideoGroup{GroupID: group.GroupID, Models: models})
	}
	return out, nil
}

// Main checks its shared image-generation permission on video creation too.
// A video-only registration needs that permission, but no image registration.
func (s *StudioService) videoEligible(id int64, status, platform string, allowGeneration bool) bool {
	return allowGeneration && id > 0 && id < studioReservedGroupID && status == "active" &&
		(platform == "grok" || platform == "composite") && !s.mediaEngineGroup(id)
}

func (s *Server) saveCanvasVideoGroups(w http.ResponseWriter, r *http.Request) {
	admin, ok := studioAdmin(w, r)
	if !ok {
		return
	}
	var in struct {
		Revision *int64             `json:"revision"`
		Groups   []StudioVideoGroup `json:"groups"`
	}
	if decode(w, r, &in) != nil || in.Revision == nil || in.Groups == nil {
		jsonResponse(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}
	groups, err := studioVideoGroups(in.Groups)
	if err == nil && len(groups) > 0 {
		var mainGroups []studioMainGroup
		if err = s.mainAPI(r, http.MethodGet, mainGroupListPath, nil, "", &mainGroups); err != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(err, ErrCredential) {
				status = http.StatusForbidden
			}
			jsonResponse(w, status, map[string]string{"error": "studio_registry_unavailable"})
			return
		}
		eligible := make(map[int64]bool, len(mainGroups))
		for _, g := range mainGroups {
			eligible[g.ID] = s.Studio.videoEligible(g.ID, g.Status, g.Platform, g.AllowImages)
		}
		for _, g := range groups {
			if !eligible[g.GroupID] {
				err = ErrStudioRegistry
				break
			}
		}
	}
	if err == nil {
		s.Studio.mu.Lock()
		next := s.Studio.registry
		next.VideoGroups = groups
		err = s.Studio.commitRegistryLocked(next, *in.Revision, admin.ID)
		s.Studio.mu.Unlock()
	}
	switch {
	case err == nil:
		jsonResponse(w, http.StatusOK, map[string]int64{"revision": *in.Revision + 1})
	case errors.Is(err, ErrStudioRegistry):
		jsonResponse(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrConflict):
		jsonResponse(w, http.StatusConflict, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrPersistenceUncertain):
		jsonResponse(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
	default:
		jsonResponse(w, http.StatusInternalServerError, map[string]string{"error": "storage_unavailable"})
	}
}
