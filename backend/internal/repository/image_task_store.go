package repository

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

const imageTaskKeyPrefix = "image_task:"

type imageTaskStore struct {
	rdb *redis.Client
}

func NewImageTaskStore(rdb *redis.Client) service.ImageTaskStore {
	return &imageTaskStore{rdb: rdb}
}

func (s *imageTaskStore) Save(ctx context.Context, task *service.ImageTaskRecord, ttl time.Duration) error {
	if task == nil || task.Status != service.ImageTaskStatusProcessing || strings.TrimSpace(task.ID) == "" || ttl <= 0 {
		return service.ErrImageTaskConflict
	}
	data, err := json.Marshal(task)
	if err != nil {
		return err
	}
	inserted, err := s.rdb.SetNX(ctx, imageTaskKey(task.ID), data, ttl).Result()
	if err == nil && !inserted {
		return service.ErrImageTaskConflict
	}
	return err
}

// Compare the serialized snapshot verbatim: decoding it with Lua cjson would
// lose precision for large account IDs. Claims keep the original retention.
var advanceImageTask = redis.NewScript(`
local value = redis.call("GET", KEYS[1])
if not value then return -1 end
if value ~= ARGV[1] then return 0 end
local clock = redis.call("TIME")
if tonumber(ARGV[5]) > 0 and tonumber(clock[1]) >= tonumber(ARGV[5]) then return -1 end
local deadline = tonumber(ARGV[4])
if deadline > 0 and clock[1] * 1000 + math.floor(clock[2] / 1000) >= deadline then return -2 end
if ARGV[3] == "0" then
    redis.call("SET", KEYS[1], ARGV[2], "KEEPTTL")
else
    redis.call("SET", KEYS[1], ARGV[2], "PX", ARGV[3])
end
return 1
`)

func (s *imageTaskStore) CompareAndSwap(ctx context.Context, before, after *service.ImageTaskRecord, ttl time.Duration) (bool, error) {
	if before == nil || after == nil || before.Status != service.ImageTaskStatusProcessing ||
		before.ID != after.ID || before.Target != after.Target || before.InstanceID != after.InstanceID || before.CreatedAt != after.CreatedAt ||
		before.UserID != after.UserID || before.APIKeyID != after.APIKeyID {
		return false, service.ErrImageTaskConflict
	}
	var millis int64
	deadline := before.DeadlineMS
	switch after.Status {
	case service.ImageTaskStatusProcessing:
		if after.IsImageDeliveryHold() && before.Delivery != nil {
			// A timed-out transfer may be parked for verification, never published.
			deadline = 0
		}
		if ttl != 0 || after.ExpiresAt != before.ExpiresAt || after.Claim == "" {
			return false, service.ErrImageTaskConflict
		}
	case service.ImageTaskStatusCompleted, service.ImageTaskStatusFailed:
		if ttl <= 0 || after.Claim != "" {
			return false, service.ErrImageTaskConflict
		}
		millis = max(1, ttl.Milliseconds())
		// An expired execution may still be closed as failed. It must
		// never claim the gateway, begin an upload or publish success.
		if after.Status == service.ImageTaskStatusFailed {
			deadline = 0
		}
	default:
		return false, service.ErrImageTaskConflict
	}
	old, err := json.Marshal(before)
	if err != nil {
		return false, err
	}
	next, err := json.Marshal(after)
	if err != nil {
		return false, err
	}
	applied, err := advanceImageTask.Run(ctx, s.rdb, []string{imageTaskKey(before.ID)}, old, next, millis, deadline, before.ExpiresAt).Int()
	if err != nil {
		return false, err
	}
	if applied == -1 {
		return false, service.ErrImageTaskNotFound
	}
	if applied == -2 {
		return false, service.ErrImageTaskDeadline
	}
	return applied == 1, nil
}

func (s *imageTaskStore) Get(ctx context.Context, id string) (*service.ImageTaskRecord, error) {
	data, err := s.rdb.Get(ctx, imageTaskKey(id)).Bytes()
	if err != nil {
		if err == redis.Nil {
			return nil, service.ErrImageTaskNotFound
		}
		return nil, err
	}
	var task service.ImageTaskRecord
	if err := json.Unmarshal(data, &task); err != nil {
		return nil, err
	}
	return &task, nil
}

func imageTaskKey(id string) string {
	return imageTaskKeyPrefix + strings.TrimSpace(id)
}
