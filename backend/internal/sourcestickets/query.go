package sourcestickets

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

type ticket struct {
	ID         int64     `json:"id"`
	Title      string    `json:"title"`
	Category   string    `json:"category"`
	Status     string    `json:"status"`
	UserID     int64     `json:"user_id"`
	AssigneeID *int64    `json:"assignee_id"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	Unread     bool      `json:"unread"`
}

type message struct {
	Attachments []attachment `json:"attachments,omitempty"`
	ID          int64        `json:"id"`
	AuthorID    int64        `json:"author_id"`
	IsStaff     bool         `json:"is_staff"`
	Internal    bool         `json:"internal"`
	Body        string       `json:"body"`
	CreatedAt   time.Time    `json:"created_at"`
}

type ticketDetail struct {
	ticketFieldsInput
	ticket
	Messages []message `json:"messages"`
}

type ticketPage struct {
	Items  []ticket      `json:"items"`
	Total  int64         `json:"total"`
	Counts *ticketCounts `json:"counts,omitempty"`
	Quota  *ticketQuota  `json:"quota,omitempty"`
}

type ticketCounts struct {
	All    int64 `json:"all"`
	Unread int64 `json:"unread"`
	Open   int64 `json:"open"`
	Closed int64 `json:"closed"`
}

func (t *ticket) scan(row interface{ Scan(...any) error }) error {
	err := row.Scan(&t.ID, &t.Title, &t.Category, &t.Status, &t.UserID,
		&t.AssigneeID, &t.CreatedAt, &t.UpdatedAt, &t.Unread)
	t.Category = canonicalCategory(t.Category)
	return err
}

const ticketFields = `id, title, category, status, user_id, assignee_id, created_at, updated_at`
const selectTicket = `SELECT ` + ticketFields + `,
	CASE WHEN $2 THEN NOT EXISTS (
		SELECT 1 FROM sources_ticket_admin_reads r
		WHERE r.ticket_id = t.id AND r.admin_id = $1 AND r.owner_revision = t.owner_revision
	) ELSE t.user_unread END`
const visibleTickets = ` FROM sources_tickets t WHERE (t.user_id = $1 OR $2)`

// Search only the public conversation, using literal substrings even for '%' and '_'.
const matchingTickets = visibleTickets + `
	AND ($4 = '' OR t.category = $4
		OR ($4 = 'billing' AND t.category = 'usage') OR ($4 = 'other' AND t.category = 'feedback'))
	AND ($6 = '' OR strpos(lower(t.title), lower($6)) > 0
		OR strpos('#' || t.id::text, $6) > 0
		OR EXISTS (SELECT 1 FROM sources_ticket_messages m
			WHERE m.ticket_id = t.id AND NOT m.internal AND strpos(lower(m.body || COALESCE(m.body_tail,'')), lower($6)) > 0))`

const ticketSelection = `($3 = '' OR t.status = $3)
	AND ($5 = 'all'
		OR ($5 = 'unread' AND t.user_unread)
		OR (t.status <> 'closed' AND (
			$5 = 'open'
			OR ($5 = 'unassigned' AND t.assignee_id IS NULL)
			OR ($5 = 'mine' AND t.assignee_id = $1))))`
const filteredTickets = matchingTickets + " AND " + ticketSelection

// Only total and the page of items follow the selected tab. All tab counts
// share the same search and category, even when the requested page is empty.
const userSummary = `SELECT count(*) FILTER (WHERE ` + ticketSelection + `),
	count(*), count(*) FILTER (WHERE t.user_unread),
	count(*) FILTER (WHERE t.status <> 'closed'), count(*) FILTER (WHERE t.status = 'closed'),
	` + quotaFields + matchingTickets

func (h *Handler) list(c *gin.Context, a actor, _ int64) (any, error) {
	page, size := response.ParsePagination(c)
	status, category := c.Query("status"), canonicalCategory(c.Query("category"))
	q, scope := strings.TrimSpace(c.Query("q")), c.Query("scope")
	if (status != "" && !validStatus(status)) || (category != "" && !validCategory(category)) ||
		(q != "" && !validText(q, 2000)) {
		return nil, errInvalid
	}
	switch scope {
	case "", "all":
		scope = "all"
	case "mine":
		if !a.staff {
			scope = "all" // User routes already select only the caller's tickets.
		}
	case "unassigned":
	case "open", "unread":
		if a.staff {
			return nil, errInvalid
		}
	default:
		return nil, errInvalid
	}

	ctx := c.Request.Context()
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	args := []any{a.id, a.staff, status, category, scope, q}
	result := ticketPage{Items: []ticket{}}
	if a.staff {
		err = tx.QueryRowContext(ctx, "SELECT count(*)"+filteredTickets, args...).Scan(&result.Total)
	} else {
		counts := &ticketCounts{}
		result.Counts, result.Quota = counts, &ticketQuota{}
		err = result.Quota.scan(tx.QueryRowContext(ctx, userSummary, args...),
			&result.Total, &counts.All, &counts.Unread, &counts.Open, &counts.Closed)
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, selectTicket+filteredTickets+
		` ORDER BY t.updated_at DESC, t.id DESC LIMIT $7 OFFSET $8`, append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var item ticket
		if err := item.scan(rows); err != nil {
			return nil, err
		}
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}

func (h *Handler) detail(c *gin.Context, a actor, id int64) (any, error) {
	ctx := c.Request.Context()
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	result := ticketDetail{Messages: []message{}}
	if err := result.scan(tx.QueryRowContext(ctx, selectTicket+visibleTickets+" AND t.id = $3", a.id, a.staff, id)); err != nil {
		return nil, err
	}
	var details []byte
	if err := tx.QueryRowContext(ctx, "SELECT details FROM sources_tickets WHERE id=$1", id).Scan(&details); err != nil {
		return nil, err
	}
	if len(details) != 0 {
		if err := json.Unmarshal(details, &result.ticketFieldsInput); err != nil {
			return nil, err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, author_id, is_staff, internal, body || COALESCE(body_tail,''), created_at
		FROM sources_ticket_messages WHERE ticket_id = $1 AND (NOT internal OR $2) ORDER BY id`, id, a.staff)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var m message
		if err := rows.Scan(&m.ID, &m.AuthorID, &m.IsStaff, &m.Internal, &m.Body, &m.CreatedAt); err != nil {
			return nil, err
		}
		result.Messages = append(result.Messages, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := loadAttachments(ctx, tx, &result); err != nil {
		return nil, err
	}
	return result, nil
}
