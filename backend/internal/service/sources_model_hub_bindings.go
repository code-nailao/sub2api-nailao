package service

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/lib/pq"
)

var errHubBindingConflict = errors.New("model hub requires a dedicated standard group, accounts and personal single-group keys")

// ValidateHubBindings runs before either the gateway or the worker is started.
// Only the registry and a retired catalog's pause switch may be changed here.
// Never repurpose an existing key, move accounts, or change task ownership.
func ValidateHubBindings(ctx context.Context, db *sql.DB, bindings []HubBinding) error {
	return validateHubRegistry(ctx, db, bindings, true)
}

// Serving instances, including the deployment startup check, only validate.
// The file-lock owner is the sole writer of the registry.
func validateHubRegistry(ctx context.Context, db *sql.DB, bindings []HubBinding, apply bool) error {
	if db == nil {
		return errors.New("model hub binding storage unavailable")
	}
	if bindings == nil {
		// Missing configuration is not a request to unbind.
		var registered bool
		if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sources_model_hub_bindings)").Scan(&registered); err != nil {
			return err
		}
		if registered {
			return errors.New("model hub configuration missing for registered groups")
		}
		return nil
	}

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: !apply})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if apply {
		if _, err := tx.ExecContext(ctx, "LOCK TABLE sources_model_hub_bindings IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
	}
	registered, err := registeredHubBindings(ctx, tx)
	if err != nil {
		return err
	}

	seen := make(map[int64]bool, len(bindings))
	for _, binding := range bindings {
		id := binding.GroupID
		if id <= 0 || seen[id] || len(binding.AccountIDs) == 0 {
			return errHubBindingConflict
		}
		seen[id] = true
		ids := slices.Clone(binding.AccountIDs)
		slices.Sort(ids)
		old, exists := registered[id]
		if ids[0] <= 0 || len(slices.Compact(ids)) != len(ids) || (exists && !slices.Equal(old, ids)) {
			return errHubBindingConflict
		}
		var ok bool
		if err := tx.QueryRowContext(ctx, validateHubScopeSQL, id, pq.Array(ids), exists).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return errHubBindingConflict
		}
		if !exists && apply {
			if _, err := tx.ExecContext(ctx, "INSERT INTO sources_model_hub_bindings(group_id,account_ids) VALUES ($1,$2)", id, pq.Array(ids)); err != nil {
				return err
			}
		}
	}
	for id, accounts := range registered {
		if !seen[id] {
			if err := retireHubBinding(ctx, tx, id, accounts, apply); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func registeredHubBindings(ctx context.Context, tx *sql.Tx) (map[int64][]int64, error) {
	rows, err := tx.QueryContext(ctx, "SELECT group_id, account_ids FROM sources_model_hub_bindings")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[int64][]int64)
	for rows.Next() {
		var id int64
		var ids []int64
		if err := rows.Scan(&id, pq.Array(&ids)); err != nil {
			return nil, err
		}
		out[id] = ids
	}
	return out, rows.Err()
}

// A newly configured group may have no live keys. Subsequent starts accept
// its personal keys but still reject any incoming smart routes or team keys.
const validateHubScopeSQL = `SELECT EXISTS (
 SELECT 1 FROM groups g
 WHERE g.id=$1 AND g.deleted_at IS NULL AND g.platform='openai'
 AND g.subscription_type='standard' AND NOT g.require_oauth_only AND NOT g.request_speed_selection_enabled
 AND g.fallback_group_id IS NULL AND g.fallback_group_id_on_invalid_request IS NULL
 AND NOT EXISTS (SELECT 1 FROM groups f WHERE f.deleted_at IS NULL
     AND (f.fallback_group_id=g.id OR f.fallback_group_id_on_invalid_request=g.id))
 AND NOT EXISTS (SELECT 1 FROM channel_groups c WHERE c.group_id=g.id)
 AND NOT EXISTS (SELECT 1 FROM account_groups ag WHERE ag.group_id=g.id AND ag.account_id<>ALL($2::bigint[]))
 AND NOT EXISTS (SELECT 1 FROM account_groups ag WHERE ag.account_id=ANY($2::bigint[]) AND ag.group_id<>g.id)
 AND (SELECT count(*) FROM account_groups ag JOIN accounts a ON a.id=ag.account_id
     WHERE ag.group_id=g.id AND a.deleted_at IS NULL AND a.parent_account_id IS NULL
     AND a.type='apikey' AND a.platform='openai')=cardinality($2::bigint[])
 AND NOT EXISTS (SELECT 1 FROM accounts a WHERE a.deleted_at IS NULL AND a.parent_account_id=ANY($2::bigint[]))
 AND NOT EXISTS (SELECT 1 FROM sources_api_key_routes r JOIN api_keys k ON k.id=r.api_key_id
     WHERE r.group_id=g.id AND k.deleted_at IS NULL)
 AND NOT EXISTS (SELECT 1 FROM api_keys k JOIN users u ON u.id=k.user_id
     WHERE k.group_id=g.id AND k.deleted_at IS NULL AND
     (NOT $3::boolean OR u.role NOT IN ('user','admin')
      OR EXISTS (SELECT 1 FROM sources_team_keys t WHERE t.api_key_id=k.id)
      OR EXISTS (SELECT 1 FROM sources_api_key_routes r WHERE r.api_key_id=k.id)))
)`

func retireHubBinding(ctx context.Context, tx *sql.Tx, id int64, accounts []int64, apply bool) error {
	var busy bool
	err := tx.QueryRowContext(ctx, `SELECT
 EXISTS(SELECT 1 FROM groups WHERE id=$1 AND status='active' AND deleted_at IS NULL)
 OR EXISTS(SELECT 1 FROM accounts WHERE id=ANY($2::bigint[]) AND status='active' AND deleted_at IS NULL)
 OR EXISTS(SELECT 1 FROM api_keys WHERE group_id=$1 AND deleted_at IS NULL)
 OR EXISTS(SELECT 1 FROM sources_model_hub_tasks WHERE group_id=$1 AND state IN ('reserved','sending','running','review'))`,
		id, pq.Array(accounts)).Scan(&busy)
	if err != nil {
		return err
	}
	if busy {
		return errors.New("cannot detach a model hub group with active resources, bound keys or pending tasks")
	}
	if !apply {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "UPDATE sources_model_hub_catalog SET paused=true,revision=revision+1 WHERE group_id=$1 AND NOT paused", id); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM sources_model_hub_bindings WHERE group_id=$1", id)
	return err
}
