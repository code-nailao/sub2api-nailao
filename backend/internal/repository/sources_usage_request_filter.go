package repository

import (
	"context"
	"database/sql"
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
func appendUsageExact(ctx context.Context, conditions []string, args []any, f UsageLogFilters) ([]string, []any, string) {
	var messageMatch string
	lookup := f.RequestLookup
	personal := f.PersonalRequestID != ""
	if personal {
		if f.UserID <= 0 || lookup != "" {
			return append(conditions, "FALSE"), args, ""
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
		digest := f.MessageDigest(ctx)
		if len(f.RequestAliases) > 0 {
			ids := slices.Sorted(maps.Keys(f.RequestAliases))
			clause := fmt.Sprintf("id = ANY($%d)", len(args)+1)
			args = append(args, pq.Array(ids))
			if digest != "" {
				// Only legacy rows with no decision may use diagnostic message
				// aliases. A new writer's NULL is final, even on a lost claim.
				var legacy []int64
				for _, id := range ids {
					if f.RequestAliases[id] == "message" {
						legacy = append(legacy, id)
					}
				}
				if len(legacy) > 0 {
					clause = fmt.Sprintf("(%s AND ((message_digest_checked IS NULL AND message_id_digest IS NULL) OR id <> ALL($%d)))", clause, len(args)+1)
					args = append(args, pq.Array(legacy))
				}
			}
			matches = append(matches, clause)
		}
		if digest != "" {
			match := fmt.Sprintf("message_id_digest = $%d", len(args)+1)
			matches = append(matches, match)
			messageMatch = ", COALESCE(" + match + ", false) AS verified_message"
			args = append(args, digest)
		}
	}
	if len(matches) == 1 {
		return append(conditions, matches[0]), args, ""
	}
	return append(conditions, "("+strings.Join(matches, " OR ")+")"), args, messageMatch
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

const usageProbeRows = 8

func usageProbeSQL(where, messageMatch, order string) string {
	return fmt.Sprintf("SELECT * FROM (SELECT %s FROM usage_logs %s LIMIT %d) AS probe ORDER BY %s",
		usageLogSelectColumns+messageMatch, where, usageProbeRows+1, order)
}

func (r *usageLogRepository) listUsageRequestMatches(ctx context.Context, where string, args []any, params pagination.PaginationParams, filters UsageLogFilters, messageMatch string) ([]service.UsageLog, *pagination.PaginationResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	// Apply all authorization and selection predicates before any limit.
	// Only complete bounded sets can supply an export revision.
	const maxMatches = 1000
	order := usageLogOrderBy(params)

	// Small pages get evidence and details in one query. One extra row
	// distinguishes a complete result from an unordered sample. Overflow
	// and narrow pages use the ID-first path under the same deadline.
	if params.Page == 1 && params.Limit() >= usageProbeRows && filters.RequestMatch != nil && !filters.RequestMatch.Incomplete &&
		filters.RequestPrefix == "" && (filters.RequestLookup != "" || filters.PersonalRequestID != "") {
		probe := usageProbeSQL(where, messageMatch, order)
		logs, verified, err := r.readUsageMatchPage(ctx, probe, args, usageProbeRows, messageMatch != "")
		if err != nil {
			return nil, nil, err
		}
		if logs != nil {
			complete := make([]int64, len(logs))
			for i := range logs {
				complete[i] = logs[i].ID
			}
			markVerifiedMessages(filters, verified)
			filters.SealRequestMatches(complete)
			return logs, paginationResultFromTotal(int64(len(complete)), params), nil
		}
	}

	query := fmt.Sprintf("SELECT ARRAY(SELECT id FROM (SELECT id, created_at, model, requested_model FROM usage_logs %s LIMIT %d) AS matched ORDER BY %s)", where, maxMatches+1, order)
	var ids pq.Int64Array
	var verified pq.Int64Array
	targets := []any{&ids}
	if messageMatch != "" {
		// Keep the bound ahead of the sort. Both arrays come from the same
		// candidate snapshot so an off-page hit can also suppress diagnostics.
		query = fmt.Sprintf(`WITH matched AS MATERIALIZED (
            SELECT id, created_at, model, requested_model%s FROM usage_logs %s LIMIT %d
        ) SELECT ARRAY(SELECT id FROM matched ORDER BY %s),
                 ARRAY(SELECT id FROM matched WHERE verified_message)`, messageMatch, where, maxMatches+1, order)
		targets = append(targets, &verified)
	}
	if err := scanSingleRow(ctx, r.sql, query, args, targets...); err != nil {
		return nil, nil, err
	}
	if len(ids) > maxMatches {
		if filters.RequestLookup != "" && filters.RequestMatch != nil {
			// Large administrative lookups retain their original fast paging.
			// Without a bounded snapshot the client cannot safely export them.
			filters.RequestMatch.Incomplete = true
			from := "(SELECT * FROM usage_logs " + where + " OFFSET 0) AS matched"
			if messageMatch != "" {
				query := fmt.Sprintf("SELECT %s%s FROM %s ORDER BY %s LIMIT $%d OFFSET $%d", usageLogSelectColumns, messageMatch, from, order, len(args)+1, len(args)+2)
				logs, hits, err := r.readUsageMatchPage(ctx, query, append(args, params.Limit()+1, params.Offset()), 0, true)
				if err != nil {
					return nil, nil, err
				}
				markVerifiedMessages(filters, hits)
				logs, page := trimUsageLogLookahead(logs, params)
				return logs, page, nil
			}
			return r.listUsageLogsWithFastPagination(ctx, from, args, params)
		}
		return nil, nil, usagestats.ErrRequestTooBroad
	}

	markVerifiedMessages(filters, verified)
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

func markVerifiedMessages(f UsageLogFilters, ids []int64) {
	if f.RequestAliases != nil {
		for _, id := range ids {
			f.RequestAliases[id] = "message"
		}
	}
}

// A request-specific projection avoids loading digests during ordinary
// browsing, hydration, statistics or serialization.
type usageMessageScanner struct {
	*sql.Rows
	verified bool
}

func (s *usageMessageScanner) Scan(dst ...any) error {
	return s.Rows.Scan(append(dst, &s.verified)...)
}

// A nil probe asks for ID-first pagination. Never decode a damaged lookahead
// or carry a discarded probe's evidence into the authoritative result.
func (r *usageLogRepository) readUsageMatchPage(ctx context.Context, query string, args []any, probe int, messages bool) (logs []service.UsageLog, verified []int64, err error) {
	rows, err := r.queryUsageMatchPage(ctx, query, args, probe)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if closeErr := rows.Close(); err == nil && closeErr != nil {
			logs, verified, err = nil, nil, closeErr
		}
	}()
	logs = make([]service.UsageLog, 0, 1)
	scanner := &usageMessageScanner{Rows: rows}
	for rows.Next() {
		if probe > 0 && len(logs) == probe {
			return nil, nil, nil
		}
		var row *service.UsageLog
		var scanErr error
		if messages {
			row, scanErr = scanUsageLog(scanner)
		} else {
			row, scanErr = scanUsageLog(rows)
		}
		if scanErr != nil {
			if probe > 0 {
				return nil, nil, rows.Err()
			}
			return nil, nil, scanErr
		}
		if scanner.verified {
			verified = append(verified, row.ID)
		}
		logs = append(logs, *row)
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	return logs, verified, nil
}
