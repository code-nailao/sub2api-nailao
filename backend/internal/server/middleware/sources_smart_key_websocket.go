package middleware

import (
	"context"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// The model of a Responses socket first appears after upgrade. Rebind exactly
// once on that frame, before model admission or supplier slot acquisition.
// Later turns stay on the selected route and retain the existing frame guards.
func PickSmartWebSocketKey(c *gin.Context, current *service.APIKey, frame []byte) (*service.APIKey, func(), error) {
	value, ok := c.Get(smartWSKeyContext)
	if !ok {
		return current, nil, nil
	}
	pending, ok := value.(smartWSKey)
	if !ok || !pending.key.IsSmartRouting() || pending.picker == nil || current == nil ||
		pending.key.ID != current.ID || pending.key.UserID != current.UserID ||
		*pending.key.GroupID != current.SmartRoutePrimaryID {
		return nil, nil, service.ErrGroupNotAllowed
	}
	// The upgrade may have waited for a frame across a key edit. The picker
	// must see the current candidate list, not the cached handshake list.
	latest, err := loadSmartWebSocketKey(c.Request.Context(), c, pending.service, current)
	if err != nil {
		return nil, nil, err
	}
	routed, finish, err := pending.picker(c, latest, frame)
	if err != nil {
		return nil, nil, err
	}
	if routed == nil || routed.UserID != current.UserID || routed.ID != current.ID ||
		routed.SmartRoutePrimaryID != current.SmartRoutePrimaryID || routed.GroupID == nil ||
		!slices.Contains(latest.RouteGroupIDs, *routed.GroupID) || !validSmartWebSocketGroup(c.Request.Context(), routed) {
		return nil, nil, service.ErrGroupNotAllowed
	}
	ctx := context.WithValue(c.Request.Context(), ctxkey.Group, routed.Group)
	ctx = service.WithRequestSpeed(ctx, 0, "")
	ctx, err = keyRequestSpeedContext(ctx, pending.service, routed)
	if err != nil {
		return nil, nil, err
	}
	ctx = service.WithHeaderOverrideRequestScope(ctx, routed.User.ID, routed.ID, routed.GroupID)
	c.Request = c.Request.WithContext(ctx)
	c.Set(string(ContextKeyAPIKey), routed)
	c.Set(string(ContextKeyUser), AuthSubject{UserID: routed.UserID, Concurrency: routed.User.Concurrency})
	c.Set(string(ContextKeyUserRole), routed.User.Role)
	SetOpsFallbackAPIKey(c, routed)
	return routed, finish, nil
}

// Read the native key directly. Auth-cache invalidation and an open socket
// have independent lifetimes. A replacement credential needs a new handshake.
func loadSmartWebSocketKey(ctx context.Context, c *gin.Context, keys *service.APIKeyService, conn *service.APIKey) (*service.APIKey, error) {
	if keys == nil || conn == nil || conn.ID <= 0 || conn.UserID <= 0 || conn.SmartRoutePrimaryID <= 0 {
		return nil, service.ErrGroupNotAllowed
	}
	latest, err := keys.GetByID(ctx, conn.ID)
	if err != nil {
		return nil, err
	}
	if !latest.IsSmartRouting() || *latest.GroupID != conn.SmartRoutePrimaryID ||
		latest.ID != conn.ID || latest.UserID != conn.UserID || latest.Key != conn.Key ||
		!latest.IsActive() || latest.IsExpired() || latest.IsQuotaExhausted() ||
		latest.User == nil || latest.User.ID != conn.UserID || !latest.User.IsActive() || latest.User.DeletedAt != nil {
		return nil, service.ErrGroupNotAllowed
	}
	if len(latest.IPWhitelist) != 0 || len(latest.IPBlacklist) != 0 {
		// The gateway snapshots the trusted forwarding settings on this request.
		clientIP := ip.GetSecurityClientIP(c, false)
		if ok, _ := ip.CheckIPRestrictionWithCompiledRules(clientIP, latest.CompiledIPWhitelist, latest.CompiledIPBlacklist); !ok {
			return nil, service.ErrGroupNotAllowed
		}
	}
	return latest, nil
}

func validSmartWebSocketGroup(ctx context.Context, key *service.APIKey) bool {
	g := key.Group
	return key.User != nil && key.User.ID == key.UserID && key.GroupID != nil &&
		service.IsGroupContextValid(g) && g.ID == *key.GroupID && g.IsActive() &&
		g.SubscriptionType == service.SubscriptionTypeStandard && !g.UpstreamRejectionBillingEnabled &&
		(domain.UsesOpenAIGateway(g.Platform) || g.Platform == service.PlatformComposite) &&
		(!g.ClaudeCodeOnly || service.IsClaudeCodeClient(ctx)) && validateAPIKeyGroupAllowed(key)
}

// RefreshSmartWebSocketKey reauthorizes only the group already serving the
// connection. It never invokes the picker or modifies the connection snapshot.
func RefreshSmartWebSocketKey(ctx context.Context, c *gin.Context, keys *service.APIKeyService, conn *service.APIKey) (*service.APIKey, error) {
	latest, err := loadSmartWebSocketKey(ctx, c, keys, conn)
	if err != nil {
		return nil, err
	}
	if conn.GroupID == nil || conn.Group == nil || conn.Group.ID != *conn.GroupID {
		return nil, service.ErrGroupNotAllowed
	}
	groups, err := keys.SmartRouteGroups(ctx, latest)
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		if g.ID != *conn.GroupID {
			continue
		}
		routed, err := latest.ForSmartRoute(g)
		if err != nil || g.Platform != conn.Group.Platform || !validSmartWebSocketGroup(ctx, routed) {
			return nil, service.ErrGroupNotAllowed
		}
		speed, err := service.ResolveAPIKeyRequestSpeed(routed)
		if err != nil || speed != service.RequestSpeedFromContext(ctx) {
			return nil, service.ErrRequestSpeedInvalid
		}
		return routed, nil
	}
	return nil, service.ErrGroupNotAllowed
}
