package sourcesdiagnostics

import (
	"context"
	"database/sql"
	"encoding/json"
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
	usage: `id, created_at, api_key_id, account_id, request_id AS usage_request_id,
 upstream_request_id, stream, model, input_tokens, output_tokens, first_token_ms,
 duration_ms AS total_ms, CASE billing_type WHEN 0 THEN 'balance' WHEN 1 THEN 'subscription' END AS billing_type,
 CASE WHEN actual_cost <> 'NaN' THEN actual_cost::text END AS actual_cost,
 CASE WHEN billing_snapshot->>'charge_kind' IN ('content_rejection','upstream_rejection')
      THEN 'CNY' ELSE 'USD' END AS currency`,
	ops: `id, created_at, api_key_id, account_id, request_id, client_request_id, stream,
 model, status_code, upstream_status_code, error_type, error_phase, duration_ms AS total_ms,
 auth_latency_ms AS auth_ms, routing_latency_ms AS routing_ms, upstream_latency_ms AS upstream_ms,
 response_latency_ms AS response_ms, time_to_first_token_ms AS first_token_ms`,
	trace: `id, created_at, started_at, api_key_id, account_id, request_id, client_request_id,
 usage_request_id, upstream_request_id, stream, status_code, outcome, zero_output, read_body_ms,
 auth_ms, routing_ms, connect_ms, first_byte_ms, upstream_ms, first_token_ms, first_visible_ms,
 forward_ms, response_ms, total_ms, attempt_count, attempts`,
}

var tables = map[string]string{usage: "usage_logs", ops: "ops_error_logs", trace: "sources_request_timings"}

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
	tx        *sql.Tx
	f         filter
	rows      map[string]*record
	truncated bool
}

func (r *record) key() string { return r.source[:1] + strconv.FormatInt(r.ID, 10) }

// The cap applies before expanding event arrays. All times in a read use the
// same database clock and the same repeatable-read snapshot.
func (r *reader) scan(ctx context.Context, src, predicate string, arg any, limit int, seed bool, nested string) (err error) {
	fields := projection[src]
	if src == ops {
		if r.f.detail != "" {
			fields += eventProjection
		}
		fields += `,left(upstream_errors->-1->>'upstream_request_id',129) AS upstream_request_id`
	}
	hours := r.f.hours
	if src == trace {
		hours = min(hours, retentionHours)
	}
	args := []any{hours, r.f.account, limit + 1}
	if arg != nil {
		args = append(args, arg)
	}
	where := ` FROM ` + tables[src] + ` WHERE created_at >= now() - $1 * interval '1 hour' AND created_at <= now()
 AND ($2::bigint=0 OR account_id=$2) AND (` + predicate + `)
 ORDER BY created_at DESC,id DESC LIMIT $3`
	sqlText := "SELECT row_to_json(x) FROM (SELECT " + fields + where + ") x"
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
			// Normal paging needs only a look-ahead. Flag an incomplete
			// search when an actual hard limit, not just the page, is reached.
			if !seed || nested != "" || limit == maxCandidates || r.f.zero && r.f.errors {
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

const errorPredicate = `(outcome IN ('failed','canceled','incomplete') OR status_code >= 400 OR attempt_count > 1)`

func (r *reader) seeds(ctx context.Context) error {
	f := r.f
	if f.detail != "" {
		id, _ := strconv.ParseInt(f.detail[1:], 10, 64)
		src := map[byte]string{'t': trace, 'u': usage, 'e': ops}[f.detail[0]]
		pred := "id=$4"
		if src == trace {
			pred = "slot=($4::bigint % 50000)::int AND id=$4"
		}
		return r.scan(ctx, src, pred, id, 1, true, "")
	}
	limit := min(maxCandidates, max(32, f.page*f.size+1))
	search := f.request
	if search == "" {
		search = f.upstream
	}
	for _, src := range []string{trace, usage, ops} {
		if search != "" {
			if err := r.search(ctx, src, search, limit); err != nil {
				return err
			}
			continue
		}
		if f.zero && src != trace || f.errors && src == usage {
			continue
		}
		pred := "true"
		if src == trace {
			if f.zero {
				pred = "zero_output"
			} else if f.errors {
				pred = errorPredicate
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
		// An explicit namespace must not match a different one. The raw
		// client/local ID can still resolve a historical usage key.
		ids := []string{search}
		if strings.HasPrefix(search, "client:") || strings.HasPrefix(search, "local:") {
			_, v, _ := strings.Cut(search, ":")
			if v != "" {
				ids = append(ids, v)
			}
		} else {
			ids = append(ids, "client:"+search, "local:"+search)
		}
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
		if rec.source != trace || r.f.detail != "" {
			timings = append(timings, id)
		}
		ns, raw, _ := strings.Cut(id, ":")
		if raw == "" || (ns != "client" && ns != "local") {
			continue
		}
		if rec.source != trace || r.f.detail != "" {
			timings = append(timings, raw)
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
		{trace, timingLookup, timings},
		{usage, "request_id=ANY($4::text[])", billing},
		{ops, "client_request_id=ANY($4::text[])", clients},
		{ops, "request_id=ANY($4::text[])", locals},
	} {
		if len(query.ids) == 0 {
			continue
		}
		limit := min(maxCandidates, len(query.ids)+16)
		if err := r.scan(ctx, query.src, query.pred, pq.Array(query.ids), limit, false, ""); err != nil {
			return err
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
	r := reader{tx: tx, f: f, rows: make(map[string]*record)}
	if err = r.seeds(ctx); err != nil {
		return nil, err
	}
	if f.detail != "" && len(r.rows) == 0 {
		return nil, sql.ErrNoRows
	}
	if err = r.expand(ctx); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return r.render()
}
