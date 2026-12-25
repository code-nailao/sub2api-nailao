package service

import (
	"context"
	"fmt"
)

// Only RowVersion is safe to publish with a shared auth snapshot. Override
// belongs to this request and may change without a group update.
type AuthToolQuote struct {
	RowVersion string
	Current    bool
	Override   *float64
}

type authToolQuoteReader interface {
	AuthToolQuote(context.Context, string, *APIKeyAuthSnapshot) (*AuthToolQuote, error)
}

// The price freezes at the successful authority check, not at the preceding
// key read. A conflict discards the entire binding, permissions and quote.
func (s *APIKeyService) loadVerifiedAuth(ctx context.Context, key, digest string, attempts int) (*APIKeyAuthCacheEntry, *AuthToolQuote, error) {
	for i := 0; i < attempts; i++ {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		entry, err := s.loadAuthCacheEntry(ctx, key)
		if err != nil {
			return nil, nil, err
		}
		quote, err := s.authToolQuote(ctx, digest, entry)
		if err != nil {
			return nil, nil, err
		}
		if quote == nil {
			return entry, nil, nil
		}
		if quote.Current {
			entry.Snapshot.Group.ToolRowVersion = quote.RowVersion
			return entry, quote, nil
		}
		if quote.RowVersion == "" && i+1 == attempts {
			return nil, nil, ErrAPIKeyNotFound
		}
	}
	return nil, nil, fmt.Errorf("tool group changed during authentication: %w", ErrAPIKeyAuthOverloaded)
}

func (s *APIKeyService) authToolQuote(ctx context.Context, digest string, entry *APIKeyAuthCacheEntry) (*AuthToolQuote, error) {
	snap := entry.Snapshot
	// SmartRouteGroups already checks grants, selected policy and effective
	// price in its own statement. Its primary is not necessarily the route.
	if entry.NotFound || snap == nil || snap.Group == nil || snap.Group.Platform != PlatformDeepseek ||
		!snap.Group.DeepSeekTools.Enabled || len(snap.RouteGroupIDs) > 0 {
		return nil, nil
	}
	if snap.UserID <= 0 || snap.UserID != snap.User.ID || snap.GroupID == nil || *snap.GroupID != snap.Group.ID {
		return nil, ErrAPIKeyNotFound
	}
	reader, ok := s.groupRepo.(authToolQuoteReader)
	if !ok {
		return nil, fmt.Errorf("tool price verification unavailable: %w", ErrAPIKeyAuthOverloaded)
	}
	q, err := reader.AuthToolQuote(ctx, digest, snap)
	if err != nil {
		return nil, fmt.Errorf("verify tool group price: %w", err)
	}
	if q == nil || q.RowVersion == "" || snap.Group.UpdatedAt.IsZero() {
		return &AuthToolQuote{}, nil
	}
	return q, nil
}
