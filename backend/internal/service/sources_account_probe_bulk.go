package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
)

// A transaction size, not a limit on the administrator's selection. Each
// response identifies the next page and has its own optimistic change ID.
const probePlanBatchSize = 10_000

type ProbeBatchInput struct {
	AfterAccountID  int64   `json:"after_account_id,omitempty"`
	AllOpenAI       bool    `json:"all_openai"`
	AccountIDs      []int64 `json:"account_ids"`
	CreateMissing   bool    `json:"create_missing"`
	IntervalMinutes int     `json:"interval_minutes"`
	Model           string  `json:"model"`
	BankIDs         []int64 `json:"bank_ids"`
	GuardEnabled    bool    `json:"guard_enabled"`
}

type ProbeBatchItem struct {
	AccountID       int64  `json:"account_id"`
	Name            string `json:"name"`
	Action          string `json:"action"`
	Reason          string `json:"reason"`
	Enabled         bool   `json:"enabled"`
	IntervalMinutes int    `json:"interval_minutes"`
}

type ProbeBatchPreview struct {
	NextAfterID int64            `json:"next_after_id,omitempty"`
	ChangeID    string           `json:"change_id"`
	Items       []ProbeBatchItem `json:"items"`
	Creates     int              `json:"creates"`
	Updates     int              `json:"updates"`
	Skips       int              `json:"skips"`
	DailyRuns   int              `json:"daily_runs"`
}

type probePlanState struct {
	revision int64
	enabled  bool
	minutes  int
	paused   bool
	pending  string
}

// IDs are monotonic, never offsets into a shrinking list of unconfigured
// accounts. Fetch one lookahead row; it belongs to the next page, not this
// transaction. Manual selection follows the same ordering as all-account mode.
func (s *AccountQualityService) probeBatchIDs(ctx context.Context, in ProbeBatchInput) ([]int64, error) {
	if in.AfterAccountID < 0 || in.AllOpenAI == (len(in.AccountIDs) > 0) {
		return nil, errProbeInvalid
	}
	if !in.AllOpenAI {
		ids := normalizeInt64IDs(in.AccountIDs)
		if len(ids) != len(in.AccountIDs) {
			return nil, errProbeInvalid
		}
		if in.AfterAccountID > 0 {
			index, found := slices.BinarySearch(ids, in.AfterAccountID)
			if !found || index+1 >= len(ids) {
				return nil, errProbeInvalid
			}
			ids = ids[index+1:]
		}
		return ids[:min(len(ids), probePlanBatchSize+1)], nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM accounts
		WHERE deleted_at IS NULL AND platform='openai' AND id>$1
		ORDER BY id LIMIT $2`, in.AfterAccountID, probePlanBatchSize+1)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func probePlanStates(ctx context.Context, tx *sql.Tx, ids []int64, apply bool) (map[int64]probePlanState, error) {
	// One short exclusive lock instead of thousands of PostgreSQL lock
	// entries. Ordinary claims and plan edits take its shared counterpart.
	// No gateway traffic, account reads or upstream calls use this lock.
	if apply {
		var locked bool
		err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(
			hashtextextended('sources:quality:bulk',0))`).Scan(&locked)
		if err != nil {
			return nil, err
		}
		if !locked {
			return nil, errProbeConflict
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.id, COALESCE(p.revision,0), COALESCE(p.enabled,false),
		COALESCE(p.interval_minutes,0), COALESCE(p.paused_reason,'')<>'', COALESCE(r.status,'')
		FROM accounts a LEFT JOIN sources_account_probe_plans p ON p.account_id=a.id
		LEFT JOIN sources_account_probe_runs r ON r.account_id=a.id AND
			(r.status='running' OR (r.status='unknown' AND r.reviewed_at IS NULL))
		WHERE a.id=ANY($1) AND a.deleted_at IS NULL`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[int64]probePlanState, len(ids))
	for rows.Next() {
		var id int64
		var p probePlanState
		if err := rows.Scan(&id, &p.revision, &p.enabled, &p.minutes, &p.paused, &p.pending); err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, rows.Err()
}

type probeEligibility struct {
	name             string
	supported, ready bool
	mappedModel      string
}

// The repository also loads groups, proxies and credentials. Never retain
// those snapshots for an entire fleet, or send them to the preview client.
func (s *AccountQualityService) probeEligibility(ctx context.Context, ids []int64, in ProbeBatchInput) (map[int64]probeEligibility, error) {
	const pageSize = 250
	byID := make(map[int64]probeEligibility, len(ids))
	for start := 0; start < len(ids); start += pageSize {
		accounts, err := s.accounts.GetByIDs(ctx, ids[start:min(start+pageSize, len(ids))])
		if err != nil {
			return nil, err
		}
		for _, a := range accounts {
			if a == nil {
				continue
			}
			v := probeEligibility{
				name:      a.Name,
				supported: a.IsOpenAI() && !a.IsSyntheticUITest() && (a.IsOpenAIApiKey() || a.IsOpenAIOAuthLike()),
				ready:     a.IsSchedulable(),
			}
			if v.supported && v.ready && in.CreateMissing && probeModelAvailable(a, in.Model) {
				v.mappedModel = resolveOpenAIAccountUpstreamModelForRequest(a, in.Model, false)
			}
			byID[a.ID] = v
		}
	}
	return byID, nil
}

func probePlanAction(a probeEligibility, p probePlanState, in ProbeBatchInput) (string, string) {
	switch {
	case !a.supported:
		return "skip", "unsupported"
	case p.pending == "unknown":
		return "skip", "unknown"
	case p.pending == "running":
		return "skip", "busy"
	case p.paused:
		return "skip", "paused"
	case p.revision > 0 && p.minutes == in.IntervalMinutes:
		return "skip", "unchanged"
	case p.revision > 0:
		return "update", ""
	case !in.CreateMissing:
		return "skip", "no_plan"
	case !a.ready:
		return "skip", "unavailable"
	case a.mappedModel == "":
		return "skip", "model_unavailable"
	default:
		return "create", ""
	}
}

func (s *AccountQualityService) PreviewProbePlans(ctx context.Context, in ProbeBatchInput) (*ProbeBatchPreview, error) {
	return s.probePlans(ctx, in, "")
}

func (s *AccountQualityService) ApplyProbePlans(ctx context.Context, in ProbeBatchInput, changeID string, confirmCost bool) (*ProbeBatchPreview, error) {
	if !confirmCost || len(changeID) != sha256.Size*2 {
		return nil, errProbeInvalid
	}
	return s.probePlans(ctx, in, changeID)
}

func (s *AccountQualityService) probePlans(ctx context.Context, in ProbeBatchInput, changeID string) (*ProbeBatchPreview, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if in.IntervalMinutes < 3 || in.IntervalMinutes > 1440 {
		return nil, errProbeInvalid
	}
	if in.CreateMissing {
		pool, err := normalizeProbePool(0, in.BankIDs)
		in.Model = strings.TrimSpace(in.Model)
		if err != nil || !probeTextModel(in.Model) {
			return nil, errProbeInvalid
		}
		in.BankIDs = pool
	} else {
		in.BankIDs, in.Model, in.GuardEnabled = nil, "", false
	}
	ids, err := s.probeBatchIDs(ctx, in)
	if err != nil {
		return nil, err
	}
	var nextAfterID int64
	if len(ids) > probePlanBatchSize {
		ids = ids[:probePlanBatchSize]
		nextAfterID = ids[len(ids)-1]
	}
	byID, err := s.probeEligibility(ctx, ids, in)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	states, err := probePlanStates(ctx, tx, ids, changeID != "")
	if err != nil {
		return nil, err
	}
	var versions []int64
	if in.CreateMissing {
		versions, err = probeBankVersions(ctx, tx, in.BankIDs)
		if err != nil {
			return nil, err
		}
	}

	out := &ProbeBatchPreview{NextAfterID: nextAfterID, Items: make([]ProbeBatchItem, 0, len(ids))}
	var create, update, revisions []int64
	// Optimistic preview identity, not an authorization token. The server
	// derives the selection again; the client never supplies the actions.
	digest := sha256.New()
	identity := json.NewEncoder(digest)
	in.AccountIDs = ids
	if err = identity.Encode(in); err != nil {
		return nil, err
	}
	if err = identity.Encode(nextAfterID); err != nil {
		return nil, err
	}
	if err = identity.Encode(versions); err != nil {
		return nil, err
	}
	for _, id := range ids {
		a := byID[id]
		state, exists := states[id]
		if !exists {
			a = probeEligibility{}
		}
		item := ProbeBatchItem{AccountID: id, IntervalMinutes: state.minutes, Enabled: state.enabled}
		item.Name = a.name
		item.Action, item.Reason = probePlanAction(a, state, in)
		var actualModel string
		switch item.Action {
		case "create":
			actualModel = a.mappedModel
			create = append(create, id)
			item.Enabled = true
		case "update":
			update = append(update, id)
			revisions = append(revisions, state.revision)
		default:
			out.Skips++
		}
		if item.Action != "skip" && item.Enabled {
			out.DailyRuns += (1440 + in.IntervalMinutes - 1) / in.IntervalMinutes
		}
		out.Items = append(out.Items, item)
		if err = identity.Encode([]any{item, state.revision, actualModel}); err != nil {
			return nil, err
		}
	}
	out.Creates, out.Updates = len(create), len(update)
	out.ChangeID = hex.EncodeToString(digest.Sum(nil))
	if changeID == "" {
		return out, nil
	}
	if changeID != out.ChangeID {
		return nil, errProbeConflict
	}
	if err = writeProbePlans(ctx, tx, in, create, update, revisions); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// Only the interval, revision and next deadline may change on existing plans.
// Even an already-isolated or manually disabled account keeps its exact state.
func writeProbePlans(ctx context.Context, tx *sql.Tx, in ProbeBatchInput, create, update, revisions []int64) error {
	check := func(want int, result sql.Result, err error) error {
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != int64(want) {
			return errProbeConflict
		}
		return nil
	}
	if len(update) > 0 {
		result, err := tx.ExecContext(ctx, `UPDATE sources_account_probe_plans p
			SET interval_minutes=$3, revision=p.revision+1,
				next_run_at=CASE WHEN p.enabled THEN now()+$3::int*interval '1 minute' ELSE p.next_run_at END
			FROM unnest($1::bigint[],$2::bigint[]) AS targets(id,rev)
			WHERE p.account_id=targets.id AND p.revision=targets.rev`, pq.Array(update), pq.Array(revisions), in.IntervalMinutes)
		if err := check(len(update), result, err); err != nil {
			return err
		}
	}
	if len(create) > 0 {
		result, err := tx.ExecContext(ctx, `INSERT INTO sources_account_probe_plans
			(account_id,bank_id,bank_ids,model,enabled,interval_minutes,guard_enabled,next_run_at)
			SELECT id,$2,$3,$4,true,$5,$6,now()+$5::int*interval '1 minute'
			FROM unnest($1::bigint[]) AS targets(id) ON CONFLICT DO NOTHING`,
			pq.Array(create), in.BankIDs[0], pq.Array(in.BankIDs), in.Model, in.IntervalMinutes, in.GuardEnabled)
		return check(len(create), result, err)
	}
	return nil
}
