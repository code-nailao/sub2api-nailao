package sourcesinflight

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/processrole"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	namespace    = "sources:usage:live:v2:"
	allIndex     = namespace + "all"
	rowPrefix    = namespace + "row:"
	adminPrefix  = namespace + "detail:"
	maxActive    = 8192
	batchSize    = 64
	cacheTimeout = 80 * time.Millisecond
	leaseTTL     = 30 * time.Second
)

func userIndex(id int64) string { return namespace + "user:" + strconv.FormatInt(id, 10) }
func member(r Record) string    { return strconv.FormatInt(r.UserID, 10) + ":" + r.LiveID }

// Keep labels and email off the personal read path. Both payloads are
// written atomically with matching owner, key, instance and TTL.
type storedItem struct {
	Item
	Owner int64 `json:"owner"`
}
type storedDetails struct {
	AdminDetails
	Owner    int64  `json:"owner"`
	LiveID   string `json:"live_id"`
	APIKeyID int64  `json:"api_key_id"`
}

// These short-lived lookup buckets keep targeted searches independent of
// the global list cap. Neither names nor request identifiers enter key names.
// Final matching always checks the full identifier and the authenticated scope.
func lookupIndex(scope, id string, prefix bool) string {
	id = bareID(id)
	kind := ":id:"
	if prefix {
		kind = ":prefix:"
		id = id[:min(len(id), 8)]
	}
	sum := sha256.Sum256([]byte(id))
	return scope + kind + hex.EncodeToString(sum[:16])
}

func lookupKeys(userID int64, id string) []string {
	if id == "" {
		return nil
	}
	user := userIndex(userID)
	keys := []string{lookupIndex(user, id, false), lookupIndex(allIndex, id, false)}
	if len(bareID(id)) >= 8 {
		keys = append(keys, lookupIndex(user, id, true), lookupIndex(allIndex, id, true))
	}
	return keys
}

// Score and expiry use Redis time, independent of clocks on draining and new
// serving processes. Both indexes expire even if their last writer crashes.
// Bound abandoned-member cleanup on a busy index as well.
const publish = `
local t = redis.call("TIME")
local now = t[1] * 1000 + math.floor(t[2] / 1000)
local ttl = tonumber(ARGV[2])
redis.call("SET", KEYS[1], ARGV[3], "PX", ttl)
redis.call("SET", KEYS[2], ARGV[4], "PX", ttl)
for i = 3, #KEYS do
  local stale = redis.call("ZRANGEBYSCORE", KEYS[i], "-inf", now - ttl, "LIMIT", 0, 16)
  if #stale > 0 then redis.call("ZREM", KEYS[i], unpack(stale)) end
  redis.call("ZADD", KEYS[i], now, ARGV[1])
  redis.call("PEXPIRE", KEYS[i], ttl * 2)
end
return 1`

const remove = `
redis.call("DEL", KEYS[1], KEYS[2])
for i = 3, #KEYS do redis.call("ZREM", KEYS[i], ARGV[1]) end
return 1`

type Store struct {
	client           *redis.Client
	reads            listReads
	ttl              time.Duration
	mu               sync.Mutex
	active           map[*Lease]struct{}
	pending          map[*Lease]struct{}
	wake             chan struct{}
	stopped          chan struct{}
	closed           bool
	unavailableUntil time.Time
	partialUntil     time.Time
	writer           string
	omitted          int
	report           bool
}

// New isolates the small observation pool from admission and billing. This
// process-local writer does no scheduling or scanning of other processes.
func New(base *redis.Client) *Store {
	return connect(base, processrole.Default().Role() != processrole.Background)
}

// NewReader cannot publish or attest for a serving process.
func NewReader(base *redis.Client) *Store { return connect(base, false) }

func connect(base *redis.Client, writer bool) *Store {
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
	const poolLimit = 8
	opt.MinIdleConns, opt.PoolSize, opt.MaxActiveConns = 0, poolLimit, poolLimit
	opt.MaxRetries, opt.DialerRetries = -1, 1
	opt.DialTimeout, opt.ReadTimeout, opt.WriteTimeout = cacheTimeout, cacheTimeout, cacheTimeout
	opt.PoolTimeout, opt.ContextTimeoutEnabled = cacheTimeout, true
	client := redis.NewClient(&opt)
	if !writer {
		return &Store{client: client, ttl: leaseTTL}
	}
	return newStore(client, leaseTTL)
}

func newStore(client *redis.Client, ttl time.Duration) *Store {
	s := &Store{client: client, ttl: ttl, writer: uuid.NewString(), report: true, active: make(map[*Lease]struct{}), pending: make(map[*Lease]struct{}),
		wake: make(chan struct{}, 1), stopped: make(chan struct{})}
	s.signal()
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
	clean := len(s.active) == 0 && s.omitted == 0 && time.Now().After(s.unavailableUntil)
	s.signal()
	s.mu.Unlock()
	if s.writer != "" {
		<-s.stopped
		if clean {
			s.leave()
		}
	}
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
	beat := time.NewTicker(heartbeatEvery)
	defer beat.Stop()
	for {
		select {
		case <-beat.C:
			s.mu.Lock()
			s.report = true
			s.mu.Unlock()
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
			final := l.ended && (l.tasks == 0 || (!l.workerStarted && !now.Before(l.settleUntil)))
			if final {
				delete(s.active, l)
				if !l.published {
					continue
				}
			}
			l.published = true
			l.row.UpdatedAt = now
			batch = append(batch, change{row: l.row, final: final, prior: l.publishedID})
			l.publishedID = l.row.RequestID
			if len(batch) == batchSize {
				break
			}
		}
		if len(s.pending) != 0 {
			s.signal()
		}
		report := s.report
		s.report = false
		s.mu.Unlock()
		if len(batch) != 0 {
			s.write(batch)
		}
		if report {
			s.mu.Lock()
			partial := s.omitted > 0 || time.Now().Before(s.partialUntil) || time.Now().Before(s.unavailableUntil)
			s.mu.Unlock()
			s.heartbeat(partial)
		}
	}
}

type change struct {
	row   Record
	final bool
	prior string
}

func (s *Store) write(batch []change) {
	ctx, cancel := context.WithTimeout(context.Background(), cacheTimeout)
	defer cancel()
	pipe := s.client.Pipeline()
	for _, ch := range batch {
		id := member(ch.row)
		keys := []string{rowPrefix + id, adminPrefix + id, userIndex(ch.row.UserID), allIndex}
		if ch.final {
			pipe.Eval(ctx, remove, append(keys, lookupKeys(ch.row.UserID, ch.prior)...), id)
			continue
		}
		if ch.prior != "" && bareID(ch.prior) != bareID(ch.row.RequestID) {
			for _, key := range lookupKeys(ch.row.UserID, ch.prior) {
				pipe.ZRem(ctx, key, id)
			}
		}
		data, err := json.Marshal(storedItem{Item: ch.row.Item, Owner: ch.row.UserID})
		if err != nil {
			continue
		}
		detail, err := json.Marshal(storedDetails{ch.row.AdminDetails, ch.row.UserID, ch.row.LiveID, ch.row.APIKeyID})
		if err != nil {
			continue
		}
		keys = append(keys, lookupKeys(ch.row.UserID, ch.row.RequestID)...)
		pipe.Eval(ctx, publish, keys, id, s.ttl.Milliseconds(), data, detail)
	}
	// No retries. A missed update heals at the next heartbeat, a missed
	// removal expires. Never feed a Redis outcome back into the request.
	if _, err := pipe.Exec(ctx); err != nil {
		// A read-only or partially failing cache can still serve old rows.
		// Do not present a known incomplete local projection as an empty list.
		s.mu.Lock()
		if time.Now().After(s.unavailableUntil) {
			s.report = true
			s.signal()
		}
		s.unavailableUntil = time.Now().Add(s.ttl)
		s.mu.Unlock()
	}
}
