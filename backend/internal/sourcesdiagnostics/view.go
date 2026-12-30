package sourcesdiagnostics

import (
	"database/sql"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
)

type item struct {
	ID             string     `json:"id"`
	CreatedAt      time.Time  `json:"created_at"`
	StartedAt      *time.Time `json:"started_at"`
	RequestID      *string    `json:"request_id"`
	ClientID       *string    `json:"client_request_id"`
	UsageID        *string    `json:"usage_request_id"`
	UpstreamID     *string    `json:"upstream_request_id"`
	Account        *int64     `json:"account_id"`
	AccountName    *string    `json:"account_name"`
	GroupID        *int64     `json:"group_id"`
	GroupName      *string    `json:"group_name"`
	Model          *string    `json:"model"`
	Stream         bool       `json:"stream"`
	Status         *int       `json:"status_code"`
	UpstreamStatus *int       `json:"upstream_status_code"`
	Outcome        string     `json:"outcome"`
	HasError       bool       `json:"has_error"`
	Zero           *bool      `json:"zero_output"`
	Input          *int64     `json:"input_tokens"`
	Output         *int64     `json:"output_tokens"`
	Billing        *string    `json:"billing_type"`
	Currency       *string    `json:"currency"`
	Cost           *string    `json:"actual_cost"`
	Total          *int64     `json:"total_ms"` // Compatibility only; prefer the explicit clocks below.
	Coverage       string     `json:"coverage"`
	Reason         *string    `json:"sample_reason"`
	Slow           bool       `json:"slow"`
	Gateway        *int64     `json:"gateway_ms"`
	Forward        *int64     `json:"forward_ms"`
	Semantic       *int64     `json:"semantic_ms"`
	Token          *int64     `json:"first_token_ms"`
	Visible        *int64     `json:"first_visible_ms"`
	Count          *int       `json:"attempt_count"`
	Sources        []string   `json:"sources"`
}

type page struct {
	Items     []item `json:"items"`
	Retention int    `json:"retention_hours"`
	Page      int    `json:"page"`
	Size      int    `json:"page_size"`
	More      bool   `json:"has_more"`
	Truncated bool   `json:"truncated"`
}

type detail struct {
	item
	UsageLogID          *string    `json:"usage_log_id"`
	UserID              *int64     `json:"user_id"`
	UserEmail           *string    `json:"user_email"`
	Username            *string    `json:"username"`
	CacheReadTokens     *int64     `json:"cache_read_tokens"`
	CacheCreationTokens *int64     `json:"cache_creation_tokens"`
	Timeline            []stage    `json:"timeline"`
	Intervals           []interval `json:"intervals"`
	Events              []event    `json:"events"`
	Attempts            []attempt  `json:"attempts"`

	usageRowID int64
}

type stage struct {
	Name   string  `json:"stage"`
	MS     *int64  `json:"ms"`
	Source *string `json:"source"`
}

type event struct {
	At             *time.Time `json:"at"`
	Kind           *string    `json:"kind"`
	Phase          *string    `json:"phase"`
	Account        *int64     `json:"account_id"`
	Status         *int       `json:"status_code"`
	UpstreamStatus *int       `json:"upstream_status_code"`
	UpstreamID     *string    `json:"upstream_request_id"`
}

type attempt struct {
	Index      int     `json:"index"`
	Account    *int64  `json:"account_id"`
	UpstreamID *string `json:"upstream_request_id"`
	Status     *int    `json:"status_code"`
	Outcome    string  `json:"outcome"`
	Connect    *int64  `json:"connect_ms"`
	FirstByte  *int64  `json:"first_byte_ms"`
	Upstream   *int64  `json:"upstream_ms"`
	Token      *int64  `json:"first_token_ms"`
	Semantic   *int64  `json:"semantic_ms"`
	Visible    *int64  `json:"first_visible_ms"`
	Forward    *int64  `json:"forward_ms"`
}

func outcome(s string) string {
	switch s {
	case timing.Completed, timing.Failed, timing.Incomplete, timing.Canceled:
		return s
	}
	return timing.Unknown
}

func idPtr(s string) *string {
	if timing.SafeID(s) == "" {
		return nil
	}
	return &s
}

func positive(n int64) *int64 {
	if n <= 0 {
		return nil
	}
	return &n
}

func status(n int) *int {
	if n < 100 || n > 599 {
		return nil
	}
	return &n
}

func duration(n *int64) *int64 {
	if n == nil || *n < 0 {
		return nil
	}
	return n
}

func phase(s string) *string {
	switch s {
	case "request", "auth", "account_auth", "routing", "upstream", "network", "internal", "response_validation":
		return &s
	}
	return nil
}

func kind(s string) *string {
	switch s {
	case "invalid_request_error", "authentication_error", "permission_error", "model_not_found",
		"service_unavailable", "rate_limit_error", "billing_error", "subscription_error", "upstream_error",
		"overloaded_error", "service_unavailable_error", "api_error", "not_found_error", "forbidden_error",
		"http_error", "request_error", "retry_exhausted", "failover", "retry":
		return &s
	}
	return nil
}

func (e rawEvent) view() event {
	account, err := strconv.ParseInt(e.Account, 10, 64)
	if err != nil {
		account = 0
	}
	code, _ := strconv.Atoi(e.Status)
	v := event{Account: positive(account), Kind: kind(e.Kind), Phase: phase(e.Phase), UpstreamStatus: status(code), UpstreamID: idPtr(e.Upstream)}
	if ms, err := strconv.ParseInt(e.At, 10, 64); err == nil && ms > 0 && ms < 253402300800000 {
		v.At = new(time.UnixMilli(ms).UTC())
	}
	return v
}

var stages = [...]string{"read_body", "auth", "routing", "connect", "first_byte", "upstream", "first_token", "semantic", "first_visible", "forward", "response", "total"}

// Timing observations take precedence over compatible historical fields.
// Stage durations overlap. Only the separate interval view partitions time.
func (d *detail) add(r *record, full bool) {
	d.Sources = append(d.Sources, r.source)
	if d.RequestID == nil {
		d.RequestID = idPtr(r.RequestID)
	}
	if d.ClientID == nil {
		d.ClientID = idPtr(r.ClientRequestID)
	}
	if d.UsageID == nil {
		d.UsageID = idPtr(r.UsageRequestID)
	}
	if d.UpstreamID == nil && (r.source != ops || d.Count == nil) {
		d.UpstreamID = idPtr(r.UpstreamRequestID)
	}
	if d.Status == nil {
		d.Status = status(r.StatusCode)
	}
	if d.Model == nil {
		d.Model = idPtr(r.Model)
	}
	if d.Total == nil {
		d.Total = duration(r.TotalMs)
	}
	if d.Token == nil {
		d.Token = duration(r.FirstTokenMs)
	}
	forward, gateway := r.ForwardMs, r.TotalMs
	if r.source == usage {
		forward, gateway = r.TotalMs, nil
	}
	if d.Forward == nil {
		d.Forward = duration(forward)
	}
	if d.Gateway == nil && r.source == trace {
		d.Gateway = duration(gateway)
	}
	if full {
		values := [...]*int64{r.ReadBodyMs, r.AuthMs, r.RoutingMs, r.ConnectMs, r.FirstByteMs, r.UpstreamMs, r.FirstTokenMs, r.SemanticMs, r.FirstVisibleMs, forward, r.ResponseMs, gateway}
		for i, v := range values {
			if d.Timeline[i].MS == nil && duration(v) != nil {
				d.Timeline[i] = stage{stages[i], v, &r.source}
			}
		}
	}
	switch r.source {
	case usage:
		d.Input, d.Output = r.InputTokens, r.OutputTokens
		d.Billing, d.Cost, d.Currency = r.BillingType, r.ActualCost, r.Currency
	case trace:
		if !r.StartedAt.IsZero() {
			d.StartedAt = &r.StartedAt
		}
		d.Outcome = outcome(r.Outcome)
		d.Semantic = duration(r.SemanticMs)
		d.Slow = r.Slow
		for _, pool := range pools {
			if r.Reason == pool.name {
				d.Reason = &r.Reason
				break
			}
		}
		d.Zero, d.Visible, d.Count = r.ZeroOutput, duration(r.FirstVisibleMs), &r.AttemptCount
		d.HasError = r.StatusCode >= 400 || d.Outcome == timing.Failed || d.Outcome == timing.Canceled || d.Outcome == timing.Incomplete
		for _, a := range r.Attempts {
			if a.Index == r.AttemptCount {
				d.UpstreamStatus = status(a.StatusCode)
			}
			if a.StatusCode >= 400 || a.Outcome == timing.Failed || a.Outcome == timing.Canceled || a.Outcome == timing.Incomplete {
				d.HasError = true
			}
			if full {
				d.Attempts = append(d.Attempts, attempt{
					Index: a.Index, Account: positive(a.AccountID), UpstreamID: idPtr(a.UpstreamRequestID),
					Status: status(a.StatusCode), Outcome: outcome(a.Outcome), Connect: duration(a.ConnectMs),
					FirstByte: duration(a.FirstByteMs), Upstream: duration(a.UpstreamMs), Token: duration(a.FirstTokenMs),
					Semantic: duration(a.SemanticMs), Visible: duration(a.FirstVisibleMs), Forward: duration(a.ForwardMs),
				})
			}
		}
	case ops:
		d.HasError = true
		// A recovered failure belongs to the event, not to a later final attempt.
		if d.Count == nil {
			d.UpstreamStatus = status(r.UpstreamStatus)
		}
		if full {
			// Keep the recorded attempt order even if some timestamps are absent.
			for _, e := range r.Events {
				d.Events = append(d.Events, e.view())
			}
			d.Events = append(d.Events, event{At: &r.CreatedAt, Kind: kind(r.Kind), Phase: phase(r.Phase), Account: positive(r.AccountID), Status: status(r.StatusCode), UpstreamStatus: status(r.UpstreamStatus)})
		}
	}
}

type scope struct {
	key, account int64
	id           string
	standalone   string
}

func (r *record) scope() scope {
	s := scope{key: r.APIKeyID, account: r.AccountID, id: r.billingID()}
	if s.key <= 0 || s.account <= 0 || s.id == "" {
		s.standalone = r.key()
	}
	return s
}

type group struct {
	records   map[string]*record
	seed      bool
	ambiguous bool
}

func (g group) groupID() *int64 {
	for _, source := range []string{usage, ops} {
		if r := g.records[source]; r != nil && r.GroupID > 0 {
			return &r.GroupID
		}
	}
	return nil
}

func (g group) view(full bool) detail {
	d := detail{item: item{Outcome: timing.Unknown, Coverage: g.coverage(), GroupID: g.groupID()}}
	if full {
		d.Attempts = []attempt{}
		d.Events = []event{}
		for _, name := range stages {
			d.Timeline = append(d.Timeline, stage{Name: name})
		}
	}
	for _, source := range []string{trace, usage, ops} {
		if r := g.records[source]; r != nil {
			if d.ID == "" {
				d.ID = r.key()
				d.CreatedAt = r.CreatedAt
				d.Stream = r.Stream
				d.Account = positive(r.AccountID)
			}
			d.add(r, full)
		}
	}
	if full {
		d.Timeline = slices.DeleteFunc(d.Timeline, func(v stage) bool { return v.MS == nil })
		d.Intervals = g.intervals()
	}
	if d.RequestID == nil {
		d.RequestID = d.UsageID
	}
	return d
}

func (r *reader) correlatedGroups() map[scope]*group {
	groups := map[scope]*group{}
	for _, v := range r.rows {
		s := v.scope()
		g := groups[s]
		if g == nil {
			g = &group{records: map[string]*record{}}
			groups[s] = g
		}
		if g.records[v.source] != nil {
			g.ambiguous = true
		}
		g.records[v.source] = v
		g.seed = g.seed || v.seed
	}
	// A reused client key, contradictory gateway IDs or duplicate source records
	// must not result in an arbitrary fee being attributed to a different request.
	for _, g := range groups {
		t, e := g.records[trace], g.records[ops]
		if t != nil && e != nil && t.RequestID != "" && e.RequestID != "" && t.RequestID != e.RequestID {
			g.ambiguous = true
		}
	}
	return groups
}

func (r *reader) render() (any, error) {
	groups := r.correlatedGroups()
	f := r.f
	p := page{Page: f.page, Size: f.size, Items: []item{}, Truncated: r.truncated, Retention: r.retention}
	for _, v := range r.rows {
		if !v.seed {
			continue
		}
		s := v.scope()
		g := groups[s]
		if !g.seed {
			continue
		}
		if g.ambiguous || r.incompleteExpansion {
			g = &group{records: map[string]*record{v.source: v}}
		} else {
			g.seed = false
		}
		if f.group > 0 {
			id := g.groupID()
			if id == nil || *id != f.group {
				continue
			}
		}
		d := g.view(f.detail != "")
		if f.detail != "" {
			d.ID = f.detail
			if matched := g.records[usage]; matched != nil {
				d.usageRowID = matched.ID
			}
			return d, nil
		}
		if f.zero && (d.Zero == nil || !*d.Zero) || f.errors && !d.HasError ||
			f.sampled && g.records[trace] == nil || f.slow && !d.Slow {
			continue
		}
		p.Items = append(p.Items, d.item)
	}
	if f.detail != "" {
		return nil, sql.ErrNoRows
	}
	sort.Slice(p.Items, func(i, j int) bool {
		a, b := p.Items[i], p.Items[j]
		if a.CreatedAt.Equal(b.CreatedAt) {
			// Keep SQL's numeric tie-break inside each source across pages.
			if a.ID[0] != b.ID[0] {
				return a.ID[0] > b.ID[0]
			}
			if len(a.ID) != len(b.ID) {
				return len(a.ID) > len(b.ID)
			}
			return a.ID > b.ID
		}
		return a.CreatedAt.After(b.CreatedAt)
	})
	lo := min((f.page-1)*f.size, len(p.Items))
	hi := min(lo+f.size, len(p.Items))
	p.More = hi < len(p.Items) && f.page < maxPage
	p.Truncated = p.Truncated || hi < len(p.Items) && !p.More
	p.Items = p.Items[lo:hi]
	return p, nil
}
