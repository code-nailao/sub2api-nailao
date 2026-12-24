package service

import (
	"context"
	"database/sql"
	"errors"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/lib/pq"
)

type AccountQualityVisibility struct {
	Revision                int64   `json:"revision"`
	ProbeExcludedGroupIDs   []int64 `json:"probe_excluded_group_ids"`
	MetricsExcludedGroupIDs []int64 `json:"metrics_excluded_group_ids"`
}

var errQualityVisibilityInvalid = infraerrors.BadRequest("QUALITY_VISIBILITY_INVALID", "Select valid groups for each exclusion list.")

func (s *AccountQualityService) Visibility(ctx context.Context) (*AccountQualityVisibility, error) {
	var v AccountQualityVisibility
	err := s.db.QueryRowContext(ctx, `SELECT revision, probe_excluded_group_ids, metrics_excluded_group_ids
		FROM sources_account_quality_visibility WHERE singleton`).
		Scan(&v.Revision, pq.Array(&v.ProbeExcludedGroupIDs), pq.Array(&v.MetricsExcludedGroupIDs))
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *AccountQualityService) SaveVisibility(ctx context.Context, in AccountQualityVisibility) (*AccountQualityVisibility, error) {
	probes := normalizeInt64IDs(in.ProbeExcludedGroupIDs)
	metrics := normalizeInt64IDs(in.MetricsExcludedGroupIDs)
	if in.Revision < 0 || in.ProbeExcludedGroupIDs == nil || in.MetricsExcludedGroupIDs == nil ||
		len(probes) != len(in.ProbeExcludedGroupIDs) || len(metrics) != len(in.MetricsExcludedGroupIDs) {
		return nil, errQualityVisibilityInvalid
	}
	// Check additions and compare the revision in the same statement. A
	// disabled or removed group may be retained only in its original column.
	err := s.db.QueryRowContext(ctx, `WITH additions(id) AS (
			(SELECT unnest($1::bigint[]) EXCEPT SELECT unnest(probe_excluded_group_ids) FROM sources_account_quality_visibility)
			UNION
			(SELECT unnest($2::bigint[]) EXCEPT SELECT unnest(metrics_excluded_group_ids) FROM sources_account_quality_visibility)
		)
		UPDATE sources_account_quality_visibility
		SET probe_excluded_group_ids=$1, metrics_excluded_group_ids=$2, revision=revision+1
		WHERE singleton AND revision=$3 AND NOT EXISTS (
			SELECT 1 FROM additions a LEFT JOIN groups g
				ON g.id=a.id AND g.platform='openai' AND g.status='active' AND g.deleted_at IS NULL
			WHERE g.id IS NULL
		) RETURNING revision`,
		pq.Array(probes), pq.Array(metrics), in.Revision).Scan(&in.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		current, err := s.Visibility(ctx)
		if err != nil {
			return nil, err
		}
		if current.Revision == in.Revision {
			return nil, errQualityVisibilityInvalid
		}
		return nil, errProbeConflict
	}
	if err != nil {
		return nil, err
	}
	in.ProbeExcludedGroupIDs, in.MetricsExcludedGroupIDs = probes, metrics
	return &in, nil
}

type AccountQualityExclusion struct {
	ProbeHidden   bool `json:"probe_hidden,omitempty"`
	MetricsHidden bool `json:"metrics_hidden,omitempty"`
}

var errProbeGroupExcluded = infraerrors.BadRequest("PROBE_GROUP_EXCLUDED", "Probes are excluded for this account by group settings.")

func checkProbeEnrollment(ctx context.Context, tx *sql.Tx, id int64) error {
	flags, err := ReadAccountQualityExclusions(ctx, tx, []int64{id})
	if err != nil {
		return err
	}
	if flags[id].ProbeHidden {
		return errProbeGroupExcluded
	}
	return nil
}

type qualityVisibilityReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// ReadAccountQualityExclusions returns only group-policy matches, keyed by account ID.
// Missing entries are visible. Callers must preserve access to active, paused,
// isolated and unresolved probes; this policy is not a schedule or a run gate.
// Pass the plan's write transaction to keep its policy stable through commit,
// or a *sql.DB for a read-only list snapshot.
func ReadAccountQualityExclusions(ctx context.Context, db qualityVisibilityReader, accountIDs []int64) (map[int64]AccountQualityExclusion, error) {
	out := make(map[int64]AccountQualityExclusion)
	if len(accountIDs) == 0 {
		return out, nil
	}
	policy := `SELECT probe_excluded_group_ids, metrics_excluded_group_ids
		FROM sources_account_quality_visibility WHERE singleton`
	if _, writing := db.(*sql.Tx); writing {
		policy += " FOR SHARE"
	}
	// Inner joins intentionally leave accounts without any effective group
	// out of the aggregate. Each column must match every remaining membership.
	rows, err := db.QueryContext(ctx, `WITH policy AS (`+policy+`)
		SELECT ag.account_id, bool_and(ag.group_id=ANY(p.probe_excluded_group_ids)),
			bool_and(ag.group_id=ANY(p.metrics_excluded_group_ids))
		FROM account_groups ag
		JOIN groups g ON g.id=ag.group_id AND g.platform='openai' AND g.status='active' AND g.deleted_at IS NULL
		JOIN accounts a ON a.id=ag.account_id AND a.platform='openai' AND a.deleted_at IS NULL
		CROSS JOIN policy p
		WHERE ag.account_id=ANY($1)
			AND (cardinality(p.probe_excluded_group_ids)>0 OR cardinality(p.metrics_excluded_group_ids)>0)
		GROUP BY ag.account_id`, pq.Array(accountIDs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var v AccountQualityExclusion
		if err := rows.Scan(&id, &v.ProbeHidden, &v.MetricsHidden); err != nil {
			return nil, err
		}
		if v.ProbeHidden || v.MetricsHidden {
			out[id] = v
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
