package repository

import (
	"context"
	"encoding/json"

	"entgo.io/ent/dialect"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

var errHubTaskPending = infraerrors.Conflict("MODEL_HUB_TASK_PENDING", "Resolve pending model hub tasks before changing the group or upstream credentials")

// Use a new statement after obtaining the same row locks as HubReserve.
// READ COMMITTED takes its snapshot before a blocked SELECT resumes, so
// checking inside the locking statement can miss a just-committed task.
func requireNoPendingHubTasks(ctx context.Context, q sqlQueryer, query string, args ...any) error {
	var pending bool
	if err := scanSingleRow(ctx, q, query, args, &pending); err != nil {
		return err
	}
	if pending {
		return errHubTaskPending
	}
	return nil
}

func guardHubKeyRebind(ctx context.Context, client *dbent.Client, ownerID, keyID int64) error {
	if client.Driver().Dialect() == dialect.SQLite {
		return nil // The SQLite unit harness does not host the task ledger.
	}
	return requireNoPendingHubTasks(ctx, client, "SELECT EXISTS (SELECT 1 FROM sources_model_hub_tasks WHERE user_id=$1 AND api_key_id=$2 AND "+hubPending+")", ownerID, keyID)
}

// Single-account writes replace credentials. Bulk edits merge just the supplied
// fields. A delete uses a nil replacement and must run before removing edges.
func guardHubCredentials(ctx context.Context, tx sqlExecutor, ids []int64, credentials map[string]any, merge bool) error {
	_, keySet := credentials["api_key"]
	_, baseSet := credentials["base_url"]
	if merge && !keySet && !baseSet {
		return nil
	}
	var dedicated []int64
	for _, id := range ids {
		if service.HubAccount(id) {
			dedicated = append(dedicated, id)
		}
	}
	if len(dedicated) == 0 {
		return nil
	}
	data, err := json.Marshal(credentials)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "SELECT id FROM accounts WHERE id=ANY($1) AND deleted_at IS NULL ORDER BY id FOR NO KEY UPDATE", pq.Array(dedicated)); err != nil {
		return err
	}
	return requireNoPendingHubTasks(ctx, tx, `SELECT EXISTS (
        SELECT 1 FROM sources_model_hub_tasks t JOIN accounts a ON a.id=t.account_id
        WHERE t.account_id=ANY($1) AND `+hubPending+` AND (
            $2::jsonb = 'null'::jsonb
            OR ((NOT $3 OR $2::jsonb ? 'base_url') AND a.credentials->'base_url' IS DISTINCT FROM $2::jsonb->'base_url')
            OR ((NOT $3 OR $2::jsonb ? 'api_key') AND a.credentials->'api_key' IS DISTINCT FROM $2::jsonb->'api_key')
        ))`, pq.Array(dedicated), string(data), merge)
}
