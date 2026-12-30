package sourcesinflight

import (
	"crypto/sha256"
	"encoding/hex"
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
	s.signal()
	s.mu.Unlock()
	if s.writer != "" {
		<-s.stopped
		s.mu.Lock()
		clean := len(s.active) == 0 && s.omitted == 0 && time.Now().After(s.unavailableUntil)
		s.active, s.pending = nil, nil
		s.mu.Unlock()
		if clean {
			s.leave()
		}
	}
	return s.client.Close()
}

// All mutation paths run under mu and only signal a coalesced local update.
// The single sender serializes renewals with final removal for each lease.
func (s *Store) enqueue(l *Lease) {
	if s.closed {
		return
	}
	empty := len(s.pending) == 0
	s.pending[l] = struct{}{}
	if empty {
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
	repair := make(map[*Lease]struct{})
	for {
		var renew, heartbeat bool
		select {
		case <-beat.C:
			heartbeat = true
		case <-tick.C:
			renew = true
		case <-s.wake:
		}
		s.mu.Lock()
		if s.closed && len(s.pending) == 0 {
			s.mu.Unlock()
			return
		}
		if renew && !s.closed {
			for l := range s.active {
				// The script checks the actual remaining lease on every
				// tick. Forced renewals are reserved for uncertain writes.
				s.pending[l] = struct{}{}
			}
		}
		now := time.Now().UTC()
		if heartbeat && !s.closed {
			for l := range repair {
				// After the bounded repair window only the normal renewal
				// tick revisits a still-active row. Final deletes expire separately.
				if now.Before(l.pub.retryUntil) {
					s.pending[l] = struct{}{}
				}
			}
		}

		batch := make([]change, 0, min(len(s.pending), batchSize))
		for l := range s.pending {
			delete(s.pending, l)
			pub := &l.pub
			final := !pub.retireBy.IsZero() || l.ended && (l.tasks == 0 || (!l.workerStarted && !now.Before(l.settleUntil)))
			if final {
				if !pub.sent || (!pub.retireBy.IsZero() && !now.Before(pub.retireBy)) {
					delete(s.active, l)
					delete(repair, l)
					continue
				}
				// Retrying deletion needs only the instance and hashed index
				// names. Do not keep a finished payload or refresh its TTL.
				if pub.retireBy.IsZero() {
					pub.retireBy = now.Add(s.ttl)
					pub.id = ""
					l.row = Record{UserID: l.row.UserID, Item: Item{LiveID: l.row.LiveID}}
				}
			} else if s.closed {
				continue
			}
			l.row.UpdatedAt = now
			batch = append(batch, change{lease: l, row: l.row, final: final})
			if len(batch) == batchSize {
				break
			}
		}
		drained := s.closed && len(s.pending) == 0
		if len(s.pending) != 0 {
			s.signal()
		}
		report := s.report || heartbeat
		s.report = false
		s.mu.Unlock()
		if len(batch) > 0 {
			err := s.write(batch)
			partialError := err == errIndexMaintenance
			now = time.Now()
			s.mu.Lock()
			for _, ch := range batch {
				if err != nil && (!partialError || ch.blocked || ch.failed) {
					if ch.lease.pub.retryUntil.IsZero() {
						ch.lease.pub.retryUntil = now.Add(s.ttl)
					}
					ch.lease.pub.renew = true
					repair[ch.lease] = struct{}{}
					continue
				}
				delete(repair, ch.lease)
				if ch.final {
					delete(s.active, ch.lease)
					delete(s.pending, ch.lease)
				}
			}
			if partialError {
				// Healthy rows remain readable, but collection is incomplete.
				if now.After(s.partialUntil) {
					report = true
				}
				s.partialUntil = now.Add(heartbeatLease)
			} else if err != nil {
				// Only disposable observations are repaired. Never replay a
				// gateway request or feed a Redis error back into settlement.
				if now.After(s.unavailableUntil) {
					report = true
				}
				s.unavailableUntil = now.Add(s.ttl)
			}
			drained = s.closed && ((err != nil && !partialError) || len(s.pending) == 0)
			s.mu.Unlock()
		}
		if drained {
			return
		}
		if report {
			s.mu.Lock()
			partial := s.omitted > 0 || len(repair) > 0 || time.Now().Before(s.partialUntil) || time.Now().Before(s.unavailableUntil)
			s.mu.Unlock()
			s.heartbeat(partial)
		}
	}
}
