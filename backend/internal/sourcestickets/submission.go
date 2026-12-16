package sourcestickets

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

type ticketFieldsInput struct {
	Contact    string `json:"contact,omitempty"`
	OccurredAt string `json:"occurred_at,omitempty"`
	Model      string `json:"model,omitempty"`
	RequestID  string `json:"request_id,omitempty"`
	ErrorCode  string `json:"error_code,omitempty"`
	OrderNo    string `json:"order_no,omitempty"`
}

func (d *ticketFieldsInput) normalize(category string) bool {
	for _, field := range []struct {
		value *string
		max   int
	}{{&d.Contact, 128}, {&d.OccurredAt, 16}, {&d.Model, 128}, {&d.RequestID, 128}, {&d.ErrorCode, 64}, {&d.OrderNo, 128}} {
		s := strings.TrimSpace(*field.value)
		if s != "" && (!validText(s, field.max) || strings.IndexFunc(s, unicode.IsControl) >= 0) {
			return false
		}
		*field.value = s
	}
	if d.OccurredAt != "" {
		if category != "api" && category != "billing" {
			return false
		}
		const layout = "2006-01-02T15:04"
		when, err := time.ParseInLocation(layout, d.OccurredAt, beijing)
		if err != nil || when.Format(layout) != d.OccurredAt {
			return false
		}
	}
	return (category == "api" || (d.Model == "" && d.RequestID == "" && d.ErrorCode == "")) && (category == "billing" || d.OrderNo == "")
}

type submission struct {
	bound    bool
	clientID string
	digest   [sha256.Size]byte
	images   []stagedImage
}

// Bind the retry key to the route, normalized fields and ordered file contents.
func newSubmission(id int64, key string, payload any, files []imageFile) (*submission, error) {
	if key == "" && len(files) == 0 {
		return nil, nil
	}
	s := &submission{images: make([]stagedImage, len(files))}
	if key != "" {
		u, err := uuid.Parse(key)
		if err != nil || u == uuid.Nil || len(key) != 36 {
			return nil, errInvalid
		}
		s.clientID = u.String()
	}
	hasher := sha256.New()
	if err := json.NewEncoder(hasher).Encode([]any{id, payload}); err != nil {
		return nil, err
	}
	for i, file := range files {
		s.images[i] = stagedImage{objectID: uuid.NewString(), checksum: sha256.Sum256(file.Data)}
		_, _ = hasher.Write(s.images[i].checksum[:]) // hash.Hash.Write never returns an error.
	}
	copy(s.digest[:], hasher.Sum(nil))
	return s, nil
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Repeat this lookup inside the existing owner/ticket write lock: an earlier
// concurrent submission may have committed while the files were in flight.
func (s *submission) replay(ctx context.Context, q rowQuerier, a actor, ticketID int64) (any, error) {
	if s == nil || s.clientID == "" {
		return nil, nil
	}
	var match bool
	var id int64
	err := q.QueryRowContext(ctx, `SELECT r.fingerprint=$4,m.ticket_id FROM sources_ticket_submissions r
 JOIN sources_ticket_messages m ON m.id=r.message_id
 WHERE r.author_id=$1 AND r.is_staff=$2 AND r.client_id=$3`, a.id, a.staff, s.clientID, s.digest[:]).Scan(&match, &id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !match {
		return nil, errSubmissionConflict
	}
	if ticketID != 0 {
		return struct{}{}, nil
	}
	var result ticket
	err = result.scan(q.QueryRowContext(ctx, selectTicket+visibleTickets+" AND t.id=$3", a.id, a.staff, id))
	return result, err
}

func (s *submission) publish(ctx context.Context, tx *sql.Tx, a actor, messageID int64) error {
	if s == nil {
		return nil
	}
	if s.clientID != "" {
		var linked int64
		err := tx.QueryRowContext(ctx, `INSERT INTO sources_ticket_submissions
   (author_id,is_staff,client_id,fingerprint,message_id) VALUES($1,$2,$3,$4,$5)
   ON CONFLICT DO NOTHING RETURNING message_id`, a.id, a.staff, s.clientID, s.digest[:], messageID).Scan(&linked)
		if errors.Is(err, sql.ErrNoRows) {
			return errSubmissionConflict
		}
		if err != nil {
			return err
		}
	}
	for _, image := range s.images {
		var id int64
		if err := tx.QueryRowContext(ctx, `UPDATE sources_ticket_attachments SET message_id=$1
  WHERE object_id=$2 AND message_id IS NULL AND created_at > clock_timestamp()-interval '10 minutes' RETURNING id`, messageID, image.objectID).Scan(&id); err != nil {
			return err
		}
	}
	s.bound = true
	return nil
}
