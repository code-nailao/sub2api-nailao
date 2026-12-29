package service

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync/atomic"
)

// Both gateways share a repository but maintain independent per-process caches.
// Bound the invalidation index independently of the number of users. Bucket
// collisions cause only an extra cache miss. Old keys expire via the normal TTL.
const rateBuckets = 1024
const rateInvalidationPrefix = "group-rate:"

type UserGroupRateCacheVersions struct {
	buckets [2 * rateBuckets]atomic.Uint64
}

func (v *UserGroupRateCacheVersions) RateVersions() *UserGroupRateCacheVersions { return v }

func rateVersions(repo UserGroupRateRepository) *UserGroupRateCacheVersions {
	if provider, ok := repo.(interface {
		RateVersions() *UserGroupRateCacheVersions
	}); ok {
		return provider.RateVersions()
	}
	return nil
}

// The version scopes both the cache and singleflight so that a lookup which
// began before an edit cannot overwrite the result for a new request.
func (v *UserGroupRateCacheVersions) key(base string, userID, groupID int64) string {
	version := v.buckets[userID%rateBuckets].Load() + v.buckets[rateBuckets+groupID%rateBuckets].Load()
	if version == 0 {
		return base
	}
	return base + ":" + strconv.FormatUint(version, 10)
}

func (s *adminServiceImpl) invalidateRateOverrides(ctx context.Context, userID, groupID int64) {
	v := rateVersions(s.userGroupRateRepo)
	if v == nil {
		return
	}
	var bucket int64
	switch {
	case userID > 0:
		bucket = userID % rateBuckets
	case groupID > 0:
		bucket = rateBuckets + groupID%rateBuckets
	default:
		return
	}
	v.buckets[bucket].Add(1)
	// Reuse the existing subscriber. Only an opaque bucket number crosses
	// processes. A lost notification is bounded by the normal rate TTL.
	if publisher, ok := s.authCacheInvalidator.(interface{ publishRateInvalidation(context.Context, string) }); ok {
		publisher.publishRateInvalidation(ctx, rateInvalidationPrefix+strconv.FormatInt(bucket, 10))
	}
}

func (s *APIKeyService) publishRateInvalidation(ctx context.Context, message string) {
	if s == nil || s.cache == nil {
		return
	}
	if err := s.cache.PublishAuthCacheInvalidation(ctx, message); err != nil {
		slog.Warn("user group rate invalidation publish failed")
	}
}

func (s *APIKeyService) receiveRateInvalidation(message string) bool {
	raw, ok := strings.CutPrefix(message, rateInvalidationPrefix)
	if !ok {
		return false
	}
	v := rateVersions(s.userGroupRateRepo)
	if i, err := strconv.Atoi(raw); err == nil && v != nil && i >= 0 && i < len(v.buckets) {
		v.buckets[i].Add(1)
	}
	return true
}
