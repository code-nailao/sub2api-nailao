package sourcesinflight

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	namespace    = "sources:usage:live:v1:"
	allIndex     = namespace + "all"
	rowPrefix    = namespace + "row:"
	maxActive    = 8192
	batchSize    = 64
	cacheTimeout = 80 * time.Millisecond
	leaseTTL     = 30 * time.Second
)

func userIndex(id int64) string { return namespace + "user:" + strconv.FormatInt(id, 10) }
func member(r Record) string    { return strconv.FormatInt(r.UserID, 10) + ":" + r.LiveID }

// Score and expiry use Redis time, independent of clocks on draining and new
// serving processes. Both indexes expire even if their last writer crashes.
// Bound abandoned-member cleanup on a busy index as well.
const publish = `
local t = redis.call("TIME")
local now = t[1] * 1000 + math.floor(t[2] / 1000)
local ttl = tonumber(ARGV[2])
redis.call("SET", KEYS[1], ARGV[3], "PX", ttl)
for i = 2, 3 do
  local stale = redis.call("ZRANGEBYSCORE", KEYS[i], "-inf", now - ttl, "LIMIT", 0, 16)
  if #stale > 0 then redis.call("ZREM", KEYS[i], unpack(stale)) end
  redis.call("ZADD", KEYS[i], now, ARGV[1])
  redis.call("PEXPIRE", KEYS[i], ttl * 2)
end
return 1`

const remove = `
redis.call("DEL", KEYS[1])
redis.call("ZREM", KEYS[2], ARGV[1])
redis.call("ZREM", KEYS[3], ARGV[1])
return 1`

type Store struct {
	client           *redis.Client
	ttl              time.Duration
	mu               sync.Mutex
	active           map[*Lease]struct{}
	pending          map[*Lease]struct{}
	wake             chan struct{}
	stopped          chan struct{}
	closed           bool
	unavailableUntil time.Time
}

// New isolates the small observation pool from admission and billing. This
// process-local writer does no scheduling or scanning of other processes.
func New(base *redis.Client) *Store {
	if base == nil {
		return nil
	}
	src := base.Options()
	// Only copy connection settings. go-redis populates Options with its
	// own mutable push processor and pool maintenance state after dialing.
	opt := redis.Options{
		Addr: src.Addr, Network: src.Network, DB: src.DB, Protocol: src.Protocol,
		Username: src.Username, Password: src.Password, TLSConfig: src.TLSConfig,
		CredentialsProvider: src.CredentialsProvider, CredentialsProviderContext: src.CredentialsProviderContext,
		StreamingCredentialsProvider: src.StreamingCredentialsProvider,
		Dialer:                       src.Dialer,
	}
	opt.MinIdleConns, opt.PoolSize, opt.MaxActiveConns = 0, 4, 4
	opt.MaxRetries, opt.DialerRetries = -1, 1
	opt.DialTimeout, opt.ReadTimeout, opt.WriteTimeout = cacheTimeout, cacheTimeout, cacheTimeout
	opt.PoolTimeout, opt.ContextTimeoutEnabled = cacheTimeout, true
	return newStore(redis.NewClient(&opt), leaseTTL)
}

func newStore(client *redis.Client, ttl time.Duration) *Store {
	s := &Store{client: client, ttl: ttl, active: make(map[*Lease]struct{}), pending: make(map[*Lease]struct{}),
		wake: make(chan struct{}, 1), stopped: make(chan struct{})}
	go s.run()
	return s
}

func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.signal()
	s.mu.Unlock()
	<-s.stopped
	return s.client.Close()
}

// All mutation paths run under mu and only signal a coalesced local update.
// The single sender serializes renewals with final removal for each lease.
func (s *Store) enqueue(l *Lease) {
	if !s.closed {
		s.pending[l] = struct{}{}
		s.signal()
	}
}

func (s *Store) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Store) run() {
	defer close(s.stopped)
	tick := time.NewTicker(s.ttl / 3)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			s.mu.Lock()
			for l := range s.active {
				s.pending[l] = struct{}{}
			}
			s.mu.Unlock()
		case <-s.wake:
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return // unflushed rows have a short hard expiry
		}
		batch := make([]change, 0, min(len(s.pending), batchSize))
		now := time.Now().UTC()
		for l := range s.pending {
			delete(s.pending, l)
			final := l.ended && (l.tasks == 0 || !now.Before(l.settleUntil))
			if final {
				delete(s.active, l)
				if !l.published {
					continue
				}
			}
			l.published = true
			l.row.UpdatedAt = now
			batch = append(batch, change{l.row, final})
			if len(batch) == batchSize {
				break
			}
		}
		if len(s.pending) != 0 {
			s.signal()
		}
		s.mu.Unlock()
		if len(batch) != 0 {
			s.write(batch)
		}
	}
}

type change struct {
	row   Record
	final bool
}

func (s *Store) write(batch []change) {
	ctx, cancel := context.WithTimeout(context.Background(), cacheTimeout)
	defer cancel()
	pipe := s.client.Pipeline()
	for _, ch := range batch {
		id := member(ch.row)
		keys := []string{rowPrefix + id, userIndex(ch.row.UserID), allIndex}
		if ch.final {
			pipe.Eval(ctx, remove, keys, id)
		} else if data, err := json.Marshal(ch.row); err == nil {
			pipe.Eval(ctx, publish, keys, id, s.ttl.Milliseconds(), data)
		}
	}
	// No retries. A missed update heals at the next heartbeat, a missed
	// removal expires. Never feed a Redis outcome back into the request.
	if _, err := pipe.Exec(ctx); err != nil {
		// A read-only or partially failing cache can still serve old rows.
		// Do not present a known incomplete local projection as an empty list.
		s.mu.Lock()
		s.unavailableUntil = time.Now().Add(s.ttl)
		s.mu.Unlock()
	}
}
