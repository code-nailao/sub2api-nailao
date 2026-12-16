package sourcestickets

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

type newTicket struct {
	ticketFieldsInput
	Title    string `json:"title"`
	Category string `json:"category"`
	Body     string `json:"body"`
	ClientID string `json:"client_id,omitempty"`
}

func (h *Handler) create(c *gin.Context, a actor, _ int64) (any, error) {
	var req newTicket
	files, err := decodeSubmission(c, &req)
	if err != nil {
		return nil, err
	}
	req.Title, req.Body = strings.TrimSpace(req.Title), strings.TrimSpace(req.Body)
	req.Category = canonicalCategory(req.Category)
	if !validCategory(req.Category) || !req.normalize(req.Category) || !validText(req.Title, 60) || !validText(req.Body, 10000) {
		return nil, errInvalid
	}
	ctx := c.Request.Context()
	sub, err := newSubmission(0, req.ClientID, req, files)
	if err != nil {
		return nil, err
	}
	if result, err := sub.replay(ctx, h.db, a, 0); err != nil || result != nil {
		return result, err
	}
	// Reject an exhausted quota before starting any object transfers. The
	// locked check below remains authoritative for concurrent requests.
	if len(files) > 0 {
		var quota ticketQuota
		if err := quota.scan(h.db.QueryRowContext(ctx, "SELECT "+quotaFields, a.id)); err != nil {
			return nil, err
		}
		if quota.Limit > 0 && quota.Used >= quota.Limit {
			if result, err := sub.replay(ctx, h.db, a, 0); err != nil || result != nil {
				return result, err
			}
			return nil, errDailyLimit
		}
	}
	return h.withImages(ctx, sub, files, func() (any, error) { return h.createTicket(ctx, a, req, sub) })
}

func (h *Handler) createTicket(ctx context.Context, a actor, req newTicket, sub *submission) (any, error) {
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// Take a fresh snapshot after waiting for any previous create by this user.
	// CURRENT_TIMESTAMP would still refer to the transaction start before the lock.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(
		hashtextextended('sources_tickets:' || $1::text, 0))`, a.id); err != nil {
		return nil, err
	}
	if result, err := sub.replay(ctx, tx, a, 0); err != nil || result != nil {
		return result, err
	}
	var quota ticketQuota
	var createdAt time.Time
	if err := quota.scan(tx.QueryRowContext(ctx, "SELECT statement_timestamp(), "+quotaFields, a.id), &createdAt); err != nil {
		return nil, err
	}
	if quota.Limit > 0 && quota.Used >= quota.Limit {
		return nil, errDailyLimit
	}
	details, err := json.Marshal(req.ticketFieldsInput)
	if err != nil {
		return nil, err
	}
	var t ticket
	err = t.scan(tx.QueryRowContext(ctx, `INSERT INTO sources_tickets (user_id, title, category, created_at, updated_at, details)
		VALUES ($1, $2, $3, $4, $4, $5) RETURNING `+ticketFields+", user_unread", a.id, req.Title, req.Category, createdAt, string(details)))
	if err != nil {
		return nil, err
	}
	if err := addMessage(ctx, tx, t.ID, a, req.Body, false, sub); err != nil {
		return nil, err
	}
	return t, tx.Commit()
}

func addMessage(ctx context.Context, tx *sql.Tx, id int64, a actor, body string, internal bool, sub *submission) error {
	var tail any
	if utf8.RuneCountInString(body) > 2000 {
		chars := []rune(body)
		body, tail = string(chars[:2000]), string(chars[2000:])
	}
	var messageID int64
	err := tx.QueryRowContext(ctx, `INSERT INTO sources_ticket_messages
 (ticket_id, author_id, is_staff, internal, body, body_tail) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		id, a.id, a.staff, internal, body, tail).Scan(&messageID)
	if err != nil {
		return err
	}
	return sub.publish(ctx, tx, a, messageID)
}

type update struct {
	Status     *string `json:"status"`
	AssigneeID *int64  `json:"assignee_id"`
}

func (h *Handler) patch(c *gin.Context, a actor, id int64) (any, error) {
	var req update
	if !decode(c, &req) || (req.Status == nil && req.AssigneeID == nil) ||
		(req.Status != nil && !validStatus(*req.Status)) {
		return nil, errInvalid
	}
	if req.AssigneeID != nil && (!a.staff || (*req.AssigneeID != 0 && *req.AssigneeID != a.id)) {
		return nil, errForbidden
	}
	return h.mutate(c.Request.Context(), a, id, change{update: req})
}

func (h *Handler) reply(c *gin.Context, a actor, id int64) (any, error) {
	var req struct {
		Body     string `json:"body"`
		Internal bool   `json:"internal"`
		ClientID string `json:"client_id,omitempty"`
	}
	files, err := decodeSubmission(c, &req)
	if err != nil {
		return nil, err
	}
	if req.Internal && !a.staff {
		return nil, errForbidden
	}
	req.Body = strings.TrimSpace(req.Body)
	if !validText(req.Body, 2000) || (req.Internal && len(files) > 0) {
		return nil, errInvalid
	}
	sub, err := newSubmission(id, req.ClientID, req, files)
	if err != nil {
		return nil, err
	}
	ctx := c.Request.Context()
	if sub != nil {
		var status string
		if err := h.db.QueryRowContext(ctx, "SELECT status"+visibleTickets+" AND t.id=$3", a.id, a.staff, id).Scan(&status); err != nil {
			return nil, err
		}
		if result, err := sub.replay(ctx, h.db, a, id); err != nil || result != nil {
			return result, err
		}
		if status == "closed" && !req.Internal {
			return nil, errClosed
		}
	}
	return h.withImages(ctx, sub, files, func() (any, error) {
		return h.mutate(ctx, a, id, change{body: req.Body, internal: req.Internal, sub: sub})
	})
}

func (h *Handler) read(c *gin.Context, a actor, id int64) (any, error) {
	return h.mutate(c.Request.Context(), a, id, change{read: true})
}

type change struct {
	sub *submission
	update
	body     string
	internal bool
	read     bool
}

type state struct {
	status   string
	assignee int64 // zero represents an unassigned ticket
}

func (s state) workingStatus() string {
	if s.assignee == 0 {
		return "open"
	}
	return "active"
}

func (s *state) apply(a actor, ch change) error {
	if ch.body != "" {
		if s.status == "closed" {
			return errClosed
		}
		if a.staff {
			if s.assignee == 0 {
				s.assignee = a.id
			}
			s.status = "waiting"
		} else {
			s.status = s.workingStatus()
		}
		return nil
	}
	if ch.AssigneeID != nil {
		s.assignee = *ch.AssigneeID
		if s.status == "open" || s.status == "active" {
			s.status = s.workingStatus()
		}
	}
	if ch.Status != nil {
		switch {
		case a.staff || *ch.Status == "closed":
			s.status = *ch.Status
		case (*ch.Status == "open" || *ch.Status == "active") &&
			(s.status == "closed" || s.status == "resolved"):
			s.status = s.workingStatus()
		default:
			return errForbidden
		}
	}
	return nil
}

// All writers lock the visible ticket first, including read receipts. An internal
// note writes only a message and cannot trigger a public change or a receipt.
func (h *Handler) mutate(ctx context.Context, a actor, id int64, ch change) (any, error) {
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var current state
	err = tx.QueryRowContext(ctx, `SELECT status, COALESCE(assignee_id, 0)`+visibleTickets+
		` AND t.id = $3 FOR UPDATE`, a.id, a.staff, id).Scan(&current.status, &current.assignee)
	if err != nil {
		return nil, err
	}
	if result, err := ch.sub.replay(ctx, tx, a, id); err != nil || result != nil {
		return result, err
	}
	if !ch.read && !ch.internal {
		next := current
		if err := next.apply(a, ch); err != nil {
			return nil, err
		}
		if next == current && ch.body == "" {
			return struct{}{}, tx.Commit()
		}
		_, err = tx.ExecContext(ctx, `UPDATE sources_tickets SET
			status = $2, assignee_id = NULLIF($3::bigint, 0), updated_at = clock_timestamp(),
			user_unread = $4, owner_revision = owner_revision + CASE WHEN $4 THEN 0 ELSE 1 END
			WHERE id = $1`, id, next.status, next.assignee, a.staff)
		if err != nil {
			return nil, err
		}
	}
	if ch.body != "" {
		if err := addMessage(ctx, tx, id, a, ch.body, ch.internal, ch.sub); err != nil {
			return nil, err
		}
	}
	switch {
	case a.staff && !ch.internal:
		_, err = tx.ExecContext(ctx, `INSERT INTO sources_ticket_admin_reads (ticket_id, admin_id, owner_revision)
			SELECT id, $2, owner_revision FROM sources_tickets WHERE id = $1
			ON CONFLICT (ticket_id, admin_id) DO UPDATE SET owner_revision = EXCLUDED.owner_revision`, id, a.id)
	case ch.read:
		_, err = tx.ExecContext(ctx, `UPDATE sources_tickets SET user_unread = FALSE WHERE id = $1 AND user_unread`, id)
	}
	if err != nil {
		return nil, err
	}
	return struct{}{}, tx.Commit()
}
