package repository

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// AuthToolQuote checks the binding and reads the personal override in the same
// statement as the group price. A lost Redis invalidation cannot certify a price.
// xmin is only an equality discriminator within the lifetime of a cache entry:
// two committed edits may have the same microsecond updated_at. Never order it.
func (r *groupRepository) AuthToolQuote(ctx context.Context, digest string, s *service.APIKeyAuthSnapshot) (*service.AuthToolQuote, error) {
	g := s.Group
	rows, err := r.sql.QueryContext(ctx, `
        SELECT g.updated_at, g.xmin::text, g.rate_multiplier, rates.rate_multiplier,
               CASE WHEN $5 THEN g.deepseek_tools END,
               CASE WHEN $5 THEN g.search_price_per_1k END,
               CASE WHEN $5 THEN g.model_pricing END
          FROM groups g
          JOIN api_keys k ON k.group_id = g.id
          JOIN users u ON u.id = k.user_id
          LEFT JOIN user_group_rate_multipliers rates ON rates.group_id = g.id AND rates.user_id = u.id
         WHERE g.id = $1 AND k.id = $2 AND u.id = $3
           AND encode(sha256(convert_to(k.key, 'UTF8')), 'hex') = $4
           AND k.status = $6 AND u.status = $7 AND u.role = $8
           AND g.status = $9 AND g.platform = $10 AND g.subscription_type = $11
           AND g.is_exclusive = $12 AND u.restrict_public_groups = $13
           AND (NOT (g.is_exclusive OR u.restrict_public_groups) OR
                EXISTS (SELECT 1 FROM user_allowed_groups a WHERE a.group_id=g.id AND a.user_id=u.id) = $14)
           AND k.deepseek_tool_mode = $15 AND k.expires_at IS NOT DISTINCT FROM $16::timestamptz
           AND COALESCE(NULLIF(k.ip_whitelist, 'null'::jsonb), '[]') = to_jsonb(COALESCE($17::text[], '{}'))
           AND COALESCE(NULLIF(k.ip_blacklist, 'null'::jsonb), '[]') = to_jsonb(COALESCE($18::text[], '{}'))
           AND k.deleted_at IS NULL AND u.deleted_at IS NULL AND g.deleted_at IS NULL`,
		g.ID, s.APIKeyID, s.UserID, digest, g.ToolRowVersion == "", s.Status, s.User.Status, s.User.Role, g.Status, g.Platform, g.SubscriptionType,
		g.IsExclusive, s.User.RestrictPublicGroups, slices.Contains(s.User.AllowedGroups, g.ID),
		s.DeepSeekToolMode, s.ExpiresAt, pq.Array(s.IPWhitelist), pq.Array(s.IPBlacklist))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return nil, rows.Err()
	}

	var q service.AuthToolQuote
	var updated time.Time
	var rate float64
	var tools, models []byte
	var search *float64
	var override *float64
	if err := rows.Scan(&updated, &q.RowVersion, &rate, &override, &tools, &search, &models); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if g.UpdatedAt.IsZero() || !g.UpdatedAt.Equal(updated) || rate != g.RateMultiplier {
		return &q, nil
	}
	if g.ToolRowVersion != "" {
		q.Current = g.ToolRowVersion == q.RowVersion
		if q.Current {
			q.Override = override
		}
		return &q, nil
	}

	// Before attaching the first row version, compare the actual projection.
	// Otherwise a delayed old read could acquire a newer row's version.
	var policy service.DeepSeekToolsConfig
	var prices []service.ChannelModelPricing
	if len(tools) > 0 {
		if err := json.Unmarshal(tools, &policy); err != nil {
			return nil, err
		}
	}
	if len(models) > 0 {
		if err := json.Unmarshal(models, &prices); err != nil {
			return nil, err
		}
	}
	q.Current = reflect.DeepEqual(g.DeepSeekTools, policy) && reflect.DeepEqual(g.SearchPricePer1k, search) && reflect.DeepEqual(g.ModelPricing, prices)
	if q.Current {
		q.Override = override
	}
	return &q, nil
}
