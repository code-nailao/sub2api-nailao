package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	apperrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

func usageBillingIDs(id string) []string {
	if strings.HasPrefix(id, "client:") || strings.HasPrefix(id, "local:") {
		return []string{id}
	}
	return []string{id, "client:" + id, "local:" + id}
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

func (r *usageLogRepository) listUsageRequestMatches(ctx context.Context, where string, args []any, params pagination.PaginationParams) ([]service.UsageLog, *pagination.PaginationResult, error) {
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
		return nil, nil, apperrors.BadRequest("USAGE_REQUEST_TOO_BROAD", "Too many matches. Narrow the request ID or date range.")
	}

	page := paginationResultFromTotal(int64(len(ids)), params)
	selected := paginateSlice(ids, params)
	if len(selected) == 0 {
		return []service.UsageLog{}, page, nil
	}
	query = fmt.Sprintf("SELECT %s FROM usage_logs %s AND id = ANY($%d) ORDER BY %s", usageLogSelectColumns, where, len(args)+1, order)
	logs, err := r.queryUsageLogs(ctx, query, append(args, pq.Array(selected))...)
	return logs, page, err
}
