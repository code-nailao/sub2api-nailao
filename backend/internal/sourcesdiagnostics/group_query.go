package sourcesdiagnostics

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/lib/pq"
)

// Group filters use facts recorded at request time. Keep these windows inlined
// so the planner can use the group/time indexes and scoped identifier lookups.
const groupWindowsSQL = `
WITH usage_window AS NOT MATERIALIZED (
 SELECT id, created_at, api_key_id, account_id, group_id, request_id AS billing_id
 FROM usage_logs
 WHERE created_at BETWEEN now()-$1*interval '1 hour' AND now()
   AND ($2::bigint=0 OR account_id=$2)
),
error_window AS NOT MATERIALIZED (
 SELECT id, created_at, api_key_id, account_id, group_id, request_id AS gateway_id, client_request_id,
        COALESCE('client:'||NULLIF(client_request_id::text,''), 'local:'||NULLIF(request_id::text,'')) AS billing_id
 FROM ops_error_logs
 WHERE created_at BETWEEN now()-$1*interval '1 hour' AND now()
   AND ($2::bigint=0 OR account_id=$2)
),
timing_window AS NOT MATERIALIZED (
 SELECT id, created_at, api_key_id, account_id, request_id AS gateway_id, client_request_id,
        usage_request_id, upstream_request_id, slow, zero_output, ` + billingKeySQL + ` AS billing_id,
        (outcome IN ('failed','canceled','incomplete') OR status_code >= 400 OR
         attempts @? '$[*] ? (@.status_code >= 400 || @.outcome == "failed" ||
                             @.outcome == "canceled" || @.outcome == "incomplete")') AS has_error
 FROM ` + timingHistory + `
 WHERE created_at BETWEEN now()-$3*interval '1 hour' AND now()
   AND ($2::bigint=0 OR account_id=$2)
),
group_scopes AS (
 SELECT api_key_id, account_id, billing_id::text FROM usage_window WHERE group_id=$4
 UNION
 SELECT api_key_id, account_id, billing_id FROM error_window WHERE group_id=$4
) `

// Two rows from any source suffice to prove ambiguity. The fact lookups use
// the exact billing namespace and the same API key and account as the root.
const groupScopeSQL = `
CROSS JOIN LATERAL (
 SELECT (b.api_key_id>0 AND b.account_id>0
         AND b.billing_id COLLATE "C" ~ $8 AND b.billing_id COLLATE "C" !~ $9) IS TRUE AS valid
) scope`

const usageMatchSQL = `
CROSS JOIN LATERAL (
 SELECT count(*) AS n, max(id) AS id, max(created_at) AS created_at,
        max(group_id) FILTER (WHERE group_id>0) AS group_id
 FROM (
  SELECT u.id,u.created_at,u.group_id FROM usage_window u
  WHERE scope.valid AND u.billing_id=b.billing_id AND u.api_key_id=b.api_key_id AND u.account_id=b.account_id
  LIMIT 2
 ) matches
) u`

// Usage seeds are already unique by the request_id/API key composite index.
const usageSeedSQL = `
CROSS JOIN LATERAL (
 SELECT 1 AS n, b.id, b.created_at, CASE WHEN b.group_id>0 THEN b.group_id END AS group_id
) u`

const errorMatchSQL = `
CROSS JOIN LATERAL (
 SELECT count(*) AS n, max(id) AS id, max(gateway_id) AS gateway_id,
        max(group_id) FILTER (WHERE group_id>0) AS group_id
 FROM (
  SELECT e.id,e.gateway_id,e.group_id FROM error_window e
  WHERE scope.valid AND e.api_key_id=b.api_key_id AND e.account_id=b.account_id
    AND left(b.billing_id,7)='client:' AND e.client_request_id=substr(b.billing_id,8)
  UNION ALL
  SELECT e.id,e.gateway_id,e.group_id FROM error_window e
  WHERE scope.valid AND e.api_key_id=b.api_key_id AND e.account_id=b.account_id
    AND left(b.billing_id,6)='local:' AND e.gateway_id=substr(b.billing_id,7) AND NULLIF(e.client_request_id,'') IS NULL
  LIMIT 2
 ) matches
) e`

// The expression index is on the current ring only; this indexed ID condition
// also finds eligible observations in the legacy ring.
const timingScopeSQL = `t.billing_id=b.billing_id AND t.api_key_id=b.api_key_id AND t.account_id=b.account_id
    AND ARRAY[t.gateway_id,t.client_request_id,t.usage_request_id,t.upstream_request_id]::text[]
        && ARRAY[b.billing_id,substr(b.billing_id,strpos(b.billing_id,':')+1)]::text[]`

const timingMatchSQL = `
CROSS JOIN LATERAL (
 SELECT count(*) AS n, max(id) AS id, max(gateway_id) AS gateway_id,
        bool_or(has_error) AS has_error
 FROM (
  SELECT t.id,t.gateway_id,t.has_error FROM timing_window t
  WHERE scope.valid AND ` + timingScopeSQL + `
  LIMIT 2
 ) matches
) t`

const groupResolutionSQL = `
CROSS JOIN LATERAL (
 SELECT NOT scope.valid OR u.n>1 OR e.n>1 OR t.n>1 OR
        (NULLIF(t.gateway_id,'') <> NULLIF(e.gateway_id,'')) IS TRUE AS standalone
) resolution
`

const sparseTimingRoot = `(SELECT match.*
 FROM group_scopes b
 CROSS JOIN LATERAL (
  SELECT t.* FROM timing_window t
  WHERE b.api_key_id>0 AND b.account_id>0 AND ` + timingScopeSQL + `
  LIMIT 2
 ) match)`

const groupRootWindow = `
 AND b.created_at >= now()-$6*interval '1 second'
 AND b.created_at < now()-$7*interval '1 second'`

const groupPageFloor = `
 AND b.created_at >= COALESCE(
  (SELECT CASE WHEN count(*)=$5 THEN min(occurred_at) END FROM trace_page),
  now()-$6*interval '1 second')`

const usageViaError = "usageViaError"

func groupPageBranch(src string, f filter, sparse bool) string {
	root, condition := "", ""
	usageMatch := usageMatchSQL
	standaloneIDs := [3]string{"NULL", "NULL", "NULL"}
	order := ""
	switch src {
	case trace:
		root = "timing_window"
		if sparse {
			root = sparseTimingRoot
		}
		condition = "NOT resolution.standalone AND COALESCE(u.group_id,e.group_id)=$4"
		if f.zero {
			condition += " AND b.zero_output"
		}
		if f.slow {
			condition += " AND b.slow"
		}
		order = "b.created_at AS occurred_at, 2 AS source_rank, b.id AS row_id"
	case usage, usageViaError:
		root = "usage_window"
		usageMatch = usageSeedSQL
		condition = "b.group_id=$4 AND (resolution.standalone OR t.id IS NULL)"
		if src == usageViaError {
			condition = `(b.group_id IS NULL OR b.group_id<=0) AND
 EXISTS (SELECT 1 FROM error_window WHERE group_id=$4) AND
 NOT resolution.standalone AND t.id IS NULL AND e.group_id=$4`
		}
		standaloneIDs[1] = "b.id"
		order = "b.created_at AS occurred_at, 3 AS source_rank, b.id AS row_id"
	case ops:
		root = "error_window"
		condition = "b.group_id=$4 AND (resolution.standalone OR (t.id IS NULL AND u.id IS NULL))"
		standaloneIDs[2] = "b.id"
		order = "b.created_at AS occurred_at, 1 AS source_rank, b.id AS row_id"
		if sparse {
			// Resolve a small error group from the indexed fact rows, even
			// when a usage row with missing group metadata supplies the view.
			condition = "b.group_id=$4 AND (resolution.standalone OR (t.id IS NULL AND u.group_id IS NULL))"
			order = `CASE WHEN resolution.standalone THEN b.created_at ELSE COALESCE(u.created_at,b.created_at) END AS occurred_at,
 CASE WHEN NOT resolution.standalone AND u.id IS NOT NULL THEN 3 ELSE 1 END AS source_rank,
 CASE WHEN resolution.standalone THEN b.id ELSE COALESCE(u.id,b.id) END AS row_id`
		}
	}
	if f.errors {
		switch src {
		case trace:
			condition += " AND (e.id IS NOT NULL OR t.has_error IS TRUE)"
		case usage:
			condition += " AND EXISTS (SELECT 1 FROM error_window) AND NOT resolution.standalone AND e.id IS NOT NULL"
		}
	}
	if !sparse || src != ops {
		condition += groupRootWindow
	} else {
		// The entire history window is read in one pass for a small group.
		condition += " AND $6>$7"
	}
	if !sparse && src != trace {
		// A full timing branch makes older facts irrelevant to this page.
		// Retain ties so the normal source and ID order still applies.
		condition += groupPageFloor
	}
	return fmt.Sprintf(`(SELECT
 CASE WHEN resolution.standalone THEN %s ELSE t.id END AS trace_id,
 CASE WHEN resolution.standalone THEN %s ELSE u.id END AS usage_id,
 CASE WHEN resolution.standalone THEN %s ELSE e.id END AS error_id,
 %s
 FROM %s b
 %s
 WHERE %s
 ORDER BY occurred_at DESC, source_rank DESC, row_id DESC LIMIT $5)`,
		standaloneIDs[0], standaloneIDs[1], standaloneIDs[2], order, root,
		groupScopeSQL+usageMatch+errorMatchSQL+timingMatchSQL+groupResolutionSQL, condition)
}

type connectionIDs [3]int64

func (r *reader) groupPageQuery(sparse bool, lower, upper, limit int) (string, []any) {
	f := r.f
	traceBranch := groupPageBranch(trace, f, sparse)
	branches := []string{traceBranch}
	windows := groupWindowsSQL
	if !sparse {
		windows += ", trace_page AS MATERIALIZED " + traceBranch
		branches[0] = "SELECT * FROM trace_page"
	}
	if !f.sampled && !f.slow && !f.zero {
		branches = append(branches, groupPageBranch(usage, f, sparse), groupPageBranch(ops, f, sparse))
		if !sparse {
			branches = append(branches, groupPageBranch(usageViaError, f, false))
		}
	}
	// Each branch owns distinct connections. Apply the filters before taking
	// enough rows from each branch to sort and serve the requested page.
	query := windows + `
SELECT COALESCE(trace_id,0), COALESCE(usage_id,0), COALESCE(error_id,0)
FROM (` + strings.Join(branches, " UNION ALL ") + `) matches
ORDER BY occurred_at DESC, source_rank DESC, row_id DESC
LIMIT $5`
	validID, credential := timing.IDPatterns()
	return query, []any{f.hours, f.account, min(f.hours, r.retention), f.group,
		limit, lower, upper, validID, credential}
}

func (r *reader) scanGroupBand(ctx context.Context, sparse bool, lower, upper, limit int) ([]connectionIDs, error) {
	query, args := r.groupPageQuery(sparse, lower, upper, limit)
	rows, err := r.tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	selected := make([]connectionIDs, 0, limit)
	for rows.Next() {
		var ids connectionIDs
		if err := rows.Scan(&ids[0], &ids[1], &ids[2]); err != nil {
			return nil, err
		}
		selected = append(selected, ids)
	}
	return selected, rows.Err()
}

const sparseGroupLimit = 512

func (r *reader) countGroupFacts(ctx context.Context) (count int, err error) {
	f := r.f
	err = r.tx.QueryRowContext(ctx, `
SELECT (SELECT count(*) FROM (
 SELECT 1 FROM usage_logs WHERE group_id=$1 AND created_at BETWEEN now()-$2*interval '1 hour' AND now()
 AND ($3::bigint=0 OR account_id=$3) LIMIT $4) u)
+ (SELECT count(*) FROM (
 SELECT 1 FROM ops_error_logs WHERE group_id=$1 AND created_at BETWEEN now()-$2*interval '1 hour' AND now()
 AND ($3::bigint=0 OR account_id=$3) LIMIT $4) e)`, f.group, f.hours, f.account, sparseGroupLimit+1).Scan(&count)
	return count, err
}

func (r *reader) selectGroupPage(ctx context.Context) ([]connectionIDs, error) {
	f := r.f
	count, err := r.countGroupFacts(ctx)
	if err != nil || count == 0 {
		return nil, err
	}
	limit := f.page*f.size + 1
	offset := (f.page - 1) * f.size
	oldest := f.hours * 3600
	if count <= sparseGroupLimit {
		selected, err := r.scanGroupBand(ctx, true, oldest, -1, limit)
		return selected[min(offset, len(selected)):], err
	}

	// Complete each time band before moving older. The bounds apply to the
	// same observation that supplies the display timestamp. Related evidence
	// can come from anywhere in its normal retention window.
	selected := make([]connectionIDs, 0, limit)
	for upper, lower := -1, min(300, oldest); upper < oldest && len(selected) < limit; {
		rows, err := r.scanGroupBand(ctx, false, lower, upper, limit-len(selected))
		if err != nil {
			return nil, err
		}
		selected = append(selected, rows...)
		upper, lower = lower, min(3*lower, oldest)
	}
	return selected[min(offset, len(selected)):], nil
}

func (r *reader) groupPage(ctx context.Context) (page, error) {
	f := r.f
	p := page{Page: f.page, Size: f.size, Items: []item{}, Retention: r.retention}
	selected, err := r.selectGroupPage(ctx)
	if err != nil {
		return p, err
	}
	if len(selected) > f.size {
		p.More = f.page < maxPage
		p.Truncated = !p.More
		selected = selected[:f.size]
	}
	sources := [3]string{trace, usage, ops}
	// Read only the normal display projections for the IDs on the page.
	for i, source := range sources {
		ids := make([]int64, 0, len(selected))
		for _, id := range selected {
			if id[i] != 0 {
				ids = append(ids, id[i])
			}
		}
		if len(ids) > 0 {
			if err := r.scan(ctx, source, "id=ANY($4::bigint[])", pq.Array(ids), len(ids), true, ""); err != nil {
				return p, err
			}
		}
	}
	for _, id := range selected {
		g := group{records: make(map[string]*record, len(sources))}
		for i, source := range sources {
			if id[i] == 0 {
				continue
			}
			rec := r.rows[source[:1]+strconv.FormatInt(id[i], 10)]
			if rec == nil {
				return p, errors.New("group page record missing from snapshot")
			}
			g.records[source] = rec
		}
		p.Items = append(p.Items, g.view(false).item)
	}
	return p, nil
}
