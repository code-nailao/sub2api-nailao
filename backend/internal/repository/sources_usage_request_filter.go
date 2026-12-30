package repository

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

func usageBillingIDs(id string) []string {
	if strings.HasPrefix(id, "client:") || strings.HasPrefix(id, "local:") {
		return []string{id}
	}
	return []string{id, "client:" + id, "local:" + id}
}

// Combine the indexed alternatives inside a single predicate. All ownership,
// date, model, row and key constraints must remain outside the OR, on both
// the candidate query and the page read. A reused ID never collapses two rows.
func appendUsageExact(ctx context.Context, conditions []string, args []any, f UsageLogFilters) ([]string, []any) {
	lookup := f.RequestLookup
	personal := f.PersonalRequestID != ""
	if personal {
		if f.UserID <= 0 || lookup != "" {
			return append(conditions, "FALSE"), args
		}
		lookup = f.PersonalRequestID
	}
	matches := []string{fmt.Sprintf("request_id = ANY($%d)", len(args)+1)}
	args = append(args, pq.Array(usageBillingIDs(lookup)))
	if adminaccess.RestrictedFromContext(ctx) == nil {
		if !personal {
			matches = append(matches, fmt.Sprintf("upstream_request_id = $%d", len(args)+1))
			args = append(args, lookup)
		}
		if len(f.RequestAliases) > 0 {
			matches = append(matches, fmt.Sprintf("id = ANY($%d)", len(args)+1))
			args = append(args, pq.Array(slices.Sorted(maps.Keys(f.RequestAliases))))
		}
	}
	if len(matches) == 1 {
		return append(conditions, matches[0]), args
	}
	return append(conditions, "("+strings.Join(matches, " OR ")+")"), args
}

func appendUsagePrefix(conditions []string, args []any, prefix string) ([]string, []any) {
	var ranges []string
	for _, lower := range usageBillingIDs(prefix) {
		// SafeID accepts only ASCII up to 'z'. Incrementing the last byte
		// gives an exclusive C-collation bound. '_' is literal, even with
		// prepared statements, and no LIKE wildcards enter the query.
		upper := []byte(lower)
		upper[len(upper)-1]++
		ranges = append(ranges, fmt.Sprintf(`(request_id COLLATE "C" >= $%d AND request_id COLLATE "C" < $%d)`, len(args)+1, len(args)+2))
		args = append(args, lower, string(upper))
	}
	return append(conditions, "("+strings.Join(ranges, " OR ")+")"), args
}

func (r *usageLogRepository) listUsageRequestMatches(ctx context.Context, where string, args []any, params pagination.PaginationParams, filters UsageLogFilters) ([]service.UsageLog, *pagination.PaginationResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	// Bound the candidate set before sorting. Reject overflow instead of
	// paging or exporting an arbitrary subset. Fetch wide rows only for this
	// page, rechecking the original scope including the authenticated user.
	const maxMatches = 1000
	order := usageLogOrderBy(params)
	query := fmt.Sprintf("SELECT ARRAY(SELECT id FROM (SELECT id, created_at, model, requested_model FROM usage_logs %s LIMIT %d) AS matched ORDER BY %s)", where, maxMatches+1, order)
	var ids pq.Int64Array
	if err := scanSingleRow(ctx, r.sql, query, args, &ids); err != nil {
		return nil, nil, err
	}
	if len(ids) > maxMatches {
		if filters.RequestLookup != "" && filters.RequestMatch != nil {
			// Large administrative lookups retain their original fast paging.
			// Without a bounded snapshot the client cannot safely export them.
			filters.RequestMatch.Incomplete = true
			return r.listUsageLogsWithFastPagination(ctx, "(SELECT * FROM usage_logs "+where+" OFFSET 0) AS matched", args, params)
		}
		return nil, nil, usagestats.ErrRequestTooBroad
	}

	filters.SealRequestMatches(ids)
	page := paginationResultFromTotal(int64(len(ids)), params)
	selected := paginateSlice(ids, params)
	if filters.RequestLookup != "" && len(ids)-params.Offset() > params.Limit() {
		page = paginationResultFromTotal(int64(params.Offset()+params.Limit()+1), params)
		page.TotalIsLowerBound = true
	}
	if len(selected) == 0 {
		return []service.UsageLog{}, page, nil
	}
	query = fmt.Sprintf("SELECT %s FROM usage_logs %s AND id = ANY($%d) ORDER BY %s", usageLogSelectColumns, where, len(args)+1, order)
	logs, err := r.queryUsageLogs(ctx, query, append(args, pq.Array(selected))...)
	if err == nil && filters.RequestMatch != nil && len(logs) != len(selected) {
		filters.RequestMatch.Incomplete = true
		filters.RequestMatch.Revision = ""
	}
	return logs, page, err
}
