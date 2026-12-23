package service

import (
	"context"
	"log/slog"
	"math"
	"time"
)

const (
	keyGroupNewWindow  = 24 * time.Hour
	keyGroupRateWindow = 48 * time.Hour
)

// KeyGroupSignal is presentation-only. Never store viewer-specific fields on
// Group: it is also used for authorization, scheduling and billing snapshots.
type KeyGroupSignal struct {
	RecentRateChange *GroupRateChange `json:"recent_rate_change,omitempty"`
	IsNew            bool             `json:"is_new,omitempty"`
	LaunchedAt       *time.Time       `json:"launched_at,omitempty"`
}

type GroupRateChange struct {
	PreviousRate float64   `json:"previous_rate"`
	CurrentRate  float64   `json:"current_rate"`
	ChangedAt    time.Time `json:"changed_at"`
}

// Optional for older repositories. The reader must exclude fixed personal
// rates in the same snapshot as the history lookup, including zero overrides.
type keyGroupRateReader interface {
	LatestGroupRateChanges(ctx context.Context, userID int64, groupIDs []int64, since time.Time) (map[int64]GroupRateChange, error)
}

// GetAvailableKeyGroups decorates only the already-authorized key picker.
// Other consumers of GetAvailableGroups incur no extra read.
func (s *APIKeyService) GetAvailableKeyGroups(ctx context.Context, userID int64) ([]Group, map[int64]KeyGroupSignal, error) {
	groups, err := s.GetAvailableGroups(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	return groups, s.keyGroupSignals(ctx, userID, groups, time.Now()), nil
}

func (s *APIKeyService) keyGroupSignals(ctx context.Context, userID int64, groups []Group, now time.Time) map[int64]KeyGroupSignal {
	if userID <= 0 || len(groups) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(groups))
	for i := range groups {
		g := &groups[i]
		if g.SubscriptionType == SubscriptionTypeStandard {
			ids = append(ids, g.ID)
		}
	}
	var changes map[int64]GroupRateChange
	if reader, ok := s.groupRepo.(keyGroupRateReader); ok && len(ids) > 0 {
		// A slow or unavailable history lookup must not break group selection.
		readCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		rows, err := reader.LatestGroupRateChanges(readCtx, userID, ids, now.Add(-keyGroupRateWindow))
		if err == nil {
			changes = rows
		} else if ctx.Err() == nil {
			slog.WarnContext(ctx, "key group rate hints unavailable", "error", err)
		}
	}

	out := make(map[int64]KeyGroupSignal)
	for i := range groups {
		g := &groups[i]
		if change, ok := changes[g.ID]; ok && g.SubscriptionType == SubscriptionTypeStandard && change.appliesTo(g, now) {
			change.ChangedAt = change.ChangedAt.UTC()
			out[g.ID] = KeyGroupSignal{RecentRateChange: &change}
		} else if !g.CreatedAt.IsZero() && !g.CreatedAt.After(now) && now.Sub(g.CreatedAt) < keyGroupNewWindow {
			launched := g.CreatedAt.UTC()
			out[g.ID] = KeyGroupSignal{IsNew: true, LaunchedAt: &launched}
		}
	}
	return out
}

func (c GroupRateChange) appliesTo(g *Group, now time.Time) bool {
	// Both values are read from the same fixed-precision database type.
	// A concurrent edit can make the earlier group snapshot obsolete.
	return !c.ChangedAt.Before(g.CreatedAt) && !c.ChangedAt.After(now) && now.Sub(c.ChangedAt) < keyGroupRateWindow &&
		c.CurrentRate == g.RateMultiplier && c.CurrentRate != c.PreviousRate &&
		c.PreviousRate >= 0 && c.CurrentRate >= 0 && !math.IsInf(c.PreviousRate, 0) && !math.IsInf(c.CurrentRate, 0)
}
