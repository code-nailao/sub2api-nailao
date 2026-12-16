package repository

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/redis/go-redis/v9"
)

const (
	sourcesDashboardFreshTTL      = time.Minute
	sourcesDashboardHistoryTTL    = 26 * time.Hour
	sourcesDashboardRedisTimeout  = 200 * time.Millisecond
	sourcesDashboardMaxEntryBytes = 2 << 20
	sourcesDashboardMaxFlights    = 64
)

var errSourcesDashboardBusy = infraerrors.TooManyRequests("USAGE_STATS_BUSY",
	"Dashboard statistics are busy. Please try again shortly.").WithMetadata(map[string]string{"retry_after": "2"})

type sourcesDashboardValidator func(context.Context, int64, time.Time, time.Time, []sourcesUserDay) (bool, error)

type sourcesDashboardCache struct {
	client                    *redis.Client
	keyPrefix                 string
	validate                  sourcesDashboardValidator
	slots                     chan struct{}
	queueTimeout, loadTimeout time.Duration

	mu      sync.Mutex
	flights map[string]*sourcesDashboardFlight
}

type sourcesDashboardFlight struct {
	done    chan struct{}
	waiters int
	cancel  context.CancelFunc
	days    []sourcesUserDay
	err     error
}

func newSourcesDashboardCache(client *redis.Client, validate ...sourcesDashboardValidator) *sourcesDashboardCache {
	c := &sourcesDashboardCache{
		keyPrefix: "sub2api:", slots: make(chan struct{}, 8),
		queueTimeout: 8 * time.Second, loadTimeout: 90 * time.Second,
		flights: make(map[string]*sourcesDashboardFlight),
	}
	if client != nil {
		c.client = client.WithTimeout(sourcesDashboardRedisTimeout)
	}
	if len(validate) > 0 {
		c.validate = validate[0]
	}
	return c
}

func (c *sourcesDashboardCache) key(userID int64, zone string, start, end time.Time) string {
	prefix := strings.TrimSpace(c.keyPrefix)
	if prefix != "" && !strings.HasSuffix(prefix, ":") {
		prefix += ":"
	}
	scope := fmt.Sprintf("%d/%s/%s/%s", userID, start.UTC().Format(time.RFC3339Nano), end.UTC().Format(time.RFC3339Nano), zone)
	return fmt.Sprintf("%sdashboard:user:days:v1:%x", prefix, sha256.Sum256([]byte(scope)))
}

// The overview and calendar share a closed-history read and an open-today read.
// Cancel the shared load only when its last waiter leaves.
func (c *sourcesDashboardCache) load(ctx context.Context, userID int64, zone string, start, end time.Time, loader func(context.Context) ([]sourcesUserDay, error)) ([]sourcesUserDay, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c == nil {
		return loader(ctx)
	}
	key := c.key(userID, zone, start, end)
	c.mu.Lock()
	f := c.flights[key]
	if f == nil {
		if len(c.flights) >= sourcesDashboardMaxFlights {
			c.mu.Unlock()
			return nil, errSourcesDashboardBusy
		}
		base, cancel := context.WithCancel(context.WithoutCancel(ctx))
		f = &sourcesDashboardFlight{done: make(chan struct{}), cancel: cancel}
		c.flights[key] = f
		go func() {
			defer func() {
				if recover() != nil {
					f.days = nil
					f.err = errors.New("dashboard query failed")
				}
				cancel()
				c.mu.Lock()
				if c.flights[key] == f {
					delete(c.flights, key)
				}
				close(f.done)
				c.mu.Unlock()
			}()
			f.days, f.err = c.fetch(base, key, userID, start, end, loader)
		}()
	}
	f.waiters++
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		c.mu.Lock()
		f.waiters--
		if f.waiters == 0 && c.flights[key] == f {
			delete(c.flights, key)
			f.cancel()
		}
		c.mu.Unlock()
		return nil, ctx.Err()
	case <-f.done:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if f.err != nil {
			return nil, f.err
		}
		days := slices.Clone(f.days)
		for i := range days {
			days[i].ByPlatform = slices.Clone(days[i].ByPlatform)
			days[i].PlatformSources = slices.Clone(days[i].PlatformSources)
		}
		return days, nil
	}
}

func (c *sourcesDashboardCache) fetch(ctx context.Context, key string, userID int64, start, end time.Time, loader func(context.Context) ([]sourcesUserDay, error)) ([]sourcesUserDay, error) {
	history := !end.IsZero() && c.validate != nil
	days, digest, fresh := c.cached(ctx, key, history)
	if fresh {
		return days, nil
	}
	timer := time.NewTimer(c.queueTimeout)
	defer timer.Stop()
	select {
	case c.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, errSourcesDashboardBusy
	}
	var verified bool
	var err error
	func() {
		defer func() { <-c.slots }()
		dbCtx, cancel := context.WithTimeout(ctx, c.loadTimeout)
		defer cancel()
		if history && digest != "" {
			verified, err = c.validate(dbCtx, userID, start, end, days)
		}
		if !verified && err == nil && dbCtx.Err() == nil {
			days, err = loader(dbCtx)
		}
		if errors.Is(dbCtx.Err(), context.DeadlineExceeded) {
			err = errSourcesDashboardBusy
		} else if dbCtx.Err() != nil {
			err = dbCtx.Err()
		}
	}()
	if err != nil {
		return nil, err
	}
	if c.client == nil || ctx.Err() != nil {
		return days, nil
	}
	writeCtx, cancel := context.WithTimeout(ctx, sourcesDashboardRedisTimeout)
	defer cancel()
	// A successful check renews only the short freshness marker. The history
	// payload still expires 26 hours after the initial read.
	if verified {
		_ = c.client.Set(writeCtx, key+":fresh", digest, sourcesDashboardFreshTTL).Err()
		return days, nil
	}
	raw, err := json.Marshal(days)
	if err != nil || len(raw) > sourcesDashboardMaxEntryBytes {
		return days, nil
	}
	entry := sourcesDashboardEntry{Data: raw, Digest: sourcesDashboardDigest(key, raw)}
	encoded, err := json.Marshal(entry)
	if err != nil || len(encoded) > sourcesDashboardMaxEntryBytes {
		return days, nil
	}
	if history {
		p := c.client.Pipeline()
		p.Set(writeCtx, key, encoded, sourcesDashboardHistoryTTL)
		p.Set(writeCtx, key+":fresh", entry.Digest, sourcesDashboardFreshTTL)
		_, _ = p.Exec(writeCtx)
	} else {
		_ = c.client.Set(writeCtx, key, encoded, sourcesDashboardFreshTTL).Err()
	}
	return days, nil
}

type sourcesDashboardEntry struct {
	Data   json.RawMessage `json:"data"`
	Digest string          `json:"digest"`
}

// Bind every payload and validation marker to its exact user, zone and range.
func sourcesDashboardDigest(key string, data []byte) string {
	h := sha256.New()
	_, _ = h.Write([]byte(key))
	_, _ = h.Write(data)
	return fmt.Sprintf("%x", h.Sum(nil))
}

func (c *sourcesDashboardCache) cached(ctx context.Context, key string, history bool) ([]sourcesUserDay, string, bool) {
	if c.client == nil {
		return nil, "", false
	}
	readCtx, cancel := context.WithTimeout(ctx, sourcesDashboardRedisTimeout)
	defer cancel()
	p := c.client.Pipeline()
	// GETRANGE is inclusive. Read at most one byte beyond the supported size.
	data := p.GetRange(readCtx, key, 0, sourcesDashboardMaxEntryBytes)
	var marker *redis.StringCmd
	if history {
		marker = p.GetRange(readCtx, key+":fresh", 0, sha256.Size*2)
	}
	if _, err := p.Exec(readCtx); err != nil || len(data.Val()) == 0 || len(data.Val()) > sourcesDashboardMaxEntryBytes {
		return nil, "", false
	}
	var entry sourcesDashboardEntry
	var days []sourcesUserDay
	if json.Unmarshal([]byte(data.Val()), &entry) != nil || entry.Digest != sourcesDashboardDigest(key, entry.Data) || json.Unmarshal(entry.Data, &days) != nil {
		return nil, "", false
	}
	return days, entry.Digest, !history || marker.Val() == entry.Digest
}
