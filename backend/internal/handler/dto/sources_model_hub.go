package dto

import (
	"context"
	"log/slog"

	"github.com/Wei-Shaw/sub2api/internal/service"
	hub "sources.local/modelhub"
)

func modelHubMarker(id int64) *hub.Public {
	binding, bound := service.HubGroup(id)
	if !bound {
		return nil
	}
	return &hub.Public{Icon: binding.Icon, Models: []hub.Model{}}
}

// LoadModelHub is for authorized group pickers only. Nested key and usage
// records keep just the marker. A failed lookup must not turn a dedicated
// group into an ordinary one or hide unrelated groups.
func (g *Group) LoadModelHub(ctx context.Context, visible func(context.Context, int64) (*hub.Public, error)) {
	if g.ModelHub == nil {
		return
	}
	catalog, err := visible(ctx, g.ID)
	if err != nil {
		slog.WarnContext(ctx, "model hub catalog unavailable for group picker")
		return
	}
	if catalog != nil {
		g.ModelHub = catalog
	}
}
