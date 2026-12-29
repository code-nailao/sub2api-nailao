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

func validStudioDisplay(order []int64, descriptions map[int64]string) bool {
	seen := make(map[int64]bool, len(order))
	for _, id := range order {
		if id <= 0 || id >= studioReservedGroupID || seen[id] {
			return false
		}
		seen[id] = true
	}
	for id, text := range descriptions {
		if id <= 0 || id >= studioReservedGroupID || strings.TrimSpace(text) == "" {
			return false
		}
	}
	return true
}

type studioDisplayEdit struct {
	Revision *int64 `json:"revision"`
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
	if decode(w, r, &edit) != nil || edit.Revision == nil || (edit.Order == nil && len(edit.Descriptions) == 0) {
		jsonResponse(w, 400, map[string]string{"error": "invalid_json"})
		return
	}
	switch err := s.Studio.editDisplay(edit, admin.ID); {
	case err == nil:
		jsonResponse(w, 200, map[string]int64{"revision": *edit.Revision + 1})
	case errors.Is(err, ErrConflict):
		jsonResponse(w, 409, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrStudioRegistry):
		jsonResponse(w, 400, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrPersistenceUncertain):
		jsonResponse(w, 500, map[string]string{"error": err.Error()})
	default:
		jsonResponse(w, 500, map[string]string{"error": "storage_unavailable"})
	}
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
