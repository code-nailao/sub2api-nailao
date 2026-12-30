package sourcesinflight

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/google/uuid"
)

const (
	maxCandidates = 512
	maxRows       = 100
)

type Snapshot struct {
	Available bool      `json:"available"`
	AsOf      time.Time `json:"as_of"`
	Items     []Record  `json:"items"`
	Truncated bool      `json:"truncated"`
}

type Filter struct {
	user, key, group, account int64
	model, exact, prefix      string
	admin                     bool
}

// Parse uses RawQuery so invalid escaping and duplicated filters cannot be
// silently discarded by URL.Query. The browser adds timezone to every GET.
func Parse(raw string, user int64, admin bool) (Filter, bool) {
	var f Filter
	if user <= 0 {
		return f, false
	}
	q, err := url.ParseQuery(raw)
	if err != nil || (q.Has("request_id") && q.Has("request_prefix")) {
		return f, false
	}
	f.admin = admin
	if !admin {
		f.user = user
	}
	for name, values := range q {
		if len(values) != 1 || values[0] == "" {
			return f, false
		}
		v := values[0]
		switch name {
		case "timezone":
			if len(v) > 64 || v == "Local" {
				return f, false
			}
			if _, err := time.LoadLocation(v); err != nil {
				return f, false
			}
		case "request_id", "request_prefix":
			bare := bareID(v)
			if timing.SafeID(v) == "" || bare == "" || (name == "request_prefix" && len(bare) < 8) {
				return f, false
			}
			if name == "request_id" {
				f.exact = v
			} else {
				f.prefix = v
			}
		case "model":
			if label(v) != v {
				return f, false
			}
			f.model = v
		case "api_key_id", "account_id", "group_id", "user_id":
			id, err := strconv.ParseInt(v, 10, 64)
			if err != nil || id <= 0 || strconv.FormatInt(id, 10) != v || (!admin && name != "api_key_id") {
				return f, false
			}
			switch name {
			case "api_key_id":
				f.key = id
			case "account_id":
				f.account = id
			case "group_id":
				f.group = id
			case "user_id":
				f.user = id
			}
		default:
			return f, false
		}
	}
	return f, true
}

func bareID(id string) string {
	if v, ok := strings.CutPrefix(id, "client:"); ok {
		return v
	}
	return strings.TrimPrefix(id, "local:")
}

func (f Filter) matches(r Record) bool {
	if (f.user != 0 && f.user != r.UserID) || (f.key != 0 && f.key != r.APIKeyID) ||
		(f.group != 0 && f.group != r.GroupID) || (f.account != 0 && f.account != r.AccountID) ||
		(f.model != "" && f.model != r.Model) {
		return false
	}
	id := r.RequestID
	// Accept the same bare form as history, but never strip a qualifier
	// explicitly supplied by the caller or equate two different qualifiers.
	if f.exact != "" {
		return id == f.exact || (bareID(f.exact) == f.exact && bareID(id) == f.exact)
	}
	return f.prefix == "" || strings.HasPrefix(id, f.prefix) ||
		(bareID(f.prefix) == f.prefix && strings.HasPrefix(bareID(id), f.prefix))
}

const candidates = `
local t = redis.call("TIME")
local cutoff = t[1] * 1000 + math.floor(t[2] / 1000) - tonumber(ARGV[1])
return redis.call("ZREVRANGEBYSCORE", KEYS[1], "+inf", "(" .. cutoff, "LIMIT", 0, ARGV[2])`

func (s *Store) List(parent context.Context, f Filter) Snapshot {
	out := Snapshot{AsOf: time.Now().UTC(), Items: []Record{}}
	if s == nil || (!f.admin && f.user <= 0) {
		return out
	}
	s.mu.Lock()
	unavailable := s.closed || out.AsOf.Before(s.unavailableUntil)
	s.mu.Unlock()
	if unavailable {
		return out
	}
	ctx, cancel := context.WithTimeout(parent, cacheTimeout)
	defer cancel()
	index := allIndex
	if f.user > 0 {
		index = userIndex(f.user)
	}
	ids, err := s.client.Eval(ctx, candidates, []string{index}, s.ttl.Milliseconds(), maxCandidates+1).StringSlice()
	if err != nil {
		return out
	}
	if len(ids) > maxCandidates {
		out.Truncated = true
		ids = ids[:maxCandidates]
	}
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		owner, live, ok := strings.Cut(id, ":")
		uid, err := strconv.ParseInt(owner, 10, 64)
		if !ok || err != nil || uid <= 0 || (f.user != 0 && uid != f.user) ||
			len(live) != 36 || uuid.Validate(live) != nil {
			return out
		}
		keys = append(keys, rowPrefix+id)
	}
	if len(keys) == 0 {
		out.Available = true
		return out
	}
	values, err := s.client.MGet(ctx, keys...).Result()
	if err != nil || len(values) != len(ids) {
		return out
	}
	rows := make([]Record, 0, len(values))
	for i, raw := range values {
		if raw == nil { // finished or expired between index and value reads
			continue
		}
		var r Record
		str, ok := raw.(string)
		if !ok || len(str) > 8192 || json.Unmarshal([]byte(str), &r) != nil ||
			member(r) != ids[i] || r.APIKeyID <= 0 || r.Model == "" || label(r.Model) != r.Model ||
			timing.SafeID(r.RequestID) != r.RequestID ||
			r.StartedAt.IsZero() || r.UpdatedAt.IsZero() ||
			(r.Stage != "waiting" && r.Stage != "streaming" && r.Stage != "settling") {
			return out
		}
		if !f.matches(r) {
			continue
		}
		if !f.admin {
			r = Record{Item: r.Item}
		}
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].StartedAt.Equal(rows[j].StartedAt) {
			return rows[i].LiveID < rows[j].LiveID
		}
		return rows[i].StartedAt.After(rows[j].StartedAt)
	})
	if len(rows) > maxRows {
		out.Truncated = true
		rows = rows[:maxRows]
	}
	out.Available = true
	out.Items = rows
	return out
}
