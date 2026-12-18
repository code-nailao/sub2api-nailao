// Package sourcesdiagnostics provides a read-only administrator view of recent
// gateway observations, usage and operational errors.
package sourcesdiagnostics

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/gin-gonic/gin"
)

const (
	maxPage      = 20
	historyHours = 7 * 24
)

type filter struct {
	page, size, hours int
	account           int64
	request, upstream string
	zero, errors      bool
	detail            string
}

func parseFilter(raw, detail string) (filter, bool) {
	f := filter{page: 1, size: 20, hours: 24, detail: detail}
	if len(raw) > 1024 {
		return f, false
	}
	q, err := url.ParseQuery(raw)
	if err != nil {
		return f, false
	}
	for k, v := range q {
		if len(v) != 1 || (detail != "" && k != "timezone") {
			return f, false
		}
		switch k {
		case "timezone": // Injected by the console. This API uses elapsed hours.
		case "request_id", "upstream_request_id":
			value := timing.SafeID(strings.TrimSpace(v[0]))
			if value == "" {
				return f, false
			}
			if k == "request_id" {
				f.request = value
			} else {
				f.upstream = value
			}
		case "account_id":
			f.account, err = strconv.ParseInt(v[0], 10, 64)
			if err != nil || f.account <= 0 {
				return f, false
			}
		case "page", "page_size", "hours":
			n, err := strconv.Atoi(v[0])
			if err != nil || n < 1 {
				return f, false
			}
			switch k {
			case "page":
				f.page = n
			case "page_size":
				f.size = n
			case "hours":
				f.hours = n
			}
		case "zero_output", "errors_only":
			if v[0] != "true" && v[0] != "false" {
				return f, false
			}
			if k == "zero_output" {
				f.zero = v[0] == "true"
			} else {
				f.errors = v[0] == "true"
			}
		default:
			return f, false
		}
	}
	if detail != "" {
		if len(detail) < 2 || len(detail) > 20 || !strings.ContainsAny(detail[:1], "ute") {
			return f, false
		}
		id, err := strconv.ParseInt(detail[1:], 10, 64)
		if err != nil || id <= 0 || strconv.FormatInt(id, 10) != detail[1:] {
			return f, false
		}
	}
	if (detail != "" || f.request != "" || f.upstream != "") && !q.Has("hours") {
		f.hours = historyHours
	}
	return f, f.page <= maxPage && f.size <= 50 && f.hours <= historyHours && (f.request == "" || f.upstream == "")
}

// Register requires the application's authenticated administrator group.
func (h *Handler) Register(group *gin.RouterGroup) {
	if group == nil {
		return
	}
	group.GET("/connections", h.handle)
	group.GET("/connections/:id", h.handle)
}

func (h *Handler) handle(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "Authentication required")
		return
	}
	if role, _ := middleware.GetUserRoleFromContext(c); role != domain.RoleAdmin {
		response.Forbidden(c, "Administrator access required")
		return
	}
	f, ok := parseFilter(c.Request.URL.RawQuery, c.Param("id"))
	if !ok {
		response.ErrorWithDetails(c, http.StatusBadRequest, "Invalid diagnostic filters", "DIAGNOSTICS_INVALID_FILTER", nil)
		return
	}
	select {
	case h.queries <- struct{}{}:
		defer func() { <-h.queries }()
		if h.db != nil {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
			defer cancel()
			result, err := h.read(ctx, f)
			if err == nil {
				response.Success(c, result)
				return
			}
			if errors.Is(err, sql.ErrNoRows) {
				response.NotFound(c, "Diagnostic record not found")
				return
			}
		}
	default:
	}
	response.ErrorWithDetails(c, http.StatusServiceUnavailable, "Request diagnostics unavailable", "DIAGNOSTICS_UNAVAILABLE", nil)
}
