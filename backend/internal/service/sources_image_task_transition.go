package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/processrole"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// ImageTaskRun holds the one authorization to enter the native gateway. The
// gateway already schedules standard usage billing before returning its body.
type ImageTaskRun struct {
	service   *ImageTaskService
	id, claim string
	source    *ImageResultUploader
}

func imageTaskExpiry(now time.Time, ttl time.Duration) int64 {
	// The API has second precision, Redis can expire a key within a second.
	return now.Add(ttl).Add(time.Second - time.Nanosecond).Unix()
}

func (s *ImageTaskService) load(ctx context.Context, id string) (*ImageTaskRecord, error) {
	if !s.Pollable() {
		return nil, ErrImageTaskUnavailable
	}
	id = strings.TrimSpace(id)
	task, err := s.store.Get(ctx, id)
	if err != nil && !errors.Is(err, ErrImageTaskNotFound) {
		return nil, ErrImageTaskUnavailable.WithCause(err)
	}
	if err != nil || task == nil || task.ID != id || task.ExpiresAt > 0 && time.Now().Unix() >= task.ExpiresAt {
		return nil, ErrImageTaskNotFound
	}
	return task, nil
}

func (s *ImageTaskService) owned(ctx context.Context, owner ImageTaskOwner, id string) (*ImageTaskRecord, error) {
	task, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	if task.UserID != owner.UserID || task.APIKeyID != owner.APIKeyID {
		return nil, ErrImageTaskNotFound
	}
	return task, nil
}

func (task *ImageTaskRecord) overdue() bool {
	return task.Status == ImageTaskStatusProcessing && task.DeadlineMS > 0 && time.Now().UnixMilli() >= task.DeadlineMS
}

// BeginExecution returns a nil run when a terminal result is already stored.
// Neither an abandoned claim nor a legacy record authorizes a new submission.
func (s *ImageTaskService) BeginExecution(ctx context.Context, owner ImageTaskOwner, id string) (*ImageTaskRun, error) {
	task, err := s.owned(ctx, owner, id)
	if err != nil {
		return nil, err
	}
	if task.Status == ImageTaskStatusCompleted || task.Status == ImageTaskStatusFailed || task.Delivery != nil {
		return nil, nil
	}
	if task.overdue() {
		return nil, s.timeout(ctx, task)
	}
	if task.Status != ImageTaskStatusProcessing || task.Claim != "" || task.DeadlineMS == 0 ||
		task.InstanceID != processrole.Default().Status().InstanceID {
		return nil, ErrImageTaskConflict
	}
	u, enabled := s.nativeStorage()
	if !enabled || task.Target != "" && task.Target != u.deliveryTarget() {
		return nil, s.storageUnavailable(ctx, task, "")
	}
	next, err := s.claim(ctx, task, "")
	if err != nil || next == nil {
		return nil, err
	}
	return &ImageTaskRun{service: s, id: task.ID, claim: next.Claim, source: u}, nil
}

// The upload has its own deadline and a new, non-transferable claim. Its
// callback digest lets concurrent identical callers check the same outcome.
func (s *ImageTaskService) claim(ctx context.Context, task *ImageTaskRecord, hash string) (*ImageTaskRecord, error) {
	if task.overdue() {
		return nil, s.timeout(ctx, task)
	}
	next := *task
	next.Claim, next.CallbackHash = uuid.NewString(), hash
	if hash != "" {
		next.DeadlineMS = time.Now().Add(s.ExecutionTimeout()).UnixMilli()
	}
	err := s.transition(ctx, task, &next, 0)
	if errors.Is(err, ErrImageTaskDeadline) {
		return nil, s.timeout(ctx, task)
	}
	if err != nil {
		return nil, err
	}
	if next.overdue() || ctx.Err() != nil {
		return nil, s.timeout(context.WithoutCancel(ctx), &next)
	}
	return &next, nil
}

// Fingerprint the callback before URLs are rewritten. Object keys are stable
// per image index, so a stored URL alone cannot distinguish different images.
func imageTaskCallbackHash(status string, code int, body json.RawMessage) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s:%d:", status, code)
	// Preserve full-precision numbers and avoid decoding a base64 response
	// into an interface tree. Ambiguous JSON is compared byte for byte.
	normalized := jsontext.Value(bytes.Clone(body))
	if err := normalized.Format(jsontext.ReorderRawObjects(true)); err == nil {
		body = json.RawMessage(normalized)
	}
	_, _ = h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

func (task *ImageTaskRecord) matchesCallback(hash string) bool {
	if task.Status != ImageTaskStatusCompleted && task.Status != ImageTaskStatusFailed {
		return false
	}
	if hash != "" && task.CallbackHash == hash {
		return true
	}
	payload := task.Result
	if task.Status == ImageTaskStatusFailed {
		payload = task.Error
	}
	return hash == imageTaskCallbackHash(task.Status, task.HTTPStatus, payload)
}

func (run *ImageTaskRun) Complete(ctx context.Context, statusCode int, result json.RawMessage) error {
	if !json.Valid(result) {
		return run.Fail(ctx, http.StatusBadGateway, imageTaskErrorJSON("api_error", "upstream returned a non-JSON image response"))
	}
	return run.finish(ctx, ImageTaskStatusCompleted, statusCode, result)
}

func (run *ImageTaskRun) Fail(ctx context.Context, statusCode int, taskErr json.RawMessage) error {
	if !json.Valid(taskErr) {
		taskErr = imageTaskErrorJSON("api_error", "image generation failed")
	}
	return run.finish(ctx, ImageTaskStatusFailed, statusCode, taskErr)
}

func (run *ImageTaskRun) finish(ctx context.Context, status string, code int, body json.RawMessage) error {
	s := run.service
	task, err := s.load(ctx, run.id)
	if err != nil {
		return err
	}
	hash := imageTaskCallbackHash(status, code, body)
	if task.Status != ImageTaskStatusProcessing || task.Claim != run.claim {
		return s.confirm(ctx, task, hash)
	}
	if task.overdue() {
		return s.timeout(ctx, task)
	}
	if status == ImageTaskStatusFailed {
		return s.terminal(ctx, task, status, code, body, hash)
	}
	uploader, enabled := s.nativeStorage()
	if task.Target != "" {
		source := run.source
		if source == nil && task.Target == uploader.deliveryTarget() {
			source = uploader
		}
		return s.deliver(ctx, task, source, hash, code, body)
	}
	if !enabled && (s.resolve != nil || uploader != nil) {
		return s.storageUnavailable(ctx, task, hash)
	}
	if uploader == nil {
		return s.terminal(ctx, task, status, code, body, hash)
	}

	// Claim before touching a deterministic object key. A losing callback
	// must not replace the bytes behind the winning URL.
	upload, err := s.claim(ctx, task, hash)
	if errors.Is(err, ErrImageTaskConflict) {
		current, readErr := s.owned(ctx, ImageTaskOwner{UserID: task.UserID, APIKeyID: task.APIKeyID}, task.ID)
		if readErr != nil {
			return readErr
		}
		return s.confirm(ctx, current, hash)
	}
	if err != nil || upload == nil {
		return err
	}
	uploadCtx, cancel := context.WithDeadline(ctx, time.UnixMilli(upload.DeadlineMS))
	defer cancel()
	rewritten, err := uploader.Rewrite(uploadCtx, upload.ID, body)
	if upload.overdue() {
		return s.timeout(ctx, upload)
	}
	if err != nil || firstImageTaskURL(rewritten) == "" {
		logger.L().Error("image_task.offload_failed", zap.String("task_id", upload.ID))
		return s.terminal(ctx, upload, ImageTaskStatusFailed, http.StatusBadGateway,
			imageTaskErrorJSON("api_error", "failed to store generated image to object storage"), hash)
	}
	return s.terminal(ctx, upload, status, code, rewritten, hash)
}

// Only acknowledge an identical callback once its terminal state is visible.
// If the uploader is still working, a duplicate must never take over.
func (s *ImageTaskService) confirm(ctx context.Context, task *ImageTaskRecord, hash string) error {
	for attempt := 0; task.Status == ImageTaskStatusProcessing && task.CallbackHash == hash; attempt++ {
		if task.Delivery != nil && task.Delivery.held() {
			return nil // the response has been recorded, not authorization to upload it again
		}
		if attempt == 5 || task.overdue() {
			return ErrImageTaskUnavailable
		}
		select {
		case <-ctx.Done():
			return ErrImageTaskUnavailable.WithCause(ctx.Err())
		case <-time.After((25 * time.Millisecond) << attempt):
		}
		current, err := s.load(ctx, task.ID)
		if err != nil {
			return err
		}
		task = current
	}
	if task.matchesCallback(hash) {
		return nil
	}
	return ErrImageTaskConflict
}

func (s *ImageTaskService) storageUnavailable(ctx context.Context, task *ImageTaskRecord, hash string) error {
	return s.terminal(ctx, task, ImageTaskStatusFailed, http.StatusServiceUnavailable,
		imageTaskErrorJSON("api_error", "image storage unavailable"), hash)
}

func (s *ImageTaskService) timeout(ctx context.Context, task *ImageTaskRecord) error {
	if task.Delivery != nil {
		return s.holdDelivery(ctx, task, deliveryReview)
	}
	return s.terminal(ctx, task, ImageTaskStatusFailed, http.StatusGatewayTimeout,
		imageTaskErrorJSON("timeout_error", "image generation task timed out"), "")
}

func (s *ImageTaskService) terminal(ctx context.Context, task *ImageTaskRecord, status string, code int, body json.RawMessage, hash string) error {
	now := time.Now()
	completed := now.Unix()
	if hash == "" {
		hash = imageTaskCallbackHash(status, code, body)
	}
	next := *task
	next.Claim, next.DeadlineMS, next.CallbackHash = "", 0, hash
	next.Delivery = nil
	next.Status, next.HTTPStatus = status, code
	next.CompletedAt, next.ExpiresAt = &completed, imageTaskExpiry(now, s.resultTTL)
	next.Result, next.Error = nil, nil
	if status == ImageTaskStatusCompleted {
		next.Result = body
	} else {
		next.Error = body
	}
	err := s.transition(ctx, task, &next, s.resultTTL)
	if status == ImageTaskStatusCompleted && errors.Is(err, ErrImageTaskDeadline) {
		return s.timeout(ctx, task)
	}
	return err
}

// Retry only the same conditional Redis write. A lost acknowledgement can also
// look like a CAS miss when the Redis client has already retried the command.
func (s *ImageTaskService) transition(ctx context.Context, before, after *ImageTaskRecord, ttl time.Duration) error {
	for attempt := 0; ; attempt++ {
		applied, err := s.store.CompareAndSwap(ctx, before, after, ttl)
		if err == nil && applied {
			return nil
		}
		if errors.Is(err, ErrImageTaskNotFound) || errors.Is(err, ErrImageTaskConflict) || errors.Is(err, ErrImageTaskDeadline) {
			return err
		}
		current, readErr := s.load(ctx, before.ID)
		if errors.Is(readErr, ErrImageTaskNotFound) {
			return readErr
		}
		if readErr == nil {
			if current.UserID != before.UserID || current.APIKeyID != before.APIKeyID ||
				current.InstanceID != before.InstanceID || current.CreatedAt != before.CreatedAt {
				return ErrImageTaskConflict
			}
			if current.Status == after.Status && current.Claim == after.Claim &&
				(current.Claim != "" || current.HTTPStatus == after.HTTPStatus && current.CallbackHash == after.CallbackHash) {
				return nil
			}
			if err == nil || current.Status != ImageTaskStatusProcessing || current.Claim != before.Claim {
				return ErrImageTaskConflict
			}
		}
		if attempt == 4 || ctx.Err() != nil {
			return ErrImageTaskUnavailable.WithCause(errors.Join(err, readErr))
		}
		select {
		case <-ctx.Done():
			return ErrImageTaskUnavailable.WithCause(ctx.Err())
		case <-time.After((50 * time.Millisecond) << attempt):
		}
	}
}
