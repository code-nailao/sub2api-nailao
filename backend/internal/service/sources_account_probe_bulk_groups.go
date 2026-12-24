package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/lib/pq"
)

// Only an omitted group_ids means "not a group selection". Decode on the
// field, not ProbeBatchInput: the apply handler embeds it next to the receipt
// and cost confirmation, and must still reject unknown fields.
type ProbeBatchGroupIDs []int64

func (ids *ProbeBatchGroupIDs) UnmarshalJSON(data []byte) error {
	var selected []int64
	if err := json.Unmarshal(data, &selected); err != nil {
		return err
	}
	if *ids != nil || len(selected) == 0 {
		return errProbeInvalid
	}
	*ids = selected
	return nil
}

type ProbeBatchGroup struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type ProbeBatchGroupScope struct {
	Groups       []ProbeBatchGroup `json:"groups"`
	AccountCount int               `json:"account_count"`
	ScopeID      string            `json:"scope_id"`
}

// Bind every page to the same ordered group labels and complete membership,
// including overlapping edges and members before the cursor. Plan edits in
// earlier batches do not change this identity. Only hydrate one page of IDs.
func probeBatchGroupPage(ctx context.Context, db probeReader, groupIDs []int64, after int64, apply bool) ([]int64, *ProbeBatchGroupScope, error) {
	var ids []int64
	var labels, membership []byte
	var cursorValid bool
	var scope ProbeBatchGroupScope
	err := db.QueryRowContext(ctx, `WITH selected AS (
			SELECT id,name,sort_order FROM groups
			WHERE id=ANY($1) AND deleted_at IS NULL AND platform='openai' AND status='active'
		), members AS (
			SELECT ag.account_id, string_agg(ag.group_id::text, ',' ORDER BY ag.group_id) AS group_ids
			FROM account_groups ag JOIN selected g ON g.id=ag.group_id
			JOIN accounts a ON a.id=ag.account_id
			WHERE a.platform='openai' AND a.deleted_at IS NULL
			GROUP BY ag.account_id
		)
		SELECT (SELECT COALESCE(json_agg(json_build_object('id',id,'name',name) ORDER BY sort_order,id),'[]') FROM selected),
			count(*),
			sha256(convert_to(COALESCE(string_agg(account_id::text || ':' || group_ids, ';' ORDER BY account_id),''),'UTF8')),
			ARRAY(SELECT account_id FROM members WHERE account_id>$2 ORDER BY account_id LIMIT $3),
			$2::bigint=0 OR EXISTS(SELECT 1 FROM members WHERE account_id=$2)
		FROM members`, pq.Array(groupIDs), after, probePlanBatchSize+1).Scan(
		&labels, &scope.AccountCount, &membership, pq.Array(&ids), &cursorValid)
	if err != nil {
		return nil, nil, err
	}
	if err = json.Unmarshal(labels, &scope.Groups); err != nil {
		return nil, nil, err
	}
	if len(scope.Groups) != len(groupIDs) {
		if apply || after > 0 {
			return nil, nil, errProbeConflict
		}
		return nil, nil, errProbeInvalid
	}
	if !cursorValid || (after > 0 && len(ids) == 0) {
		return nil, nil, errProbeConflict
	}
	digest := sha256.New()
	digest.Write(labels)
	digest.Write(membership)
	scope.ScopeID = hex.EncodeToString(digest.Sum(nil))
	return ids, &scope, nil
}

// Group edits do not necessarily touch accounts.xmin. Fence new links at
// their parent (including FK checks) and removals at the existing page edges,
// then re-read the scope in a fresh statement before doing any plan writes.
func lockProbeBatchGroups(ctx context.Context, tx *sql.Tx, in ProbeBatchInput, ids []int64, expected string) error {
	groups := pq.Array([]int64(in.GroupIDs))
	_, err := tx.ExecContext(ctx, `SELECT id FROM groups WHERE id=ANY($1) ORDER BY id FOR UPDATE NOWAIT`, groups)
	if err == nil {
		_, err = tx.ExecContext(ctx, `SELECT 1 FROM account_groups
			WHERE group_id=ANY($1) AND account_id=ANY($2)
			ORDER BY account_id,group_id FOR SHARE NOWAIT`, groups, pq.Array(ids))
	}
	if err != nil {
		var pg *pq.Error
		if errors.As(err, &pg) && pg.Code == "55P03" {
			return errProbeConflict
		}
		return err
	}
	_, current, err := probeBatchGroupPage(ctx, tx, in.GroupIDs, in.AfterAccountID, true)
	if err != nil {
		return err
	}
	if expected != current.ScopeID {
		return errProbeConflict
	}
	return nil
}
