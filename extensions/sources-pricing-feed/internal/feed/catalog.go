package feed

import (
	"fmt"
	"strings"
)

// Visibility is about (group ID, original model name), never an alias or a
// public group label. Validate the directory before interpreting any absence:
// encoding/json distinguishes [] from a missing or null slice.
type modelSet map[int64]map[string]bool

func (c Config) visibleModels(src plazaResponse) (modelSet, error) {
	if src.Code == nil || *src.Code != 0 || src.Data == nil || src.Data.Groups == nil {
		return nil, fmt.Errorf("invalid source envelope")
	}
	groups := make(modelSet, len(src.Data.Groups))
	for _, g := range src.Data.Groups {
		if _, duplicate := groups[g.ID]; duplicate || g.ID <= 0 || g.Models == nil {
			return nil, fmt.Errorf("invalid or duplicate source group")
		}
		names := make(map[string]bool, len(g.Models))
		for _, m := range g.Models {
			if m.Name == "" || strings.TrimSpace(m.Name) != m.Name || names[m.Name] {
				return nil, fmt.Errorf("invalid or duplicate source model")
			}
			names[m.Name] = true
		}
		if g.Exclusive || g.UserRate != nil {
			names = nil // Never persist private rates or reuse a former public quote.
		}
		groups[g.ID] = names
	}
	visible := make(modelSet, len(c.Quotes))
	for _, q := range c.Quotes {
		// Keep the selection of every public name for this source group.
		names := visible[q.GroupID]
		if names == nil {
			names = make(map[string]bool, len(q.Models))
			visible[q.GroupID] = names
		}
		for _, name := range q.Models {
			if groups[q.GroupID][name] {
				names[name] = true
			}
		}
	}
	return visible, nil
}

// Project onto the selected public rows without mutating a source that may
// still be in use by a reader. An empty projection remains an explicit [].
func (src plazaResponse) retain(visible modelSet) (plazaResponse, bool) {
	data := *src.Data
	data.Groups = make([]plazaGroup, 0, len(visible))
	removed := false
	for _, g := range src.Data.Groups {
		var models []plazaModel
		for _, m := range g.Models {
			if visible[g.ID][m.Name] {
				models = append(models, m)
			} else {
				removed = true
			}
		}
		if len(models) > 0 {
			g.Models = models
			data.Groups = append(data.Groups, g)
		}
	}
	src.Data = &data
	return src, removed
}
