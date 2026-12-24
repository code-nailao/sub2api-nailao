package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/lib/pq"
)

// A transaction size, not a limit on the administrator's selection. Each
// response identifies the next page and has its own optimistic change ID.
const probePlanBatchSize = 10_000

type ProbeBatchInput struct {
	AfterAccountID  int64              `json:"after_account_id,omitempty"`
	AllOpenAI       bool               `json:"all_openai"`
	AccountIDs      []int64            `json:"account_ids"`
	GroupIDs        ProbeBatchGroupIDs `json:"group_ids,omitzero"`
	ExistingAction  string             `json:"existing_action,omitempty"`
	CreateMissing   bool               `json:"create_missing"`
	IntervalMinutes int                `json:"interval_minutes"`
	Model           string             `json:"model"`
	BankIDs         []int64            `json:"bank_ids"`
	GuardEnabled    bool               `json:"guard_enabled"`
}

type ProbeBatchItem struct {
	AccountID      int64    `json:"account_id"`
	Name           string   `json:"name"`
	Action         string   `json:"action"`
	Reason         string   `json:"reason"`
	ExistingAction string   `json:"existing_action,omitempty"`
	ChangedFields  []string `json:"changed_fields,omitempty"`
	Enabled        bool     `json:"enabled"`
	// The previous interval (zero for a new plan), not the projected frequency.
	IntervalMinutes int `json:"interval_minutes"`
}

type ProbeBatchPreview struct {
	GroupScope  *ProbeBatchGroupScope `json:"group_scope,omitempty"`
	NextAfterID int64                 `json:"next_after_id,omitempty"`
	ChangeID    string                `json:"change_id"`
	Items       []ProbeBatchItem      `json:"items"`
	Creates     int                   `json:"creates"`
	Updates     int                   `json:"updates"`
	Skips       int                   `json:"skips"`
	DailyRuns   int                   `json:"daily_runs"`
}

type probePlanState struct {
	Revision     int64
	Enabled      bool
	Minutes      int
	PausedReason string
	Pending      string
	Isolated     bool
	GuardEnabled bool
	Model        string
	BankIDs      []int64

	// Fence the two reads within apply, not the time the administrator spends
	// reviewing. Unrelated account activity must not invalidate a preview.
	accountVersion string
	planVersion    string
}

// IDs are monotonic, never offsets into a shrinking list of unconfigured
// accounts. Fetch one lookahead row; it belongs to the next page, not this
// transaction. Manual selection follows the same ordering as all-account mode.
func (s *AccountQualityService) probeBatchIDs(ctx context.Context, in ProbeBatchInput, apply bool) ([]int64, *ProbeBatchGroupScope, error) {
	if in.AfterAccountID < 0 {
		return nil, nil, errProbeInvalid
	}
	if in.GroupIDs != nil {
		if in.AllOpenAI || len(in.AccountIDs) != 0 || len(in.GroupIDs) == 0 {
			return nil, nil, errProbeInvalid
		}
		return probeBatchGroupPage(ctx, s.db, in.GroupIDs, in.AfterAccountID, apply)
	}
	if in.AllOpenAI == (len(in.AccountIDs) > 0) {
		return nil, nil, errProbeInvalid
	}
	if !in.AllOpenAI {
		ids := normalizeInt64IDs(in.AccountIDs)
		if len(ids) != len(in.AccountIDs) {
			return nil, nil, errProbeInvalid
		}
		if in.AfterAccountID > 0 {
			index, found := slices.BinarySearch(ids, in.AfterAccountID)
			if !found || index+1 >= len(ids) {
				return nil, nil, errProbeInvalid
			}
			ids = ids[index+1:]
		}
		return ids[:min(len(ids), probePlanBatchSize+1)], nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM accounts
		WHERE deleted_at IS NULL AND platform='openai' AND id>$1
		ORDER BY id LIMIT $2`, in.AfterAccountID, probePlanBatchSize+1)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil, rows.Err()
}

func probePlanStates(ctx context.Context, db *sql.DB, ids []int64) (map[int64]probePlanState, error) {
	rows, err := db.QueryContext(ctx, `SELECT a.id, a.xmin::text, COALESCE(p.xmin::text,''),
		COALESCE(p.revision,0), COALESCE(p.enabled,false), COALESCE(p.interval_minutes,0),
		COALESCE(p.paused_reason,''), COALESCE(r.status,''), COALESCE(p.isolated,false),
		COALESCE(p.guard_enabled,false), COALESCE(p.model,''),
		CASE WHEN p.bank_id IS NULL THEN '{}'::bigint[] ELSE COALESCE(NULLIF(p.bank_ids,'{}'),ARRAY[p.bank_id]) END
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
		if err := rows.Scan(&id, &p.accountVersion, &p.planVersion, &p.Revision, &p.Enabled, &p.Minutes,
			&p.PausedReason, &p.Pending, &p.Isolated, &p.GuardEnabled, &p.Model, pq.Array(&p.BankIDs)); err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, rows.Err()
}

type probeEligibility struct {
	name             string
	accountType      string
	supported, ready bool
	excluded         bool
	mappedModel      string
	expiresAt        *time.Time
}

// The repository also loads groups, proxies and credentials. Never retain
// those snapshots for an entire fleet, or send them to the preview client.
func (s *AccountQualityService) probeEligibility(ctx context.Context, ids []int64, in ProbeBatchInput, states map[int64]probePlanState) (map[int64]probeEligibility, error) {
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
			state, exists := states[a.ID]
			if !exists {
				continue
			}
			v := probeEligibility{
				name:        a.Name,
				accountType: a.Type,
				supported:   a.IsOpenAI() && !a.IsSyntheticUITest() && (a.IsOpenAIApiKey() || a.IsOpenAIOAuthLike()),
				ready:       a.IsSchedulable(),
			}
			if a.AutoPauseOnExpired {
				v.expiresAt = a.ExpiresAt
			}
			model := state.Model
			if state.Revision == 0 || in.ExistingAction == "replace" {
				model = in.Model
			}
			if v.supported && v.ready && probeTextModel(model) && probeModelAvailable(a, model) {
				v.mappedModel = resolveOpenAIAccountUpstreamModelForRequest(a, model, false)
			}
			byID[a.ID] = v
		}
	}
	return byID, nil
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
	if err := in.normalize(); err != nil {
		return nil, err
	}
	ids, groupScope, err := s.probeBatchIDs(ctx, in, changeID != "")
	if err != nil {
		return nil, err
	}
	var nextAfterID int64
	if len(ids) > probePlanBatchSize {
		ids = ids[:probePlanBatchSize]
		nextAfterID = ids[len(ids)-1]
	}
	states, err := probePlanStates(ctx, s.db, ids)
	if err != nil {
		return nil, err
	}
	byID, err := s.probeEligibility(ctx, ids, in, states)
	if err != nil {
		return nil, err
	}

	// One sorted, bounded library read, including retained plans: editing a
	// bank does not bump the revisions of the plans that reference it.
	banks := make(map[int64]struct{})
	for _, bankID := range in.BankIDs {
		banks[bankID] = struct{}{}
	}
	for _, p := range states {
		for _, bankID := range p.BankIDs {
			banks[bankID] = struct{}{}
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	excluded, err := ReadAccountQualityExclusions(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	var versions []int64
	if len(banks) > 0 {
		versions, err = probeBankVersions(ctx, tx, slices.Sorted(maps.Keys(banks)))
		if changeID != "" && errors.Is(err, errProbeBankMissing) {
			return nil, errProbeConflict
		}
		if err != nil {
			return nil, err
		}
	}

	out := &ProbeBatchPreview{GroupScope: groupScope, NextAfterID: nextAfterID, Items: make([]ProbeBatchItem, 0, len(ids))}
	var writes probeBatchWrites
	// Optimistic preview identity, not an authorization token. The server
	// derives the selection again; the client never supplies the actions.
	digest := sha256.New()
	identity := json.NewEncoder(digest)
	page := in
	page.AccountIDs = ids
	if err = identity.Encode([]any{page, groupScope, nextAfterID, versions}); err != nil {
		return nil, err
	}
	for _, id := range ids {
		a, state := byID[id], states[id]
		// Hidden groups cannot opt in through a broad selection. It must
		// still be possible to turn a running plan or guard off explicitly.
		a.excluded = excluded[id].ProbeHidden && in.ExistingAction != "disable" && in.ExistingAction != "guard_off"
		decision := probePlanDecision(id, a, state, in)
		item := decision.item
		switch item.Action {
		case "create":
			writes.create = append(writes.create, id)
		case "update":
			writes.update = append(writes.update, id)
			writes.revisions = append(writes.revisions, state.Revision)
			writes.planVersions = append(writes.planVersions, state.planVersion)
			writes.resetStreak = append(writes.resetStreak, decision.resetStreak)
		default:
			out.Skips++
		}
		out.DailyRuns += decision.dailyRuns
		out.Items = append(out.Items, item)
		if err = identity.Encode([]any{item, state, a.accountType, a.supported, a.ready, a.mappedModel}); err != nil {
			return nil, err
		}
	}
	out.Creates, out.Updates = len(writes.create), len(writes.update)
	out.ChangeID = hex.EncodeToString(digest.Sum(nil))
	if changeID == "" {
		return out, nil
	}
	if changeID != out.ChangeID {
		return nil, errProbeConflict
	}
	if groupScope != nil {
		if err = lockProbeBatchGroups(ctx, tx, in, ids, groupScope.ScopeID); err != nil {
			return nil, err
		}
	}
	targets := slices.Concat(writes.create, writes.update)
	if err = lockProbeBatchTargets(ctx, tx, targets, states); err != nil {
		return nil, err
	}
	if len(targets) > 0 && in.ExistingAction != "disable" && in.ExistingAction != "guard_off" {
		checked, err := ReadAccountQualityExclusions(ctx, tx, targets)
		if err != nil {
			return nil, err
		}
		for _, id := range targets {
			if checked[id].ProbeHidden {
				return nil, errProbeConflict
			}
		}
	}
	if err = writeProbePlans(ctx, tx, in, writes); err != nil {
		return nil, err
	}
	// Expiry is the one loss of scheduling eligibility that does not require
	// a row update. A large page can cross that boundary while it is read.
	now := time.Now()
	for _, id := range targets {
		if until := byID[id].expiresAt; until != nil && !now.Before(*until) {
			return nil, errProbeConflict
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// The repository reads cannot share the plan transaction. Only lock the
// affected accounts after the paged reads and cost verification. A concurrent
// edit (including a mapping change), a new claim or a locked row rejects the
// entire batch, rather than applying a smaller, unreviewed selection.
func lockProbeBatchTargets(ctx context.Context, tx *sql.Tx, ids []int64, states map[int64]probePlanState) error {
	if len(ids) == 0 {
		return nil
	}
	var locked bool
	err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(
		hashtextextended('sources:quality:bulk',0))`).Scan(&locked)
	if err != nil {
		return err
	}
	if !locked {
		return errProbeConflict
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.id, a.xmin::text FROM accounts a
		WHERE a.id=ANY($1) AND a.deleted_at IS NULL AND a.platform='openai'
			AND a.status='active' AND a.schedulable AND NOT EXISTS (
				SELECT 1 FROM sources_account_probe_runs r WHERE r.account_id=a.id
				AND (r.status='running' OR (r.status='unknown' AND r.reviewed_at IS NULL)))
		ORDER BY a.id FOR SHARE OF a SKIP LOCKED`, pq.Array(ids))
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	n := 0
	for rows.Next() {
		var id int64
		var version string
		if err := rows.Scan(&id, &version); err != nil {
			return err
		}
		if states[id].accountVersion != version {
			return errProbeConflict
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if n != len(ids) {
		return errProbeConflict
	}
	return nil
}

type probeBatchWrites struct {
	create, update, revisions []int64
	planVersions              []string
	resetStreak               []bool
}

// Keep SQL field ownership as narrow as the preview. Guard outcomes can change
// without a plan revision, hence the additional transaction-local row fence.
func writeProbePlans(ctx context.Context, tx *sql.Tx, in ProbeBatchInput, w probeBatchWrites) error {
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
	if len(w.update) > 0 {
		var fields string
		args := []any{pq.Array(w.update), pq.Array(w.revisions), pq.Array(w.planVersions), pq.Array(w.resetStreak)}
		switch in.ExistingAction {
		case "", "interval":
			fields = `interval_minutes=$5,
				next_run_at=CASE WHEN p.enabled THEN now()+$5::int*interval '1 minute' ELSE p.next_run_at END`
			args = append(args, in.IntervalMinutes)
		case "replace":
			// Preserve the legacy empty-array representation of an unchanged single bank.
			fields = `bank_id=$5, bank_ids=CASE WHEN p.bank_ids='{}' AND ARRAY[p.bank_id]=$6::bigint[] THEN p.bank_ids ELSE $6 END,
				model=$7, interval_minutes=$8, guard_enabled=$9,
				next_run_at=CASE WHEN p.interval_minutes<>$8 THEN now()+$8::int*interval '1 minute' ELSE p.next_run_at END,
				wrong_streak=CASE WHEN targets.restart THEN 0 ELSE p.wrong_streak END,
				correct_streak=CASE WHEN targets.restart THEN 0 ELSE p.correct_streak END,
				streak_bank_revision=CASE WHEN targets.restart THEN 0 ELSE p.streak_bank_revision END,
				streak_model=CASE WHEN targets.restart THEN '' ELSE p.streak_model END`
			args = append(args, in.BankIDs[0], pq.Array(in.BankIDs), in.Model, in.IntervalMinutes, in.GuardEnabled)
		case "enable":
			fields = `enabled=true, next_run_at=now()+p.interval_minutes*interval '1 minute'`
		case "disable":
			fields = `enabled=false, next_run_at=NULL`
		case "guard_on", "guard_off":
			fields = `guard_enabled=$5`
			args = append(args, in.ExistingAction == "guard_on")
		default:
			return errProbeInvalid
		}
		result, err := tx.ExecContext(ctx, `UPDATE sources_account_probe_plans p
			SET revision=p.revision+1, `+fields+`
			FROM unnest($1::bigint[],$2::bigint[],$3::text[],$4::boolean[]) AS targets(id,rev,version,restart)
			WHERE p.account_id=targets.id AND p.revision=targets.rev AND p.xmin::text=targets.version`, args...)
		if err := check(len(w.update), result, err); err != nil {
			return err
		}
	}
	if len(w.create) > 0 {
		result, err := tx.ExecContext(ctx, `INSERT INTO sources_account_probe_plans
			(account_id,bank_id,bank_ids,model,enabled,interval_minutes,guard_enabled,next_run_at)
			SELECT id,$2,$3,$4,true,$5,$6,now()+$5::int*interval '1 minute'
			FROM unnest($1::bigint[]) AS targets(id) ON CONFLICT DO NOTHING`,
			pq.Array(w.create), in.BankIDs[0], pq.Array(in.BankIDs), in.Model, in.IntervalMinutes, in.GuardEnabled)
		return check(len(w.create), result, err)
	}
	return nil
}
