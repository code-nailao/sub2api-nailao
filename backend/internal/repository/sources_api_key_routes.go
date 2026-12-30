package repository

import (
	"context"
	"encoding/json"
	"fmt"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/apikey"
	"github.com/Wei-Shaw/sub2api/ent/group"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/ent/userallowedgroup"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

const apiKeyRoutesColumn = "sources_route_group_ids"

// A scalar projection keeps the route and the binding in the same statement
// snapshot, including on auth cache misses. The primary key bounds each lookup
// to eight rows without multiplying key rows or changing pagination.
func selectAPIKeyRoutes(s *entsql.Selector) {
	aggregate := "json_agg(r.group_id ORDER BY r.position)::text"
	if s.Dialect() == dialect.SQLite {
		aggregate = "json_group_array(r.group_id ORDER BY r.position)"
	}
	// SQLite cannot infer the scan type of a NULL custom projection.
	s.AppendSelectExprAs(entsql.Raw(`COALESCE((SELECT `+aggregate+`
        FROM sources_api_key_routes r
        JOIN groups g ON g.id = r.group_id AND g.deleted_at IS NULL
        WHERE r.api_key_id = `+s.C(apikey.FieldID)+`
        HAVING MIN(r.position) = 1), '[]')`), apiKeyRoutesColumn)
}

func apiKeyWithRoutes(m *dbent.APIKey) (*service.APIKey, error) {
	key := apiKeyEntityToService(m)
	if key.GroupID == nil {
		return key, nil
	}
	value, err := m.Value(apiKeyRoutesColumn)
	if err != nil {
		return nil, err
	}
	raw, ok := value.(string)
	if !ok {
		return nil, fmt.Errorf("unexpected API key route projection type %T", value)
	}
	if raw == "[]" {
		return key, nil
	}
	var ids []int64
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fmt.Errorf("decode API key routes: %w", err)
	}
	// A soft-deleted primary or a legacy rebind must never promote a fallback.
	if len(ids) > 1 && ids[0] == *key.GroupID {
		key.RouteGroupIDs = ids
	}
	return key, nil
}

func apiKeysWithRoutes(rows []*dbent.APIKey) ([]service.APIKey, error) {
	keys := make([]service.APIKey, 0, len(rows))
	for _, row := range rows {
		key, err := apiKeyWithRoutes(row)
		if err != nil {
			return nil, err
		}
		keys = append(keys, *key)
	}
	return keys, nil
}

// Match the current primary as well as the route's key ID, so stale routes
// left by an older writer cannot surface in another group's search results.
func apiKeyInGroup(id int64) func(*entsql.Selector) {
	return func(s *entsql.Selector) {
		s.Where(entsql.Or(entsql.EQ(s.C(apikey.FieldGroupID), id), entsql.P(func(b *entsql.Builder) {
			b.WriteString("(").Ident(s.C(apikey.FieldID)).WriteString(", ").Ident(s.C(apikey.FieldGroupID)).
				WriteString(`) IN (
                    SELECT r.api_key_id, p.group_id
                    FROM sources_api_key_routes r
                    JOIN sources_api_key_routes p ON p.api_key_id = r.api_key_id AND p.position = 1
                    JOIN groups g ON g.id = r.group_id AND g.deleted_at IS NULL
                    JOIN groups pg ON pg.id = p.group_id AND pg.deleted_at IS NULL
                    WHERE r.position > 1 AND r.group_id = `).Arg(id).WriteString(")")
		})))
	}
}

// Invalidate even after soft deletion. A stale cache entry may still name
// the retired group. IN de-duplicates the primary without fetching keys twice.
func apiKeyForGroupInvalidation(id int64) func(*entsql.Selector) {
	return func(s *entsql.Selector) {
		d := entsql.Dialect(s.Dialect())
		primary := d.Select(apikey.FieldID).From(d.Table(apikey.Table)).Where(entsql.EQ(apikey.FieldGroupID, id))
		routes := d.Select("api_key_id").From(d.Table("sources_api_key_routes")).Where(entsql.EQ("group_id", id))
		s.Where(entsql.In(s.C(apikey.FieldID), primary.UnionAll(routes)))
	}
}

// Return generated IDs, timestamps and any default tier only after the entire
// operation succeeds. A rejected route must not leave a phantom key in memory.
func (r *apiKeyRepository) withAPIKeyWrite(ctx context.Context, key *service.APIKey, write func(context.Context, *dbent.Client, *service.APIKey) error) error {
	pending := *key
	err := r.withAPIKeyTx(ctx, func(txCtx context.Context, client *dbent.Client) error {
		return write(txCtx, client, &pending)
	})
	if err == nil {
		*key = pending
	}
	return err
}

// Lock group IDs in a stable order. The group, owner and grants
// must still permit this binding when the key is written, even if a deletion
// or permission change raced the service's validation.
func lockAPIKeyRoutes(ctx context.Context, client *dbent.Client, key *service.APIKey) error {
	ids := key.RouteGroupIDs
	if len(ids) == 0 {
		return nil
	}
	if !key.IsSmartRouting() {
		return service.ErrGroupNotAllowed
	}
	groups := client.Group.Query().Where(group.IDIn(ids...), group.DeletedAtIsNil(),
		group.StatusEQ(service.StatusActive), group.SubscriptionTypeEQ(service.SubscriptionTypeStandard)).
		Order(dbent.Asc(group.FieldID))
	owner := client.User.Query().Where(user.IDEQ(key.UserID), user.DeletedAtIsNil(), user.StatusEQ(service.StatusActive))
	if client.Driver().Dialect() == dialect.Postgres {
		groups.ForShare()
		owner.ForShare()
	}
	locked, err := groups.Select(group.FieldID, group.FieldIsExclusive).All(ctx)
	if err != nil {
		return err
	}
	if len(locked) != len(ids) {
		return service.ErrGroupNotAllowed
	}
	u, err := owner.Select(user.FieldRestrictPublicGroups).Only(ctx)
	if err != nil {
		return translatePersistenceError(err, service.ErrGroupNotAllowed, nil)
	}
	var required []int64
	for _, g := range locked {
		if u.RestrictPublicGroups || g.IsExclusive {
			required = append(required, g.ID)
		}
	}
	if len(required) == 0 {
		return nil
	}
	grants := client.UserAllowedGroup.Query().Where(userallowedgroup.UserIDEQ(key.UserID),
		userallowedgroup.GroupIDIn(required...)).Order(dbent.Asc(userallowedgroup.FieldGroupID))
	if client.Driver().Dialect() == dialect.Postgres {
		grants.ForShare()
	}
	allowed, err := grants.Select(userallowedgroup.FieldGroupID).All(ctx)
	if err != nil {
		return err
	}
	if len(allowed) != len(required) {
		return service.ErrGroupNotAllowed
	}
	return nil
}

func insertAPIKeyRoutes(ctx context.Context, client *dbent.Client, key *service.APIKey) error {
	if len(key.RouteGroupIDs) == 0 {
		return nil
	}
	stmt := entsql.Dialect(client.Driver().Dialect()).Insert("sources_api_key_routes").
		Columns("api_key_id", "position", "group_id")
	for i, groupID := range key.RouteGroupIDs {
		stmt.Values(key.ID, i+1, groupID)
	}
	query, args := stmt.Query()
	_, err := client.ExecContext(ctx, query, args...)
	return err
}

func deleteAPIKeyRoutes(ctx context.Context, client *dbent.Client, id int64) error {
	_, err := client.ExecContext(ctx, "DELETE FROM sources_api_key_routes WHERE api_key_id = $1", id)
	return err
}

// The original outbox trigger observes group_id changes but cannot see
// changes to the candidate order. Enqueue in the same transaction.
func replaceAPIKeyRoutes(ctx context.Context, client *dbent.Client, key *service.APIKey, changedGroup bool) error {
	if err := deleteAPIKeyRoutes(ctx, client, key.ID); err != nil {
		return err
	}
	if err := insertAPIKeyRoutes(ctx, client, key); err != nil {
		return err
	}
	if !changedGroup && client.Driver().Dialect() == dialect.Postgres {
		_, err := client.ExecContext(ctx, "SELECT enqueue_auth_cache_invalidation(key) FROM api_keys WHERE id = $1", key.ID)
		return err
	}
	return nil
}

// An administrative move authorizes a new primary, never a new fallback on
// other keys. Remove just the departing candidate there. Keep the original
// affected count (changed primary bindings) for the existing admin API.
func (r *apiKeyRepository) rebindAPIKeyGroup(ctx context.Context, userID *int64, from int64, to *int64) (int64, error) {
	if to != nil && from == *to {
		return 0, nil
	}
	var affected int
	err := r.withAPIKeyTx(ctx, func(ctx context.Context, client *dbent.Client) error {
		if client.Driver().Dialect() == dialect.Postgres {
			// Serialize with smart and legacy binds. NO KEY UPDATE permits the
			// FK locks taken by the preceding grant in ReplaceUserGroup.
			if _, err := client.ExecContext(ctx, "SELECT id FROM groups WHERE id IN ($1, $2) ORDER BY id FOR NO KEY UPDATE", from, to); err != nil {
				return err
			}
		}
		tier, err := resolveKeyRequestSpeedForWrite(ctx, client, to, nil, true)
		if err != nil {
			return err
		}
		if err := detachAPIKeyGroupRoutes(ctx, client, from, userID); err != nil {
			return err
		}
		update := client.APIKey.Update().Where(apikey.GroupIDEQ(from), apikey.DeletedAtIsNil())
		if userID != nil {
			update.Where(apikey.UserIDEQ(*userID))
		}
		if to == nil {
			update.ClearGroupID()
		} else {
			update.SetGroupID(*to)
		}
		if tier == nil {
			update.ClearRequestSpeedTier()
		} else {
			update.SetRequestSpeedTier(*tier)
		}
		affected, err = update.Save(ctx)
		return err
	})
	if err != nil {
		return 0, err
	}
	return int64(affected), nil
}

func detachAPIKeyGroupRoutes(ctx context.Context, client *dbent.Client, groupID int64, userID *int64) error {
	const targets = ` FROM api_keys k
        WHERE k.deleted_at IS NULL
          AND (k.group_id = $1 OR k.id IN (SELECT api_key_id FROM sources_api_key_routes WHERE group_id = $1))
          AND (CAST($2 AS BIGINT) IS NULL OR k.user_id = $2)`
	if client.Driver().Dialect() == dialect.Postgres {
		// Wait for edits/deletes before taking a fresh snapshot of the
		// routes. All writers lock the owning key before touching its rows.
		if _, err := client.ExecContext(ctx, "SELECT k.id"+targets+" ORDER BY k.id FOR UPDATE", groupID, userID); err != nil {
			return err
		}
		if err := requireNoPendingHubTasks(ctx, client, "SELECT EXISTS (SELECT 1"+targets+
			" AND EXISTS (SELECT 1 FROM sources_model_hub_tasks t WHERE t.user_id=k.user_id AND t.api_key_id=k.id AND "+hubPending+"))", groupID, userID); err != nil {
			return err
		}
		if _, err := client.ExecContext(ctx, "SELECT enqueue_auth_cache_invalidation(k.key)"+targets+" AND k.group_id <> $1", groupID, userID); err != nil {
			return err
		}
	}
	// A route with only its primary left is a legacy single-group binding.
	// Gaps in position preserve the other candidates' order.
	_, err := client.ExecContext(ctx, `WITH affected AS (SELECT k.id, k.group_id`+targets+`)
        DELETE FROM sources_api_key_routes
        WHERE (group_id = $1 AND api_key_id IN (SELECT id FROM affected))
           OR api_key_id IN (
               SELECT a.id FROM affected a
               WHERE a.group_id = $1 OR
                   (SELECT COUNT(*) FROM sources_api_key_routes r WHERE r.api_key_id = a.id) <= 2
           )`, groupID, userID)
	return err
}
