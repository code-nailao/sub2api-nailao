package service

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/dgraph-io/ristretto"
)

// The production Redis cache supports an atomic read and conditional fill.
// Keep APIKeyCache usable by in-process implementations as well.
type revisionedAuthCache interface {
	ReadAuthCache(ctx context.Context, key string, withEntry bool) (*APIKeyAuthCacheEntry, string, error)
	StoreAuthCacheIfCurrent(ctx context.Context, key, revision string, entry *APIKeyAuthCacheEntry, ttl time.Duration) (bool, error)
}

// A fixed number of stripes bounds memory even for arbitrary invalid keys.
// Slots are never used to identify a credential or its permissions.
type authCacheRevisions [4096]authCacheStripe

type authCacheStripe struct {
	sync.Mutex
	version     uint64
	bypassUntil time.Time
}

func (s *APIKeyService) authStripe(key string) *authCacheStripe {
	n, _ := strconv.ParseUint(key[:min(3, len(key))], 16, 12)
	return &s.authCfg.revisions[n]
}

type authRead struct {
	key     string
	version uint64
	remote  string
}

type localAuthEntry struct {
	authRead
	entry *APIKeyAuthCacheEntry
}

func (s *APIKeyService) invalidateLocalAuthCache(key string) {
	if s == nil || s.authCfg.revisions == nil {
		return
	}
	stripe := s.authStripe(key)
	stripe.Lock()
	defer stripe.Unlock()
	s.dropAuthEntryLocked(key, stripe, false)
}

func (s *APIKeyService) dropAuthEntryLocked(key string, stripe *authCacheStripe, failed bool) {
	stripe.version++
	if failed {
		// A failed delete can leave an old value in Redis. Do not trust that
		// stripe for the maximum jittered lifetime, even after reconnecting.
		stripe.bypassUntil = time.Now().Add(2 * s.authCfg.l2TTL)
	}
	if s.authCacheL1 != nil {
		s.authCacheL1.Del(key)
	}
	if s.authNegativeCacheL1 != nil {
		s.authNegativeCacheL1.Del(key)
	}
}

func (s *APIKeyService) deleteAuthCache(ctx context.Context, key string) {
	if s.cache == nil {
		s.invalidateLocalAuthCache(key)
		return
	}
	if s.authCfg.revisions == nil {
		_ = s.cache.DeleteAuthCache(ctx, key)
	} else {
		stripe := s.authStripe(key)
		// Only the legacy in-process implementation needs serialization with
		// SetAuthCache. Redis compares revisions atomically, outside this lock.
		_, atomicWrite := s.cache.(revisionedAuthCache)
		if !atomicWrite {
			stripe.Lock()
		}
		err := s.cache.DeleteAuthCache(ctx, key)
		if atomicWrite {
			stripe.Lock()
		}
		s.dropAuthEntryLocked(key, stripe, err != nil)
		stripe.Unlock()
	}
	_ = s.cache.PublishAuthCacheInvalidation(ctx, key)
}

func (s *APIKeyService) authKeyForRequest(ctx context.Context, key string) (*APIKey, error) {
	read := authRead{key: s.authCacheKey(key)}
	source, entry := s.readAuthCache(ctx, &read)
	var quote *AuthToolQuote
	// Only the entry is shared. A caller that joined a flight must check its
	// own authority and rate, just as it would on an L1 or L2 hit.
	leader := false
	if entry == nil {
		load := func() (*APIKeyAuthCacheEntry, error) {
			leader = true
			fresh, q, err := s.loadVerifiedAuth(ctx, key, read.key, 2)
			if err != nil {
				return nil, err
			}
			quote = q
			if source != authBypass {
				s.fillAuthCache(ctx, read, fresh)
			}
			return fresh, nil
		}
		var err error
		if s.authCfg.singleflight && source != authBypass {
			flight := read.key + ":" + strconv.FormatUint(read.version, 10) + ":" + read.remote
			var value any
			value, err, _ = s.authGroup.Do(flight, func() (any, error) { return load() })
			entry, _ = value.(*APIKeyAuthCacheEntry)
		} else {
			entry, err = load()
		}
		if err != nil {
			return nil, err
		}
	}
	if !leader {
		var err error
		quote, err = s.authToolQuote(ctx, read.key, entry)
		if err != nil {
			return nil, err
		}
		if quote != nil && !quote.Current {
			// Do not rejoin this revision's flight or splice a current override
			// into a stale group. Spend the remaining attempt on a full read.
			s.deleteAuthCache(ctx, read.key)
			entry, quote, err = s.loadVerifiedAuth(ctx, key, read.key, 1)
			if err != nil {
				return nil, err
			}
		} else if source == authL2 {
			s.saveLocalAuth(read, entry)
		}
	}
	apiKey, used, err := s.applyAuthCacheEntry(key, entry)
	if err != nil {
		return nil, fmt.Errorf("get api key: %w", err)
	}
	if !used {
		return nil, ErrAPIKeyNotFound
	}
	if quote != nil {
		rate := apiKey.Group.RateMultiplier
		if quote.Override != nil {
			rate = *quote.Override
		}
		if err := apiKey.Group.FreezeSmartRouteRate(apiKey.UserID, rate); err != nil {
			return nil, err
		}
	}
	return apiKey, nil
}

type authSource int

const (
	authMiss authSource = iota
	authL1
	authL2
	authBypass
)

func (s *APIKeyService) readAuthCache(ctx context.Context, read *authRead) (authSource, *APIKeyAuthCacheEntry) {
	if s.authCfg.revisions == nil {
		return authBypass, nil
	}
	stripe := s.authStripe(read.key)
	stripe.Lock()
	read.version = stripe.version
	bypass := time.Now().Before(stripe.bypassUntil)
	stripe.Unlock()
	if bypass {
		return authBypass, nil
	}
	cache, _ := s.cache.(revisionedAuthCache)
	for _, local := range []*ristretto.Cache{s.authCacheL1, s.authNegativeCacheL1} {
		if local == nil {
			continue
		}
		val, _ := local.Get(read.key)
		hit, ok := val.(*localAuthEntry)
		if !ok || hit.key != read.key || hit.version != read.version {
			continue
		}
		// A disabled group can be re-enabled before Pub/Sub arrives. Enabled
		// direct groups are checked against the primary database below.
		if snap := hit.entry.Snapshot; cache != nil && snap != nil && snap.Group != nil &&
			snap.Group.Platform == PlatformDeepseek && !snap.Group.DeepSeekTools.Enabled && len(snap.RouteGroupIDs) == 0 {
			_, revision, err := cache.ReadAuthCache(ctx, read.key, false)
			if err != nil {
				return authBypass, nil
			}
			if revision != hit.remote {
				break
			}
		}
		return authL1, hit.entry
	}
	var entry *APIKeyAuthCacheEntry
	if cache != nil && (s.authCfg.l2Enabled() || s.authCfg.singleflight || s.authCacheL1 != nil) {
		var err error
		entry, read.remote, err = cache.ReadAuthCache(ctx, read.key, s.authCfg.l2Enabled())
		if err != nil {
			return authBypass, nil
		}
	} else if s.cache != nil && s.authCfg.l2Enabled() {
		if e, err := s.cache.GetAuthCache(ctx, read.key); err == nil {
			entry = e
		}
	}
	if entry != nil && (entry.NotFound || entry.Snapshot != nil && entry.Snapshot.Version == apiKeyAuthSnapshotVersion) {
		return authL2, entry
	}
	return authMiss, nil
}

func (s *APIKeyService) fillAuthCache(ctx context.Context, read authRead, entry *APIKeyAuthCacheEntry) {
	// Untrusted misses stay in bounded local memory, never in Redis.
	if !entry.NotFound {
		cache, _ := s.cache.(revisionedAuthCache)
		ttl := s.authCfg.jitterTTL(s.authCfg.l2TTL)
		if cache != nil && (s.authCfg.l2Enabled() || s.authCacheL1 != nil) {
			stripe := s.authStripe(read.key)
			stripe.Lock()
			current := stripe.version == read.version
			stripe.Unlock()
			if !current {
				return
			}
			if ok, err := cache.StoreAuthCacheIfCurrent(ctx, read.key, read.remote, entry, ttl); err != nil || !ok {
				return
			}
		} else if s.cache != nil && s.authCfg.l2Enabled() {
			stripe := s.authStripe(read.key)
			stripe.Lock()
			if read.version == stripe.version {
				_ = s.cache.SetAuthCache(ctx, read.key, entry, ttl)
			}
			stripe.Unlock()
		}
	}
	s.saveLocalAuth(read, entry)
}

func (s *APIKeyService) saveLocalAuth(read authRead, entry *APIKeyAuthCacheEntry) {
	cache, ttl := s.authCacheL1, s.authCfg.l1TTL
	if entry.NotFound {
		cache, ttl = s.authNegativeCacheL1, s.authCfg.negativeTTL
	}
	if cache == nil {
		return
	}
	stripe := s.authStripe(read.key)
	stripe.Lock()
	defer stripe.Unlock()
	if read.version == stripe.version {
		_ = cache.SetWithTTL(read.key, &localAuthEntry{authRead: read, entry: entry}, 1, s.authCfg.jitterTTL(ttl))
	}
}
