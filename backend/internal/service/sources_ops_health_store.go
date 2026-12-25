package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
	"github.com/lib/pq"
)

// A direct policy takes precedence. Among enabled groups, stricter cadence wins
// and the lowest ID breaks ties. Disabled groups contribute no policy.
const healthPolicyJoins = `
	LEFT JOIN sources_ops_health_policies ap ON ap.account_id=a.id
	LEFT JOIN LATERAL (
		SELECT p.id,p.group_id,p.interval_minutes,p.pause_on_invalid,p.revision,p.updated_at
		FROM account_groups ag
		JOIN groups g ON g.id=ag.group_id AND g.deleted_at IS NULL
		JOIN sources_ops_health_policies p ON p.group_id=g.id AND p.enabled
		WHERE ag.account_id=a.id AND ap.enabled IS NULL
		ORDER BY p.interval_minutes,p.group_id LIMIT 1
	) gp ON TRUE
	LEFT JOIN sources_ops_health_observations o ON o.account_id=a.id
	LEFT JOIN sources_ops_health_events le ON le.id=o.last_action_id`

const (
	healthEnabled  = `COALESCE(ap.enabled,gp.id IS NOT NULL)`
	healthInterval = `COALESCE(CASE WHEN ap.enabled IS NOT NULL THEN ap.interval_minutes END,gp.interval_minutes,60)`
	healthPolicyAt = `COALESCE(CASE WHEN ap.enabled IS NOT NULL THEN ap.updated_at END,gp.updated_at)`
	healthCheckDue = `CASE WHEN NOT ` + healthEnabled + ` THEN NULL
		WHEN o.checked_at IS NULL OR o.checked_at < ` + healthPolicyAt + ` THEN ` + healthPolicyAt + `
		ELSE o.checked_at + make_interval(mins => ` + healthInterval + `) END`
	healthStale = `(o.checked_at + make_interval(mins => 2 * ` + healthInterval + `) <= $1 OR
		(o.state='healthy' AND o.expires_at <= $1))`
	healthPlatform  = `CASE WHEN a.platform=ANY($6::text[]) THEN a.platform ELSE 'other' END`
	healthStateSQL  = `CASE WHEN o.checked_at IS NULL OR ` + healthStale + ` THEN 'unknown' ELSE o.state END`
	healthReasonSQL = `CASE WHEN o.checked_at IS NULL THEN 'not_checked' WHEN ` + healthStale + `
		THEN 'observation_stale' ELSE o.reason END`
)

const healthAccountFilters = `
	WHERE a.deleted_at IS NULL AND ($2::bigint=0 OR a.id=$2)
	AND ($3::bigint=0 OR EXISTS (
		SELECT 1 FROM account_groups ag JOIN groups g ON g.id=ag.group_id AND g.deleted_at IS NULL
		WHERE ag.account_id=a.id AND ag.group_id=$3
	))
	AND ($4::text='' OR (` + healthPlatform + `)=$4) AND ($5::text='' OR (` + healthStateSQL + `)=$5)`

func (s *AccountOperationsService) ListHealthAccounts(ctx context.Context, f HealthPageFilter) ([]HealthAccountRow, int64, error) {
	if !f.valid() {
		return nil, 0, errHealthInvalid
	}
	args := []any{time.Now().UTC(), f.AccountID, f.GroupID, f.Platform, f.State, pq.Array(domain.ConcretePlatformIDs())}
	return readHealthPage(ctx, s.db, f, `FROM accounts a`+healthPolicyJoins+healthAccountFilters, `
		a.id,`+healthPlatform+`,a.schedulable,
			ARRAY(SELECT ag.group_id FROM account_groups ag JOIN groups g ON g.id=ag.group_id
				WHERE ag.account_id=a.id AND g.deleted_at IS NULL ORDER BY ag.group_id),
			CASE ap.enabled WHEN true THEN 'on' WHEN false THEN 'off' ELSE 'inherit' END,
			COALESCE(ap.interval_minutes,60),COALESCE(ap.pause_on_invalid,false),COALESCE(ap.revision,0),
			CASE WHEN `+healthEnabled+` THEN 'on' ELSE 'off' END,`+healthInterval+`,
			COALESCE(CASE WHEN ap.enabled IS NOT NULL THEN ap.pause_on_invalid END,gp.pause_on_invalid,false),
			COALESCE(CASE WHEN ap.enabled IS NOT NULL THEN ap.revision END,gp.revision,0),gp.group_id,
			`+healthStateSQL+`,`+healthReasonSQL+`,o.checked_at,o.expires_at,`+healthCheckDue+`,COALESCE(o.pause_possible,false),
			COALESCE(le.kind,''),COALESCE(le.result,'')`,
		"a.id", args, func(rows *sql.Rows) (HealthAccountRow, error) {
			row := HealthAccountRow{UpstreamAuth: healthUnknown, EvidenceSource: healthLocalSource}
			var groups pq.Int64Array
			err := rows.Scan(&row.AccountID, &row.Platform, &row.Schedulable, &groups,
				&row.Policy.Mode, &row.Policy.IntervalMinutes, &row.Policy.PauseOnInvalid, &row.Policy.Revision,
				&row.EffectivePolicy.Mode, &row.EffectivePolicy.IntervalMinutes, &row.EffectivePolicy.PauseOnInvalid,
				&row.EffectivePolicy.Revision, &row.EffectivePolicy.SourceGroupID, &row.State, &row.Reason,
				&row.ObservedAt, &row.ConfiguredExpiresAt, &row.NextCheckAt, &row.PausePossible, &row.LastActionKind, &row.LastActionResult)
			row.GroupIDs = groups
			return row, err
		})
}

func (s *AccountOperationsService) ListHealthGroups(ctx context.Context, f HealthPageFilter) ([]HealthGroupRow, int64, error) {
	if !f.valid() || f.AccountID != 0 || f.Platform != "" || f.State != "" {
		return nil, 0, errHealthInvalid
	}
	return readHealthPage(ctx, s.db, f,
		`FROM groups g LEFT JOIN sources_ops_health_policies p ON p.group_id=g.id
		WHERE g.deleted_at IS NULL AND ($1::bigint=0 OR g.id=$1)`,
		`g.id,CASE WHEN p.enabled THEN 'on' ELSE 'off' END,
			COALESCE(p.interval_minutes,60),COALESCE(p.pause_on_invalid,false),COALESCE(p.revision,0)`,
		"g.id", []any{f.GroupID}, func(rows *sql.Rows) (HealthGroupRow, error) {
			var row HealthGroupRow
			err := rows.Scan(&row.GroupID, &row.Policy.Mode, &row.Policy.IntervalMinutes,
				&row.Policy.PauseOnInvalid, &row.Policy.Revision)
			return row, err
		})
}

func (s *AccountOperationsService) ListHealthEvents(ctx context.Context, f HealthPageFilter) ([]HealthEvent, int64, error) {
	if !f.valid() || f.Platform != "" || f.State != "" || (f.AccountID > 0 && f.GroupID > 0) {
		return nil, 0, errHealthInvalid
	}
	return readHealthPage(ctx, s.db, f,
		`FROM sources_ops_health_events WHERE ($1::bigint=0 OR account_id=$1) AND ($2::bigint=0 OR group_id=$2)`,
		`id,account_id,group_id,actor_id,kind,previous_state,state,reason,result,policy_mode,interval_minutes,
			pause_on_invalid,policy_revision,created_at`,
		"id DESC", []any{f.AccountID, f.GroupID}, func(rows *sql.Rows) (HealthEvent, error) {
			var row HealthEvent
			err := rows.Scan(&row.ID, &row.AccountID, &row.GroupID, &row.ActorID, &row.Kind, &row.PreviousState,
				&row.State, &row.Reason, &row.Result, &row.PolicyMode, &row.IntervalMinutes, &row.PauseOnInvalid,
				&row.PolicyRevision, &row.CreatedAt)
			return row, err
		})
}

func readHealthPage[T any](ctx context.Context, db *sql.DB, f HealthPageFilter, from, columns, order string,
	args []any, scan func(*sql.Rows) (T, error),
) (_ []T, _ int64, retErr error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	var total int64
	if err := tx.QueryRowContext(ctx, "SELECT count(*) "+from, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	query := fmt.Sprintf("SELECT %s %s ORDER BY %s LIMIT $%d OFFSET $%d", columns, from, order, len(args)+1, len(args)+2)
	rows, err := tx.QueryContext(ctx, query, append(args, f.PageSize, (f.Page-1)*f.PageSize)...)
	if err != nil {
		return nil, 0, err
	}
	items, err := scanHealthRows(rows, scan)
	if err != nil {
		return nil, 0, err
	}
	return items, total, tx.Commit()
}

func scanHealthRows[T any](rows *sql.Rows, scan func(*sql.Rows) (T, error)) (_ []T, retErr error) {
	defer dbcleanup.Close(rows, &retErr)
	items := make([]T, 0)
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// Serializes policy and observation journal updates. The shared scheduler owns
// all scheduling leases and is called after this transaction commits.
func beginHealthMutation(ctx context.Context, db *sql.DB) (*sql.Tx, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(425314)`); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func (s *AccountOperationsService) SaveHealthPolicies(ctx context.Context, actorID int64, in HealthPolicyInput) (_ int, retErr error) {
	if actorID <= 0 || !in.valid() {
		return 0, errHealthInvalid
	}
	tx, err := beginHealthMutation(ctx, s.db)
	if err != nil {
		return 0, err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	table, column := "accounts", "account_id"
	if in.Scope == "group" {
		table, column = "groups", "group_id"
	}
	var enabled *bool
	if in.Mode != "inherit" {
		v := in.Mode == "on"
		enabled = &v
	}
	changed := 0
	now := time.Now().UTC()
	for _, target := range in.Targets {
		var current sql.NullBool
		var interval int
		var pause bool
		var revision int64
		err := tx.QueryRowContext(ctx, `
			SELECT p.enabled,COALESCE(p.interval_minutes,60),COALESCE(p.pause_on_invalid,false),COALESCE(p.revision,0)
			FROM `+table+` n LEFT JOIN sources_ops_health_policies p ON p.`+column+`=n.id
			WHERE n.id=$1 AND n.deleted_at IS NULL FOR SHARE OF n`, target.ID).
			Scan(&current, &interval, &pause, &revision)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, errHealthMissing
		}
		if err != nil {
			return 0, err
		}
		if revision != *target.Revision {
			return 0, errHealthRevision
		}
		if revision == 0 && enabled == nil {
			continue
		}
		if current.Valid == (enabled != nil) && (enabled == nil || (current.Bool == *enabled &&
			interval == in.IntervalMinutes && pause == in.PauseOnInvalid)) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO sources_ops_health_policies (`+column+`,enabled,interval_minutes,pause_on_invalid,updated_at)
			VALUES ($1,$2,$3,$4,$5) ON CONFLICT (`+column+`) DO UPDATE SET enabled=EXCLUDED.enabled,
				interval_minutes=EXCLUDED.interval_minutes,pause_on_invalid=EXCLUDED.pause_on_invalid,
				revision=sources_ops_health_policies.revision+1,updated_at=EXCLUDED.updated_at`,
			target.ID, enabled, in.IntervalMinutes, in.PauseOnInvalid, now); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO sources_ops_health_events (`+column+`,actor_id,kind,policy_mode,interval_minutes,pause_on_invalid,policy_revision,created_at)
			VALUES ($1,$2,'policy_changed',$3,$4,$5,$6,$7)`,
			target.ID, actorID, in.Mode, in.IntervalMinutes, in.PauseOnInvalid, revision+1, now); err != nil {
			return 0, err
		}
		changed++
	}
	return changed, tx.Commit()
}
