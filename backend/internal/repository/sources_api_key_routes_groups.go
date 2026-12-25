package repository

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/Wei-Shaw/sub2api/ent/apikey"
	"github.com/Wei-Shaw/sub2api/ent/group"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/ent/userallowedgroup"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

const routePrimaryPlatform = "sources_primary_platform"
const routeUserPrice = "sources_user_price"

// GetByIDsLite reads the requested route policies without account aggregates
// or presentation-only tier availability. SmartRouteGroups restores priority.
func (r *groupRepository) GetByIDsLite(ctx context.Context, ids []int64) ([]service.Group, error) {
	return r.routeGroups(ctx, ids, nil)
}

// GetSmartToolPrimary reads only the expected primary. Its binding, live grant,
// tool policy, base prices and personal rate must all match in one statement.
func (r *groupRepository) GetSmartToolPrimary(ctx context.Context, key *service.APIKey, digest string) (*service.Group, error) {
	ctx = context.WithValue(ctx, ctxkey.UserID, key.UserID)
	rows, err := r.routeGroups(ctx, []int64{*key.GroupID}, func(s *entsql.Selector, u *entsql.SelectTable) {
		k := entsql.Table(apikey.Table)
		s.Join(k).On(k.C(apikey.FieldGroupID), s.C(group.FieldID)).
			On(k.C(apikey.FieldUserID), u.C(user.FieldID))
		s.Where(entsql.And(
			entsql.EQ(k.C(apikey.FieldID), key.ID),
			entsql.EQ(k.C(apikey.FieldStatus), service.StatusAPIKeyActive),
			entsql.IsNull(k.C(apikey.FieldDeletedAt)),
			entsql.EQ(u.C(user.FieldRole), key.User.Role),
			entsql.Or(entsql.IsNull(k.C(apikey.FieldExpiresAt)), entsql.GT(k.C(apikey.FieldExpiresAt), entsql.Raw("CURRENT_TIMESTAMP"))),
			entsql.Or(entsql.LTE(k.C(apikey.FieldQuota), 0), entsql.ColumnsGT(k.C(apikey.FieldQuota), k.C(apikey.FieldQuotaUsed))),
		))
		// The address check already ran in middleware. Never transfer that
		// decision to a rotated credential or changed IP rules.
		s.Where(entsql.P(func(b *entsql.Builder) {
			b.WriteString("encode(sha256(convert_to(").Ident(k.C(apikey.FieldKey)).
				WriteString(", 'UTF8')), 'hex') = ").Arg(digest)
		}))
		for _, rule := range []struct {
			field  string
			values []string
		}{{apikey.FieldIPWhitelist, key.IPWhitelist}, {apikey.FieldIPBlacklist, key.IPBlacklist}} {
			expected, _ := json.Marshal(append([]string{}, rule.values...))
			s.Where(entsql.P(func(b *entsql.Builder) {
				b.WriteString("COALESCE(NULLIF(").Ident(k.C(rule.field)).
					WriteString(", 'null'::jsonb), '[]'::jsonb) = ").Arg(string(expected)).WriteString("::jsonb")
			}))
		}
	})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

func (r *groupRepository) routeGroups(ctx context.Context, ids []int64, match func(*entsql.Selector, *entsql.SelectTable)) ([]service.Group, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > service.MaxAPIKeyRouteGroups {
		return nil, service.ErrGroupNotAllowed
	}
	for i, id := range ids {
		if id <= 0 || slices.Contains(ids[:i], id) {
			return nil, service.ErrGroupNotAllowed
		}
	}

	q := clientFromContext(ctx, r.client).Group.Query().Where(group.IDIn(ids...), group.DeletedAtIsNil(),
		group.StatusEQ(service.StatusActive), group.SubscriptionTypeEQ(service.SubscriptionTypeStandard))
	q.Where(func(s *entsql.Selector) {
		if match == nil {
			// A missing primary invalidates the whole binding, even for a cached
			// key. A present but unavailable primary permits authorized fallbacks.
			p := entsql.Table(group.Table).As("primary_group")
			s.Join(p).OnP(entsql.EQ(p.C(group.FieldID), ids[0]))
			s.Where(entsql.IsNull(p.C(group.FieldDeletedAt)))
			s.Where(entsql.In(p.C(group.FieldStatus), service.StatusActive, service.StatusDisabled, "inactive"))
			s.AppendSelectAs(p.C(group.FieldPlatform), routePrimaryPlatform)
		}
		if owner, ok := ctx.Value(ctxkey.UserID).(int64); ok {
			// A cached grant can have been revoked since authentication.
			u := entsql.Table(user.Table)
			grant := entsql.Table(userallowedgroup.Table)
			// Take the user override and the group default in the same statement
			// as live grants, so a smart request has one authoritative price.
			prices := entsql.Table("user_group_rate_multipliers").As("route_rates")
			s.LeftJoin(prices).On(prices.C("group_id"), s.C(group.FieldID)).
				OnP(entsql.EQ(prices.C("user_id"), owner))
			s.AppendSelectExprAs(entsql.Raw("CAST(COALESCE("+prices.C("rate_multiplier")+", "+s.C(group.FieldRateMultiplier)+") AS text)"), routeUserPrice)
			s.Join(u).OnP(entsql.EQ(u.C(user.FieldID), owner))
			s.Where(entsql.And(entsql.EQ(u.C(user.FieldStatus), service.StatusActive), entsql.IsNull(u.C(user.FieldDeletedAt))))
			s.LeftJoin(grant).On(grant.C(userallowedgroup.FieldUserID), u.C(user.FieldID)).
				On(grant.C(userallowedgroup.FieldGroupID), s.C(group.FieldID))
			s.Where(entsql.Or(entsql.NotNull(grant.C(userallowedgroup.FieldGroupID)),
				entsql.And(entsql.IsFalse(u.C(user.FieldRestrictPublicGroups)), entsql.IsFalse(s.C(group.FieldIsExclusive)))))
			if match != nil {
				match(s, u)
			}
		}
	})
	rows, err := q.All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	out := make([]service.Group, 0, len(ids))
	hasPrimary := false
	for _, row := range rows {
		hasPrimary = hasPrimary || row.ID == ids[0]
		candidate := groupEntityToService(row)
		if owner, ok := ctx.Value(ctxkey.UserID).(int64); ok {
			raw, err := row.Value(routeUserPrice)
			if err != nil {
				return nil, err
			}
			value, _ := raw.(string)
			price, err := strconv.ParseFloat(value, 64)
			if err != nil {
				return nil, err
			}
			if err := candidate.FreezeSmartRouteRate(owner, price); err != nil {
				return nil, err
			}
		}
		out = append(out, *candidate)
	}
	if !hasPrimary {
		// Expose existence only. No policy or prices from an unauthorized
		// primary may be used for admission, selection or billing.
		value, err := rows[0].Value(routePrimaryPlatform)
		if err != nil {
			return nil, err
		}
		platform, _ := value.(string)
		out = append(out, service.Group{ID: ids[0], Platform: platform, Status: service.StatusDisabled, Hydrated: true})
	}
	return out, nil
}
