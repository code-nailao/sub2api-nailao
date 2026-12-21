package sourcesinvoices

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

type invoiceStorage interface {
	InvoiceObjectStore(context.Context) (service.BackupObjectStore, string, error)
}

func NewWithStorage(db *sql.DB, storage invoiceStorage) *Handler {
	return &Handler{db: db, storage: storage}
}

var (
	errAttachment         = errors.New("请上传有效的 PDF、OFD 或 XML 原件，每种格式限一份")
	errAttachmentTooLarge = errors.New("单份发票附件不能超过 10 MiB")
	errStorage            = errors.New("发票文件暂不可用，请检查备份对象存储配置或稍后重试")
	errFileVersion        = errors.New("开票状态或附件已更新，请刷新后重新核对")
)

// The table and object namespace are selected by the route or multipart
// field, never by a client-supplied path, MIME type or object name.
type invoiceFileKind uint8

const (
	originalFile invoiceFileKind = iota
	pictureFile
)

func (k invoiceFileKind) table() string {
	if k == pictureFile {
		return "sources_invoice_pictures"
	}
	return "sources_invoice_attachments"
}

type attachment struct {
	kind     invoiceFileKind
	id       int64
	format   string
	objectID uuid.UUID
	data     []byte
	digest   []byte
}

func newAttachment(kind invoiceFileKind, format string, data []byte) attachment {
	sum := sha256.Sum256(data)
	return attachment{kind: kind, format: format, objectID: uuid.New(), data: data, digest: sum[:]}
}

type delivery struct {
	number, revision string
	pictureRevision  *string
	pictureCount     int
	round            reworkID
	confirmedTerms   bool
	files            []attachment
}

func (d delivery) hasOriginals() bool { return len(d.files) > d.pictureCount }

const deliveryLimit = 3*invoiceFileLimit + invoicePictureCount*invoicePictureLimit + (64 << 10)

// Read bounded parts directly. Do not spool invoices to the server's temp directory.
func parseDelivery(c *gin.Context) (delivery, error) {
	var d delivery
	if c.Request.ContentLength > deliveryLimit {
		return d, errAttachmentTooLarge
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, deliveryLimit)
	r, err := c.Request.MultipartReader()
	if err != nil {
		return d, errAttachment
	}
	seen := map[string]bool{}
	for {
		part, err := r.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil || part.Header.Get("Content-Transfer-Encoding") != "" {
			return d, errAttachment
		}
		field := part.FormName()
		switch field {
		case "number", "revision", "picture_revision", "confirmed_terms", "rework_id":
			if seen[field] || part.FileName() != "" {
				return d, errInput
			}
			seen[field] = true
			raw, err := io.ReadAll(io.LimitReader(part, 257))
			if err != nil || len(raw) > 256 || !utf8.Valid(raw) {
				return d, errInput
			}
			switch field {
			case "rework_id":
				if err := d.round.UnmarshalJSON(raw); err != nil {
					return d, errInput
				}
			case "confirmed_terms":
				if string(raw) != "true" {
					return d, errInput
				}
				d.confirmedTerms = true
			case "number":
				d.number = strings.TrimSpace(string(raw))
			case "revision":
				d.revision = string(raw)
			case "picture_revision":
				revision := string(raw)
				if !cleanText(revision, 64) {
					return d, errInput
				}
				d.pictureRevision = &revision
			}
		case "files":
			if len(d.files)-d.pictureCount >= 3 || part.FileName() == "" {
				return d, errAttachment
			}
			data, err := io.ReadAll(io.LimitReader(part, invoiceFileLimit+1))
			if err != nil || len(data) > invoiceFileLimit {
				return d, errAttachmentTooLarge
			}
			format, err := validateInvoiceFile(part.FileName(), data)
			if err != nil || seen[format] {
				return d, errAttachment
			}
			seen[format] = true
			d.files = append(d.files, newAttachment(originalFile, format, data))
		case "pictures":
			if d.pictureCount >= invoicePictureCount {
				return d, errPictureLimit
			}
			// Part.FileName strips directories; validate the original name too.
			_, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
			if err != nil || part.FileName() == "" || params["filename"] != part.FileName() {
				return d, errPicture
			}
			data, err := io.ReadAll(io.LimitReader(part, invoicePictureLimit+1))
			if err != nil {
				return d, errPicture
			}
			format, err := validateInvoicePicture(c.Request.Context(), part.FileName(), data)
			if err != nil {
				return d, err
			}
			d.pictureCount++
			d.files = append(d.files, newAttachment(pictureFile, format, data))
		default:
			return d, errInput
		}
	}
	// Count the epilogue too if a streaming client omitted Content-Length.
	if _, err := io.Copy(io.Discard, c.Request.Body); err != nil {
		return d, errAttachmentTooLarge
	}
	if !seen["revision"] || d.number == "" || !cleanText(d.number, 64) ||
		(d.pictureCount > 0 && d.pictureRevision == nil) {
		return d, errInput
	}
	if len(d.files) == 0 {
		return d, errAttachment
	}
	return d, nil
}

func (h *Handler) objects(ctx context.Context) (service.BackupObjectStore, string, error) {
	if h.storage == nil {
		return nil, "", errStorage
	}
	store, prefix, err := h.storage.InvoiceObjectStore(ctx)
	if err != nil || store == nil || prefix == "" {
		return nil, "", errStorage
	}
	return store, prefix, nil
}

func (f attachment) keys(prefix string) [2]string {
	if f.kind == pictureFile {
		prefix += "/pictures"
	}
	suffix := "/" + f.objectID.String() + "." + f.format
	return [2]string{prefix + "/originals" + suffix, prefix + "/archive" + suffix}
}

func (h *Handler) upload(c *gin.Context, adminID int64) (any, error) {
	id, err := pathID(c)
	if err != nil {
		return nil, err
	}
	d, err := parseDelivery(c)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()
	before, err := readInvoiceState(h.db.QueryRowContext(ctx, invoiceStateSQL, id), d.round)
	if err != nil {
		return nil, err
	}
	// A supplemental upload can never register a number or publish the first
	// delivery. A non-empty revision must match real current originals below.
	if !d.hasOriginals() && (before.needsNumber || d.revision == "") {
		return nil, errPictureNeedsOriginal
	}
	if before.needsNumber {
		if d.revision != "" {
			return nil, errFileVersion
		}
		if before.configured && !d.confirmedTerms {
			return nil, errInput
		}
	} else if before.status != "issued" || before.number != d.number {
		return nil, errFileVersion
	}
	if d.pictureCount != 0 {
		// Fail before touching storage for missing originals or stale groups.
		// Both checks are repeated after the upload under the invoice lock.
		if err := checkRevision(ctx, h.db, id, originalFile, d.revision); err != nil {
			return nil, err
		}
		if err := checkRevision(ctx, h.db, id, pictureFile, *d.pictureRevision); err != nil {
			return nil, err
		}
	}
	store, prefix, err := h.objects(ctx)
	if err != nil {
		return nil, err
	}
	h.reapDrafts(ctx, store, prefix)
	// Keep slow object storage calls outside the invoice row lock.
	if err = h.stage(ctx, id, adminID, prefix, d.files); err != nil {
		return nil, err
	}
	for _, file := range d.files {
		for _, key := range file.keys(prefix) {
			n, putErr := store.Upload(ctx, key, bytes.NewReader(file.data), "application/octet-stream")
			if putErr != nil || n != int64(len(file.data)) {
				h.discard(store, prefix, d.files)
				return nil, errStorage
			}
		}
	}
	err = h.write(ctx, func(tx *sql.Tx) error {
		current, err := readInvoiceState(tx.QueryRowContext(ctx, invoiceStateSQL+" FOR UPDATE", id), d.round)
		if err != nil {
			return err
		}
		if before.status != current.status || before.number != current.number {
			return errFileVersion
		}
		if d.pictureRevision != nil {
			if err := checkRevision(ctx, tx, id, pictureFile, *d.pictureRevision); err != nil {
				return err
			}
		}
		if current.needsNumber {
			issue := decision{Status: "issued", Number: d.number, ConfirmedTerms: d.confirmedTerms, ReworkID: d.round}
			if err := finishReview(ctx, tx, id, adminID, current, issue); err != nil {
				return err
			}
		} else if err := checkRevision(ctx, tx, id, originalFile, d.revision); err != nil {
			return err
		}
		return d.publish(ctx, tx, id)
	})
	if err != nil {
		// A commit error may represent a lost response. Delete only confirmed drafts.
		h.discard(store, prefix, d.files)
		return nil, err
	}
	return gin.H{"status": "issued", "stage": "delivered", "rework_id": d.round, "reworking": false}, nil
}

// Originals replace only their own format. A non-empty picture batch replaces
// the entire group in the same transaction; omission leaves it untouched.
func (d delivery) publish(ctx context.Context, tx *sql.Tx, id int64) error {
	var pictures []int64
	for _, f := range d.files {
		if f.kind == pictureFile {
			pictures = append(pictures, f.id)
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE sources_invoice_attachments SET replaced_at=statement_timestamp()
			WHERE invoice_id=$1 AND format=$2 AND published_at IS NOT NULL AND replaced_at IS NULL`, id, f.format); err != nil {
			return err
		}
		var published int64
		if err := tx.QueryRowContext(ctx, `UPDATE sources_invoice_attachments SET published_at=statement_timestamp()
			WHERE id=$1 AND invoice_id=$2 AND published_at IS NULL RETURNING id`, f.id, id).Scan(&published); err != nil {
			return err
		}
	}
	if len(pictures) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sources_invoice_pictures SET replaced_at=statement_timestamp()
		WHERE invoice_id=$1 AND published_at IS NOT NULL AND replaced_at IS NULL`, id); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE sources_invoice_pictures
		SET published_at=statement_timestamp(),rework_id=NULLIF($3::bigint,0)
		WHERE invoice_id=$1 AND id=ANY($2) AND published_at IS NULL`, id, pq.Array(pictures), d.round)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != int64(len(pictures)) {
		return errFileVersion
	}
	return nil
}

func (kind invoiceFileKind) authorizedFile() string {
	current := currentInvoiceFile
	if kind == pictureFile {
		current = currentInvoicePicture
	}
	return ` FROM ` + kind.table() + ` f JOIN sources_invoices i ON i.id=f.invoice_id
    WHERE i.id=$1 AND f.id=$2 AND (i.user_id=$3 OR $4) AND i.status='issued'
    AND f.published_at IS NOT NULL AND (
        (` + current + `)
        OR ($4 AND f.replaced_at IS NOT NULL AND EXISTS (
            SELECT 1 FROM sources_invoice_reworks r WHERE r.id=f.archived_rework_id AND r.invoice_id=i.id)))`
}

func (h *Handler) download(admin bool, kind invoiceFileKind) action {
	authorizedInvoiceFile := kind.authorizedFile()
	return func(c *gin.Context, uid int64) (any, error) {
		id, err := pathID(c)
		if err != nil {
			return nil, err
		}
		fileID, err := strconv.ParseInt(c.Param("fileId"), 10, 64)
		if err != nil || fileID <= 0 {
			return nil, errInput
		}
		f := attachment{kind: kind}
		var prefix string
		var size int64
		ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
		defer cancel()
		err = h.db.QueryRowContext(ctx, `SELECT f.object_id,f.storage_prefix,f.format,f.size_bytes,f.sha256`+authorizedInvoiceFile, id, fileID, uid, admin).
			Scan(&f.objectID, &prefix, &f.format, &size, &f.digest)
		if err != nil {
			return nil, err
		}
		store, _, err := h.objects(ctx)
		if err != nil {
			return nil, err
		}
		for _, key := range f.keys(prefix) {
			stream, err := store.Download(ctx, key)
			if err != nil || stream == nil {
				continue
			}
			data, readErr := io.ReadAll(io.LimitReader(stream, size+1))
			closeErr := stream.Close()
			sum := sha256.Sum256(data)
			if readErr != nil || closeErr != nil || int64(len(data)) != size || !bytes.Equal(sum[:], f.digest) {
				continue
			}
			// A reopen or replacement may have retired the file while storage was reading it.
			var visible bool
			if err := h.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1"+authorizedInvoiceFile+")", id, fileID, uid, admin).Scan(&visible); err != nil {
				return nil, err
			}
			if !visible {
				return nil, sql.ErrNoRows
			}
			name := fmt.Sprintf("invoice-%d.%s", id, f.format)
			if kind == pictureFile {
				name = fmt.Sprintf("invoice-%d-picture-%d.%s", id, fileID, f.format)
			}
			c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", name))
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("Cache-Control", "private, no-store")
			c.Data(http.StatusOK, "application/octet-stream", data)
			return nil, nil
		}
		return nil, errStorage
	}
}
