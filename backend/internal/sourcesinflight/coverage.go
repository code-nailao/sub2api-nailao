package sourcesinflight

import (
	"context"
	"time"
)

// Independent of request renewals. A reader never publishes a heartbeat.
// A healthy heartbeat is evidence only for this serving generation and
// interval. An isolated writer cannot reliably publish a failure marker, so
// reads also require positive, fresh evidence on the Redis clock.
// Do not forget a missing peer just because another writer kept renewing.
// Bound the roster and expire it only after all publications have ceased.
const (
	writersKey     = namespace + "writers"
	gapKey         = namespace + "gap"
	heartbeatEvery = time.Second
	heartbeatLease = 4 * heartbeatEvery
	rosterTTL      = 2 * leaseTTL
	maxWriters     = 64
)

const reportCoverage = `
local t = redis.call("TIME")
local now = t[1] * 1000 + math.floor(t[2] / 1000)
if not redis.call("ZSCORE", KEYS[1], ARGV[1]) and redis.call("ZCARD", KEYS[1]) >= tonumber(ARGV[5]) then
  redis.call("SET", KEYS[2], "1", "PX", ARGV[4])
  return 0
end
redis.call("ZADD", KEYS[1], now, ARGV[1])
redis.call("PEXPIRE", KEYS[1], ARGV[2])
if ARGV[3] == "1" then redis.call("SET", KEYS[2], "1", "PX", ARGV[4]) end
return 1`

func (s *Store) heartbeat(partial bool) {
	ctx, cancel := context.WithTimeout(context.Background(), cacheTimeout)
	defer cancel()
	// If this cannot reach Redis the existing positive lease expires.
	_ = s.client.Eval(ctx, reportCoverage, []string{writersKey, gapKey}, s.writer, rosterTTL.Milliseconds(), partial, heartbeatLease.Milliseconds(), maxWriters).Err()
}

func (s *Store) leave() {
	ctx, cancel := context.WithTimeout(context.Background(), cacheTimeout)
	defer cancel()
	_ = s.client.ZRem(ctx, writersKey, s.writer).Err()
}

// A rejected observation holds no entry in the writer's bounded maps. Keep
// reporting incomplete coverage until the last omitted request actually ends.
func (s *Store) omit() *Lease {
	s.omitted++
	s.partialUntil = time.Now().Add(heartbeatLease)
	if s.omitted == 1 {
		s.report = true
		s.signal()
	}
	return &Lease{store: s, omitted: true}
}
