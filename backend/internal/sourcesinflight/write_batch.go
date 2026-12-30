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
local clock = redis.call("TIME")
local now = clock[1] * 1000 + math.floor(clock[2] / 1000)
local ids, renew, drop = {}, {}, {}
local p = 3
for i = 1, n do
  local row, detail = KEYS[2*i-1], KEYS[2*i]
  local value, private, mode = ARGV[p+1], ARGV[p+2], ARGV[p+3]
  ids[i] = ARGV[p]
  p = p+4
  if mode == "end" then
    drop[#drop+1] = row
    drop[#drop+1] = detail
  elseif mode == "renew" or redis.call("PTTL", row) <= ttl/3 or redis.call("PTTL", detail) <= ttl/3 then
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
for k = 2*n+1, #KEYS do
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
    if not score or tonumber(score) <= now-ttl then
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
    if #adds == 0 and remaining <= ttl/3 then
      redis.call("PEXPIRE", key, ttl*2)
    elseif #adds > 0 then
      -- A template is a new set containing exactly these batch positions.
      -- No previously populated key or other scope's members can enter it.
      -- COPY preserves its TTL and never replaces an existing destination.
      local copied = false
      if remaining == -2 and #adds == 2*active then
        local signature = table.concat(ARGV, ",", first, first+active-1)
        local template = fresh[signature]
        if template then
          copied = redis.pcall("COPY", template, key) == 1
        else
          fresh[signature] = key
        end
      end
      if not copied then
        redis.call("ZADD", key, unpack(adds))
        if remaining <= ttl then redis.call("PEXPIRE", key, ttl*2) end
      end
      if remaining >= 0 then
        local stale = redis.call("ZRANGEBYSCORE", key, "-inf", now-ttl, "LIMIT", 0, 64)
        if #stale > 0 then redis.call("ZREM", key, unpack(stale)) end
      end
    end
  end
end
if #drop > 0 then redis.call("DEL", unpack(drop)) end
return n`)

// Only the single writer touches publication state. A failed command may
// have reached Redis, so keep its possible lookup keys as well as the last
// acknowledged set until the next successful update.
type publication struct {
	sent      bool
	renew     bool
	attempt   int
	id        string
	keys      []string
	uncertain []string
	retireBy  time.Time
}

type change struct {
	lease *Lease
	row   Record
	final bool
	next  []string
}

type indexDelta struct {
	live, remove []int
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
	var repair redis.Pipeliner
	for i := range batch {
		ch := &batch[i]
		r := ch.row
		pub := &ch.lease.pub
		id := member(r)
		keys = append(keys, rowPrefix+id, adminPrefix+id)
		pos := i + 1
		if ch.final {
			args = append(args, id, "", "", "end")
		} else {
			ch.next = pub.keys
			if r.RequestID != pub.id {
				ch.next = lookupKeys(r.UserID, r.RequestID)
			}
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
		for _, key := range pub.uncertain {
			if slices.Contains(pub.keys, key) || slices.Contains(ch.next, key) {
				continue
			}
			if ch.final {
				d := index(key)
				d.remove = append(d.remove, pos)
			} else {
				// Another rename after an ambiguous write: retire only the
				// unconfirmed aliases first, bounding the repair set even if
				// the next write also loses its reply.
				if repair == nil {
					repair = s.client.Pipeline()
				}
				repair.ZRem(ctx, key, id)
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
	if repair != nil {
		if _, err := repair.Exec(ctx); err != nil {
			return err
		}
	}
	written, err := writeBatch.Run(ctx, s.client, keys, args...).Int()
	if err == nil && written != len(batch) {
		err = errors.New("incomplete live usage batch acknowledgement")
	}
	for _, ch := range batch {
		pub := &ch.lease.pub
		pub.sent = true
		if err != nil {
			if !ch.final {
				pub.uncertain = ch.next
			}
			continue
		}
		*pub = publication{sent: true, attempt: ch.row.AttemptCount, id: ch.row.RequestID, keys: ch.next}
	}
	return err
}
