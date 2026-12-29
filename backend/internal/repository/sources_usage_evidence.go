package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"log/slog"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type usageEvidenceBatch struct {
	ids   pq.ByteaArray
	bases pq.StringArray
}

func (b *usageEvidenceBatch) add(apiKeyID int64, requestID string, evidence *service.UsageEvidence) {
	raw := evidence.JSON()
	if raw == "" {
		return
	}
	sum := sha256.Sum256([]byte(strconv.FormatInt(apiKeyID, 10) + ":" + requestID))
	b.ids = append(b.ids, sum[:])
	b.bases = append(b.bases, raw)
}

// Claim and archive checks have already decided which commands can settle.
func retainUsageEvidenceBatch(ctx context.Context, tx *sql.Tx, cmds []*service.UsageBillingCommand, applied []bool) error {
	var batch usageEvidenceBatch
	for i, cmd := range cmds {
		if applied[i] {
			batch.add(cmd.APIKeyID, cmd.RequestID, cmd.Evidence)
		}
	}
	return batch.retain(ctx, tx)
}

// One savepoint per settlement transaction, released by the enclosing commit.
// Discard optional evidence on a statement failure, never a valid charge.
// A failed rollback leaves an unusable transaction: propagate that error.
func (b *usageEvidenceBatch) retain(ctx context.Context, tx *sql.Tx) error {
	if len(b.ids) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT sources_usage_evidence"); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO sources_usage_evidence(event_id, basis)
		SELECT id, basis::jsonb FROM unnest($1::bytea[], $2::text[]) AS e(id, basis)
		ON CONFLICT DO NOTHING`, b.ids, b.bases)
	if err != nil {
		if _, rollbackErr := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sources_usage_evidence"); rollbackErr != nil {
			return rollbackErr
		}
		slog.Warn("sources_usage_evidence_write_failed")
	}
	return nil
}
