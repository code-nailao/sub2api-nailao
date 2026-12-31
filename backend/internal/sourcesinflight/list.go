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
	"github.com/redis/go-redis/v9"
)

const (
	maxCandidates = 512
	maxRows       = 100
	maxEvidence   = 64 // Only for empty ID lookups. Never a second result window.
)

type Snapshot struct {
	Available bool      `json:"available"`
	AsOf      time.Time `json:"as_of"`
	Items     []Record  `json:"items"`
	Truncated bool      `json:"truncated"`
}

type Filter struct {
	viewer                    int64
	user, key, group, account int64
	model, exact, prefix      string
	admin, independent        bool
}

// WithoutSharing keeps the same viewer and filters but reserves an
// independent read within the usual execution limit.
func (f Filter) WithoutSharing() Filter {
	f.independent = true
	return f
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
	f.viewer, f.admin = user, admin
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

// Sample coverage, the bounded index and its payloads on the same Redis
// clock. Never use a member outside the requested owner prefix as a key.
// All payload and member identity checks remain mandatory in Go.
const candidates = `
local t = redis.call("TIME")
local now = t[1] * 1000 + math.floor(t[2] / 1000)
local healthy = redis.call("ZCOUNT", KEYS[2], "(" .. (now - tonumber(ARGV[3])), "+inf")
if healthy == 0 then return {} end
local partial = healthy ~= redis.call("ZCARD", KEYS[2]) or redis.call("EXISTS", KEYS[3]) == 1
local limit = tonumber(ARGV[2])
local since = "(" .. (now - tonumber(ARGV[1]))
local ids = redis.call("ZREVRANGEBYSCORE", KEYS[1], "+inf", since, "LIMIT", 0, limit + 1)
local evidence = not partial and #ids == 0 and KEYS[4]
if evidence then
  -- An empty bucket is normally a miss. Check one bounded, same-scope
  -- sample for independent evidence only; never mix it into the results.
  ids = redis.call("ZREVRANGEBYSCORE", KEYS[4], "+inf", since, "LIMIT", 0, tonumber(ARGV[7]))
elseif #ids > limit then
  partial = true
  ids[#ids] = nil
end
local keys = {}
local owner = ARGV[4]
-- A positive decimal owner, one colon and the fixed-width live UUID.
for i, id in ipairs(ids) do
  if #id < 38 or #id > 56 or (#owner > 0 and string.sub(id, 1, #owner) ~= owner) then return {} end
  keys[i] = ARGV[5] .. id
end
if ARGV[6] ~= "" then
  for i, id in ipairs(ids) do keys[#ids + i] = ARGV[6] .. id end
end
local values = {}
if #keys > 0 then values = redis.call("MGET", unpack(keys)) end
return {evidence and "evidence" or partial and "partial" or "ok", ids, values}`

var listScript = redis.NewScript(candidates)

func (s *Store) List(parent context.Context, f Filter) Snapshot {
	out := Snapshot{AsOf: time.Now().UTC(), Items: []Record{}}
	if s == nil || (!f.admin && f.user <= 0) || parent.Err() != nil {
		return out
	}
	unavailable, omitted := s.coverage(out.AsOf)
	if unavailable {
		return out
	}
	result := s.readList(parent, f)
	if !result.Available || parent.Err() != nil {
		return out
	}
	// A concurrent writer failure, capacity gap or shutdown supersedes the
	// state sampled when this caller joined the read.
	unavailable, partial := s.coverage(time.Now())
	if unavailable {
		return out
	}
	result.Truncated = result.Truncated || omitted || partial
	return result
}

func (s *Store) coverage(now time.Time) (unavailable, partial bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed || now.Before(s.unavailableUntil), s.omitted > 0 || now.Before(s.partialUntil)
}

func (s *Store) fetchList(ctx context.Context, f Filter) []any {
	if ctx.Err() != nil {
		return nil
	}
	index, owner, detailPrefix := allIndex, "", ""
	if f.user > 0 {
		index = userIndex(f.user)
		owner = strconv.FormatInt(f.user, 10) + ":"
	}
	if f.admin {
		detailPrefix = adminPrefix
	}
	keys := []string{index, writersKey, gapKey}
	if f.exact != "" {
		keys[0] = lookupIndex(index, f.exact, false)
		// Prefer the narrower sibling bucket when the writer maintains one.
		if len(bareID(f.exact)) >= 8 {
			index = lookupIndex(index, f.exact, true)
		}
		keys = append(keys, index)
	} else if f.prefix != "" {
		keys[0] = lookupIndex(index, f.prefix, true)
		keys = append(keys, index)
	}
	batch, err := listScript.Run(ctx, s.client, keys,
		s.ttl.Milliseconds(), maxCandidates, heartbeatLease.Milliseconds(), owner, rowPrefix, detailPrefix, maxEvidence).Slice()
	if err != nil {
		return nil
	}
	return batch
}

func decodeList(ctx context.Context, f Filter, batch []any) Snapshot {
	return decodeWindow(ctx, f, batch, nil).limitRows()
}

func (out Snapshot) limitRows() Snapshot {
	if len(out.Items) > maxRows {
		out.Truncated = true
		out.Items = out.Items[:maxRows:maxRows]
	}
	return out
}

// Keep the full validated candidate window until each model has its own
// slice. Only callers with identical access to the same index can reach it.
func decodeWindow(ctx context.Context, f Filter, batch []any, models map[string]Snapshot) Snapshot {
	var out Snapshot
	if len(batch) != 3 || ctx.Err() != nil {
		return out
	}
	status, statusOK := batch[0].(string)
	ids, idsOK := batch[1].([]any)
	values, valuesOK := batch[2].([]any)
	count := len(ids)
	if f.admin {
		count *= 2
	}
	evidence := status == "evidence" && (f.exact != "" || f.prefix != "") && len(ids) <= maxEvidence
	if !statusOK || (status != "ok" && status != "partial" && !evidence) || !idsOK || !valuesOK ||
		len(ids) > maxCandidates || len(values) != count {
		return out
	}
	out.Truncated = status == "partial"
	rows := make([]Record, 0, len(ids))
	// Reuse decode scratch only within this batch. Reset the targets before
	// each unmarshal so an omitted field cannot inherit a previous value.
	var buf []byte
	// The writer always includes stream. Shadow it only while decoding so
	// absent and null cannot be mistaken for an explicit false.
	type wireItem struct {
		storedItem
		Stream *bool `json:"stream"`
	}
	var item wireItem
	var detail storedDetails
	for i, raw := range values[:len(ids)] {
		if i%batchSize == 0 && ctx.Err() != nil {
			return Snapshot{}
		}
		id, _ := ids[i].(string)
		owner, live, ok := strings.Cut(id, ":")
		uid, err := strconv.ParseInt(owner, 10, 64)
		// Match member's canonical decimal owner without rebuilding the key.
		if !ok || owner == "" || owner[0] < '1' || owner[0] > '9' || err != nil || uid <= 0 || (f.user != 0 && uid != f.user) ||
			len(live) != 36 || uuid.Validate(live) != nil {
			return out
		}
		if raw == nil {
			// Only fresh members reached this point. A missing primary
			// payload leaves the result uncertain until repair or expiry.
			// A sampled sibling without a payload cannot prove a match.
			if !evidence {
				out.Truncated = true
			}
			continue
		}
		str, ok := raw.(string)
		if !ok || len(str) > 8192 {
			return out
		}
		item = wireItem{}
		buf = append(buf[:0], str...)
		if json.Unmarshal(buf, &item) != nil || item.Stream == nil {
			return out
		}
		item.Item.Stream = *item.Stream
		r := Record{Item: item.Item, UserID: item.Owner}
		if r.UserID != uid || r.LiveID != live || r.APIKeyID <= 0 || r.Model == "" || label(r.Model) != r.Model ||
			timing.SafeID(r.RequestID) != r.RequestID ||
			r.StartedAt.IsZero() || r.UpdatedAt.IsZero() ||
			(r.Stage != "waiting" && r.Stage != "streaming" && r.Stage != "settling") {
			return out
		}
		if f.admin {
			private, ok := values[i+len(ids)].(string)
			if !ok || len(private) > 4096 {
				return out
			}
			detail = storedDetails{}
			buf = append(buf[:0], private...)
			if json.Unmarshal(buf, &detail) != nil ||
				detail.Owner != r.UserID || detail.LiveID != r.LiveID || detail.APIKeyID != r.APIKeyID {
				return out
			}
			r.AdminDetails = detail.AdminDetails
		}
		if models != nil {
			if _, wanted := models[r.Model]; !wanted {
				continue
			}
		}
		if !f.matches(r) {
			continue
		}
		if evidence {
			out.Truncated = true
			continue
		}
		if !f.admin {
			r = Record{Item: r.Item}
		}
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if models != nil && rows[i].Model != rows[j].Model {
			return rows[i].Model < rows[j].Model
		}
		if rows[i].StartedAt.Equal(rows[j].StartedAt) {
			return rows[i].LiveID < rows[j].LiveID
		}
		return rows[i].StartedAt.After(rows[j].StartedAt)
	})
	if ctx.Err() != nil {
		return Snapshot{}
	}
	out.Available = true
	out.Items = rows
	out.AsOf = time.Now().UTC()
	return out
}
