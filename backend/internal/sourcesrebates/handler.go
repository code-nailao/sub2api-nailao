// Package sourcesrebates serves a read-only view of the signed-in user's affiliate ledger.
package sourcesrebates

import (
	"context"
	"database/sql"
	"net/url"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	db *sql.DB
}

func New(db *sql.DB) *Handler { return &Handler{db: db} }

// Register is mounted on the authenticated /user group.
func (h *Handler) Register(group *gin.RouterGroup) {
	group.GET("/aff/records", h.list)
}

func (h *Handler) list(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	_, apiKey := c.Get(string(middleware.ContextKeyAPIKey))
	if method := c.GetString("auth_method"); apiKey || (method != "" && method != "jwt") {
		response.Forbidden(c, "Console session required")
		return
	}
	f, ok := parseFilter(c.Request.URL.RawQuery)
	if !ok {
		response.BadRequest(c, "Invalid rebate filter")
		return
	}
	page, size := response.ParsePagination(c)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	items, total, err := h.records(ctx, subject.UserID, f, size, (page-1)*size)
	if err != nil {
		response.InternalError(c, "Unable to load rebate records")
		return
	}
	response.Paginated(c, items, total, page, size)
}

type filter struct {
	inviteeID  *int64
	start, end *time.Time
	status     string
	sourceType string
}

func parseFilter(rawQuery string) (filter, bool) {
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return filter{}, false
	}
	for key, values := range q {
		if len(values) != 1 {
			return filter{}, false
		}
		switch key {
		case "page", "page_size":
			n, err := strconv.ParseUint(values[0], 10, 31)
			if err != nil || n == 0 || (key == "page_size" && n > 1000) {
				return filter{}, false
			}
		case "source_user_id", "source_type", "status", "start_at", "end_at", "timezone":
		default:
			return filter{}, false
		}
	}
	f := filter{status: q.Get("status"), sourceType: q.Get("source_type")}
	switch f.status {
	case "", "credited", "frozen", "transferred", "withdrawn":
	default:
		return filter{}, false
	}
	switch f.sourceType {
	case "", "order", "unknown", "transfer", "withdraw":
	default:
		return filter{}, false
	}
	if q.Has("source_user_id") {
		id, err := strconv.ParseInt(q.Get("source_user_id"), 10, 64)
		if err != nil || id <= 0 {
			return filter{}, false
		}
		f.inviteeID = &id
	}
	loc := timezone.Location()
	if zone := q.Get("timezone"); zone != "" {
		loc, err = time.LoadLocation(zone)
		if err != nil {
			return filter{}, false
		}
	}
	if start := q.Get("start_at"); start != "" {
		day, err := time.ParseInLocation(time.DateOnly, start, loc)
		if err != nil || day.Year() < 1 {
			return filter{}, false
		}
		f.start = &day
	}
	if end := q.Get("end_at"); end != "" {
		day, err := time.ParseInLocation(time.DateOnly, end, loc)
		if err != nil || day.Year() < 1 || (f.start != nil && day.Before(*f.start)) {
			return filter{}, false
		}
		// The selected end date is inclusive even on short and long local days.
		next := day.AddDate(0, 0, 1)
		f.end = &next
	}
	return f, true
}
