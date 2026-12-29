package portal

import (
	"cmp"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
)

// Apply presentation only after Main visibility and the Studio capability
// checks. Never send the unfiltered list of IDs to a user or use it for routing.
func (state studioRegistryState) applyDisplay(groups []StudioGroup) {
	for i := range groups {
		if desc := state.DisplayDescriptions[groups[i].ID]; desc != "" {
			groups[i].Description = desc
		}
	}
	if len(state.DisplayOrder) == 0 {
		return
	}
	positions := make(map[int64]int, len(state.DisplayOrder))
	for i, id := range state.DisplayOrder {
		positions[id] = i - len(state.DisplayOrder)
	}
	// New groups have rank zero, after all explicitly positioned groups.
	slices.SortStableFunc(groups, func(a, b StudioGroup) int {
		return cmp.Compare(positions[a.ID], positions[b.ID])
	})
}

func validStudioIDs(ids []int64) bool {
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || id >= studioReservedGroupID || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func validStudioDisplay(order []int64, descriptions map[int64]string) bool {
	if !validStudioIDs(order) {
		return false
	}
	for id, text := range descriptions {
		if id <= 0 || id >= studioReservedGroupID || strings.TrimSpace(text) == "" {
			return false
		}
	}
	return true
}

func validStudioRecommendations(picks map[string][]int64) bool {
	for kind, ids := range picks {
		if (kind != "image" && kind != "video" && kind != "text") || ids == nil || !validStudioIDs(ids) {
			return false
		}
	}
	return true
}

type studioDisplayEdit struct {
	Revision *int64 `json:"revision"`
	// Only submitted lists are replaced. An empty list disables that kind.
	Recommendations map[string][]int64   `json:"recommendations"`
	TextVisibility  canvasTextVisibility `json:"text_visibility"`
	// Omitted preserves the existing order. An empty array resets it.
	Order        []int64 `json:"order"`
	Descriptions []struct {
		GroupID int64   `json:"group_id"`
		Text    *string `json:"text"`
	} `json:"descriptions"`
}

func (s *Server) saveStudioDisplay(w http.ResponseWriter, r *http.Request) {
	admin, ok := studioAdmin(w, r)
	if !ok {
		return
	}
	var edit studioDisplayEdit
	if decode(w, r, &edit) != nil || edit.Revision == nil ||
		(edit.Order == nil && len(edit.Descriptions) == 0 && len(edit.Recommendations) == 0 && edit.TextVisibility.Mode == "") {
		jsonResponse(w, 400, map[string]string{"error": "invalid_json"})
		return
	}
	err := s.validateDisplaySelections(r, edit)
	if err == nil {
		err = s.Studio.editDisplay(edit, admin.ID)
	}
	switch {
	case err == nil:
		jsonResponse(w, 200, map[string]int64{"revision": *edit.Revision + 1})
	case errors.Is(err, ErrConflict):
		jsonResponse(w, 409, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrStudioRegistry):
		jsonResponse(w, 400, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrPersistenceUncertain):
		jsonResponse(w, 500, map[string]string{"error": err.Error()})
	case errors.Is(err, errCanvasTextCatalogUnavailable):
		jsonResponse(w, 503, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrCredential):
		jsonResponse(w, 403, map[string]string{"error": "studio_registry_unavailable"})
	case errors.Is(err, ErrTransport):
		jsonResponse(w, 503, map[string]string{"error": "studio_registry_unavailable"})
	default:
		jsonResponse(w, 500, map[string]string{"error": "storage_unavailable"})
	}
}

// Only new picks require Main. Existing, temporarily unavailable picks can be
// kept or removed without a working text catalog. No locks span network I/O;
// editDisplay rechecks the same revision before committing every field.
func (s *Server) validateDisplaySelections(r *http.Request, edit studioDisplayEdit) error {
	if len(edit.Recommendations) == 0 && edit.TextVisibility.Mode == "" {
		return nil
	}
	if !validStudioRecommendations(edit.Recommendations) {
		return ErrStudioRegistry
	}
	state, _ := s.Studio.registrySnapshot()
	if state.Revision != *edit.Revision {
		return ErrConflict
	}
	added := make(map[string][]int64)
	for kind, ids := range edit.Recommendations {
		for _, id := range ids {
			if !slices.Contains(state.Recommendations[kind], id) {
				added[kind] = append(added[kind], id)
			}
		}
	}
	for _, id := range edit.TextVisibility.GroupIDs {
		if !slices.Contains(state.TextVisibility.GroupIDs, id) {
			added["text"] = append(added["text"], id)
		}
	}
	if len(added) == 0 {
		return nil
	}
	rows, unavailable, err := s.studioRegistryRows(r, state, len(added["text"]) > 0)
	if errors.Is(err, ErrCredential) {
		return ErrCredential
	}
	if err != nil {
		return ErrTransport
	}
	if unavailable {
		return errCanvasTextCatalogUnavailable
	}
	byID := make(map[int64]studioRegistryRow, len(rows))
	for _, row := range rows {
		byID[row.GroupID] = row
	}
	for kind, ids := range added {
		for _, id := range ids {
			row := byID[id]
			if kind == "image" && (!row.Enabled || len(row.Blockers) != 0) ||
				kind == "video" && (!row.VideoEligible || len(row.VideoModels) == 0) ||
				kind == "text" && !row.TextEligible {
				return ErrStudioRegistry
			}
		}
	}
	return nil
}

func (s *StudioService) editDisplay(edit studioDisplayEdit, adminID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if *edit.Revision != s.registry.Revision {
		return ErrConflict
	}
	registered := make(map[int64]bool, len(s.effective))
	for _, group := range s.effective {
		registered[group.GroupID] = true
	}
	for _, group := range s.registry.VideoGroups {
		registered[group.GroupID] = true
	}
	next := s.registry
	if edit.TextVisibility.Mode != "" {
		next.TextVisibility = edit.TextVisibility
		next.TextVisibility.GroupIDs = slices.Clone(edit.TextVisibility.GroupIDs)
	}
	if len(edit.Recommendations) > 0 {
		next.Recommendations = maps.Clone(s.registry.Recommendations)
		if next.Recommendations == nil {
			next.Recommendations = make(map[string][]int64)
		}
		for kind, ids := range edit.Recommendations {
			if len(ids) == 0 {
				delete(next.Recommendations, kind)
			} else {
				next.Recommendations[kind] = slices.Clone(ids)
			}
		}
	}
	if edit.Order != nil {
		for _, id := range edit.Order {
			if !registered[id] {
				return ErrStudioRegistry
			}
		}
		next.DisplayOrder = slices.Clone(edit.Order)
	}
	// Preserve overrides for temporarily inactive groups and keep readers'
	// snapshots immutable until the full write succeeds.
	if len(edit.Descriptions) > 0 {
		next.DisplayDescriptions = maps.Clone(s.registry.DisplayDescriptions)
		if next.DisplayDescriptions == nil {
			next.DisplayDescriptions = make(map[int64]string)
		}
		seen := make(map[int64]bool, len(edit.Descriptions))
		for _, change := range edit.Descriptions {
			if change.Text == nil || !registered[change.GroupID] || seen[change.GroupID] {
				return ErrStudioRegistry
			}
			seen[change.GroupID] = true
			text := strings.TrimSpace(*change.Text)
			if text == "" {
				delete(next.DisplayDescriptions, change.GroupID)
			} else {
				next.DisplayDescriptions[change.GroupID] = text
			}
		}
	}
	if !validStudioDisplay(next.DisplayOrder, next.DisplayDescriptions) {
		return ErrStudioRegistry
	}
	return s.commitRegistryLocked(next, *edit.Revision, adminID)
}
