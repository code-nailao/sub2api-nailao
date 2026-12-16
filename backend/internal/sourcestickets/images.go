package sourcestickets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type privateStorage interface {
	TicketObjectStore(context.Context) (service.BackupObjectStore, string, error)
}
type stagedImage struct {
	objectID string
	checksum [sha256.Size]byte
}

type attachment struct {
	ID          int64  `json:"id"`
	ContentType string `json:"content_type"`
	Size        int    `json:"size"`
}

var (
	errStorage            = errors.New("图片存储暂不可用，请重试或移除图片")
	errSubmissionConflict = errors.New("提交内容已变更，请刷新工单后重试")
)

func (h *Handler) objects(ctx context.Context) (service.BackupObjectStore, string, error) {
	if h.storage == nil {
		return nil, "", errStorage
	}
	store, prefix, err := h.storage.TicketObjectStore(ctx)
	if err != nil || store == nil || prefix == "" {
		return nil, "", errStorage
	}
	return store, prefix, nil
}

// Avoid holding a transaction or ticket lock during object transfers. Record
// drafts before uploading so failed requests can also be recovered after restart.
func (h *Handler) withImages(ctx context.Context, s *submission, files []imageFile, write func() (any, error)) (any, error) {
	if len(files) == 0 {
		return write()
	}
	upload, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	store, prefix, err := h.objects(upload)
	if err != nil {
		return nil, err
	}
	h.reapDrafts(upload, store, prefix)
	published := false
	defer func() {
		if published {
			return
		}
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		for _, image := range s.images {
			h.removeDraft(cleanup, store, prefix, image.objectID)
		}
	}()
	for i, file := range files {
		image := s.images[i]
		_, err = h.db.ExecContext(upload, `INSERT INTO sources_ticket_attachments
   (object_id,object_prefix,media_type,byte_size,checksum) VALUES ($1,$2,$3,$4,$5)`,
			image.objectID, prefix, file.ContentType, len(file.Data), image.checksum[:])
		if err != nil {
			return nil, err
		}
		n, err := store.Upload(upload, prefix+"/"+image.objectID, bytes.NewReader(file.Data), file.ContentType)
		if err != nil || n != int64(len(file.Data)) {
			return nil, errStorage
		}
	}
	result, err := write()
	published = err == nil && s.bound
	return result, err
}

// Never delete a published file even if a COMMIT response was lost. Each key
// is server-generated, immutable and private to one upload attempt.
func (h *Handler) removeDraft(ctx context.Context, store service.BackupObjectStore, prefix, key string) {
	var draft bool
	if err := h.db.QueryRowContext(ctx, `SELECT message_id IS NULL FROM sources_ticket_attachments
 WHERE object_id=$1 AND object_prefix=$2 FOR UPDATE`, key, prefix).Scan(&draft); err != nil || !draft {
		return
	}
	if store.Delete(ctx, prefix+"/"+key) != nil {
		return
	}
	_, _ = h.db.ExecContext(ctx, `DELETE FROM sources_ticket_attachments WHERE object_id=$1 AND object_prefix=$2 AND message_id IS NULL`, key, prefix)
}

func (h *Handler) reapDrafts(ctx context.Context, store service.BackupObjectStore, prefix string) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	rows, err := h.db.QueryContext(ctx, `SELECT object_id FROM sources_ticket_attachments WHERE message_id IS NULL
 AND object_prefix=$1 AND created_at < now()-interval '1 hour' ORDER BY created_at LIMIT 8`, prefix)
	if err != nil {
		return
	}
	var keys []string
	for rows.Next() {
		var key string
		if rows.Scan(&key) == nil {
			keys = append(keys, key)
		}
	}
	_ = rows.Close()
	if rows.Err() != nil {
		return
	}
	for _, key := range keys {
		h.removeDraft(ctx, store, prefix, key)
	}
}

func (h *Handler) image(c *gin.Context, a actor, id int64) (any, error) {
	fileID, err := strconv.ParseInt(c.Param("attachmentID"), 10, 64)
	if err != nil || fileID <= 0 {
		return nil, errInvalid
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	var key, prefix, mime string
	var size int
	var sha []byte
	err = h.db.QueryRowContext(ctx, `SELECT f.object_id,f.object_prefix,f.media_type,f.byte_size,f.checksum
 FROM sources_ticket_attachments f JOIN sources_ticket_messages m ON m.id=f.message_id
 JOIN sources_tickets t ON t.id=m.ticket_id WHERE f.id=$1 AND t.id=$2 AND
 (t.user_id=$3 OR $4) AND NOT m.internal`, fileID, id, a.id, a.staff).Scan(&key, &prefix, &mime, &size, &sha)
	if err != nil {
		return nil, err
	}
	store, active, err := h.objects(ctx)
	if err != nil || prefix != active || size < 1 || size > maxImageBytes {
		return nil, errStorage
	}
	stream, err := store.Download(ctx, prefix+"/"+key)
	if err != nil || stream == nil {
		return nil, errStorage
	}
	defer func() { _ = stream.Close() }()
	body, err := io.ReadAll(io.LimitReader(stream, int64(size)+1))
	digest := sha256.Sum256(body)
	if err != nil || len(body) != size || !bytes.Equal(sha, digest[:]) {
		return nil, errStorage
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", "inline")
	c.Header("Cross-Origin-Resource-Policy", "same-origin")
	c.Data(http.StatusOK, mime, body)
	return nil, nil
}

func loadAttachments(ctx context.Context, tx *sql.Tx, d *ticketDetail) error {
	rows, err := tx.QueryContext(ctx, `SELECT m.id,f.id,f.media_type,f.byte_size FROM sources_ticket_messages m
 JOIN sources_ticket_attachments f ON m.id=f.message_id WHERE m.ticket_id=$1 AND NOT m.internal ORDER BY m.id,f.id`, d.ID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	byID := make(map[int64]*message, len(d.Messages))
	for i := range d.Messages {
		byID[d.Messages[i].ID] = &d.Messages[i]
	}
	for rows.Next() {
		var mid int64
		var f attachment
		if err := rows.Scan(&mid, &f.ID, &f.ContentType, &f.Size); err != nil {
			return err
		}
		if m := byID[mid]; m != nil {
			m.Attachments = append(m.Attachments, f)
		}
	}
	return rows.Err()
}
