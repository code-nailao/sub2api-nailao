package sourcesdiagnostics

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/lib/pq"
)

// record is private to the reader. Never serialize it to an HTTP response.
type record struct {
	timing.Snapshot
	ID             int64      `json:"id"`
	GroupID        int64      `json:"group_id"`
	Reason         string     `json:"reason"`
	Slow           bool       `json:"slow"`
	CreatedAt      time.Time  `json:"created_at"`
	Model          string     `json:"model"`
	InputTokens    *int64     `json:"input_tokens"`
	OutputTokens   *int64     `json:"output_tokens"`
	BillingType    *string    `json:"billing_type"`
	ActualCost     *string    `json:"actual_cost"`
	Currency       *string    `json:"currency"`
	Phase          string     `json:"error_phase"`
	Kind           string     `json:"error_type"`
	UpstreamStatus int        `json:"upstream_status_code"`
	Events         []rawEvent `json:"events"`
	Match          string     `json:"match"`
	source         string
	seed           bool
}

type rawEvent struct {
	At       string `json:"at"`
	Account  string `json:"account"`
	Status   string `json:"status"`
	Upstream string `json:"upstream"`
	Kind     string `json:"kind"`
	Phase    string `json:"phase"`
}

const (
	usage = "usage"
	ops   = "error"
	trace = "timing"
)

// All projections and predicates are fixed program text. Never fetch full Ops
// JSON, message/detail, headers or request/response bodies into the application.
var projection = map[string]string{
	usage: `id, created_at, api_key_id, account_id, group_id, request_id AS usage_request_id,
 upstream_request_id, stream, model, input_tokens, output_tokens, first_token_ms,
 duration_ms AS total_ms, CASE billing_type WHEN 0 THEN 'balance' WHEN 1 THEN 'subscription' END AS billing_type,
 CASE WHEN actual_cost <> 'NaN' THEN actual_cost::text END AS actual_cost,
 CASE WHEN billing_snapshot->>'charge_kind' IN ('content_rejection','upstream_rejection')
      THEN 'CNY' ELSE 'USD' END AS currency`,
	ops: `id, created_at, api_key_id, account_id, group_id, request_id, client_request_id, stream,
 model, status_code, upstream_status_code, error_type, error_phase, duration_ms AS total_ms,
 auth_latency_ms AS auth_ms, routing_latency_ms AS routing_ms, upstream_latency_ms AS upstream_ms,
 response_latency_ms AS response_ms, time_to_first_token_ms AS first_token_ms`,
	trace: timingColumns + ", semantic_ms, reason, slow",
}

const timingColumns = `id, created_at, started_at, api_key_id, account_id, request_id, client_request_id,
 usage_request_id, upstream_request_id, stream, status_code, outcome, zero_output, read_body_ms,
 auth_ms, routing_ms, connect_ms, first_byte_ms, upstream_ms, first_token_ms, first_visible_ms,
 forward_ms, response_ms, total_ms, attempt_count, attempts`

// The shared sequence and fixed projection span rolling upgrades without
// assigning new meanings to historical TTFT values or changing the old ring.
const timingHistory = `(SELECT ` + timingColumns + `, NULL::int AS semantic_ms, NULL::varchar(16) AS reason, false AS slow
    FROM sources_request_timings WHERE created_at >= now()-interval '24 hours'
    UNION ALL SELECT ` + timingColumns + `, semantic_ms, reason, slow FROM sources_timing_samples) AS observations`

var tables = map[string]string{usage: "usage_logs", ops: "ops_error_logs", trace: timingHistory}

const eventProjection = `, (
  SELECT json_agg(json_build_object(
   'at',left(e->>'at_unix_ms',24), 'account',left(e->>'account_id',24),
   'status',left(e->>'upstream_status_code',4), 'upstream',left(e->>'upstream_request_id',129),
   'phase',left(e->>'stage',40), 'kind',left(e->>'kind',64)) ORDER BY ord)
  FROM (SELECT value AS e, ordinality AS ord FROM jsonb_array_elements(
    CASE WHEN jsonb_typeof(upstream_errors)='array' THEN upstream_errors ELSE '[]'::jsonb END
  ) WITH ORDINALITY LIMIT 32) events
 ) AS events`

type reader struct {
	tx                  *sql.Tx
	f                   filter
	rows                map[string]*record
	truncated           bool
	incompleteExpansion bool
	retention           int
	usageLookup         bool
}

type scopedIDs struct {
	keys, accounts []int64
	billingIDs     []string
}

func (b *scopedIDs) add(s scope, id string) {
	b.billingIDs = append(b.billingIDs, id)
	b.keys = append(b.keys, s.key)
	b.accounts = append(b.accounts, s.account)
}

func (r *record) key() string { return r.source[:1] + strconv.FormatInt(r.ID, 10) }

// The cap applies before expanding event arrays. All times in a read use the
// same database clock and the same repeatable-read snapshot.
func (r *reader) scan(ctx context.Context, src, predicate string, arg any, limit int, seed bool, nested string) (err error) {
	fields := projection[src]
	if r.usageLookup {
		fields = usageIdentity[src]
	} else if src == ops {
		if r.f.detail != "" {
			fields += eventProjection
		}
		fields += `,left(upstream_errors->-1->>'upstream_request_id',129) AS upstream_request_id`
	}
	hours := r.f.hours
	if src == trace {
		hours = min(hours, r.retention)
	}
	args := []any{hours, r.f.account, limit + 1}
	where := ` FROM ` + tables[src] + ` WHERE created_at >= now() - $1 * interval '1 hour' AND created_at <= now()
 AND ($2::bigint=0 OR account_id=$2) AND (` + predicate + `)`
	var sqlText string
	if lookup, ok := arg.(scopedIDs); ok {
		// Check just the selected scopes in one batch. Two records in a
		// single source are enough for the renderer to reject that merge.
		args = append(args, pq.Array(lookup.billingIDs), pq.Array(lookup.keys), pq.Array(lookup.accounts))
		accountBinding := " AND account_id=wanted.account"
		if r.usageLookup && src != usage {
			// Check the full billing/key identity for contradictory final
			// accounts, even when the second observation used another alias.
			accountBinding = ""
		}
		sqlText = `SELECT row_to_json(x)
FROM unnest($4::text[], $5::bigint[], $6::bigint[]) AS wanted(billing_id, key_id, account)
CROSS JOIN LATERAL (SELECT ` + fields + where +
			" AND api_key_id=wanted.key_id" + accountBinding + " LIMIT 2) x LIMIT $3"
	} else {
		order := "created_at DESC,id DESC"
		if arg != nil {
			args = append(args, arg)
			if src == trace {
				// The GIN match should run before walking the time order.
				order = "created_at DESC NULLS LAST,id DESC"
			}
		}
		where += " ORDER BY " + order + " LIMIT $3"
		sqlText = "SELECT row_to_json(x) FROM (SELECT " + fields + where + ") x"
	}
	if nested != "" {
		// No index on legacy nested JSON. Probe only recent candidates, in the
		// database. Return NULL for misses instead of materializing private events.
		column := "upstream_errors"
		if src == trace {
			column = "attempts"
		}
		args = append(args, nested)
		sqlText = `SELECT CASE WHEN x.matched THEN (to_jsonb(x)-'matched') END
       FROM (SELECT ` + fields + ", " + column + ` @> jsonb_build_array(jsonb_build_object('upstream_request_id',$4::text)) AS matched` + where + ") x"
	}
	return r.scanRecords(ctx, src, sqlText, args, limit, seed, nested != "")
}

func (r *reader) scanRecords(ctx context.Context, src, sqlText string, args []any, limit int, seed, nested bool) (err error) {
	rows, err := r.tx.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := rows.Close(); err == nil {
			err = closeErr
		}
	}()
	for n := 0; rows.Next(); n++ {
		if n == limit {
			if !seed {
				// The omitted row can be a duplicate in the same scope,
				// even when the rows occupying the limit use other keys.
				r.incompleteExpansion = true
			}
			// Normal paging needs only a look-ahead. Flag an incomplete
			// search when an actual hard limit, not just the page, is reached.
			if !seed || nested || limit == maxCandidates {
				r.truncated = true
			}
			break
		}
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		if raw == nil {
			continue
		}
		rec := &record{source: src, seed: seed}
		if err := json.Unmarshal(raw, rec); err != nil {
			return err
		}

		if old := r.rows[rec.key()]; old == nil || (!old.seed && seed) {
			r.rows[rec.key()] = rec
		}
	}
	return rows.Err()
}

const maxCandidates = 1000

const timingLookup = "ARRAY[request_id,client_request_id,usage_request_id,upstream_request_id]::text[] && $4::text[]"

// Correlating one usage page uses just the namespaced billing key, not a
// union of all four ID namespaces. Keep this expression identical to the
// sample billing-key index and the priority in billingID.
const billingKeySQL = `COALESCE(NULLIF(usage_request_id::text,''), 'client:'||NULLIF(client_request_id::text,''),
    'local:'||NULLIF(request_id::text,''))`

const billingLookup = billingKeySQL + "=ANY($4::text[])"

const errorPredicate = `(outcome IN ('failed','canceled','incomplete') OR status_code >= 400 OR attempt_count > 1)`

func (r *reader) seeds(ctx context.Context) error {
	f := r.f
	if f.detail != "" {
		id, _ := strconv.ParseInt(f.detail[1:], 10, 64)
		src := map[byte]string{'t': trace, 'u': usage, 'e': ops}[f.detail[0]]
		return r.scan(ctx, src, "id=$4", id, 1, true, "")
	}
	limit := min(maxCandidates, max(32, f.page*f.size+1))
	search := f.request
	if search == "" {
		search = f.upstream
	}
	if f.group > 0 && search != "" {
		// Filter exact-search results after scoped expansion, before slicing a page.
		limit = maxCandidates
	}
	for _, src := range []string{trace, usage, ops} {
		if search != "" {
			if err := r.search(ctx, src, search, limit); err != nil {
				return err
			}
			continue
		}
		if (f.zero || f.slow || f.sampled) && src != trace || f.errors && src == usage {
			continue
		}
		pred := "true"
		if src == trace {
			if f.zero {
				pred += " AND zero_output"
			}
			if f.slow {
				pred += " AND slow"
			}
			if f.errors {
				pred += " AND " + errorPredicate
			}
		}
		if err := r.scan(ctx, src, pred, nil, limit, true, ""); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) search(ctx context.Context, src, search string, limit int) error {
	if r.f.upstream == "" {
		// Namespaced billing IDs are exact. A client ID is not a local
		// request ID or an upstream ID, even when the strings coincide.
		// Avoid probing unrelated event JSON (and falsely reporting a
		// truncated search) for a direct link from the usage page.
		ns, raw, ok := strings.Cut(search, ":")
		if ok && (ns == "client" || ns == "local") && raw != "" {
			column := "client_request_id"
			if ns == "local" {
				column = "request_id"
			}
			switch src {
			case usage:
				return r.scan(ctx, src, "request_id=$4", search, limit, true, "")
			case ops:
				return r.scan(ctx, src, column+"=$4", raw, limit, true, "")
			case trace:
				pred := timingLookup + " AND (usage_request_id=($4::text[])[1] OR " + column + "=($4::text[])[2])"
				return r.scan(ctx, src, pred, pq.Array([]string{search, raw}), limit, true, "")
			}
		}
		ids := []string{search, "client:" + search, "local:" + search}
		pred := "request_id=ANY($4::text[])"
		switch src {
		case trace:
			pred = timingLookup
		case ops:
			pred += " OR client_request_id=ANY($4::text[])"
		}
		if err := r.scan(ctx, src, pred, pq.Array(ids), limit, true, ""); err != nil {
			return err
		}
	}
	if src == usage {
		return r.scan(ctx, src, "upstream_request_id=$4", search, limit, true, "")
	}
	pred := "true"
	if src == trace {
		if r.f.upstream != "" {
			if err := r.scan(ctx, src, timingLookup+" AND upstream_request_id=ANY($4::text[])", pq.Array([]string{search}), limit, true, ""); err != nil {
				return err
			}
		}
		pred = "attempt_count>1"
	}
	return r.scan(ctx, src, pred, nil, 256, true, search)
}

// usage_logs keys are namespaced (client before local). Only an exact,
// nonempty key in the same API-key and account scope may attach billing.
// Upstream IDs are search terms, never ownership or uniqueness evidence.
func (r *record) billingID() string {
	if r.UsageRequestID != "" {
		return timing.SafeID(r.UsageRequestID)
	}
	if r.ClientRequestID != "" {
		return timing.SafeID("client:" + r.ClientRequestID)
	}
	if r.RequestID != "" {
		return timing.SafeID("local:" + r.RequestID)
	}
	return ""
}

func (r *reader) expand(ctx context.Context) error {
	if r.f.detail != "" || r.f.group > 0 {
		return r.expandScoped(ctx)
	}
	// Only seek missing sources. Avoid re-fetching a full page of wide
	// usage rows or JSON events and never expand recursively.
	var billing, clients, locals, timings []string
	for _, rec := range r.rows {
		id := rec.billingID()
		if id == "" || rec.APIKeyID <= 0 || rec.AccountID <= 0 {
			continue
		}
		if rec.source != usage {
			billing = append(billing, id)
		}
		// Also probe timing seeds for duplicate billing keys before
		// attaching costs, including on sampled-only lists.
		timings = append(timings, id)
		ns, raw, _ := strings.Cut(id, ":")
		if raw == "" || (ns != "client" && ns != "local") {
			continue
		}
		if rec.source != ops {
			if ns == "client" {
				clients = append(clients, raw)
			} else {
				locals = append(locals, raw)
			}
		}
	}
	for _, query := range []struct {
		src, pred string
		ids       []string
	}{
		{trace, billingLookup, timings},
		{usage, "request_id=ANY($4::text[])", billing},
		{ops, "client_request_id=ANY($4::text[])", clients},
		{ops, "request_id=ANY($4::text[])", locals},
	} {
		if len(query.ids) == 0 {
			continue
		}
		slices.Sort(query.ids)
		ids := slices.Compact(query.ids)
		limit := min(maxCandidates, len(ids)+16)
		if err := r.scan(ctx, query.src, query.pred, pq.Array(ids), limit, false, ""); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) expandScoped(ctx context.Context) error {
	scopes := make(map[scope]struct{}, len(r.rows))
	for _, rec := range r.rows {
		if s := rec.scope(); s.standalone == "" {
			scopes[s] = struct{}{}
		}
	}
	var billings, timings, clients, locals scopedIDs
	for s := range scopes {
		billings.add(s, s.id)
		timings.add(s, s.id)
		ns, raw, _ := strings.Cut(s.id, ":")
		if raw == "" {
			continue
		}
		switch ns {
		case "client":
			clients.add(s, raw)
		case "local":
			locals.add(s, raw)
		}
	}
	for _, q := range []struct {
		source, predicate string
		lookup            scopedIDs
	}{
		{usage, "request_id=wanted.billing_id", billings},
		{trace, billingKeySQL + `=wanted.billing_id AND
 ARRAY[request_id,client_request_id,usage_request_id,upstream_request_id]::text[]
 && ARRAY[wanted.billing_id,substr(wanted.billing_id,strpos(wanted.billing_id,':')+1)]::text[]`, timings},
		{ops, "client_request_id=wanted.billing_id", clients},
		{ops, "request_id=wanted.billing_id AND NULLIF(client_request_id,'') IS NULL", locals},
	} {
		if n := len(q.lookup.billingIDs); n > 0 {
			if err := r.scan(ctx, q.source, q.predicate, q.lookup, n*2, false, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *reader) loadDetailContext(ctx context.Context, d *detail) error {
	if d.usageRowID <= 0 && d.Account == nil && d.GroupID == nil {
		return nil
	}
	// Anchor each lookup to an ID retained by the renderer. The single
	// constant row preserves names for details without a matched usage row.
	var usageRowID *int64
	err := r.tx.QueryRowContext(ctx, `
SELECT l.id, l.user_id, NULLIF(u.email,''), NULLIF(u.username,''), NULLIF(a.name,''),
       l.cache_read_tokens, l.cache_creation_tokens, NULLIF(g.name,'')
FROM (VALUES (1)) AS selected(anchor)
LEFT JOIN usage_logs l ON l.id = $1
LEFT JOIN users u ON u.id = l.user_id
LEFT JOIN accounts a ON a.id = $2
LEFT JOIN groups g ON g.id = $3`, positive(d.usageRowID), d.Account, d.GroupID).Scan(
		&usageRowID, &d.UserID, &d.UserEmail, &d.Username, &d.AccountName, &d.CacheReadTokens, &d.CacheCreationTokens,
		&d.GroupName,
	)
	if err != nil {
		return err
	}
	if usageRowID != nil {
		d.UsageLogID = new(strconv.FormatInt(*usageRowID, 10))
	}
	return nil
}

func (r *reader) loadPageNames(ctx context.Context, items []item) error {
	accountIDs := make([]int64, 0, len(items))
	groupIDs := make([]int64, 0, len(items))
	for _, item := range items {
		if item.Account != nil {
			accountIDs = append(accountIDs, *item.Account)
		}
		if item.GroupID != nil {
			groupIDs = append(groupIDs, *item.GroupID)
		}
	}
	if len(accountIDs) == 0 && len(groupIDs) == 0 {
		return nil
	}
	slices.Sort(accountIDs)
	slices.Sort(groupIDs)
	rows, err := r.tx.QueryContext(ctx, `
SELECT true, id, name FROM accounts WHERE id=ANY($1::bigint[]) AND name<>''
UNION ALL
SELECT false, id, name FROM groups WHERE id=ANY($2::bigint[]) AND name<>''`,
		pq.Array(slices.Compact(accountIDs)), pq.Array(slices.Compact(groupIDs)))
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	accounts, groups := map[int64]*string{}, map[int64]*string{}
	for rows.Next() {
		var account bool
		var id int64
		var name string
		if err := rows.Scan(&account, &id, &name); err != nil {
			return err
		}
		if account {
			accounts[id] = &name
		} else {
			groups[id] = &name
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range items {
		item := &items[i]
		if item.Account != nil {
			item.AccountName = accounts[*item.Account]
		}
		if item.GroupID != nil {
			item.GroupName = groups[*item.GroupID]
		}
	}
	return nil
}

func (h *Handler) read(ctx context.Context, f filter) (any, error) {
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	r := reader{tx: tx, f: f, rows: make(map[string]*record), retention: 24}
	if p := h.config.Load(); p != nil {
		r.retention = p.RetentionHours
	}
	var result any
	if f.group > 0 && f.request == "" && f.upstream == "" {
		result, err = r.groupPage(ctx)
	} else {
		result, err = r.readConnections(ctx)
	}
	if err != nil {
		return nil, err
	}
	switch v := result.(type) {
	case page:
		if err := r.loadPageNames(ctx, v.Items); err != nil {
			return nil, err
		}
	case detail:
		if err := r.loadDetailContext(ctx, &v); err != nil {
			return nil, err
		}
		result = v
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *reader) readConnections(ctx context.Context) (any, error) {
	if err := r.seeds(ctx); err != nil {
		return nil, err
	}
	if r.f.detail != "" && len(r.rows) == 0 {
		return nil, sql.ErrNoRows
	}
	if err := r.expand(ctx); err != nil {
		return nil, err
	}
	return r.render()
}
