package sourcesinvoices

import (
	"context"
	"database/sql"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Persist a cleanup handle before sending bytes. A later upload can collect
// abandoned handles even if this process stopped halfway through a delivery.
func (h *Handler) stage(ctx context.Context, id, adminID int64, prefix string, files []attachment) error {
	return h.write(ctx, func(tx *sql.Tx) error {
		for i := range files {
			f := &files[i]
			if err := tx.QueryRowContext(ctx, `INSERT INTO sources_invoice_attachments
     (invoice_id,format,size_bytes,sha256,storage_prefix,object_id,uploaded_by)
     VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
				id, f.format, len(f.data), f.digest, prefix, f.objectID, adminID).Scan(&f.id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (h *Handler) discard(store service.BackupObjectStore, prefix string, files []attachment) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	for _, f := range files {
		// Wait for any ambiguous publishing transaction to resolve first.
		var id int64
		if err := h.db.QueryRowContext(ctx, `SELECT id FROM sources_invoice_attachments
    WHERE id=$1 AND object_id=$2 AND published_at IS NULL FOR UPDATE`, f.id, f.objectID).Scan(&id); err != nil {
			continue
		}
		keys := f.keys(prefix)
		if store.Delete(ctx, keys[0]) != nil || store.Delete(ctx, keys[1]) != nil {
			continue
		}
		_, _ = h.db.ExecContext(ctx, `DELETE FROM sources_invoice_attachments WHERE id=$1 AND published_at IS NULL`, id)
	}
}

func (h *Handler) reapDrafts(ctx context.Context, store service.BackupObjectStore, prefix string) {
	rows, err := h.db.QueryContext(ctx, `SELECT id,object_id,format FROM sources_invoice_attachments
    WHERE published_at IS NULL AND created_at<now()-interval '1 hour' AND storage_prefix=$1
    ORDER BY created_at LIMIT 3`, prefix)
	if err != nil {
		return
	}
	var files []attachment
	for rows.Next() {
		var f attachment
		if rows.Scan(&f.id, &f.objectID, &f.format) == nil {
			files = append(files, f)
		}
	}
	if err := rows.Close(); err == nil && rows.Err() == nil && len(files) > 0 {
		h.discard(store, prefix, files)
	}
}
