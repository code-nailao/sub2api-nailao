package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

type snapshotCacheEntry struct {
	ETag        string
	Payload     any
	GeneratedAt time.Time
	ExpiresAt   time.Time
}

type snapshotCache struct {
	mu    sync.RWMutex
	ttl   time.Duration
	items map[string]snapshotCacheEntry
	sf    singleflight.Group

	loadsMu sync.Mutex
	loads   map[string]*snapshotCacheLoad
}

type snapshotCacheLoadResult struct {
	Entry snapshotCacheEntry
	Hit   bool
}

type snapshotCacheLoad struct {
	waiters int
	cancel  context.CancelFunc
	done    chan struct{}
	entry   snapshotCacheEntry
	err     error
}

func newSnapshotCache(ttl time.Duration) *snapshotCache {
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	return &snapshotCache{
		ttl:   ttl,
		items: make(map[string]snapshotCacheEntry),
	}
}

func (c *snapshotCache) Get(key string) (snapshotCacheEntry, bool) {
	if c == nil || key == "" {
		return snapshotCacheEntry{}, false
	}
	now := time.Now()

	c.mu.RLock()
	entry, ok := c.items[key]
	c.mu.RUnlock()
	if !ok {
		return snapshotCacheEntry{}, false
	}
	if now.After(entry.ExpiresAt) {
		c.mu.Lock()
		// A load may have replaced the expired entry after we released the read lock.
		entry, ok = c.items[key]
		if ok && time.Now().After(entry.ExpiresAt) {
			delete(c.items, key)
			ok = false
		}
		c.mu.Unlock()
		if !ok {
			return snapshotCacheEntry{}, false
		}
	}
	return entry, true
}

func (c *snapshotCache) pruneExpired() {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for key, entry := range c.items {
		if now.After(entry.ExpiresAt) {
			delete(c.items, key)
		}
	}
}

func (c *snapshotCache) Set(key string, payload any) snapshotCacheEntry {
	if c == nil {
		return snapshotCacheEntry{}
	}
	etag := buildETagFromAny(payload)
	now := time.Now()
	entry := snapshotCacheEntry{ETag: etag, Payload: payload, GeneratedAt: now.UTC(), ExpiresAt: now.Add(c.ttl)}
	if key == "" {
		return entry
	}
	c.mu.Lock()
	c.items[key] = entry
	c.mu.Unlock()
	return entry
}

func (c *snapshotCache) GetOrLoad(key string, load func() (any, error)) (snapshotCacheEntry, bool, error) {
	if load == nil {
		return snapshotCacheEntry{}, false, nil
	}
	if entry, ok := c.Get(key); ok {
		return entry, true, nil
	}
	if c == nil || key == "" {
		payload, err := load()
		if err != nil {
			return snapshotCacheEntry{}, false, err
		}
		return c.Set(key, payload), false, nil
	}

	value, err, _ := c.sf.Do(key, func() (any, error) {
		if entry, ok := c.Get(key); ok {
			return snapshotCacheLoadResult{Entry: entry, Hit: true}, nil
		}
		payload, err := load()
		if err != nil {
			return nil, err
		}
		return snapshotCacheLoadResult{Entry: c.Set(key, payload), Hit: false}, nil
	})
	if err != nil {
		return snapshotCacheEntry{}, false, err
	}
	result, ok := value.(snapshotCacheLoadResult)
	if !ok {
		return snapshotCacheEntry{}, false, nil
	}
	return result.Entry, result.Hit, nil
}

// GetOrLoadContext is used by caches whose callers can cancel independently.
// The shared query stops when its last waiter leaves or its own deadline expires.
func (c *snapshotCache) GetOrLoadContext(ctx context.Context, key string, timeout time.Duration, load func(context.Context) (any, error)) (snapshotCacheEntry, bool, error) {
	for {
		if err := ctx.Err(); err != nil {
			return snapshotCacheEntry{}, false, err
		}
		if entry, ok := c.Get(key); ok {
			return entry, true, nil
		}

		c.loadsMu.Lock()
		if entry, ok := c.Get(key); ok {
			c.loadsMu.Unlock()
			return entry, true, nil
		}
		pending := c.loads[key]
		if pending == nil {
			loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
			pending = &snapshotCacheLoad{cancel: cancel, done: make(chan struct{})}
			if c.loads == nil {
				c.loads = make(map[string]*snapshotCacheLoad)
			}
			c.loads[key] = pending
			go c.finishLoad(loadCtx, key, pending, load)
		} else if pending.waiters == 0 {
			// Wait for an abandoned query to stop before starting another for the same key.
			c.loadsMu.Unlock()
			select {
			case <-ctx.Done():
				return snapshotCacheEntry{}, false, ctx.Err()
			case <-pending.done:
				continue
			}
		}
		pending.waiters++
		c.loadsMu.Unlock()

		select {
		case <-pending.done:
			if err := ctx.Err(); err != nil {
				return snapshotCacheEntry{}, false, err
			}
			return pending.entry, false, pending.err
		case <-ctx.Done():
			c.loadsMu.Lock()
			pending.waiters--
			if pending.waiters == 0 {
				pending.cancel()
			}
			c.loadsMu.Unlock()
			return snapshotCacheEntry{}, false, ctx.Err()
		}
	}
}

func (c *snapshotCache) finishLoad(ctx context.Context, key string, pending *snapshotCacheLoad, load func(context.Context) (any, error)) {
	// This query runs outside the handler's recovery middleware.
	defer func() {
		if recover() != nil {
			slog.ErrorContext(ctx, "dashboard statistics query panicked", "stack", string(debug.Stack()))
			pending.err = errors.New("dashboard statistics query panicked")
		}
		pending.cancel()
		c.loadsMu.Lock()
		delete(c.loads, key)
		close(pending.done)
		c.loadsMu.Unlock()
	}()

	payload, err := load(ctx)
	if err != nil {
		pending.err = err
	} else if err := ctx.Err(); err != nil {
		pending.err = err
	} else {
		pending.entry = c.Set(key, payload)
	}
}

func buildETagFromAny(payload any) string {
	raw, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return "\"" + hex.EncodeToString(sum[:]) + "\""
}

func parseBoolQueryWithDefault(raw string, def bool) bool {
	value := strings.TrimSpace(strings.ToLower(raw))
	if value == "" {
		return def
	}
	switch value {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}
