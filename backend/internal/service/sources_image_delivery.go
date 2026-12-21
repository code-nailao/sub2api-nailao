package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// Only native storage that can verify bytes and conditionally create an
// absent object may offer delivery recovery. The gateway is not a dependency.
type imageDeliveryStorage interface {
	ImageStorage
	ImageDeliveryID() string
	VerifyImageDelivery(context.Context, string, int64, string) (url string, missing bool, err error)
	SaveImageDeliveryIfMissing(context.Context, string, string, []byte) (string, error)
}

type imageDeliveryCache interface {
	Put(context.Context, imageDeliveryKey, []byte) error
	Get(context.Context, imageDeliveryKey) ([]byte, error)
	Remove(context.Context, string, int64, int64) error
	Prune(context.Context) error
}

const (
	deliveryStoring    = "storing"
	deliveryPublishing = "publishing"
	deliveryReview     = "pending_verification"
	deliveryBlocked    = "delivery_failed"
	deliveryNoCopy     = "no_copy" // internal outcome, never serialized as a public phase
	deliveryVerifying  = "verifying"
	maxDeliveryParts   = 64
)

var (
	errDeliveryBusy        = infraerrors.New(http.StatusTooManyRequests, "IMAGE_DELIVERY_BUSY", "Image delivery recovery is busy. Poll the same task before trying again.")
	errDeliveryUnavailable = infraerrors.New(http.StatusServiceUnavailable, "IMAGE_DELIVERY_UNAVAILABLE", "Image generated; original storage is unavailable. Do not submit a new generation.")
)

// This private Redis receipt contains no input, source URL or image data.
// The actual object name is always derived from the pinned namespace, task
// and index, never from an HTTP parameter supplied by the caller.
type imageDelivery struct {
	State   string              `json:"state"`
	Code    int                 `json:"code"`
	Created int64               `json:"created"`
	Count   int                 `json:"count"`
	Parts   []imageDeliveryPart `json:"parts,omitempty"`
	RetryAt int64               `json:"retry_at,omitempty"`
	NoCopy  bool                `json:"no_copy,omitempty"`
}

type imageDeliveryPart struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	MIME   string `json:"mime"`
}

func (u *ImageResultUploader) deliveryTarget() string {
	if u == nil {
		return ""
	}
	store, ok := u.storage.(imageDeliveryStorage)
	if !ok {
		return ""
	}
	id := store.ImageDeliveryID()
	if id == "" {
		return ""
	}
	return sha256Hash([]byte(id + "\x00" + u.prefix))
}

func (s *ImageTaskService) destination(target string) (*ImageResultUploader, imageDeliveryStorage) {
	u, enabled := s.nativeStorage()
	if !enabled || u == nil || target == "" || u.deliveryTarget() != target {
		return nil, nil
	}
	store, _ := u.storage.(imageDeliveryStorage)
	return u, store
}

func (d *imageDelivery) held() bool {
	return d != nil && (d.State == deliveryReview || d.State == deliveryBlocked)
}

func (d *imageDelivery) completeManifest() bool {
	return d != nil && d.Count > 0 && d.Count <= maxDeliveryParts && len(d.Parts) == d.Count
}

func (d *imageDelivery) recoverable() bool {
	return d.completeManifest() && !d.NoCopy
}

// IsImageDeliveryHold permits the store to park an expired transfer, never
// to start new work past a deadline.
func (task *ImageTaskRecord) IsImageDeliveryHold() bool {
	return task.Delivery.held() && task.Status == ImageTaskStatusProcessing && task.DeadlineMS == 0 && task.Claim != "" && task.Target != "" && task.CallbackHash != ""
}

func (task *ImageTaskRecord) describeDelivery(view *ImageTask) {
	d := task.Delivery
	if d == nil {
		if task.Status == ImageTaskStatusCompleted {
			view.GenerationCompleted = true
			view.DeliveryStatus = "delivered"
		}
		return
	}
	view.GenerationCompleted = true
	view.DeliveryStatus = d.State
	if d.held() {
		// Preserve the original status enum. Existing studio clients stop
		// polling and keep the task receipt when they see requires_review.
		view.RequiresReview = true
		view.ReviewReason = "image_delivery_requires_review"
		view.CanRecoverDelivery = d.recoverable()
		view.HTTPStatus = http.StatusServiceUnavailable
		message := "Image generated; delivery needs verification. Do not resubmit the generation."
		if !view.CanRecoverDelivery {
			message = "Image generated; delivery requires operator review. Do not resubmit the generation."
		} else if d.State == deliveryBlocked {
			message = "Image generated but delivery failed. Recover this task instead of submitting a new generation."
		}
		view.Error = imageTaskErrorJSON(d.State, message)
	}
}

func (task *ImageTaskRecord) deliveryKey(i int) imageDeliveryKey {
	part := task.Delivery.Parts[i]
	return imageDeliveryKey{TaskID: task.ID, UserID: task.UserID, APIKeyID: task.APIKeyID, Index: i, Target: task.Target, SHA256: part.SHA256, Size: part.Size, ExpiresAt: task.ExpiresAt}
}

// Every checkpoint changes the claim. A lost CAS acknowledgement can only
// match the exact writer, including intermediate states in the same phase.
func (s *ImageTaskService) checkpoint(ctx context.Context, task *ImageTaskRecord, d imageDelivery, deadline int64) (*ImageTaskRecord, error) {
	next := *task
	next.Claim = uuid.NewString()
	next.DeadlineMS = deadline
	next.Delivery = &d
	if err := s.transition(ctx, task, &next, 0); err != nil {
		return nil, err
	}
	return &next, nil
}

func (s *ImageTaskService) holdDelivery(ctx context.Context, task *ImageTaskRecord, state string) error {
	if task.Delivery == nil {
		return ErrImageTaskConflict
	}
	d := *task.Delivery
	d.State = state
	if state == deliveryNoCopy {
		d.State, d.NoCopy = deliveryBlocked, true
	}
	if !d.recoverable() {
		d.RetryAt = 0
	}
	// Preserve evidence even if the transfer owner timed out or disconnected.
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
	defer cancel()
	_, err := s.checkpoint(save, task, d, 0)
	return err
}

func (s *ImageTaskService) pruneDeliveryBuffer() {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if err := s.buffer.Prune(ctx); err != nil {
		logger.L().Warn("image_task.delivery_buffer_prune_failed")
	}
}

// The existing uploader decodes and validates one item at a time. Save is
// intercepted only for native asynchronous results, never for synchronous or
// media-engine calls. The receiver belongs to one claimed callback.
type deliveryWriter struct {
	service           *ImageTaskService
	task              *ImageTaskRecord
	failed, uncertain bool
	checkpointErr     error
}

func (w *deliveryWriter) Save(ctx context.Context, key, ct string, data []byte) (string, error) {
	d := *w.task.Delivery
	i := len(d.Parts)
	if i >= d.Count || len(data) == 0 || len(ct) > 128 || !strings.HasPrefix(ct, "image/") {
		return "", errors.New("invalid image delivery item")
	}
	d.Parts = append(d.Parts[:i:i], imageDeliveryPart{Size: int64(len(data)), SHA256: sha256Hash(data), MIME: ct})
	task, err := w.service.checkpoint(ctx, w.task, d, w.task.DeadlineMS)
	if err != nil {
		w.checkpointErr = err
		return "", err
	}
	w.task = task
	u, storage := w.service.destination(task.Target)
	if storage != nil && u.buildKey(task.ID, i, ct) == key {
		url, saveErr := storage.Save(ctx, key, ct, data)
		if saveErr == nil && url != "" {
			return url, nil
		}
		// A failed response may mean either a lost acknowledgement or an absent object.
		w.uncertain = true
	}
	w.failed = true
	if w.service.buffer != nil {
		save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 6*time.Second)
		defer cancel()
		if err := w.service.buffer.Put(save, task.deliveryKey(i), data); err != nil {
			logger.L().Warn("image_task.delivery_buffer_unavailable", zap.String("task_id", task.ID), zap.Int("index", i))
		}
	}
	// Continue capturing later parts. Never publish a partial response.
	return "", nil
}

func (s *ImageTaskService) deliver(ctx context.Context, task *ImageTaskRecord, source *ImageResultUploader, hash string, code int, body json.RawMessage) error {
	d := imageDelivery{State: deliveryStoring, Code: code, Count: int(gjson.GetBytes(body, "data.#").Int()), Created: gjson.GetBytes(body, "created").Int()}
	if d.Count < 1 {
		return s.terminal(ctx, task, ImageTaskStatusFailed, http.StatusBadGateway,
			imageTaskErrorJSON("api_error", "upstream returned no generated images"), hash)
	}
	// The first checkpoint must cover the paid generation before any upload.
	next := *task
	next.Claim, next.CallbackHash = uuid.NewString(), hash
	next.DeadlineMS = time.Now().Add(s.ExecutionTimeout()).UnixMilli()
	next.Delivery = &d
	err := s.transition(ctx, task, &next, 0)
	if errors.Is(err, ErrImageTaskConflict) {
		current, e := s.owned(ctx, ImageTaskOwner{UserID: task.UserID, APIKeyID: task.APIKeyID}, task.ID)
		if e != nil {
			return e
		}
		return s.confirm(ctx, current, hash)
	}
	if err != nil {
		return err
	}
	if d.Count > maxDeliveryParts || source == nil || source.deliveryTarget() != task.Target {
		return s.holdDelivery(ctx, &next, deliveryBlocked)
	}

	writer := &deliveryWriter{service: s, task: &next}
	upload := *source
	upload.storage = writer
	work, cancel := context.WithDeadline(ctx, time.UnixMilli(next.DeadlineMS))
	defer cancel()
	result, err := upload.Rewrite(work, task.ID, body)
	if writer.checkpointErr != nil {
		if errors.Is(writer.checkpointErr, ErrImageTaskDeadline) || work.Err() != nil {
			return s.holdDelivery(ctx, writer.task, deliveryReview)
		}
		return writer.checkpointErr
	}
	if writer.uncertain || writer.task.overdue() {
		return s.holdDelivery(ctx, writer.task, deliveryReview)
	}
	if err != nil || writer.failed || !writer.task.Delivery.completeManifest() || firstImageTaskURL(result) == "" {
		return s.holdDelivery(ctx, writer.task, deliveryBlocked)
	}
	return s.publishDelivery(ctx, writer.task, result)
}

func (s *ImageTaskService) publishDelivery(ctx context.Context, task *ImageTaskRecord, result json.RawMessage) error {
	if _, dst := s.destination(task.Target); dst == nil {
		return s.holdDelivery(ctx, task, deliveryReview)
	}
	d := *task.Delivery
	d.State = deliveryPublishing
	publishing, err := s.checkpoint(ctx, task, d, task.DeadlineMS)
	if errors.Is(err, ErrImageTaskDeadline) {
		return s.holdDelivery(ctx, task, deliveryReview)
	}
	if err != nil {
		return err
	}
	err = s.terminal(ctx, publishing, ImageTaskStatusCompleted, d.Code, result, task.CallbackHash)
	if errors.Is(err, ErrImageTaskUnavailable) {
		// Even when publishing URLs failed, the receipt may still be durable.
		// Only an acknowledged CAS of this exact claim clears the drain blocker.
		if parked := s.holdDelivery(ctx, publishing, deliveryReview); parked == nil {
			return nil
		}
	}
	return err
}

// RecoverDelivery is never called by polling. It only handles existing image
// bytes, cannot invoke the gateway, and cannot submit any usage or charge.
func (s *ImageTaskService) RecoverDelivery(ctx context.Context, owner ImageTaskOwner, id string) (*ImageTask, error) {
	task, err := s.owned(ctx, owner, id)
	if err != nil {
		return nil, err
	}
	if task.Status == ImageTaskStatusCompleted {
		return imageTaskToPublic(task), nil
	}
	if !task.IsImageDeliveryHold() || !task.Delivery.recoverable() {
		return nil, ErrImageTaskConflict
	}
	if task.Delivery.RetryAt > time.Now().Unix() {
		return nil, errDeliveryBusy
	}
	u, storage := s.destination(task.Target)
	if storage == nil {
		return nil, errDeliveryUnavailable
	}
	select {
	case s.recoverySlots <- struct{}{}:
		defer func() { <-s.recoverySlots }()
	default:
		return nil, errDeliveryBusy
	}
	d := *task.Delivery
	d.State = deliveryVerifying
	d.RetryAt = time.Now().Add(30 * time.Second).Unix()
	until := time.Now().Add(min(s.ExecutionTimeout(), 2*time.Minute))
	current, err := s.checkpoint(ctx, task, d, until.UnixMilli())
	if err != nil {
		return nil, err
	}
	work, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	urls := make([]map[string]string, 0, d.Count)
	for i, part := range d.Parts {
		url, state := s.verifyDeliveryPart(work, current, i, part, u, storage)
		if state != "" {
			if err := s.holdDelivery(ctx, current, state); err != nil {
				return nil, err
			}
			return s.Get(ctx, owner, id)
		}
		urls = append(urls, map[string]string{"url": url})
	}
	result, err := json.Marshal(struct {
		Created int64               `json:"created,omitempty"`
		Data    []map[string]string `json:"data"`
	}{d.Created, urls})
	if err != nil {
		return nil, fmt.Errorf("compose image delivery: %w", err)
	}
	if err := s.publishDelivery(ctx, current, result); err != nil {
		return nil, err
	}
	view, err := s.Get(ctx, owner, id)
	if err == nil && view.Status == ImageTaskStatusCompleted && s.buffer != nil {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		if err := s.buffer.Remove(cleanup, task.ID, owner.UserID, owner.APIKeyID); err != nil {
			logger.L().Warn("image_task.delivery_buffer_cleanup_deferred", zap.String("task_id", id))
		}
	}
	return view, err
}

func (s *ImageTaskService) verifyDeliveryPart(ctx context.Context, task *ImageTaskRecord, i int, part imageDeliveryPart, u *ImageResultUploader, storage imageDeliveryStorage) (string, string) {
	if ctx.Err() != nil || task.overdue() || time.Now().Unix() >= task.ExpiresAt {
		return "", deliveryReview
	}
	key := u.buildKey(task.ID, i, part.MIME)
	url, missing, err := storage.VerifyImageDelivery(ctx, key, part.Size, part.SHA256)
	if err != nil {
		return "", deliveryReview
	}
	if !missing && url != "" {
		return url, ""
	}
	if !missing {
		return "", deliveryReview
	}
	if s.buffer == nil {
		return "", deliveryNoCopy
	}
	data, err := s.buffer.Get(ctx, task.deliveryKey(i))
	if errors.Is(err, sql.ErrNoRows) {
		return "", deliveryNoCopy
	}
	if err != nil {
		// A changed decryption key can be restored; do not discard that recovery path.
		return "", deliveryReview
	}
	if int64(len(data)) != part.Size || sha256Hash(data) != part.SHA256 {
		return "", deliveryNoCopy
	}
	_, live := s.destination(task.Target)
	if live == nil || ctx.Err() != nil || task.overdue() || time.Now().Unix() >= task.ExpiresAt {
		return "", deliveryReview
	}
	url, err = live.SaveImageDeliveryIfMissing(ctx, key, part.MIME, data)
	if err != nil || url == "" {
		return "", deliveryReview
	}
	return url, ""
}
