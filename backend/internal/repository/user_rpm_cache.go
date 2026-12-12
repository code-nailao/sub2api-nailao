package repository

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

// 用户/分组级 RPM 计数器 Redis 实现。
//
// 设计说明：
//   - key 形式：rpm:ug:{uid}:{gid}:{minute}、rpm:u:{uid}:{minute}
//   - 时间来源：由 Redis TIME 决定当前分钟，客户端只预测用于路由的完整 key。
//   - 原子操作：仅访问显式传入的单个 key，保持原有键名和分片。
//   - TTL：120s，覆盖当前分钟窗口 + 少量冗余。
//   - 返回值语义：超限判断由调用方（billing_cache_service.checkRPM）与 RPMLimit 比较完成。
const (
	userGroupRPMKeyPrefix = "rpm:ug:"
	userRPMKeyPrefix      = "rpm:u:"

	userRPMKeyTTL = 120 * time.Second
)

type userRPMCacheImpl struct {
	rdb *redis.Client
}

// NewUserRPMCache 创建用户/分组级 RPM 计数器。
func NewUserRPMCache(rdb *redis.Client) service.UserRPMCache {
	return &userRPMCacheImpl{rdb: rdb}
}

// minuteTS 获取当前 Redis 服务端分钟时间戳。
func (c *userRPMCacheImpl) minuteTS(ctx context.Context) (int64, error) {
	t, err := c.rdb.Time(ctx).Result()
	if err != nil {
		return 0, fmt.Errorf("redis TIME: %w", err)
	}
	return t.Unix() / 60, nil
}

// Check the proposed minute and whether Lua can return the count exactly.
// A nil reply leaves the counter untouched. Pass the full key in KEYS so
// routing does not depend on a key computed inside the script.
const incrementUserRPMIfCurrent = `
redis.replicate_commands()
if math.floor(redis.call('TIME')[1] / 60) ~= tonumber(ARGV[1]) then return false end
local raw = redis.pcall('GET', KEYS[1])
if type(raw) == 'table' then return false end
local previous = tonumber(raw)
if previous and math.abs(previous) >= 9007199254740992 then return false end
local count = redis.pcall('INCR', KEYS[1])
redis.call('EXPIRE', KEYS[1], ARGV[2])
return count
`

func (c *userRPMCacheImpl) increment(ctx context.Context, prefix string) (int, error) {
	minute := time.Now().Unix() / 60
	key := prefix + strconv.FormatInt(minute, 10)
	// Keep the transaction pipeline's no-replay-on-read-error behavior for
	// this non-idempotent operation. Never retry an ambiguous INCR result.
	pipe := c.rdb.TxPipeline()
	count := pipe.Eval(ctx, incrementUserRPMIfCurrent, []string{key}, minute, int(userRPMKeyTTL/time.Second))
	_, err := pipe.Exec(ctx)
	if err == nil {
		return count.Int()
	}
	// A nil script reply or a discarded MULTI proves no increment occurred.
	if err != redis.Nil && !redis.HasErrorPrefix(err, "EXECABORT") {
		return 0, fmt.Errorf("user rpm increment: %w", err)
	}
	// The original transaction uses server time and returns the exact integer.
	minute, err = c.minuteTS(ctx)
	if err != nil {
		return 0, err
	}
	key = prefix + strconv.FormatInt(minute, 10)
	pipe = c.rdb.TxPipeline()
	incr := pipe.Incr(ctx, key)
	pipe.Expire(ctx, key, userRPMKeyTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, fmt.Errorf("user rpm increment: %w", err)
	}
	return int(incr.Val()), nil
}

// IncrementUserGroupRPM 递增 (user, group) 分钟计数。
func (c *userRPMCacheImpl) IncrementUserGroupRPM(ctx context.Context, userID, groupID int64) (int, error) {
	return c.increment(ctx, fmt.Sprintf("%s%d:%d:", userGroupRPMKeyPrefix, userID, groupID))
}

// IncrementUserRPM 递增用户分钟计数。
func (c *userRPMCacheImpl) IncrementUserRPM(ctx context.Context, userID int64) (int, error) {
	return c.increment(ctx, fmt.Sprintf("%s%d:", userRPMKeyPrefix, userID))
}

// GetUserGroupRPM 获取 (user, group) 当前分钟已用 RPM（只读）。
func (c *userRPMCacheImpl) GetUserGroupRPM(ctx context.Context, userID, groupID int64) (int, error) {
	minute, err := c.minuteTS(ctx)
	if err != nil {
		return 0, err
	}
	key := fmt.Sprintf("%s%d:%d:%d", userGroupRPMKeyPrefix, userID, groupID, minute)
	val, err := c.rdb.Get(ctx, key).Int()
	if err == redis.Nil {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("user group rpm get: %w", err)
	}
	return val, nil
}

// GetUserRPM 获取用户当前分钟已用 RPM（只读）。
func (c *userRPMCacheImpl) GetUserRPM(ctx context.Context, userID int64) (int, error) {
	minute, err := c.minuteTS(ctx)
	if err != nil {
		return 0, err
	}
	key := fmt.Sprintf("%s%d:%d", userRPMKeyPrefix, userID, minute)
	val, err := c.rdb.Get(ctx, key).Int()
	if err == redis.Nil {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("user rpm get: %w", err)
	}
	return val, nil
}
