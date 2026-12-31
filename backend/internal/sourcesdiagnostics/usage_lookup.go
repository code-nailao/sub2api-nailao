package sourcesdiagnostics

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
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
	if adminaccess.RestrictedFromContext(ctx) != nil ||
		timing.SafeID(id) == "" || strings.HasPrefix(id, "client:") || strings.HasPrefix(id, "local:") {
		return nil, nil
	}
	if h == nil || h.db == nil {
		return nil, errors.New("diagnostic lookup unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if h.lookups != nil {
		if err := h.lookups.acquire(ctx); err != nil {
			return nil, err
		}
		defer h.lookups.release()
	} else {
		// A reduced diagnostic handler may expose only its original read budget.
		select {
		case h.queries <- struct{}{}:
			defer func() { <-h.queries }()
		default:
			return nil, errLookupBusy
		}
	}
	retention := 24
	if p := h.config.Load(); p != nil {
		retention = p.RetentionHours
	}
	digest := timing.ResultIDDigest(id)
	args := []any{min(historyHours, retention), f.UserID, f.APIKeyID, pq.Array([]string{id}), maxCandidates + 1}
	if digest != "" {
		args = append(args, digest)
	}
	args = append(args, f.AccountID)
	// All seed and expansion reads share one PostgreSQL statement snapshot
	// and clock. A query, scan, cancellation or close error invalidates it.
	shape := usageLookupShape{personal, digest != ""}
	r := reader{rows: make(map[string]*record)}
	if err := r.readUsageEvidence(ctx, h, shape, args, f.AccountID); err != nil {
		return nil, err
	}
	matches := make(usagestats.RequestAliases)
	for s, g := range r.correlatedGroups() {
		row := g.records[usage]
		if !g.seed || s.standalone != "" || g.ambiguous || row == nil || row.ID <= 0 || row.UserID <= 0 ||
			f.UserID > 0 && row.UserID != f.UserID || f.APIKeyID > 0 && row.APIKeyID != f.APIKeyID {
			continue
		}
		if source := g.usageMatch(row); source != "" {
			matches[row.ID] = source
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return matches, nil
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
// A diagnostic message requires both a legacy sample and a legacy usage
// row. A newer duplicate can be the only sample for an older billing ID.
// Only an absent writer marker counts as legacy, regardless of its value.
// Response, gateway and attempt aliases retain their original semantics.
// Limit by time order *before* inspecting JSON, never filter events over history.
func usageSeedQuery(src string, personal, probeResult bool) string {
	return usageSeedRows(src, personal, probeResult, usageWindow)
}

func usageSeedRows(src string, personal, probeResult bool, bound string) string {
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
	window := " FROM " + tables[src] + bound
	project := "SELECT " + fields + ", " + billing + " AS billing_id, "
	hits := project + match + " END AS match" + window + " AND (" + direct + ")"
	if src == trace {
		// Probe the identifier index before applying the retention window. With
		// a parameterized cutoff the planner can otherwise intersect it with
		// almost every timestamp in the active ring, even for a single ID.
		hits = project + match + " END AS match FROM (SELECT " + fields +
			", created_at FROM " + tables[src] + " WHERE " + direct +
			" AND created_at BETWEEN now()-" + strconv.Itoa(historyHours) + "*interval '1 hour' AND now() OFFSET 0) by_identifier" + bound
	}
	if src == trace && probeResult {
		hits += " UNION ALL " + project + finalResultMatch +
			" FROM (SELECT " + fields + ", attempt_count, attempts, status_code, outcome" + window +
			` ORDER BY created_at DESC,id DESC LIMIT 256) recent
 CROSS JOIN LATERAL (SELECT attempts->-1 AS result) final
 WHERE CASE WHEN (result->>'response_id_digest'=$6::text OR
                  (result->>'message_id_digest'=$6::text AND NOT (result ? 'usage_msg_writer')))
 THEN NULLIF(usage_request_id,'') IS NOT NULL AND attempt_count>0
   AND status_code BETWEEN 200 AND 299 AND outcome='completed'
   AND result->>'outcome'='completed' AND result->>'status_code' ~ '^2[0-9]{2}$'
   AND result->>'response_id_digest' ~ '^r1[$][0-9a-f]{64}$'
   AND (result->>'response_id_digest'=$6::text OR EXISTS (
       SELECT 1 FROM usage_logs legacy
       WHERE legacy.api_key_id=recent.api_key_id AND legacy.account_id=recent.account_id
         AND legacy.request_id=recent.usage_request_id
         AND legacy.message_digest_checked IS NULL AND legacy.message_id_digest IS NULL
   ))
   AND result->'index'=to_jsonb(attempt_count)
   AND result->'account_id'=to_jsonb(account_id)
   AND NOT (attempts - (-1)) @> jsonb_build_array(jsonb_build_object('index',attempt_count)) ELSE false END`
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
			" WHERE events @> (SELECT jsonb_build_array(jsonb_build_object('upstream_request_id'," + usageTerm + ")))" + evidence
	}
	// A typed projection avoids row_to_json and decoding a full timing record.
	// Upstream IDs, attempts and operational event data never leave the SQL probe.
	kind, owner, usageID := "'error'::text", "h.user_id", "NULL::text"
	if src == trace {
		kind, owner, usageID = "'timing'::text", "NULL::bigint", "h.usage_request_id::text"
	}
	return "SELECT " + kind + " AS src, h.id, " + owner + ` AS user_id, h.api_key_id, h.account_id,
 h.request_id::text AS request_id, h.client_request_id::text AS client_request_id, ` +
		usageID + " AS usage_request_id, h.match, h.billing_id FROM (" + hits + `) h
 WHERE h.match IS NOT NULL AND h.api_key_id>0 AND h.account_id>0
 AND ($3::bigint=0 OR h.api_key_id=$3)
 AND ($2::bigint=0 OR EXISTS (
     SELECT 1 FROM usage_logs u
     WHERE u.user_id=$2 AND u.api_key_id=h.api_key_id
       AND u.request_id=h.billing_id
 )) LIMIT $5`
}

// All four shapes contain only fixed SQL fragments. Values, including the
// search term, typed digest and scope, are always supplied as parameters.
type usageLookupShape struct {
	personal, result bool
}

var usageLookupStatements = func() map[usageLookupShape]string {
	queries := make(map[usageLookupShape]string, 4)
	for _, personal := range []bool{false, true} {
		for _, result := range []bool{false, true} {
			queries[usageLookupShape{personal, result}] = usageEvidenceSQL(personal, result)
		}
	}
	return queries
}()

// A raw hit counts against its own source limit even if the same observation
// also appears in the retry window. The combined limit counts unique rows.
// Direct evidence precedes result digests, which precede nested attempts.
func seedPriority(match string) int {
	switch match {
	case "client", "gateway", "diagnostic":
		return 3
	case "message", "response":
		return 2
	case "attempt":
		return 1
	default:
		return 0
	}
}

func (r *reader) readUsageEvidence(ctx context.Context, h *Handler, shape usageLookupShape, args []any, accountID int64) (err error) {
	var rows *sql.Rows
	if h.lookups != nil {
		rows, err = h.lookups.query(ctx, h.db, shape, args...)
	} else {
		rows, err = h.db.QueryContext(ctx, usageLookupStatements[shape], args...)
	}
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := rows.Close(); err == nil {
			err = closeErr
		}
	}()

	// Do not depend on the executor visiting UNION ALL branches in order.
	// Keep expanded witnesses separate until the original seed checks pass.
	var expanded []*record
	counts := map[string]int{}
	for rows.Next() {
		rec := &record{}
		var owner, account sql.NullInt64
		var gateway, client, billing sql.NullString
		if err := rows.Scan(&rec.seed, &rec.source, &rec.ID, &owner, &rec.APIKeyID, &account,
			&gateway, &client, &billing, &rec.Match); err != nil {
			return err
		}
		rec.UserID, rec.AccountID = owner.Int64, account.Int64
		rec.RequestID, rec.ClientRequestID, rec.UsageRequestID = gateway.String, client.String, billing.String
		if !rec.seed {
			if rec.source != usage && rec.source != trace && rec.source != ops {
				return errors.New("unknown diagnostic source")
			}
			expanded = append(expanded, rec)
			continue
		}
		if (rec.source != trace && rec.source != ops) || seedPriority(rec.Match) == 0 {
			return errors.New("invalid diagnostic seed")
		}
		counts[rec.source]++
		key := rec.key()
		if old := r.rows[key]; old == nil || seedPriority(rec.Match) > seedPriority(old.Match) {
			r.rows[key] = rec
		}
		if counts[rec.source] > maxCandidates || len(r.rows) > maxCandidates {
			return usagestats.ErrRequestTooBroad
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r.filterUsageSeeds(accountID)
	for _, rec := range expanded {
		key := rec.key()
		if r.rows[key] == nil {
			r.rows[key] = rec
		}
	}
	r.filterUsageSeeds(accountID)
	return nil
}

// Keep the exact key + account check on usage. Timing/error probes are
// deliberately NOT constrained by account (or caller visibility filters):
// competing final accounts must invalidate the proposed association.
// LIMIT 2 belongs to each source and each full billing/key scope, never to
// the combined candidate list. Use distinct indexed client and local probes.
func usageEvidenceSQL(personal, result bool) string {
	history := " WHERE created_at BETWEEN now()-" + strconv.Itoa(historyHours) + "*interval '1 hour' AND now()"
	account := "$6"
	if result {
		account = "$7"
	}
	return `WITH seeds AS MATERIALIZED (
 (` + usageSeedQuery(trace, personal, result) + `)
 UNION ALL
 (` + usageSeedRows(ops, personal, false, history) + `)
), wanted AS MATERIALIZED (
 SELECT api_key_id AS key_id, billing_id, MIN(account_id) AS account
 FROM seeds
 WHERE octet_length(billing_id) BETWEEN 1 AND 128
 GROUP BY api_key_id, billing_id
 HAVING MIN(account_id)=MAX(account_id)
    AND (` + account + `::bigint=0 OR MIN(account_id)=` + account + `)
)
SELECT true, src, id, user_id, api_key_id, account_id,
       request_id, client_request_id, usage_request_id, match
FROM seeds
UNION ALL
SELECT false, proof.*, ''::text
FROM wanted w
CROSS JOIN LATERAL (
 (SELECT 'usage'::text, id, user_id, api_key_id, account_id,
         NULL::text, NULL::text, request_id::text
  FROM usage_logs` + history + `
    AND request_id=w.billing_id AND api_key_id=w.key_id AND account_id=w.account
  LIMIT 2)
 UNION ALL
 (SELECT 'timing'::text, id, NULL::bigint, api_key_id, account_id,
         request_id::text, client_request_id::text, usage_request_id::text
  FROM ` + timingHistory + usageWindow + `
    AND api_key_id=w.key_id AND ` + billingKeySQL + `=w.billing_id
    AND ARRAY[request_id,client_request_id,usage_request_id,upstream_request_id]::text[]
        && ARRAY[w.billing_id,substr(w.billing_id,strpos(w.billing_id,':')+1)]::text[]
  LIMIT 2)
 UNION ALL
 (SELECT 'error'::text, id, user_id, api_key_id, account_id,
         request_id::text, client_request_id::text, NULL::text
  FROM ops_error_logs` + history + `
    AND left(w.billing_id,7)='client:' AND length(w.billing_id)>7
    AND client_request_id=substr(w.billing_id,8) AND api_key_id=w.key_id
  LIMIT 2)
 UNION ALL
 (SELECT 'error'::text, id, user_id, api_key_id, account_id,
         request_id::text, client_request_id::text, NULL::text
  FROM ops_error_logs` + history + `
    AND left(w.billing_id,6)='local:' AND length(w.billing_id)>6
    AND request_id=substr(w.billing_id,7) AND NULLIF(client_request_id,'') IS NULL
    AND api_key_id=w.key_id
  LIMIT 2)
) AS proof`
}
