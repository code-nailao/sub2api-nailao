package sourcesdiagnostics

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/lib/pq"
)

// The list needs only identity columns, including during conflict checks.
// Keep attempts and operational events inside PostgreSQL.
var usageIdentity = map[string]string{
	usage: "id, user_id, api_key_id, account_id, request_id AS usage_request_id",
	ops:   "id, user_id, api_key_id, account_id, request_id, client_request_id",
	trace: "id, api_key_id, account_id, request_id, client_request_id, usage_request_id, upstream_request_id",
}

// ResolveUsageLogID resolves one search term to all independently verified
// ledger rows. The list combines these with direct matches before pagination.
func (h *Handler) ResolveUsageLogID(ctx context.Context, f usagestats.UsageLogFilters) (usagestats.RequestAliases, error) {
	id := f.RequestLookup
	personal := f.PersonalRequestID != ""
	if personal {
		if f.UserID <= 0 || id != "" {
			return nil, errors.New("invalid personal lookup scope")
		}
		id = f.PersonalRequestID
	}
	if h == nil || h.db == nil || adminaccess.RestrictedFromContext(ctx) != nil ||
		timing.SafeID(id) == "" || strings.HasPrefix(id, "client:") || strings.HasPrefix(id, "local:") {
		return nil, nil
	}
	select {
	case h.queries <- struct{}{}:
		defer func() { <-h.queries }()
	default:
		return nil, errors.New("diagnostic lookup is busy")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	r := reader{tx: tx, f: filter{hours: historyHours}, rows: make(map[string]*record), retention: 24, usageLookup: true}
	if p := h.config.Load(); p != nil {
		r.retention = p.RetentionHours
	}
	digest := timing.ResultIDDigest(id)
	for _, src := range []string{trace, ops} {
		probeResult := src == trace && digest != ""
		query := usageSeedQuery(src, personal, probeResult)
		hours := historyHours
		if src == trace {
			hours = min(hours, r.retention)
		}
		args := []any{hours, f.UserID, f.APIKeyID, pq.Array([]string{id}), maxCandidates + 1}
		if probeResult {
			// Never include a digest in the ordinary correlation-ID array.
			args = append(args, digest)
		}
		if err := r.scanRecords(ctx, src, query, args, maxCandidates, true, false); err != nil {
			return nil, err
		}
		if r.truncated || len(r.rows) > maxCandidates {
			return nil, usagestats.ErrRequestTooBroad
		}
	}
	r.filterUsageSeeds(f.AccountID)
	if err := r.expandScoped(ctx); err != nil {
		return nil, err
	}
	if r.incompleteExpansion {
		return nil, errors.New("incomplete diagnostic lookup")
	}
	r.filterUsageSeeds(f.AccountID)
	matches := make(usagestats.RequestAliases)
	for s, g := range r.correlatedGroups() {
		row := g.records[usage]
		if s.standalone != "" || g.ambiguous || row == nil || row.ID <= 0 || row.UserID <= 0 ||
			f.UserID > 0 && row.UserID != f.UserID || f.APIKeyID > 0 && row.APIKeyID != f.APIKeyID {
			continue
		}
		if source := g.usageMatch(row); source != "" {
			matches[row.ID] = source
		}
	}
	return matches, tx.Commit()
}

// A billing ID is unique per key. Two matching observations that claim
// different final accounts for that identity contradict one another,
// even if the caller filters down to one account. Check before filtering.
func (r *reader) filterUsageSeeds(accountID int64) {
	accounts := make(map[scope]int64)
	for _, seed := range r.rows {
		s := seed.scope()
		billing := scope{key: s.key, id: s.id}
		if prev, found := accounts[billing]; found && prev != s.account {
			accounts[billing] = 0
		} else {
			accounts[billing] = s.account
		}
	}
	for key, seed := range r.rows {
		s := seed.scope()
		if s.standalone != "" || accounts[scope{key: s.key, id: s.id}] == 0 || accountID > 0 && s.account != accountID {
			delete(r.rows, key)
		}
	}
}

// A repeated source or contradictory gateway IDs already make a group
// ambiguous. Also reject inconsistent owners and conflicting billing evidence.
func (g group) usageMatch(row *record) string {
	var match string
	namespace, raw, qualified := strings.Cut(row.UsageRequestID, ":")
	for _, source := range []string{trace, ops} {
		v := g.records[source]
		if v == nil {
			continue
		}
		if v.UserID != 0 && v.UserID != row.UserID {
			return ""
		}
		if qualified {
			switch namespace {
			case "client":
				if raw == "" || v.ClientRequestID != "" && v.ClientRequestID != raw {
					return ""
				}
			case "local":
				if raw == "" || v.ClientRequestID != "" || v.RequestID != "" && v.RequestID != raw {
					return ""
				}
			}
		}
		if v.seed && match == "" {
			match = v.Match
		}
	}
	return match
}

const usageTerm = "($4::text[])[1]"
const usageWindow = " WHERE created_at BETWEEN now()-$1*interval '1 hour' AND now()"

// Match only a typed digest from the verified final attempt. Neither legacy
// plaintext fields nor the client-supplied text are used as digest values.
const finalResultMatch = `CASE
 WHEN result->'message_id_digest'=to_jsonb($6::text)
      AND result->>'message_id_digest' ~ '^m1[$][0-9a-f]{64}$' THEN 'message'
 WHEN result->'response_id_digest'=to_jsonb($6::text) THEN 'response'
 END`

// Top-level IDs use the existing GIN and equality indexes. The unindexed
// JSON probes use the same small, recent windows as the connection reader.
// Limit by time order *before* inspecting JSON, never filter events over history.
func usageSeedQuery(src string, personal, probeResult bool) string {
	fields := usageIdentity[src]
	direct := "request_id=" + usageTerm + " OR client_request_id=" + usageTerm
	match := "CASE WHEN client_request_id=" + usageTerm + " THEN 'client' WHEN request_id=" + usageTerm + " THEN 'gateway'"
	billing := "COALESCE('client:'||NULLIF(client_request_id::text,''),'local:'||NULLIF(request_id::text,''))"
	if src == trace {
		billing = billingKeySQL
		direct = timingLookup
		if !personal {
			match += " WHEN upstream_request_id=" + usageTerm + " THEN 'diagnostic'"
		}
	}
	window := " FROM " + tables[src] + usageWindow
	project := "SELECT " + fields + ", " + billing + " AS billing_id, "
	hits := project + match + " END AS match" + window + " AND (" + direct + ")"
	if src == trace && probeResult {
		hits += " UNION ALL " + project + finalResultMatch +
			" FROM (SELECT " + fields + ", attempt_count, attempts, status_code, outcome" + window +
			` ORDER BY created_at DESC,id DESC LIMIT 256) recent
 CROSS JOIN LATERAL (SELECT attempts->-1 AS result) final
 WHERE NULLIF(usage_request_id,'') IS NOT NULL AND attempt_count>0
   AND status_code BETWEEN 200 AND 299 AND outcome='completed'
   AND result->>'outcome'='completed' AND result->>'status_code' ~ '^2[0-9]{2}$'
   AND result->>'response_id_digest' ~ '^r1[$][0-9a-f]{64}$'
   AND result->'index'=to_jsonb(attempt_count)
   AND result->'account_id'=to_jsonb(account_id)
   AND NOT (attempts - (-1)) @> jsonb_build_array(jsonb_build_object('index',attempt_count))`
	}
	if !personal {
		events, retry, evidence := "upstream_errors AS events", "", ""
		if src == trace {
			events, retry = "attempts AS events, attempt_count", " AND attempt_count>1"
			evidence = ` AND upstream_request_id IS DISTINCT FROM ($4::text[])[1]
 AND (events->-1->'index' IS DISTINCT FROM to_jsonb(attempt_count)
      OR events->-1->'account_id'=to_jsonb(account_id))`
		}
		hits += " UNION ALL " + project + "'attempt' FROM (SELECT " + fields + ", " + events +
			window + retry + " ORDER BY created_at DESC,id DESC LIMIT 256) recent" +
			" WHERE events @> jsonb_build_array(jsonb_build_object('upstream_request_id'," + usageTerm + "))" + evidence
	}
	return "SELECT row_to_json(h) FROM (" + hits + `) h
 WHERE h.match IS NOT NULL AND h.api_key_id>0 AND h.account_id>0
 AND ($3::bigint=0 OR h.api_key_id=$3)
 AND ($2::bigint=0 OR EXISTS (
     SELECT 1 FROM usage_logs u
     WHERE u.user_id=$2 AND u.api_key_id=h.api_key_id
       AND u.request_id=h.billing_id
 )) LIMIT $5`
}
