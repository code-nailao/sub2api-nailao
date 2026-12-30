package sourcesinflight

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/redis/go-redis/v9"
)

// One script per bounded batch. KEYS starts with the public/private key pairs,
// followed by each distinct index once. ARGV has the TTL, row count, one
// (member, public, private, mode) tuple per row and then the add/remove row
// numbers for each index. No key names are derived from Redis values.
var writeBatch = redis.NewScript(`
local ttl, n = tonumber(ARGV[1]), tonumber(ARGV[2])
-- A tick is one third of the lease. Only defer while more than half
-- remains, leaving at least one sixth for repairs after the next tick.
local threshold = ttl/2
local clock = redis.call("TIME")
local now = clock[1] * 1000 + math.floor(clock[2] / 1000)
local ids, renew, drop = {}, {}, {}
local p = 3
for i = 1, n do
  local row, detail = KEYS[2*i-1], KEYS[2*i]
  local value, private, mode = ARGV[p+1], ARGV[p+2], ARGV[p+3]
  ids[i] = ARGV[p]
  p = p+4
  if mode == "skip" then
    -- A failed prior-alias cleanup must not consume another ID generation.
  elseif mode == "end" then
    drop[#drop+1] = row
    drop[#drop+1] = detail
  elseif mode == "renew" or redis.call("PTTL", row) <= threshold or redis.call("PTTL", detail) <= threshold then
    redis.call("SET", row, value, "PX", ttl)
    redis.call("SET", detail, private, "PX", ttl)
    renew[i] = true
  else
    redis.call("SET", row, value, "XX", "KEEPTTL")
    if mode == "account" then
      redis.call("SET", detail, private, "XX", "KEEPTTL")
    end
  end
end

local fresh = {}
local function maintain(k, p)
  local key = KEYS[k]
  local adds, removes = {}, {}
  local active = tonumber(ARGV[p])
  p = p+1
  local first = p
  for j = 1, active do
    local i = tonumber(ARGV[p])
    p = p+1
    -- Content updates preserve an existing score. Heal a missing member
    -- immediately, even when another request still owns the same bucket.
    local score = not renew[i] and redis.call("ZSCORE", key, ids[i])
    if not score or tonumber(score) <= now-threshold then
      adds[#adds+1] = now
      adds[#adds+1] = ids[i]
    end
  end
  local ended = tonumber(ARGV[p])
  p = p+1
  for j = 1, ended do
    removes[j] = ids[tonumber(ARGV[p])]
    p = p+1
  end

  if ended > 0 then
    -- A cardinality check alone could erase a different owner's live row
    -- after an eviction or a lost acknowledgement. Verify every member.
    local complete = active == 0 and redis.call("ZCARD", key) == ended
    if complete then
      for _, id in ipairs(removes) do
        if not redis.call("ZSCORE", key, id) then complete = false; break end
      end
    end
    if complete then
      drop[#drop+1] = key
    else
      redis.call("ZREM", key, unpack(removes))
    end
  end
  if active > 0 then
    local remaining = redis.call("PTTL", key)
    if #adds == 0 and remaining <= threshold then
      redis.call("PEXPIRE", key, ttl*2)
    elseif #adds > 0 then
      -- A template is a new set containing exactly these batch positions.
      -- No previously populated key or other scope's members can enter it.
      -- COPY preserves its TTL and never replaces an existing destination.
      local copied, signature = false, nil
      if remaining == -2 and #adds == 2*active then
        signature = table.concat(ARGV, ",", first, first+active-1)
        local template = fresh[signature]
        if template then
          copied = redis.pcall("COPY", template, key) == 1
        end
      end
      if not copied then
        redis.call("ZADD", key, unpack(adds))
        if remaining <= ttl then redis.call("PEXPIRE", key, ttl*2) end
        if signature then fresh[signature] = key end
      end
      if remaining >= 0 then
        local stale = redis.call("ZRANGEBYSCORE", key, "-inf", now-ttl, "LIMIT", 0, 64)
        if #stale > 0 then redis.call("ZREM", key, unpack(stale)) end
      end
    end
  end
end
-- Advance the argument cursor independently of each index operation. A
-- malformed bucket cannot prevent unrelated keys or final deletes running.
local failed
for k = 2*n+1, #KEYS do
  local first = p
  p = p+1+tonumber(ARGV[p])
  p = p+1+tonumber(ARGV[p])
  if not pcall(maintain, k, first) then
    if not failed then failed = {n} end
    failed[#failed+1] = k
  end
end
if #drop > 0 then redis.call("DEL", unpack(drop)) end
return failed or n`)

// Only the single writer touches publication state. A failed command may
// have reached Redis, so keep its possible lookup keys as well as the last
// acknowledged set until the next successful update.
type publication struct {
	sent           bool
	renew          bool
	attempt        int
	id             string
	keys           []string
	uncertain      []string
	uncertainUntil time.Time
	retryUntil     time.Time
	retireBy       time.Time
}

type change struct {
	lease   *Lease
	row     Record
	final   bool
	next    []string
	blocked bool
	failed  bool
	stale   []string
}

type indexDelta struct {
	live, remove []int
}

var (
	errIndexMaintenance = errors.New("incomplete live usage index maintenance")
	errWriteReply       = errors.New("incomplete live usage batch acknowledgement")
)

// A second rename after a lost acknowledgement must retire any unconfirmed
// aliases first. Keep a separate budget for this exceptional path and block
// only the owners of failed commands. No unbounded history is retained.
func (s *Store) prepareAliases(ctx context.Context, batch []change) bool {
	type cleanup struct {
		owner *change
		cmd   *redis.IntCmd
	}
	var repair redis.Pipeliner
	var pending []cleanup
	for i := range batch {
		ch := &batch[i]
		pub := &ch.lease.pub
		ch.next, ch.stale, ch.blocked, ch.failed = nil, nil, false, false
		if ch.final {
			continue
		}
		ch.next = pub.keys
		if ch.row.RequestID != pub.id {
			ch.next = lookupKeys(ch.row.UserID, ch.row.RequestID)
		}
		if len(pub.uncertain) == 0 {
			continue
		}
		if !time.Now().Before(pub.uncertainUntil) {
			// No score on these retired aliases can still be visible.
			pub.uncertain = nil
			continue
		}
		for _, key := range pub.uncertain {
			if slices.Contains(pub.keys, key) || slices.Contains(ch.next, key) {
				continue
			}
			if repair == nil {
				repair = s.client.Pipeline()
			}
			pending = append(pending, cleanup{ch, repair.ZRem(ctx, key, member(ch.row))})
		}
	}
	if repair == nil {
		return false
	}
	repairCtx, cancel := context.WithTimeout(ctx, cacheTimeout/4)
	defer cancel()
	if _, err := repair.Exec(repairCtx); err != nil {
		// A transport failure may leave individual results unset.
		var serverErr redis.Error
		identified := false
		if errors.As(err, &serverErr) {
			for _, item := range pending {
				if item.cmd.Err() != nil {
					item.owner.blocked = true
					identified = true
				}
			}
		}
		if !identified {
			for _, item := range pending {
				item.owner.blocked = true
			}
		}
		return true
	}
	return false
}

func (s *Store) write(batch []change) error {
	ctx, cancel := context.WithTimeout(context.Background(), cacheTimeout)
	defer cancel()
	args := make([]any, 0, 2+len(batch)*20)
	args = append(args, s.ttl.Milliseconds(), len(batch))
	keys := make([]string, 0, len(batch)*8)
	indexes := make(map[string]*indexDelta, len(batch)*4)
	index := func(key string) *indexDelta {
		d := indexes[key]
		if d == nil {
			d = &indexDelta{}
			indexes[key] = d
		}
		return d
	}
	partial := s.prepareAliases(ctx, batch)
	for i := range batch {
		ch := &batch[i]
		r := ch.row
		pub := &ch.lease.pub
		id := member(r)
		keys = append(keys, rowPrefix+id, adminPrefix+id)
		pos := i + 1
		// A failed cleanup blocks another rename, not a renewal of the
		// already acknowledged ID. Leave blocked set so acknowledgement
		// below preserves the retired keys and their original expiry.
		if ch.blocked && (!pub.sent || pub.id != r.RequestID) {
			args = append(args, id, "", "", "skip")
			continue
		}
		if ch.final {
			args = append(args, id, "", "", "end")
		} else {
			value, err := json.Marshal(storedItem{Item: r.Item, Owner: r.UserID})
			if err != nil {
				return err
			}
			details, err := json.Marshal(storedDetails{r.AdminDetails, r.UserID, r.LiveID, r.APIKeyID})
			if err != nil {
				return err
			}
			mode := "content"
			if !pub.sent || pub.renew {
				mode = "renew"
			} else if pub.attempt != r.AttemptCount {
				mode = "account"
			}
			args = append(args, id, value, details, mode)
		}
		for _, key := range []string{allIndex, userIndex(r.UserID)} {
			d := index(key)
			if ch.final {
				d.remove = append(d.remove, pos)
			} else {
				d.live = append(d.live, pos)
			}
		}
		for _, key := range ch.next {
			d := index(key)
			d.live = append(d.live, pos)
		}
		for _, key := range pub.keys {
			if !slices.Contains(ch.next, key) {
				d := index(key)
				d.remove = append(d.remove, pos)
			}
		}
		if ch.final {
			for _, key := range pub.uncertain {
				if !slices.Contains(pub.keys, key) {
					d := index(key)
					d.remove = append(d.remove, pos)
				}
			}
		}
	}
	for key, d := range indexes {
		keys = append(keys, key)
		args = append(args, len(d.live))
		for _, pos := range d.live {
			args = append(args, pos)
		}
		args = append(args, len(d.remove))
		for _, pos := range d.remove {
			args = append(args, pos)
		}
	}
	if len(indexes) == 0 {
		return errIndexMaintenance
	}
	result, err := writeBatch.Run(ctx, s.client, keys, args...).Result()
	if err == nil {
		err = acknowledgeIndexes(result, keys, indexes, batch)
	}
	for i := range batch {
		ch := &batch[i]
		pub := &ch.lease.pub
		if ch.blocked {
			continue
		}
		pub.sent = true
		if err != nil {
			if !ch.final {
				pub.uncertain = ch.next
				pub.uncertainUntil = time.Now().Add(s.ttl)
			}
			continue
		}
		if ch.failed {
			partial = true
			if ch.final {
				continue
			}
			// The payload and unrelated buckets were committed. Keep only
			// failed removals, not the previous generation's entire history.
			pub.keys, pub.id = ch.next, ch.row.RequestID
			pub.uncertain = ch.stale
			pub.uncertainUntil = time.Now().Add(s.ttl)
			pub.renew = true
			continue
		}
		*pub = publication{sent: true, attempt: ch.row.AttemptCount, id: ch.row.RequestID, keys: ch.next}
	}
	if err != nil {
		return err
	}
	if partial {
		return errIndexMaintenance
	}
	return nil
}

// The fast path returns just the row count. A partial reply also identifies
// the failing KEYS positions, never their names or the underlying payloads.
func acknowledgeIndexes(result any, keys []string, indexes map[string]*indexDelta, batch []change) error {
	expected := int64(len(batch))
	if result == expected {
		return nil
	}
	failed, ok := result.([]any)
	if !ok || len(failed) < 2 || failed[0] != expected || len(failed) > len(indexes)+1 {
		return errWriteReply
	}
	var previous int64
	for _, v := range failed[1:] {
		k, valid := v.(int64)
		if !valid || k <= previous || k <= 2*expected || k > int64(len(keys)) {
			return errWriteReply
		}
		previous = k
		key := keys[k-1]
		d := indexes[key]
		for _, pos := range d.live {
			batch[pos-1].failed = true
		}
		for _, pos := range d.remove {
			ch := &batch[pos-1]
			ch.failed = true
			if !ch.final {
				ch.stale = append(ch.stale, key)
			}
		}
	}
	return nil
}
