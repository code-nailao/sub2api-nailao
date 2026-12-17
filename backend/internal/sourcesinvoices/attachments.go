package sourcesinvoices

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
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

type attachment struct {
	id       int64
	format   string
	objectID uuid.UUID
	data     []byte
	digest   []byte
}
type delivery struct {
	number, revision string
	confirmedTerms   bool
	files            []attachment
}

// Read bounded parts directly. Do not spool invoices to the server's temp directory.
func parseDelivery(c *gin.Context) (delivery, error) {
	var d delivery
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 3*invoiceFileLimit+(64<<10))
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
		case "number", "revision", "confirmed_terms":
			if seen[field] || part.FileName() != "" {
				return d, errInput
			}
			seen[field] = true
			raw, err := io.ReadAll(io.LimitReader(part, 257))
			if err != nil || len(raw) > 256 || !utf8.Valid(raw) {
				return d, errInput
			}
			switch field {
			case "confirmed_terms":
				if string(raw) != "true" {
					return d, errInput
				}
				d.confirmedTerms = true
			case "number":
				d.number = strings.TrimSpace(string(raw))
			case "revision":
				d.revision = string(raw)
			}
		case "files":
			if len(d.files) >= 3 || part.FileName() == "" {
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
			sum := sha256.Sum256(data)
			d.files = append(d.files, attachment{format: format, objectID: uuid.New(), data: data, digest: sum[:]})
		default:
			return d, errInput
		}
	}
	if !seen["revision"] || d.number == "" || !cleanText(d.number, 64) {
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
	var status, number string
	var configured bool
	if err = h.db.QueryRowContext(ctx, "SELECT status,number,terms IS NOT NULL FROM sources_invoices WHERE id=$1", id).Scan(&status, &number, &configured); err != nil {
		return nil, err
	}
	if (status != "pending" && status != "issued") || (status == "issued" && number != d.number) {
		return nil, errFileVersion
	}
	if status == "pending" && configured && !d.confirmedTerms {
		return nil, errInput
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
		var uid, total int64
		var current, currentNumber, revision string
		if err := tx.QueryRowContext(ctx, `SELECT user_id,amount_cents,status,number FROM sources_invoices
     WHERE id=$1 FOR UPDATE`, id).Scan(&uid, &total, &current, &currentNumber); err != nil {
			return err
		}
		if status != current || currentNumber != number {
			return errFileVersion
		}
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(string_agg(id::text,',' ORDER BY id),'')
     FROM sources_invoice_attachments WHERE invoice_id=$1 AND published_at IS NOT NULL AND replaced_at IS NULL`, id).Scan(&revision); err != nil {
			return err
		}
		if revision != d.revision {
			return errFileVersion
		}
		if status == "pending" {
			if err := finishReview(ctx, tx, id, uid, total, adminID, decision{Status: "issued", Number: d.number, ConfirmedTerms: d.confirmedTerms}); err != nil {
				return err
			}
		}
		for _, f := range d.files {
			if _, err := tx.ExecContext(ctx, `UPDATE sources_invoice_attachments SET replaced_at=now()
      WHERE invoice_id=$1 AND format=$2 AND published_at IS NOT NULL AND replaced_at IS NULL`, id, f.format); err != nil {
				return err
			}
			var published int64
			if err := tx.QueryRowContext(ctx, `UPDATE sources_invoice_attachments SET published_at=now()
      WHERE id=$1 AND invoice_id=$2 AND published_at IS NULL RETURNING id`, f.id, id).Scan(&published); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		// A commit error may represent a lost response. Delete only confirmed drafts.
		h.discard(store, prefix, d.files)
		return nil, err
	}
	return gin.H{"status": "issued"}, nil
}

func (h *Handler) download(admin bool) action {
	return func(c *gin.Context, uid int64) (any, error) {
		id, err := pathID(c)
		if err != nil {
			return nil, err
		}
		fileID, err := strconv.ParseInt(c.Param("fileId"), 10, 64)
		if err != nil || fileID <= 0 {
			return nil, errInput
		}
		var f attachment
		var prefix string
		var size int64
		ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
		defer cancel()
		err = h.db.QueryRowContext(ctx, `SELECT f.object_id,f.storage_prefix,f.format,f.size_bytes,f.sha256
    FROM sources_invoice_attachments f JOIN sources_invoices i ON i.id=f.invoice_id
    WHERE i.id=$1 AND f.id=$2 AND (i.user_id=$3 OR $4) AND i.status='issued'
    AND f.published_at IS NOT NULL AND f.replaced_at IS NULL`, id, fileID, uid, admin).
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
			if err != nil {
				continue
			}
			data, readErr := io.ReadAll(io.LimitReader(stream, size+1))
			closeErr := stream.Close()
			sum := sha256.Sum256(data)
			if readErr != nil || closeErr != nil || int64(len(data)) != size || !bytes.Equal(sum[:], f.digest) {
				continue
			}
			c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"invoice-%d.%s\"", id, f.format))
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("Cache-Control", "private, no-store")
			c.Data(http.StatusOK, "application/octet-stream", data)
			return nil, nil
		}
		return nil, errStorage
	}
}
