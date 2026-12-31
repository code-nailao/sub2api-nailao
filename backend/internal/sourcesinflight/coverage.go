package sourcesinflight

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// Independent of request renewals. A reader never publishes a heartbeat.
// A healthy heartbeat is evidence only for this serving generation and
// interval. An isolated writer cannot reliably publish a failure marker, so
// reads also require positive, fresh evidence on the Redis clock.
// A missing generation remains partial for its own roster lease. A live peer
// cannot extend that generation forever just by refreshing the shared key.
const (
	writersKey     = namespace + "writers"
	gapKey         = namespace + "gap"
	heartbeatEvery = time.Second
	heartbeatLease = 4 * heartbeatEvery
	rosterTTL      = 2 * leaseTTL
	maxWriters     = 64
)

var reportCoverage = redis.NewScript(`
local t = redis.call("TIME")
local now = t[1] * 1000 + math.floor(t[2] / 1000)
local expired = redis.call("ZRANGEBYSCORE", KEYS[1], "-inf", now - tonumber(ARGV[2]), "LIMIT", 0, ARGV[5])
if #expired > 0 then redis.call("ZREM", KEYS[1], unpack(expired)) end
if not redis.call("ZSCORE", KEYS[1], ARGV[1]) and redis.call("ZCARD", KEYS[1]) >= tonumber(ARGV[5]) then
  redis.call("SET", KEYS[2], "1", "PX", ARGV[4])
  return 0
end
redis.call("ZADD", KEYS[1], now, ARGV[1])
-- Each generation still expires by score. Only the container can
-- outlive the last score by one heartbeat lease, with no request data.
local lifetime = tonumber(ARGV[2])
if redis.call("PTTL", KEYS[1]) <= lifetime then
  redis.call("PEXPIRE", KEYS[1], lifetime + tonumber(ARGV[4]))
end
if ARGV[3] == "1" then redis.call("SET", KEYS[2], "1", "PX", ARGV[4]) end
return 1`)

func (s *Store) heartbeat(partial bool) {
	ctx, cancel := context.WithTimeout(context.Background(), cacheTimeout)
	defer cancel()
	// If this cannot reach Redis the existing positive lease expires.
	_ = reportCoverage.Run(ctx, s.client, []string{writersKey, gapKey}, s.writer, rosterTTL.Milliseconds(), partial, heartbeatLease.Milliseconds(), maxWriters).Err()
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
