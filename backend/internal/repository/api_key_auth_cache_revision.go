package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Only invalidations create revision keys. Bound their number independently
// of credential cardinality. A collision can discard an unrelated fill, but
// snapshots, invalidations and singleflight always use the full digest.
func authRevisionKey(key string) string {
	return "apikey:auth-revision:" + key[:min(4, len(key))]
}

func (c *apiKeyCache) invalidateAuthCache(ctx context.Context, key string) error {
	_, err := c.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.Set(ctx, authRevisionKey(key), uuid.NewString(), 0)
		p.Del(ctx, apiKeyAuthCacheKey(key))
		return nil
	})
	return err
}

// Read the revision and data from one Redis snapshot, including on misses.
// A local-only cache still needs the revision when requests can be coalesced.
func (c *apiKeyCache) ReadAuthCache(ctx context.Context, key string, withEntry bool) (*service.APIKeyAuthCacheEntry, string, error) {
	if !withEntry {
		rev, err := c.rdb.Get(ctx, authRevisionKey(key)).Result()
		if err == redis.Nil {
			return nil, "", nil
		}
		return nil, rev, err
	}
	values, err := c.rdb.MGet(ctx, authRevisionKey(key), apiKeyAuthCacheKey(key)).Result()
	if err != nil {
		return nil, "", err
	}
	revision, _ := values[0].(string)
	data, ok := values[1].(string)
	if !ok {
		return nil, revision, nil
	}
	var entry service.APIKeyAuthCacheEntry
	if err := json.Unmarshal([]byte(data), &entry); err != nil {
		return nil, revision, nil
	}
	return &entry, revision, nil
}

// Checking before a separate SET would let an invalidation race the write.
var storeAuthCacheIfCurrent = redis.NewScript(`
if (redis.call('GET', KEYS[1]) or '') ~= ARGV[1] then return 0 end
if tonumber(ARGV[3]) > 0 then redis.call('SET', KEYS[2], ARGV[2], 'PX', ARGV[3]) end
return 1
`)

func (c *apiKeyCache) StoreAuthCacheIfCurrent(ctx context.Context, key, revision string, entry *service.APIKeyAuthCacheEntry, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		_, current, err := c.ReadAuthCache(ctx, key, false)
		return err == nil && current == revision, err
	}
	payload, err := json.Marshal(entry)
	if err != nil {
		return false, err
	}
	return storeAuthCacheIfCurrent.Run(ctx, c.rdb, []string{authRevisionKey(key), apiKeyAuthCacheKey(key)}, revision, payload, max(1, ttl.Milliseconds())).Bool()
}
