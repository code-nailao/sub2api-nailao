package service

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
)

type imageDeliveryKey struct {
	TaskID           string
	UserID, APIKeyID int64
	Index            int
	Target, SHA256   string
	Size             int64
	ExpiresAt        int64
}

// Only for bytes already generated but not delivered. There is no request,
// task state, billing operation or automatic recovery in this buffer.
type imageDeliveryBuffer struct {
	db        *sql.DB
	encryptor SecretEncryptor
	// Bound allocation of large ciphertexts even before the DB quota lock.
	writers chan struct{}
}

func newImageDeliveryBuffer(db *sql.DB, encryptor SecretEncryptor) *imageDeliveryBuffer {
	return &imageDeliveryBuffer{db: db, encryptor: encryptor, writers: make(chan struct{}, 2)}
}

const (
	imageBufferMaxSize   = 32 << 20
	imageBufferUserBytes = 96 << 20
	imageBufferMaxBytes  = 512 << 20
	imageBufferMaxRows   = 4096 // Bound the quota scan even for tiny images.
	imageBufferTTL       = 6 * time.Hour
	imageBufferBatch     = 64
	imageBufferLockSQL   = "SELECT pg_try_advisory_xact_lock(hashtextextended('sources_image_delivery_buffer', 0))"
)

var (
	imageBufferTaskID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	imageBufferDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

	errImageBufferInvalid     = errors.New("invalid image delivery buffer entry")
	errImageBufferUnavailable = errors.New("image delivery buffer unavailable")
	errImageBufferBusy        = errors.New("image delivery buffer busy")
	errImageBufferFull        = errors.New("image delivery buffer full")
)

func (k imageDeliveryKey) valid() bool {
	return imageBufferTaskID.MatchString(k.TaskID) && k.UserID > 0 && k.APIKeyID > 0 &&
		k.Index >= 0 && k.Index <= math.MaxInt32 && k.Size > 0 && k.Size <= imageBufferMaxSize &&
		imageBufferDigest.MatchString(k.Target) && imageBufferDigest.MatchString(k.SHA256) &&
		k.ExpiresAt > time.Now().Unix()
}

// SecretEncryptor accepts a byte-preserving string. Authenticate the exact
// versioned header and raw image together, without base64-encoding twice.
// Validated identifiers cannot contain a newline. Bind both the original
// task deadline and the (possibly shorter) immutable retention deadline.
func (k imageDeliveryKey) header(until int64) string {
	return fmt.Sprintf("sources/image-delivery/v1\n%s\n%d\n%d\n%d\n%s\n%s\n%d\n%d\n%d\n",
		k.TaskID, k.UserID, k.APIKeyID, k.Index, k.Target, k.SHA256, k.Size, k.ExpiresAt, until)
}

func (b *imageDeliveryBuffer) Put(ctx context.Context, k imageDeliveryKey, data []byte) error {
	if b == nil || b.db == nil || b.encryptor == nil {
		return errImageBufferUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !k.valid() || int64(len(data)) != k.Size || sha256Hash(data) != k.SHA256 {
		return errImageBufferInvalid
	}
	select {
	case b.writers <- struct{}{}:
		defer func() { <-b.writers }()
	default:
		return errImageBufferBusy
	}
	until := min(k.ExpiresAt, time.Now().Add(imageBufferTTL).Unix())
	plain := k.header(until) + string(data)
	sealed, err := b.encryptor.Encrypt(plain)
	if err != nil || sealed == "" || sealed == plain {
		return errImageBufferUnavailable
	}
	if len(sealed) > imageBufferUserBytes {
		return errImageBufferFull
	}

	var duplicate bool
	err = b.transaction(ctx, func(ctx context.Context, tx *sql.Tx) error {
		// Acquire in a separate statement: READ COMMITTED gives the quota
		// check a fresh snapshot of the previous writer's commit. No crypto
		// under this lock. Deletes can only reduce the totals.
		var locked bool
		if err := tx.QueryRowContext(ctx, imageBufferLockSQL).Scan(&locked); err != nil {
			return err
		}
		if !locked {
			return errImageBufferBusy
		}
		// Include expired rows until actually deleted. octet_length measures
		// the stored ciphertext, not the raw size or TOAST compression.
		var wrongOwner, fits bool
		err := tx.QueryRowContext(ctx, `
			SELECT count(*) FILTER (WHERE task_id=$1 AND image_index=$2) > 0,
			       count(*) FILTER (WHERE task_id=$1 AND (user_id<>$3 OR api_key_id<>$4)) > 0,
			       count(*) < $5 AND coalesce(sum(octet_length(ciphertext)),0) <= $6
			         AND coalesce(sum(octet_length(ciphertext)) FILTER (WHERE user_id=$3),0) <= $7
			FROM sources_image_delivery_buffer`, k.TaskID, k.Index, k.UserID, k.APIKeyID,
			imageBufferMaxRows, imageBufferMaxBytes-len(sealed), imageBufferUserBytes-len(sealed)).
			Scan(&duplicate, &wrongOwner, &fits)
		if err != nil {
			return err
		}
		if wrongOwner {
			return errImageBufferInvalid
		}
		if duplicate {
			return nil
		}
		if !fits {
			return errImageBufferFull
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO sources_image_delivery_buffer
				(task_id, image_index, user_id, api_key_id, expires_at, ciphertext)
			VALUES ($1,$2,$3,$4,$5,$6)`, k.TaskID, k.Index, k.UserID, k.APIKeyID, time.Unix(until, 0).UTC(), sealed)
		return err
	})
	if err != nil {
		return err
	}
	if duplicate {
		// Never replace a slot or extend its lifetime, even at capacity.
		stored, err := b.Get(ctx, k)
		if err != nil {
			return err
		}
		if !bytes.Equal(stored, data) {
			return errImageBufferInvalid
		}
	}
	return nil
}

func (b *imageDeliveryBuffer) Get(ctx context.Context, k imageDeliveryKey) ([]byte, error) {
	if b == nil || b.db == nil || b.encryptor == nil {
		return nil, errImageBufferUnavailable
	}
	if !k.valid() {
		return nil, errImageBufferInvalid
	}
	var sealed string
	var expires time.Time
	err := b.transaction(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `
			SELECT expires_at, ciphertext FROM sources_image_delivery_buffer
			WHERE task_id=$1 AND image_index=$2 AND user_id=$3 AND api_key_id=$4
			  AND expires_at > statement_timestamp()`, k.TaskID, k.Index, k.UserID, k.APIKeyID).
			Scan(&expires, &sealed)
	})
	if err != nil {
		return nil, err
	}
	return k.open(ctx, b.encryptor, sealed, expires)
}

func (k imageDeliveryKey) open(ctx context.Context, encryptor SecretEncryptor, sealed string, expires time.Time) ([]byte, error) {
	now := time.Now()
	if expires.Nanosecond() != 0 || expires.Unix() > k.ExpiresAt || !expires.After(now) || expires.After(now.Add(imageBufferTTL)) {
		return nil, errImageBufferInvalid
	}
	plain, err := encryptor.Decrypt(sealed)
	if err != nil || plain == sealed {
		return nil, errImageBufferInvalid
	}
	body, ok := strings.CutPrefix(plain, k.header(expires.Unix()))
	if !ok || int64(len(body)) != k.Size {
		return nil, errImageBufferInvalid
	}
	data := []byte(body)
	if sha256Hash(data) != k.SHA256 || !expires.After(time.Now()) {
		return nil, errImageBufferInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return data, nil
}

func (b *imageDeliveryBuffer) Remove(ctx context.Context, taskID string, userID, apiKeyID int64) error {
	if !imageBufferTaskID.MatchString(taskID) || userID <= 0 || apiKeyID <= 0 {
		return errImageBufferInvalid
	}
	return b.transaction(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			DELETE FROM sources_image_delivery_buffer
			WHERE task_id=$1 AND user_id=$2 AND api_key_id=$3`, taskID, userID, apiKeyID)
		return err
	})
}

func (b *imageDeliveryBuffer) Prune(ctx context.Context) error {
	return b.transaction(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			WITH expired AS (
				SELECT task_id, image_index FROM sources_image_delivery_buffer
				WHERE expires_at <= statement_timestamp()
				ORDER BY expires_at, task_id, image_index LIMIT $1 FOR UPDATE SKIP LOCKED
			)
			DELETE FROM sources_image_delivery_buffer b USING expired e
			WHERE b.task_id=e.task_id AND b.image_index=e.image_index`, imageBufferBatch)
		return err
	})
}

// Prefer losing the optional recovery copy to queueing behind a busy pool
// or database. The longer budget is for transferring a single large image.
func (b *imageDeliveryBuffer) transaction(ctx context.Context, work func(context.Context, *sql.Tx) error) error {
	if b == nil || b.db == nil {
		return errImageBufferUnavailable
	}
	acquire, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	conn, err := b.db.Conn(acquire)
	cancel()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SET LOCAL lock_timeout='150ms'; SET LOCAL statement_timeout='4s'`); err != nil {
		return err
	}
	if err := work(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}
