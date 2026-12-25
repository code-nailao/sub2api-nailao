// Package sourcesbilling reads the authenticated user's existing balance history.
package sourcesbilling

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

type Handler struct {
	db         *sql.DB
	simpleMode bool
}

func New(db *sql.DB) *Handler {
	// Snapshot the same run mode that config.Load reads at startup. Simple
	// mode records priced usage even though the gateway skips wallet billing.
	return &Handler{db: db, simpleMode: config.NormalizeRunMode(viper.GetString("run_mode")) == config.RunModeSimple}
}

func (h *Handler) Register(group *gin.RouterGroup) {
	group.GET("/billing", h.list)
}

func (h *Handler) list(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	if method := c.GetString("auth_method"); method != "" && method != "jwt" {
		response.Forbidden(c, "Console session required")
		return
	}
	q, ok := parseQuery(c.Request.URL.RawQuery, time.Now())
	if !ok {
		response.ErrorWithDetails(c, http.StatusBadRequest, "Invalid billing filters", "BILLING_INVALID_FILTER", nil)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	result, err := h.read(ctx, subject.UserID, q)
	if err != nil {
		response.ErrorWithDetails(c, http.StatusInternalServerError, "Billing history unavailable", "BILLING_UNAVAILABLE", nil)
		return
	}
	response.Success(c, result)
}

type query struct {
	start, end      time.Time // Inclusive start and exclusive end.
	kind, direction string
	page, size      int
}

func parseQuery(raw string, now time.Time) (query, bool) {
	var q query
	values, err := url.ParseQuery(raw)
	if err != nil {
		return q, false
	}
	for key, entries := range values {
		switch key {
		case "page", "page_size", "type", "direction", "start_date", "end_date", "timezone":
		default:
			return q, false
		}
		if len(entries) != 1 {
			return q, false
		}
	}

	q.page = positiveInt(values.Get("page"), 1)
	q.size = positiveInt(values.Get("page_size"), 20)
	if q.page == 0 || q.size == 0 || q.size > 100 {
		return q, false
	}
	q.kind = values.Get("type")
	switch q.kind {
	case "all", "":
		q.kind = ""
	case "payment", "admin_credit", "redeem", "bonus", "deduction", "refund", "affiliate", "invoice_fee", "invoice_refund", "usage", "team_deposit", "team_withdraw":
	default:
		return q, false
	}
	q.direction = values.Get("direction")
	switch q.direction {
	case "all", "":
		q.direction = ""
	case "income", "expense":
	default:
		return q, false
	}

	zone := values.Get("timezone")
	if zone == "" {
		zone = timezone.Name()
		if zone == "Local" {
			zone = "UTC"
		}
	}
	if len(zone) > 64 || zone == "Local" {
		return q, false
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return q, false
	}
	first, last := values.Get("start_date"), values.Get("end_date")
	if first == "" && last == "" {
		last = now.In(loc).Format(time.DateOnly)
		first = now.In(loc).AddDate(0, 0, -29).Format(time.DateOnly)
	}
	start, err := time.ParseInLocation(time.DateOnly, first, loc)
	if err != nil || start.Year() < 1 {
		return q, false
	}
	end, err := time.ParseInLocation(time.DateOnly, last, loc)
	if err != nil || end.Before(start) || !end.Before(start.AddDate(0, 0, 366)) {
		return q, false
	}
	q.start, q.end = start, end.AddDate(0, 0, 1)
	return q, true
}

func positiveInt(value string, fallback int) int {
	if value == "" {
		return fallback
	}
	n, err := strconv.ParseUint(value, 10, 31)
	if err != nil {
		return 0
	}
	return int(n)
}
